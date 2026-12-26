package audio

import (
	"fmt"
	"time"

	"github.com/gen2brain/malgo"
)

// Cancelamento de eco: com caixas de som, a voz dos outros sai pelo
// alto-falante, entra no microfone e volta para eles. No macOS a unidade de voz
// do sistema (vpio_darwin.c) tira do microfone tudo o que o computador toca.
//
// No automático ela liga sozinha quando o som sai por alto-falantes. Com fone
// não há eco, e o caminho comum é mais simples — a não ser que outro programa
// esteja usando a unidade de voz: aí o microfone embutido só chega no volume
// certo por ela (ver takenMic).
const (
	EchoAuto = "auto" // liga com alto-falantes, ou quando outro programa tomou o microfone
	EchoOn   = "on"
	EchoOff  = "off"
)

// audioRoute são os dispositivos que valem agora. Os identificadores são os
// que não mudam: o número do dispositivo no CoreAudio muda até quando a unidade
// de voz abre, e compará-lo a reiniciaria sem parar.
type audioRoute struct {
	input, output string
	kind          int
	betterMic     string // ver BetterMic
}

const (
	outputUnknown    = iota // USB, Bluetooth, placa virtual: pode ser fone ou caixa
	outputSpeaker           // alto-falantes do Mac, monitor, TV
	outputHeadphones        // fone na saída de fone
)

func (r audioRoute) sameDevices(o audioRoute) bool {
	return r.input == o.input && r.output == o.output
}

// micState é o estado do microfone em uso.
type micState struct {
	raw    bool // o embutido está com os canais crus à mostra: algum programa (talvez o nosso) usa a unidade de voz
	shared bool // outro programa está gravando (ou o sistema não sabe dizer)
}

// takenMic acompanha se outro programa, com a unidade de voz do sistema, tomou o
// microfone embutido: enquanto isso, pelo caminho comum, a nossa voz chegaria
// quase inaudível.
type takenMic struct {
	seen int // vezes seguidas em que isso foi visto
	on   bool
}

// takenChecks: o microfone leva um instante para voltar ao normal depois que uma
// unidade de voz fecha (a nossa, por exemplo); uma vez só não basta.
const takenChecks = 2

// update recebe o estado do microfone agora. ours diz se a nossa unidade de voz
// está aberta: ela mesma deixa os canais à mostra, então nesse caso só se sabe que
// acabou quando ninguém mais está gravando.
func (t *takenMic) update(m micState, ours bool) {
	switch {
	case !m.shared:
		*t = takenMic{}
	case ours:
	case !m.raw:
		*t = takenMic{}
	default:
		t.seen++
		t.on = t.seen >= takenChecks
	}
}

// wantEcho diz se a unidade de voz deve estar em uso. leaky é a saída em que o
// microfone já ouviu os nossos avisos sonoros: é caixa de som, seja o que for
// que o sistema diga dela. taken: outro programa tomou o microfone (takenMic).
func wantEcho(mode string, r audioRoute, leaky string, taken bool) bool {
	switch mode {
	case EchoOn:
		return true
	case EchoOff:
		return false
	}
	return r.kind == outputSpeaker || taken || (leaky != "" && r.output == leaky)
}

// SetEchoMode escolhe quando cancelar o eco: EchoAuto, EchoOn ou EchoOff. Se o
// sistema recusar, o áudio segue sem cancelamento e o erro diz o motivo.
func (e *Engine) SetEchoMode(mode string) error {
	if mode != EchoOn && mode != EchoOff {
		mode = EchoAuto
	}
	e.dev.mu.Lock()
	defer e.dev.mu.Unlock()
	if mode == EchoOff {
		e.dev.leaky = ""
	}
	e.dev.echoMode = mode
	e.dev.refused = nil
	return e.applyLocked()
}

func (e *Engine) EchoMode() string {
	e.dev.mu.Lock()
	defer e.dev.mu.Unlock()
	return e.dev.echoMode
}

// EchoActive indica se o eco está sendo cancelado agora (só com o microfone
// aberto).
func (e *Engine) EchoActive() bool { return e.echoActive.Load() || e.ownEcho.Load() }

// OnSpeakers indica se o som está saindo por alto-falantes, até onde dá para
// saber.
func (e *Engine) OnSpeakers() bool {
	e.dev.mu.Lock()
	defer e.dev.mu.Unlock()
	return e.dev.route.kind == outputSpeaker || (e.dev.leaky != "" && e.dev.route.output == e.dev.leaky) || e.echoHeard.Load()
}

// BetterMic devolve o nome do microfone do Mac quando o que está em uso é o de um
// fone Bluetooth em modo de chamada, que deixa em qualidade de telefone a nossa voz
// e tudo o que se ouve no fone. "" se não é o caso. Não trocamos sozinhos: com a
// tampa fechada o microfone do Mac fica mudo, e isso o sistema não diz.
func (e *Engine) BetterMic() string {
	e.dev.mu.Lock()
	defer e.dev.mu.Unlock()
	return e.dev.route.betterMic
}

// SystemEchoCancellation indica se o cancelamento de eco é o do sistema, que tira
// do microfone o som de todos os programas. O próprio (aec.go) só conhece o que
// este app toca.
func SystemEchoCancellation() bool { return vpAvailable }

