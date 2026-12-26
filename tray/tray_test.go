package tray

import (
	"bytes"
	"encoding/binary"
	"image"
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

var allIcons = []Icon{Offline, Online, Talking, Muted, Deafened}

// Cada estado precisa de um desenho próprio, e no macOS (onde o sistema pinta
// o ícone) a diferença não pode depender de cor.
func TestIconsAreDistinct(t *testing.T) {
	for _, size := range []int{16, 18, 20, 24, 32, 36} {
		for name, draw := range map[string]func(Icon, int) *image.NRGBA{"template": drawTemplate, "tile": drawTile} {
			seen := map[string]Icon{}
			for _, i := range allIcons {
				img := draw(i, size)
				if img.Rect.Dx() != size || img.Rect.Dy() != size {
					t.Fatalf("%s %d em %d: saiu %v", name, i, size, img.Rect)
				}
				if other, dup := seen[string(img.Pix)]; dup {
					t.Errorf("%s em %d pixels: os estados %d e %d têm o mesmo desenho", name, size, other, i)
				}
				seen[string(img.Pix)] = i
			}
		}
	}
	for _, i := range allIcons {
		img := drawTemplate(i, 36)
		var ink float64
		for p := 0; p < len(img.Pix); p += 4 {
			if img.Pix[p] != 0 || img.Pix[p+1] != 0 || img.Pix[p+2] != 0 {
				t.Fatalf("estado %d: a imagem para a barra de menus só pode ter transparência", i)
			}
			ink += float64(img.Pix[p+3]) / 255
		}
		if part := ink / (36 * 36); part < 0.08 || part > 0.5 {
			t.Errorf("estado %d: o desenho cobre %.0f%% do ícone", i, 100*part)
		}
	}
}

// O bloco montado à mão para o Windows precisa conter a mesma imagem.
func TestIconResource(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32} {
		img := drawTile(Muted, size)
		res := iconResource(img)
		le := binary.LittleEndian
		maskLen := (size + 31) / 32 * 4 * size
		if want := 40 + 4*size*size + maskLen; len(res) != want {
			t.Fatalf("%d pixels: %d bytes, esperava %d", size, len(res), want)
		}
		if le.Uint32(res) != 40 || le.Uint32(res[4:]) != uint32(size) || le.Uint32(res[8:]) != uint32(2*size) || le.Uint16(res[14:]) != 32 {
			t.Fatalf("%d pixels: cabeçalho errado: % x", size, res[:40])
		}
		for y := range size {
			for x := range size {
				p := res[40+4*((size-1-y)*size+x):]
				if c := img.NRGBAAt(x, y); p[0] != c.B || p[1] != c.G || p[2] != c.R || p[3] != c.A {
					t.Fatalf("%d pixels: o ponto (%d,%d) mudou", size, x, y)
				}
			}
		}
		if !bytes.Equal(res[len(res)-maskLen:], make([]byte, maskLen)) {
			t.Errorf("%d pixels: a máscara deveria estar zerada", size)
		}
	}
}

func TestMenu(t *testing.T) {
	find := func(s State, a Action) item {
		for _, it := range menuItems(s) {
			if it.action == a {
				return it
			}
		}
		t.Fatalf("o menu não tem a ação %d", a)
		return item{}
	}
	off := State{Status: "Desconectado"}
	on := State{Icon: Muted, Status: "Conectado a Exemplo", Connected: true, Muted: true, Away: true}
	if a, b := len(menuItems(off)), len(menuItems(on)); a != b {
		t.Errorf("a quantidade de linhas não pode mudar com o estado: %d e %d", a, b)
	}
	for _, s := range []State{{}, off, on} { // a linha da situação não pode virar um separador, nem vazia
		if it := menuItems(s)[1]; it.separator || it.label != s.Status || it.enabled {
			t.Errorf("linha da situação: %+v", it)
		}
	}
	for _, a := range []Action{Open, ToggleMute, ToggleDeafen, Quit} {
		if !find(off, a).enabled {
			t.Errorf("a ação %d deveria valer mesmo desconectado", a)
		}
	}
	if find(off, ToggleAway).enabled || !find(on, ToggleAway).enabled {
		t.Error("ausente só faz sentido conectado")
	}
	if !find(on, ToggleMute).checked || find(on, ToggleDeafen).checked || !find(on, ToggleAway).checked {
		t.Error("as marcas do menu não seguem o estado")
	}
	if tip := tooltip(on); !strings.Contains(tip, "Conectado a Exemplo") || !strings.Contains(tip, "microfone mutado") {
		t.Errorf("dica do ícone: %q", tip)
	}
}

// O nome do servidor é escolhido por quem o administra.
func TestStatusFromOutside(t *testing.T) {
	if got := clean("a\nb\x00c\x1bd"); got != "a b c d" {
		t.Errorf("caracteres de controle: %q", got)
	}
	if got := clean("servidor \xff\xfe"); got != "servidor ?" {
		t.Errorf("bytes inválidos: %q", got)
	}
	if got := []rune(clean(strings.Repeat("ã", 500))); len(got) != maxStatus || got[len(got)-1] != '…' {
		t.Errorf("nome longo: %d caracteres", len(got))
	}
}

func TestUTF16Fields(t *testing.T) {
	if got := utf16z("olá", 10); len(got) != 4 || got[3] != 0 || string(utf16.Decode(got[:3])) != "olá" {
		t.Errorf("texto curto: %v", got)
	}
	for limit := 1; limit < 12; limit++ {
		got := utf16z("a🎧b🎧c", limit)
		if len(got) > limit || got[len(got)-1] != 0 {
			t.Fatalf("limite %d: %v", limit, got)
		}
		for _, r := range utf16.Decode(got[:len(got)-1]) {
			if r == '\uFFFD' {
				t.Errorf("limite %d: partiu um caractere ao meio", limit)
			}
		}
	}
	if got := utf16z("a\x00b", 10); len(got) != 2 {
		t.Errorf("o texto acaba no NUL: %v", got)
	}
}

func TestDispatch(t *testing.T) {
	got := make(chan Action, 1)
	mu.Lock()
	old := handler
	handler = func(a Action) { got <- a }
	mu.Unlock()
	defer func() { mu.Lock(); handler = old; mu.Unlock() }()

	dispatch(ToggleDeafen)
	select {
	case a := <-got:
		if a != ToggleDeafen {
			t.Errorf("chegou a ação %d", a)
		}
	case <-time.After(time.Second):
		t.Fatal("a escolha não chegou")
	}
	dispatch(0)
	dispatch(Quit + 1)
	select {
	case a := <-got:
		t.Errorf("ação que não existe chegou: %d", a)
	case <-time.After(50 * time.Millisecond):
	}
}

// As formas usadas no desenho.
func TestShapes(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if d := line(point{0, 0}, point{10, 0}, 2)(point{5, 3}); !near(d, 2) {
		t.Errorf("linha: %v", d)
	}
	if d := line(point{1, 1}, point{1, 1}, 2)(point{1, 4}); !near(d, 2) {
		t.Errorf("linha sem comprimento: %v", d)
	}
	if d := box(0, 0, 10, 10, 2)(point{5, 5}); !near(d, -5) {
		t.Errorf("retângulo: %v", d)
	}
	if d := arc(point{0, 0}, 5, 180, 360, 2)(point{0, -5}); !near(d, -1) {
		t.Errorf("arco: %v", d)
	}
	if d := arc(point{0, 0}, 5, 180, 360, 2)(point{0, 5}); d < 3 {
		t.Errorf("o arco de cima não pode aparecer embaixo: %v", d)
	}
}
