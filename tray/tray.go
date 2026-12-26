// Package tray põe o app na barra de menus do macOS e na bandeja do Windows:
// um ícone que mostra o estado do microfone e um menu com o essencial, para
// usar o app com a janela fechada.
package tray

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"
)

// Icon é o que o ícone mostra.
type Icon int

const (
	Offline  Icon = iota // sem conexão
	Online               // conectado, em silêncio
	Talking              // a nossa voz está sendo transmitida
	Muted                // microfone mutado
	Deafened             // alto-falantes mutados
)

// Action é o que a pessoa escolheu no ícone ou no menu dele.
type Action int

const (
	Open Action = iota + 1 // mostrar a janela
	ToggleMute
	ToggleDeafen
	ToggleAway
	Quit
)

// State é o que o ícone e o menu mostram.
type State struct {
	Icon      Icon
	Status    string // a situação da conexão, em uma linha
	Connected bool
	Muted     bool
	Deafened  bool
	Away      bool
	// CloseHides: fechar a janela só a esconde, e o app segue aberto aqui.
	CloseHides bool
}

// item é uma linha do menu.
type item struct {
	separator bool
	action    Action // 0 = só informa
	label     string
	checked   bool
	enabled   bool
}

// menuItems monta o menu. A quantidade e a ordem das linhas não mudam com o
// estado, para um menu aberto poder ser atualizado no lugar.
func menuItems(s State) []item {
	return []item{
		{action: Open, label: "Abrir o Furito TS", enabled: true},
		{label: s.Status},
		{separator: true},
		{action: ToggleMute, label: "Mutar o microfone", checked: s.Muted, enabled: true},
		{action: ToggleDeafen, label: "Mutar os alto-falantes", checked: s.Deafened, enabled: true},
		{action: ToggleAway, label: "Ausente", checked: s.Away, enabled: s.Connected},
		{separator: true},
		{action: Quit, label: "Sair do Furito TS", enabled: true},
	}
}

// tooltip é o texto que aparece ao parar o mouse no ícone, e o que um leitor
// de tela lê.
func tooltip(s State) string {
	text := "Furito TS: " + s.Status
	switch {
	case s.Deafened && s.Muted:
		text += ", microfone e alto-falantes mutados"
	case s.Deafened:
		text += ", alto-falantes mutados"
	case s.Muted:
		text += ", microfone mutado"
	}
	return text
}

var (
	mu      sync.Mutex
	handler func(Action)
	current = State{Status: "Desconectado"}
)

// Start põe o ícone no sistema e passa a chamar act, fora da thread da
// janela, a cada escolha. Só pode ser chamado com a janela já criada.
func Start(act func(Action)) error {
	mu.Lock()
	handler = act
	s := current
	mu.Unlock()
	return start(s)
}

// Set atualiza o ícone e o menu.
func Set(s State) {
	s.Status = clean(s.Status)
	mu.Lock()
	same := s == current
	current = s
	mu.Unlock()
	if !same {
		update(s)
	}
}

// Stop tira o ícone do sistema.
func Stop() { stop() }

// dispatch entrega uma escolha a quem chamou Start.
func dispatch(a Action) {
	mu.Lock()
	act := handler
	mu.Unlock()
	if act != nil && a >= Open && a <= Quit {
		go act(a)
	}
}

const maxStatus = 80 // caracteres; o resto vira reticências

// clean prepara um texto que veio de fora (o nome do servidor) para o menu:
// sem quebras de linha nem outros caracteres de controle, sem bytes que não
// formam um caractere e de tamanho razoável.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
	if r := []rune(s); len(r) > maxStatus {
		s = string(r[:maxStatus-1]) + "…"
	}
	return s
}

// utf16z converte s para o formato de texto do Windows, com o NUL do fim, em
// no máximo limit unidades. O corte nunca parte um caractere ao meio.
func utf16z(s string, limit int) []uint16 {
	out := make([]uint16, 0, limit)
	for _, r := range s {
		if r == 0 || len(out)+utf16.RuneLen(r) >= limit {
			break
		}
		out = utf16.AppendRune(out, r)
	}
	return append(out, 0)
}
