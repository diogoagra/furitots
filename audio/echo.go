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
// não há eco, e o caminho comum é mais simples.
const (
	EchoAuto = "auto" // liga com alto-falantes
	EchoOn   = "on"
	EchoOff  = "off"
)

// audioRoute são os dispositivos que valem agora. Os identificadores são os
// que não mudam: o número do dispositivo no CoreAudio muda até quando a unidade
// de voz abre, e compará-lo a reiniciaria sem parar.
type audioRoute struct {
	input, output string
	kind          int
}

const (
	outputUnknown    = iota // USB, Bluetooth, placa virtual: pode ser fone ou caixa
	outputSpeaker           // alto-falantes do Mac, monitor, TV
	outputHeadphones        // fone na saída de fone
)

func (r audioRoute) sameDevices(o audioRoute) bool {
	return r.input == o.input && r.output == o.output
}

// wantEcho diz se a unidade de voz deve estar em uso. leaky é a saída em que o
// microfone já ouviu os nossos avisos sonoros: é caixa de som, seja o que for
// que o sistema diga dela.
func wantEcho(mode string, r audioRoute, leaky string) bool {
	switch mode {
	case EchoOn:
		return true
	case EchoOff:
		return false
	}
	return r.kind == outputSpeaker || (leaky != "" && r.output == leaky)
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
func (e *Engine) EchoActive() bool { return e.echoActive.Load() }

// OnSpeakers indica se o som está saindo por alto-falantes, até onde dá para
// saber.
func (e *Engine) OnSpeakers() bool {
	e.dev.mu.Lock()
	defer e.dev.mu.Unlock()
	return e.dev.route.kind == outputSpeaker || (e.dev.leaky != "" && e.dev.route.output == e.dev.leaky)
}

// EchoCancellationAvailable indica se o sistema oferece cancelamento de eco.
func EchoCancellationAvailable() bool { return vpAvailable }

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
		e.dev.route = currentRoute(e.dev.inChoice, e.dev.outChoice)
	}
}

func (e *Engine) wantVPLocked() bool {
	return vpAvailable && e.dev.wantCapture && wantEcho(e.dev.echoMode, e.dev.route, e.dev.leaky) &&
		(e.dev.refused == nil || !e.dev.refused.sameDevices(e.dev.route))
}

// OnDevicesChange define quem é avisado quando a saída de som muda sozinha ou o
// cancelamento de eco liga ou desliga por causa disso. err: o sistema recusou.
func (e *Engine) OnDevicesChange(fn func(err error)) { e.onDevices.Store(&fn) }
