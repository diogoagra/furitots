package audio

import (
	"math"
	"math/rand"
	"testing"
)

// talk monta um sinal de microfone com trechos de voz em pontos marcados.
type talk struct {
	in  []float64
	rng *rand.Rand
}

func newTalk(ms int) *talk {
	s := &talk{in: make([]float64, ms*48), rng: rand.New(rand.NewSource(60))}
	for i := range s.in {
		s.in[i] = s.rng.NormFloat64() * 30
	}
	return s
}

func (s *talk) add(atMs int, x []float64) {
	for i, v := range x {
		s.in[atMs*48+i] += v
	}
}

func (s *talk) voice(atMs, ms int, amp float64) {
	v := &voiceSynth{f0: 220, amp: amp, steady: true}
	s.add(atMs, v.next(ms*48))
}

// hiss soma um "s": chiado acima de ~4 kHz.
func (s *talk) hiss(atMs, ms int, amp float64) {
	hp1, hp2 := newHighpass(4500, 0.707), newHighpass(4500, 0.707)
	out := make([]float64, ms*48)
	for i := range out {
		env := math.Min(1, math.Min(float64(i), float64(len(out)-i))/480)
		out[i] = hp2.step(hp1.step(s.rng.NormFloat64()*amp)) * env
	}
	s.add(atMs, out)
}

// O microfone não fecha nas pausas da fala: tudo entre duas frases separadas por
// menos de 1 s é transmitido, sem buraco, e a transmissão termina uma vez só.
func TestMicStaysOpenThroughPauses(t *testing.T) {
	eachNoiseMode(t, func(t *testing.T, mode string) {
		e, c := newTestEngine(t)
		e.SetNoiseMode(mode)
		s := newTalk(6000)
		s.voice(1000, 400, 6000)
		s.voice(1700, 300, 6000) // pausa de 300 ms
		s.voice(2800, 400, 6000) // pausa de 800 ms
		weight, _, _ := traceTx(e, s.in)
		if got := sentShare(weight, 1000, 3200); got < 0.999 {
			t.Errorf("a transmissão teve buracos: %.1f%% enviado", 100*got)
		}
		if _, ends := c.get(); ends != 1 {
			t.Errorf("a transmissão deveria terminar uma vez, no fim; terminou %d", ends)
		}
		if got := sentShare(weight, 4600, 5800); got != 0 {
			t.Errorf("o microfone deveria ter fechado depois da fala (%.0f%% enviado)", 100*got)
		}
	})
}

// frameOf monta um quadro com as medidas vistas em fala de verdade: "." é o
// ambiente, "s" uma consoante de sopro que a rede não ouviu, "v" voz de que ela
// tem certeza, "t" uma tecla.
func frameOf(kind rune) txSlot {
	f := txSlot{voice: make([]float64, FrameSize), plain: make([]float64, FrameSize), unheard: true, sustain: 0.9, level: 3}
	switch kind {
	case 's':
		f.sound, f.level, f.highSNR, f.high, f.sustain = true, 300, 21, 1, 0.6
	case 'v':
		f.sound, f.sure, f.unheard, f.level, f.snr = true, true, false, 3000, 25
	case 't':
		f.sound, f.level, f.highSNR, f.high, f.sustain = true, 2000, 15, 0.3, 0.05
	}
	return f
}

func framesOf(kinds string) (out []txSlot) {
	for _, k := range kinds {
		out = append(out, frameOf(k))
	}
	return out
}

// O começo da palavra que acabou de ser confirmada, buscado nos quadros
// guardados. "Se precisar": a voz só é confirmada no "pre", e o silêncio do "p"
// separa dele o "se", que precisa entrar junto.
func TestPreRollFindsWordStart(t *testing.T) {
	for _, c := range []struct {
		name, hist string
		want       int
	}{
		{"consoante e vogal seguidas, mais um quadro de ambiente", "......ssvv", 5},
		{"sílaba curta antes de uma parada", ".....sssvvv...vv", 12},
		{"duas sílabas curtas", "...vv...svv..vv", 13},
		{"parada longa demais: é outra palavra", "..vvv.........vv", 3},
		{"tecla antes da palavra", "....tt...vv", 3},
		{"só ambiente", "........", 1},
	} {
		e, _ := newTestEngine(t)
		e.hist = framesOf(c.hist)
		cur := frameOf('v')
		if got := e.preRoll(&cur); got != c.want {
			t.Errorf("%s (%s): %d quadros, esperado %d", c.name, c.hist, got, c.want)
		}
	}

	// O que já foi transmitido não volta, a não ser a consoante que o RNNoise apagou.
	e, _ := newTestEngine(t)
	e.hist = framesOf("..vvssv")
	for i := range e.hist[:6] {
		e.hist[i].sent = true
	}
	cur := frameOf('v')
	if got := e.preRoll(&cur); got != 3 {
		t.Errorf("logo depois de fechar: %d quadros, esperado 3 (o \"ss\" e a vogal)", got)
	}
}