// wantOwnEchoLocked diz se o cancelador próprio deve estar em uso: onde o sistema
// não oferece um, ou o recusou. Lá não dá para saber se a saída é um fone, então
// ele fica sempre à escuta; sem eco, não muda nada no som.
func (e *Engine) wantOwnEchoLocked() bool {
	return e.dev.wantCapture && e.dev.echoMode != EchoOff &&
		(!vpAvailable || wantEcho(e.dev.echoMode, e.dev.route, e.dev.leaky, false))
}

// useOwnEcho liga ou desliga o cancelador próprio.
func (e *Engine) useOwnEcho(on bool) {
	if on == e.ownEcho.Load() {
		return
	}
	e.echoRef.reset()
	e.echoHeard.Store(false)
	e.ownEcho.Store(on)
	e.regain.Store(true)
}

// cancelEcho tira do quadro do microfone o que este app tocou no alto-falante.
func (e *Engine) cancelEcho(mic []float64) {
	if !e.ownEcho.Load() {
		e.aec = nil
		return
	}
	if e.aec == nil {
		e.aec = newEchoCanceller()
	}
	played := make([]float64, len(mic))
	e.echoRef.next(played)
	e.aec.run(mic, played)
	e.echoHeard.Store(e.aec.heard > 0)
}

// startVPLocked passa o áudio para a unidade de voz. Se o sistema recusar, a
// recusa fica anotada: só se tenta de novo quando algo mudar.
func (e *Engine) startVPLocked() error {
	if e.dev.vp != nil && e.dev.vpRoute.sameDevices(e.dev.route) {
		return nil
	}
	e.stopVPLocked()
	e.stopMalgoLocked(true, true)
	e.dev.micAcc = e.dev.micAcc[:0]
	vp, err := startVP(e, e.dev.inChoice, e.dev.outChoice)
	if err != nil {
		refused := e.dev.route
		e.dev.refused = &refused
		return fmt.Errorf("cancelamento de eco indisponível (%w); usando o áudio padrão", err)
	}
	e.dev.vp, e.dev.vpRoute = vp, e.dev.route
	e.echoSwitched(true)
	return nil
}

func (e *Engine) stopVPLocked() {
	if e.dev.vp == nil {
		return
	}
	e.dev.vp.stop()
	e.dev.vp = nil
	e.echoSwitched(false)
}

// echoSwitched: por um caminho e pelo outro o microfone chega com outro volume
// e ouve, ou não, o que sai do alto-falante. O que foi aprendido não vale mais.
func (e *Engine) echoSwitched(on bool) {
	e.echoActive.Store(on)
	e.coupling.Store(couplingUnknown)
	e.regain.Store(true)
}

// watchRoute acompanha a troca de dispositivos (o fone foi plugado, a saída
// padrão mudou) para ligar e desligar o cancelamento de eco.
func (e *Engine) watchRoute() {
	if !vpAvailable {
		return
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-e.stop:
			return
		case <-tick.C:
		}
		if changed, err := e.checkRoute(); changed || err != nil {
			if fn := e.onDevices.Load(); fn != nil {
				(*fn)(err)
			}
		}
	}
}

// checkRoute confere os dispositivos uma vez. changed: a saída ou o
// cancelamento mudou.
func (e *Engine) checkRoute() (changed bool, err error) {
	e.dev.mu.Lock()
	defer e.dev.mu.Unlock()
	select {
	case <-e.stop: // o app está fechando: não reabre nada
		return false, nil
	default:
	}
	before, wasOn := e.dev.route, e.dev.vp != nil
	e.updateRouteLocked()
	if e.dev.vp == nil && e.coupling.Load() == couplingHeard {
		e.dev.leaky = e.dev.route.output
	}
	if before != e.dev.route && e.dev.ctx != nil {
		// Sem escolha, o áudio acompanha sozinho o padrão do sistema: só o nome muda.
		e.dev.inName = e.deviceName(malgo.Capture, e.dev.inChoice)
		e.dev.outName = e.deviceName(malgo.Playback, e.dev.outChoice)
	}
	if !e.dev.wantCapture {
		return before != e.dev.route, nil
	}
	want := e.wantVPLocked()
	if want == wasOn && (!wasOn || e.dev.vpRoute.sameDevices(e.dev.route)) {
		return before != e.dev.route, nil
	}
	err = e.applyLocked()
	return true, err
}

func (e *Engine) updateRouteLocked() {
	if vpAvailable {
		route, mic := currentRoute(e.dev.inChoice, e.dev.outChoice)
		if !route.sameDevices(e.dev.route) {
			e.dev.taken = takenMic{}
		}
		e.dev.route = route
		e.dev.taken.update(mic, e.dev.vp != nil)
	}
}

func (e *Engine) wantVPLocked() bool {
	return vpAvailable && e.dev.wantCapture && wantEcho(e.dev.echoMode, e.dev.route, e.dev.leaky, e.dev.taken.on) &&
		(e.dev.refused == nil || !e.dev.refused.sameDevices(e.dev.route))
}

// OnDevicesChange define quem é avisado quando a saída de som muda sozinha ou o
// cancelamento de eco liga ou desliga por causa disso. err: o sistema recusou.
func (e *Engine) OnDevicesChange(fn func(err error)) { e.onDevices.Store(&fn) }
