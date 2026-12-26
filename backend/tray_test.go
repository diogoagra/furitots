package backend

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"furito-ts/tray"
)

// fakeTray guarda o último estado mandado ao ícone.
type fakeTray struct {
	mu   sync.Mutex
	last tray.State
	n    int
}

func (f *fakeTray) set(s tray.State) { f.mu.Lock(); f.last = s; f.n++; f.mu.Unlock() }
func (f *fakeTray) get() tray.State  { f.mu.Lock(); defer f.mu.Unlock(); return f.last }

func (f *fakeTray) wait(t *testing.T, what string, ok func(tray.State) bool) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok(f.get()) {
			return
		}
	}
	t.Fatalf("%s: o ícone ficou em %+v", what, f.get())
}

// O ícone acompanha a conexão e o microfone, e as escolhas do menu dele valem
// para o app — tudo sem a janela participar.
func TestTrayFollowsTheApp(t *testing.T) {
	app, _ := newTestApp(t)
	icon := &fakeTray{}
	app.SetTray(icon.set)
	icon.wait(t, "ao abrir", func(s tray.State) bool {
		return s.Icon == tray.Offline && !s.Connected && s.Status == "Desconectado" && s.CloseHides
	})

	c := app.current()
	up(c)
	icon.wait(t, "conectado", func(s tray.State) bool { return s.Icon == tray.Online && s.Connected })

	app.TrayAction(tray.ToggleMute)
	icon.wait(t, "microfone mutado", func(s tray.State) bool { return s.Icon == tray.Muted && s.Muted })
	if !app.engine.Muted() {
		t.Error("mutar pelo ícone não mutou o microfone")
	}
	app.TrayAction(tray.ToggleDeafen)
	icon.wait(t, "alto-falantes mutados", func(s tray.State) bool { return s.Icon == tray.Deafened && s.Deafened && s.Muted })
	app.TrayAction(tray.ToggleDeafen)
	app.TrayAction(tray.ToggleMute)
	icon.wait(t, "tudo ligado de novo", func(s tray.State) bool { return s.Icon == tray.Online && !s.Muted && !s.Deafened })

	app.TrayAction(tray.ToggleAway)
	icon.wait(t, "ausente", func(s tray.State) bool { return s.Away })
	if !app.API().GetState().Self.Away {
		t.Error("ausente pelo ícone não chegou ao app")
	}
	app.TrayAction(tray.ToggleAway)
	icon.wait(t, "de volta", func(s tray.State) bool { return !s.Away })

	// transmitindo, é isso que o ícone mostra, mesmo com os alto-falantes mutados
	app.API().ToggleDeafen()
	if s := app.trayState(true); s.Icon != tray.Talking || !s.Deafened {
		t.Errorf("transmitindo: %+v", s)
	}
	app.API().ToggleDeafen()

	leave(c)
	icon.wait(t, "ao sair do servidor", func(s tray.State) bool { return s.Icon == tray.Offline && !s.Connected })

	quit := make(chan struct{}, 1)
	app.SetQuit(func() { quit <- struct{}{} })
	app.TrayAction(tray.Quit)
	select {
	case <-quit:
	default:
		t.Error("Sair, no menu do ícone, não pediu para encerrar")
	}
}

func TestTrayStatus(t *testing.T) {
	tab := func(status, name string) TabDTO { return TabDTO{Status: status, Name: name} }
	for _, c := range []struct {
		tabs []TabDTO
		text string
		up   bool
	}{
		{nil, "Desconectado", false},
		{[]TabDTO{tab(statusDisconnected, "")}, "Desconectado", false},
		{[]TabDTO{tab(statusConnecting, "a")}, "Conectando…", false},
		{[]TabDTO{tab(statusReconnecting, "a")}, "Reconectando…", false},
		{[]TabDTO{tab(statusDisconnected, "a"), tab(statusConnected, "Guilda")}, "Conectado a Guilda", true},
		{[]TabDTO{tab(statusConnected, "a"), tab(statusConnected, "b")}, "Conectado a 2 servidores", true},
		{[]TabDTO{tab(statusConnected, "Guilda"), tab(statusReconnecting, "b")}, "Conectado a Guilda, reconectando a outro", true},
	} {
		if text, up := trayStatus(c.tabs); text != c.text || up != c.up {
			t.Errorf("%+v: %q %v, esperava %q %v", c.tabs, text, up, c.text, c.up)
		}
	}
}

// Fechar a janela deixa o app aberto por padrão, também para quem já tinha
// ajustes salvos; a escolha e o aviso da primeira vez são lembrados.
func TestCloseToTraySetting(t *testing.T) {
	opts := testOptions(t)
	if err := os.MkdirAll(filepath.Dir(opts.SettingsPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(opts.SettingsPath, []byte(`{"nickname":"Furico"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	app, err := NewApp(opts)
	if err != nil {
		t.Fatal(err)
	}
	icon := &fakeTray{}
	app.SetTray(icon.set)
	icon.wait(t, "por padrão", func(s tray.State) bool { return s.CloseHides })
	if _, err := app.Bridge().Call(0, "SetCloseToTray", []json.RawMessage{json.RawMessage("false")}); err != nil {
		t.Fatal(err)
	}
	icon.wait(t, "desligado", func(s tray.State) bool { return !s.CloseHides })
	if !app.TrayHintDue() || app.TrayHintDue() {
		t.Error("o aviso é só da primeira vez")
	}
	app.Shutdown()

	again, err := NewApp(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Shutdown()
	if again.API().GetState().CloseToTray {
		t.Error("a escolha deveria ser lembrada ao reabrir")
	}
	if again.TrayHintDue() {
		t.Error("o aviso não deveria voltar ao reabrir")
	}
}
