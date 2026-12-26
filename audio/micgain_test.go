package audio

import (
	"math"
	"math/rand"
	"testing"
)

// strong é o nível das sílabas fortes de um trecho (o percentil 80 dos quadros).
func strong(x []float64) float64 {
	var l []float64
	for i := 0; i+FrameSize <= len(x); i += FrameSize {
		l = append(l, rmsFloat(x[i:i+FrameSize]))
	}
	for i := range l { // ordena
		for j := i; j > 0 && l[j] < l[j-1]; j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
	return l[len(l)*8/10]
}

// A voz sai com o mesmo volume qualquer que seja o do microfone, e já na
// primeira frase: quem fala baixo não passa os primeiros segundos inaudível.
func TestMicGainLevelsFirstSentence(t *testing.T) {
	eachNoiseMode(t, func(t *testing.T, mode string) {
		first := func(amp float64) float64 {
			e, _ := newTestEngine(t)
			e.SetNoiseMode(mode)
			rng := rand.New(rand.NewSource(5))
			in := make([]float64, 3*SampleRate)
			for i := range in {
				in[i] = rng.NormFloat64() * 8
			}
			v := &voiceSynth{f0: 220, amp: amp}
			for i, x := range v.next(SampleRate) {
				in[SampleRate+i] += x
			}
			_, _, sent := traceTx(e, in)
			return strong(region(sent, 1100, 2000))
		}
		normal := first(6000)
		for _, down := range []float64{12, 20} {
			quiet := first(6000 * math.Pow(10, -down/20))
			diff := 20 * math.Log10(quiet/normal)
			t.Logf("microfone %.0f dB mais baixo: primeira frase sai %.1f dB em relação à normal", down, diff)
			if diff < -5 {
				t.Errorf("microfone %.0f dB mais baixo: a primeira frase saiu %.1f dB abaixo", down, diff)
			}
		}
	})
}

// Depois de conhecer a voz de quem fala, uma voz bem mais baixa (alguém ao
// fundo, uma sílaba engolida) quase não puxa o ganho; e um ruído antes da voz,
// não confirmado, não mexe nele.
func TestMicGainHoldsForBackgroundVoice(t *testing.T) {
	g := newMicGain()
	for i := 0; i < 100; i++ {
		g.learn(3000, true)
	}
	own := g.gain
	for i := 0; i < 150; i++ { // 3 s de uma voz 20 dB abaixo
		g.learn(300, true)
	}
	if up := 20 * math.Log10(g.gain/own); up > 6 {
		t.Errorf("3 s de voz de fundo subiram o ganho em %.1f dB", up)
	}

	g = newMicGain()
	for i := 0; i < 50; i++ {
		g.learn(300, false)
	}
	if g.gain != 1 {
		t.Errorf("ruído sem voz mudou o ganho para %.2f", g.gain)
	}
}

// Com o ruído alto no próprio áudio (sem supressão), o ganho não o leva além do
// teto; e o ganho desligado não altera nada.
func TestMicGainNoiseCeilingAndOff(t *testing.T) {
	g := newMicGain()
	for i := 0; i < 50; i++ {
		g.learn(130, false)
	}
	for i := 0; i < 200; i++ {
		g.learn(400, true)
	}
	if out := 130 * g.gain; out > micMaxNoise*1.01 {
		t.Errorf("o ganho levou o ruído a %.0f (teto %.0f)", out, micMaxNoise)
	}
	buf := []float64{100, 100, 100, 100}
	g.apply(buf, false, false)
	for _, v := range buf {
		if v != 100 {
			t.Fatalf("ganho desligado alterou o áudio: %v", buf)
		}
	}
}
