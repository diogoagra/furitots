package audio

import (
	"math"
	"math/rand"
	"testing"

	"gopkg.in/hraban/opus.v2"
)

// runMusic é um bot de música tocando em estéreo: uma nota de 330 Hz só à esquerda
// e uma de 495 Hz só à direita. Devolve os dois lados do que sai.
func runMusic(t *testing.T, e *Engine, seconds float64, arrive func(sentMs float64) float64) (left, right []float64) {
	t.Helper()
	enc, err := opus.NewEncoder(SampleRate, 2, opus.AppAudio)
	if err != nil {
		t.Fatal(err)
	}
	enc.SetBitrate(128000)
	var packets [][]byte
	var at []float64
	pl, pr := 0.0, 0.0
	for ms := 0.0; ms < seconds*1000; ms += 20 {
		l, r := sine(FrameSize, 330, 6000, &pl), sine(FrameSize, 495, 6000, &pr)
		pcm := make([]int16, 2*FrameSize)
		for i := range l {
			pcm[2*i], pcm[2*i+1] = l[i], r[i]
		}
		buf := make([]byte, 1500)
		n, err := enc.Encode(pcm, buf)
		if err != nil {
			t.Fatal(err)
		}
		packets, at = append(packets, buf[:n]), append(at, arrive(ms))
	}
	block := make([]int16, FrameSize)
	next := 0
	for now := 0.0; now < seconds*1000; now += 10 {
		for next < len(packets) && at[next] <= now {
			e.PushVoice(0, 3, uint16(next), packets[next])
			next++
		}
		e.fillStereo(block)
		for i := 0; i < len(block); i += 2 {
			left, right = append(left, float64(block[i])), append(right, float64(block[i+1]))
		}
		if st := e.streams[voiceKey{0, 3}]; st != nil && len(st.pcm) != len(st.side.pcm) {
			t.Fatalf("em %.0f ms os dois lados se desencontraram: %d e %d amostras", now, len(st.pcm), len(st.side.pcm))
		}
	}
	return left, right
}

// toneLevel é a amplitude da frequência hz em x.
func toneLevel(x []float64, hz float64) float64 {
	var re, im float64
	for i, v := range x {
		w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(len(x)))
		s, c := math.Sincos(2 * math.Pi * hz * float64(i) / SampleRate)
		re, im = re+w*v*c, im+w*v*s
	}
	return 4 * math.Hypot(re, im) / float64(len(x))
}

func onTime(ms float64) float64 { return ms }

// A música em estéreo chega em estéreo: cada nota só do lado em que foi tocada, no
// volume em que foi tocada. Numa saída mono as duas se somam pela metade.
func TestStereoMusicStaysStereo(t *testing.T) {
	e, _ := newTestEngine(t)
	e.SetNormalizeVoices(false)
	l, r := runMusic(t, e, 2, onTime)
	l, r = l[SampleRate:], r[SampleRate:]
	own, leak := toneLevel(l, 330), toneLevel(l, 495)
	if math.Abs(own-6000) > 300 || leak > 60 {
		t.Errorf("à esquerda: a nota dela a %.0f (tocada a 6000) e a da direita a %.0f", own, leak)
	}
	own, leak = toneLevel(r, 495), toneLevel(r, 330)
	if math.Abs(own-6000) > 300 || leak > 60 {
		t.Errorf("à direita: a nota dela a %.0f (tocada a 6000) e a da esquerda a %.0f", own, leak)
	}

	mono := make([]int16, SampleRate/50)
	x := make([]float64, 0, SampleRate)
	st := e.streams[voiceKey{0, 3}]
	st.pcm, st.side.pcm = nil, nil
	for i := 0; i < SampleRate; i++ {
		st.pcm = append(st.pcm, 6000*math.Sin(2*math.Pi*330*float64(i)/SampleRate))
		st.side.pcm = append(st.side.pcm, 9000)
	}
	st.playing = true
	for i := 0; i < 20; i++ {
		e.fillPlayback(mono)
		for _, s := range mono {
			x = append(x, float64(s))
		}
	}
	if got := toneLevel(x[SampleRate/10:], 330); math.Abs(got-6000) > 200 {
		t.Errorf("em mono só o meio deveria sair (6000), saiu a %.0f", got)
	}
}

// Travadas da rede, com a fila devolvida depois, não desencontram os dois lados
// nem estalam em nenhum deles.
func TestStereoSurvivesStalls(t *testing.T) {
	for _, normalize := range []bool{false, true} {
		e, _ := newTestEngine(t)
		e.SetNormalizeVoices(normalize)
		l, r := runMusic(t, e, 9, func(ms float64) float64 { return stall(stall(ms, 2000, 200), 3500, 90) })
		for side, x := range [][]float64{l, r} {
			var usual, worst float64
			for i := SampleRate; i < len(x); i++ {
				if d := math.Abs(x[i] - x[i-1]); i < 2*SampleRate {
					usual = math.Max(usual, d)
				} else {
					worst = math.Max(worst, d)
				}
			}
			if worst > 1.7*usual {
				t.Errorf("nivelar=%v, lado %d: degrau de %.0f; na música sem travada o maior é %.0f", normalize, side, worst, usual)
			}
		}
		end := 8 * SampleRate
		if own, leak := toneLevel(l[end:], 330), toneLevel(l[end:], 495); leak > own/50 {
			t.Errorf("nivelar=%v: depois das travadas os lados se misturaram (%.0f e %.0f à esquerda)", normalize, own, leak)
		}
	}
}

