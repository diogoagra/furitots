package audio

import (
	"math"
	"math/rand"
	"testing"

	"gopkg.in/hraban/opus.v2"
)

func TestWantEcho(t *testing.T) {
	speaker := audioRoute{output: "a", kind: outputSpeaker}
	phones := audioRoute{output: "b", kind: outputHeadphones}
	usb := audioRoute{output: "c"}
	for _, c := range []struct {
		name, mode string
		route      audioRoute
		leaky      string
		taken      bool
		want       bool
	}{
		{"automático nos alto-falantes", EchoAuto, speaker, "", false, true},
		{"automático no fone", EchoAuto, phones, "", false, false},
		{"automático em USB: não dá para saber", EchoAuto, usb, "", false, false},
		{"automático em USB que o microfone ouviu", EchoAuto, usb, "c", false, true},
		{"automático, a caixa que vazava não é a saída de agora", EchoAuto, phones, "c", false, false},
		{"automático sem saída nenhuma", EchoAuto, audioRoute{}, "", false, false},
		{"sempre, no fone", EchoOn, phones, "", false, true},
		{"desligado, nos alto-falantes", EchoOff, speaker, "a", false, false},
		{"automático no fone, com o microfone tomado por outro programa", EchoAuto, phones, "", true, true},
		{"desligado, com o microfone tomado", EchoOff, phones, "", true, false},
	} {
		if got := wantEcho(c.mode, c.route, c.leaky, c.taken); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

// Outro programa com a unidade de voz aberta deixa o microfone embutido quase
// mudo para quem o abre do jeito comum. A nossa unidade causa o mesmo sinal, então
// com ela aberta ele não prova nada.
func TestTakenMic(t *testing.T) {
	alone, call, plain := micState{raw: true}, micState{raw: true, shared: true}, micState{shared: true}
	var m takenMic
	step := func(what string, s micState, ours, want bool) {
		t.Helper()
		if m.update(s, ours); m.on != want {
			t.Errorf("%s: tomado = %v", what, m.on)
		}
	}
	step("ninguém mais grava", micState{}, false, false)
	step("outro programa grava do jeito comum", plain, false, false)
	step("a nossa unidade acabou de fechar", alone, false, false)
	step("outro programa em chamada, primeira vez", call, false, false)
	step("outro programa em chamada, confirmado", call, false, true)
	for i := 0; i < 5; i++ {
		step("a nossa unidade abriu por causa disso", call, true, true)
	}
	step("a chamada acabou", alone, true, false)
	step("nossa unidade aberta por outro motivo", call, true, false)
	step("e fechada agora", call, false, false)
	step("mas o microfone voltou ao normal", plain, false, false)
}

// Um modo desconhecido (arquivo de ajustes de outra versão) é o automático.
func TestEchoModeFallsBackToAuto(t *testing.T) {
	e, _ := newTestEngine(t)
	if got := e.EchoMode(); got != EchoAuto {
		t.Errorf("padrão: %q", got)
	}
	for in, want := range map[string]string{EchoOn: EchoOn, EchoOff: EchoOff, "": EchoAuto, "xyz": EchoAuto} {
		if err := e.SetEchoMode(in); err != nil {
			t.Fatal(err)
		}
		if got := e.EchoMode(); got != want {
			t.Errorf("SetEchoMode(%q): ficou %q", in, got)
		}
		if e.EchoActive() {
			t.Error("sem microfone aberto o cancelamento não deveria estar em uso")
		}
	}
}

// speakerRig é uma conversa por caixas de som: a voz de outra pessoa chega pela
// rede, sai pelo alto-falante e volta para o microfone com atraso.
type speakerRig struct {
	t     *testing.T
	e     *Engine
	enc   *opus.Encoder
	seq   uint16
	other *voiceSynth
	rng   *rand.Rand
	echo  float64
	delay [][]int16
	sent  []float64 // nível de cada quadro transmitido
}

func newSpeakerRig(t *testing.T, echo float64) *speakerRig {
	enc, err := opus.NewEncoder(SampleRate, 1, opus.AppVoIP)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := newTestEngine(t)
	r := &speakerRig{t: t, e: e, enc: enc, echo: echo, rng: rand.New(rand.NewSource(5)),
		other: &voiceSynth{f0: 210, amp: 6000}, delay: make([][]int16, 4)}
	e.onQueue = func(_ int, _ bool, audio []float64) { r.sent = append(r.sent, rmsFloat(audio)) }
	return r
}

// run avança n quadros: talk diz se a outra pessoa fala; me é a nossa voz.
// Devolve quantos quadros foram transmitidos e o nível médio deles.
func (r *speakerRig) run(n int, talk bool, me *voiceSynth) (frames int, level float64) {
	r.sent = r.sent[:0]
	buf := make([]byte, 1500)
	for i := 0; i < n; i++ {
		if talk {
			k, err := r.enc.Encode(r.other.nextPCM(FrameSize), buf)
			if err != nil {
				r.t.Fatal(err)
			}
			r.e.PushVoice(1, 7, r.seq, append([]byte(nil), buf[:k]...))
			r.seq++
		}
		mic := ambientPCM(r.rng)
		if heard := r.delay[0]; heard != nil {
			for j := range mic {
				mic[j] += int16(float64(heard[j]) * r.echo)
			}
		}
		if me != nil {
			for j, v := range me.nextPCM(FrameSize) {
				mic[j] += v
			}
		}
		r.e.txFrame(mic)
		out := make([]int16, FrameSize)
		r.e.fillPlayback(out)
		r.delay = append(r.delay[1:], out)
	}
	var sum float64
	for _, v := range r.sent {
		sum += v * v
	}
	return len(r.sent), math.Sqrt(sum / math.Max(float64(len(r.sent)), 1))
}

// Sem cancelamento de eco, a voz dos outros que volta fraca do alto-falante não
// abre o microfone nem é trazida para o volume da nossa.
func TestWeakEchoIsNotAmplified(t *testing.T) {
	me := func() *voiceSynth { return &voiceSynth{f0: 220, amp: 5000} }

	// Antes de falarmos: não dá para saber o que é eco, mas ele não ganha volume.
	r := newSpeakerRig(t, 0.05)
	if _, level := r.run(300, true, nil); level > 400 {
		t.Errorf("eco antes da nossa primeira fala: sai com nível %.0f", level)
	}
	if g := r.e.gain.gain; g > 1.01 {
		t.Errorf("o ganho automático aprendeu com a voz dos outros: %.1fx", g)
	}

	// Depois de falarmos, o eco fraco não abre mais o microfone.
	r = newSpeakerRig(t, 0.05)
	r.run(150, false, me())
	r.run(holdMax+20, false, nil)
	gain := r.e.gain.gain
	if n, level := r.run(300, true, nil); n > 15 {
		t.Errorf("eco fraco transmitido em %d de 300 quadros (nível %.0f)", n, level)
	}
	if g := r.e.gain.gain; g > 1.05*gain {
		t.Errorf("o ganho subiu com o eco: %.2f para %.2f", gain, g)
	}

	// E a nossa voz passa por cima da dos outros.
	if n, _ := r.run(200, true, me()); n < 185 {
		t.Errorf("falando junto com os outros: só %d de 200 quadros transmitidos", n)
	}
}

// Com fone de ouvido, ou com o eco já cancelado, a proteção não se aplica: uma
// fala mais baixa enquanto os outros falam tem de passar.
func TestEchoGuardOnlyWithSpeakers(t *testing.T) {
	quiet := func() *voiceSynth { return &voiceSynth{f0: 220, amp: 900} } // 15 dB abaixo
	for _, c := range []struct {
		name string
		set  func(e *Engine)
		pass bool
	}{
		{"fone de ouvido", func(e *Engine) { e.coupling.Store(couplingSilent) }, true},
		{"eco cancelado pelo sistema", func(e *Engine) { e.echoActive.Store(true) }, true},
		{"caixas de som", func(e *Engine) { e.coupling.Store(couplingHeard) }, false},
	} {
		r := newSpeakerRig(t, 0)
		c.set(r.e)
		r.run(150, false, &voiceSynth{f0: 220, amp: 5000})
		r.run(holdMax+20, false, nil)
		r.run(20, true, nil)
		n, _ := r.run(150, true, quiet())
		if c.pass && n < 135 || !c.pass && n > 20 {
			t.Errorf("%s: %d de 150 quadros transmitidos", c.name, n)
		}
	}
}