// Depois de uma pausa com o microfone aberto, a consoante que abre a palavra já
// saiu, mas apagada: volta ela, e só ela.
func TestLostOnsetReturnsOnlyConsonant(t *testing.T) {
	for hist, want := range map[string]int{"....sss": 3, ".......": 0, "...vv": 0, "..sss..": 0, "...tt": 0} {
		e, _ := newTestEngine(t)
		e.prevPass, e.txOn = true, true
		e.hist = framesOf(hist)
		var queued []int
		for i := range e.hist {
			e.hist[i].seq, e.hist[i].sent, e.hist[i].pause = i, true, true
		}
		e.onQueue = func(seq int, _ bool, _ []float64) { queued = append(queued, seq) }
		cur := frameOf('v')
		cur.seq = len(hist)
		e.enqueue(&cur, true, VADAuto, false)
		if len(queued) != want+1 {
			t.Errorf("%q: entraram na fila os quadros %v, esperado %d guardados e o atual", hist, queued, want)
		}
	}
}

// Fim da espera de 1 s: fecha no silêncio, mas não se a rede já ouve a próxima
// palavra chegando; e essa folga tem limite.
func TestHoldDoesNotCloseOnNextWord(t *testing.T) {
	decide := func(since int, ahead string, heard bool) bool {
		e, _ := newTestEngine(t)
		e.prevPass, e.sinceVoice = true, since
		e.ring = framesOf(ahead)
		e.ring[len(e.ring)-1].unheard = !heard
		cur := frameOf('.')
		return e.decide(&cur, VADAuto)
	}
	if !decide(holdFrames-1, "...", false) {
		t.Error("dentro de 1 s o microfone deveria seguir aberto no silêncio")
	}
	if decide(holdFrames, "...", false) {
		t.Error("depois de 1 s de silêncio o microfone deveria fechar")
	}
	if !decide(holdFrames, "..s", true) {
		t.Error("fechou com a próxima palavra chegando")
	}
	if decide(holdMax, "..s", true) {
		t.Error("a folga deveria acabar")
	}
}

// Com o microfone ainda aberto da frase anterior, o "s" que abre a frase
// seguinte chega com o som dele: o RNNoise sozinho o apagaria.
func TestOnsetConsonantAfterPause(t *testing.T) {
	e, _ := newTestEngine(t)
	e.SetAutoGain(false)
	s := newTalk(4000)
	s.voice(1000, 400, 6000)
	s.hiss(1960, 140, 1200)
	s.voice(2100, 400, 6000) // 560 ms depois da primeira
	_, _, sent := traceTx(e, s.in)
	db := 20 * math.Log10(rmsFloat(region(sent, 1980, 2090))/rmsFloat(region(s.in, 1980, 2090)))
	t.Logf("\"s\" depois da pausa: %.1f dB em relação à entrada", db)
	if db < -4 {
		t.Errorf("o \"s\" que abre a frase saiu %.1f dB abaixo", db)
	}
}

// Por volume: o limiar vale para o volume que os outros ouvem. Uma voz que
// chega 20 dB mais baixa ao microfone abre com o mesmo limiar.
func TestLevelModeWorksWithQuietMic(t *testing.T) {
	for _, amp := range []float64{6000, 600} {
		e, _ := newTestEngine(t)
		e.SetVADMode(VADLevel)
		s := newTalk(4000)
		s.voice(1000, 1500, amp)
		weight, _, _ := traceTx(e, s.in)
		if got := sentShare(weight, 1000, 2500); got < 0.95 {
			t.Errorf("voz com amplitude %.0f: só %.0f%% transmitido", amp, 100*got)
		}
		if got := sentShare(weight, 0, 700); got != 0 {
			t.Errorf("o ambiente abriu o microfone (%.0f%%)", 100*got)
		}
	}
}
