package backend

import (
	"fmt"

	"furito-ts/tray"
)

// O ícone na barra de menus (macOS) ou na bandeja (Windows). O pacote tray
// desenha; aqui se decide o que ele mostra e o que cada escolha faz.

// SetTray define para onde vai o estado do ícone.
func (a *App) SetTray(update func(tray.State)) {
	a.trayUpdate.Store(&update)
	a.markDirty()
}

// updateTray manda ao ícone o estado de agora. tx: a nossa voz está sendo
// transmitida.
func (a *App) updateTray(tx bool) {
	if update := a.trayUpdate.Load(); update != nil {
		(*update)(a.trayState(tx))
	}
}

func (a *App) trayState(tx bool) tray.State {
	a.mu.Lock()
	away, closeHides := a.away, a.settings.CloseToTray
	a.mu.Unlock()
	s := tray.State{
		Muted:      a.engine.Muted(),
		Deafened:   a.engine.Deafened(),
		CloseHides: closeHides,
	}
	s.Status, s.Connected = trayStatus(a.tabList())
	s.Away = away && s.Connected
	switch {
	case !s.Connected:
		s.Icon = tray.Offline
	case tx: // antes dos outros: é o que mais importa saber com a janela fechada
		s.Icon = tray.Talking
	case s.Deafened:
		s.Icon = tray.Deafened
	case s.Muted:
		s.Icon = tray.Muted
	default:
		s.Icon = tray.Online
	}
	return s
}

// trayStatus resume as conexões em uma linha e diz se alguma está de pé.
func trayStatus(tabs []TabDTO) (text string, connected bool) {
	count := map[string]int{}
	name := ""
	for _, t := range tabs {
		count[t.Status]++
		if t.Status == statusConnected {
			name = t.Name
		}
	}
	switch up := count[statusConnected]; {
	case up == 1:
		text = "Conectado a " + name
	case up > 1:
		text = fmt.Sprintf("Conectado a %d servidores", up)
	case count[statusReconnecting] > 0:
		return "Reconectando…", false
	case count[statusConnecting] > 0:
		return "Conectando…", false
	default:
		return "Desconectado", false
	}
	if count[statusReconnecting] > 0 { // um dos servidores caiu
		text += ", reconectando a outro"
	}
	return text, true
}

// TrayAction faz o que a pessoa escolheu no menu do ícone. Mostrar a janela é
// com quem a criou (main).
func (a *App) TrayAction(action tray.Action) {
	switch action {
	case tray.ToggleMute:
		a.API().ToggleMute()
	case tray.ToggleDeafen:
		a.API().ToggleDeafen()
	case tray.ToggleAway:
		a.mu.Lock()
		away := a.away
		a.mu.Unlock()
		a.API().SetAway(!away, "") // sem a janela não há onde escrever a mensagem
	case tray.Quit:
		a.Quit()
	}
}

// TrayHintDue diz se é a primeira vez que a janela se esconde na bandeja: só
// então se avisa onde o app foi parar.
func (a *App) TrayHintDue() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settings.TrayHintShown {
		return false
	}
	a.settings.TrayHintShown = true
	a.scheduleSaveLocked()
	return true
}

// SetCloseToTray escolhe se fechar a janela mantém o app aberto no ícone (true)
// ou o encerra (false).
func (api *API) SetCloseToTray(on bool) {
	api.app.updateSettings(func(s *Settings) { s.CloseToTray = on })
}