// Uma voz mono sai igual nos dois lados, e igual ao que sairia numa saída mono.
func TestMonoVoiceIsCentered(t *testing.T) {
	a, _ := newTestEngine(t)
	b, _ := newTestEngine(t)
	pair, mono := make([]int16, 2*FrameSize), make([]int16, FrameSize)
	for i, f := range encodeFrames(t, 30, false) {
		a.PushVoice(0, 7, uint16(i), f)
		b.PushVoice(0, 7, uint16(i), f)
		a.fillStereo(pair)
		b.fillPlayback(mono)
		for k, v := range mono {
			if pair[2*k] != v || pair[2*k+1] != v {
				t.Fatalf("quadro %d, amostra %d: esquerda %d, direita %d, mono %d", i, k, pair[2*k], pair[2*k+1], v)
			}
		}
	}
}

// O limitador da saída nunca passa do teto em nenhum dos lados, não toca em nada
// que caiba nele, e com alguém a 400% distorce menos que um que só age no pico.
func TestAheadLimiter(t *testing.T) {
	const ceiling = 30000.0
	v := &voiceSynth{f0: 120, amp: 9000}
	in := v.next(3 * SampleRate)
	run := func(gain, width float64) (mid, side []float64) {
		mid, side = make([]float64, len(in)+limitAhead-1), make([]float64, len(in)+limitAhead-1)
		for i, x := range in {
			mid[i], side[i] = gain*x, width*gain*in[(i+5000)%len(in)]
		}
		newAheadLimiter(ceiling, 120).run(mid, side)
		return mid[limitAhead-1:], side[limitAhead-1:]
	}

	mid, side := run(1, 0.3)
	for i := range mid {
		if math.Abs(mid[i]-in[i]) > 0.01 || math.Abs(side[i]-0.3*in[(i+5000)%len(in)]) > 0.01 {
			t.Fatalf("abaixo do teto o som deveria passar intacto (amostra %d)", i)
		}
	}

	peak := 0.0
	mid, side = run(6, 0.5)
	for i := range mid {
		peak = math.Max(peak, math.Max(math.Abs(mid[i]+side[i]), math.Abs(mid[i]-side[i])))
	}
	if peak > ceiling+0.01 {
		t.Errorf("passou do teto: %.0f", peak)
	}
	if peak < 0.8*ceiling {
		t.Fatalf("o limitador nem foi preciso (pico %.0f): o teste não vale", peak)
	}

	loud := make([]float64, len(in))
	for i, x := range in {
		loud[i] = 6 * x
	}
	sudden := append([]float64(nil), loud...)
	newLimiter(ceiling, 120).run(sudden)
	ahead, _ := run(6, 0)
	a, b := distortion(loud, sudden), distortion(loud, ahead)
	t.Logf("distorção: %.1f dB agindo no pico, %.1f dB olhando à frente", a, b)
	if b > a-3 {
		t.Errorf("olhar à frente deveria distorcer menos: %.1f dB, contra %.1f", b, a)
	}
}

// distortion é o que há em out que não é in com outro volume, em dB, medido em
// trechos de 10 ms.
func distortion(in, out []float64) float64 {
	const n = SampleRate / 100
	var signal, noise float64
	for s := 0; s+n <= len(in); s += n {
		var xx, xy float64
		for i := s; i < s+n; i++ {
			xx, xy = xx+in[i]*in[i], xy+in[i]*out[i]
		}
		g := xy / (xx + 1e-9)
		for i := s; i < s+n; i++ {
			signal += g * g * in[i] * in[i]
			noise += (out[i] - g*in[i]) * (out[i] - g*in[i])
		}
	}
	return 10 * math.Log10(noise/signal)
}

// Um sussurro não tem tom nem pausas, e mesmo assim o atraso do começo da frase é
// recuperado, sem o volume oscilar. Já um "s" de 200 ms passa inteiro.
func TestWhisperCatchesUp(t *testing.T) {
	const late = 15 // quadros de atraso
	run := func(frames int) (left int, out []float64) {
		e, _ := newTestEngine(t)
		rng := rand.New(rand.NewSource(7))
		lp, hp := newLowpass(3000, 0.7), newHighpass(700, 0.7)
		breath := func(n int) []float64 {
			x := make([]float64, n)
			for i := range x {
				x[i] = hp.step(lp.step(rng.NormFloat64() * 3000))
			}
			return x
		}
		e.outq, e.outPeak = breath(late*FrameSize), 1000
		for i := 0; i < frames; i++ {
			e.outq = append(e.outq, breath(FrameSize)...)
			e.catchUp()
			out = append(out, e.outq[:FrameSize]...)
			e.outq = e.outq[:copy(e.outq, e.outq[FrameSize:])]
		}
		return len(e.outq), out
	}
	if left, _ := run(10); left != late*FrameSize {
		t.Errorf("uma consoante de 200 ms foi encurtada em %d ms", (late*FrameSize-left)/48)
	}
	left, out := run(250)
	if left > 2*FrameSize {
		t.Errorf("depois de 5 s de sussurro ainda sobram %d ms de atraso, dos %d do começo", left/48, late*20)
	}
	usual := rmsFloat(out[:20*FrameSize])
	for i := 20 * FrameSize; i+FrameSize <= len(out); i += FrameSize {
		if db := 20 * math.Log10(rmsFloat(out[i:i+FrameSize])/usual); math.Abs(db) > 2.5 {
			t.Errorf("o volume saltou %.1f dB em %d ms", db, i/48)
		}
	}
}
