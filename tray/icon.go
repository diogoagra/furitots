package tray

import (
	"encoding/binary"
	"image"
	"image/color"
	"math"
)

// O ícone é desenhado aqui, por distâncias até as formas, em vez de vir de
// arquivos: sai nítido em qualquer tamanho (a barra de menus e a bandeja usam
// vários) e os cinco estados ficam com o mesmo traço. As medidas são numa
// grade de 18×18, o tamanho de um ícone da barra de menus do macOS.
const grid = 18

type point struct{ x, y float64 }

// shape diz a distância de um ponto até a borda: negativa do lado de dentro.
type shape func(p point) float64

// line é um traço reto de pontas redondas.
func line(a, b point, width float64) shape {
	return func(p point) float64 {
		dx, dy := b.x-a.x, b.y-a.y
		t := 0.0
		if l := dx*dx + dy*dy; l > 0 {
			t = min(max(((p.x-a.x)*dx+(p.y-a.y)*dy)/l, 0), 1)
		}
		return math.Hypot(p.x-a.x-t*dx, p.y-a.y-t*dy) - width/2
	}
}

// arc é um traço curvo, do ângulo from ao to (em graus; 0 = direita, 90 = baixo).
func arc(c point, radius, from, to, width float64) shape {
	at := func(deg float64) point {
		s, cos := math.Sincos(deg * math.Pi / 180)
		return point{c.x + radius*cos, c.y + radius*s}
	}
	a, b := at(from), at(to)
	return func(p point) float64 {
		deg := math.Atan2(p.y-c.y, p.x-c.x) * 180 / math.Pi
		for deg < from {
			deg += 360
		}
		if deg <= to {
			return math.Abs(math.Hypot(p.x-c.x, p.y-c.y)-radius) - width/2
		}
		return min(math.Hypot(p.x-a.x, p.y-a.y), math.Hypot(p.x-b.x, p.y-b.y)) - width/2
	}
}

// box é um retângulo de cantos redondos.
func box(x0, y0, x1, y1, radius float64) shape {
	return func(p point) float64 {
		dx := math.Abs(p.x-(x0+x1)/2) - (x1-x0)/2 + radius
		dy := math.Abs(p.y-(y0+y1)/2) - (y1-y0)/2 + radius
		return math.Hypot(max(dx, 0), max(dy, 0)) + min(max(dx, dy), 0) - radius
	}
}

func union(shapes ...shape) shape {
	return func(p point) float64 {
		d := math.Inf(1)
		for _, s := range shapes {
			d = min(d, s(p))
		}
		return d
	}
}

// crossed é a forma riscada na diagonal, com um vão entre ela e o risco.
func crossed(s shape) shape {
	a, b := point{2.6, 2.2}, point{15.4, 15.8}
	slash, gap := line(a, b, 1.6), line(a, b, 4.2)
	return func(p point) float64 { return min(slash(p), max(s(p), -gap(p))) }
}

var (
	// o fone de ouvido do ícone do app
	headset = union(
		arc(point{9, 8.6}, 6.2, 180, 360, 1.6),
		box(1.7, 8.2, 4.9, 13.2, 1.4),
		box(13.1, 8.2, 16.3, 13.2, 1.4),
		arc(point{12.6, 13.2}, 2.4, 0, 90, 1.3),
		line(point{10.3, 15.6}, point{12.6, 15.6}, 1.3),
		line(point{9.4, 15.6}, point{10.6, 15.6}, 2),
	)
	// as barras de som dele
	bars = union(
		line(point{6.9, 8.6}, point{6.9, 10}, 1.3),
		line(point{9, 7.2}, point{9, 11.4}, 1.3),
		line(point{11.1, 8.6}, point{11.1, 10}, 1.3),
	)
	microphone = union(
		line(point{9, 4.2}, point{9, 8}, 4.8),
		arc(point{9, 7.9}, 4.7, 0, 180, 1.5),
		line(point{9, 12.6}, point{9, 15.6}, 1.5),
		line(point{6.6, 15.8}, point{11.4, 15.8}, 1.5),
	)
)

func glyph(i Icon) shape {
	switch i {
	case Talking:
		return union(headset, bars)
	case Muted:
		return crossed(microphone)
	case Deafened:
		return crossed(headset)
	}
	return headset
}

// coverage diz quanto do pixel (x, y) a forma cobre numa imagem de size pixels.
func coverage(s shape, x, y, size int) float64 {
	unit := float64(grid) / float64(size)
	d := s(point{(float64(x) + 0.5) * unit, (float64(y) + 0.5) * unit})
	return min(max(0.5-d/unit, 0), 1)
}

// drawTemplate desenha o ícone só com transparência, em preto: a barra de
// menus do macOS o pinta conforme o tema e o fundo.
func drawTemplate(i Icon, size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	strength := 1.0
	if i == Offline {
		strength = 0.45
	}
	s := glyph(i)
	for y := range size {
		for x := range size {
			img.SetNRGBA(x, y, color.NRGBA{A: uint8(math.Round(255 * strength * coverage(s, x, y, size)))})
		}
	}
	return img
}

// tileColor é o fundo do ícone colorido em cada estado.
func tileColor(i Icon) color.NRGBA {
	switch i {
	case Offline:
		return color.NRGBA{R: 0x7a, G: 0x82, B: 0x8c, A: 255}
	case Talking:
		return color.NRGBA{R: 0x1f, G: 0x9d, B: 0x55, A: 255}
	case Muted, Deafened:
		return color.NRGBA{R: 0xc6, G: 0x3b, B: 0x3b, A: 255}
	}
	return color.NRGBA{R: 0x2f, G: 0x6f, B: 0xd6, A: 255}
}

// drawTile desenha o ícone em branco sobre um quadrado colorido: a bandeja do
// Windows não pinta os ícones, e a barra de tarefas pode ser clara ou escura.
func drawTile(i Icon, size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	bg, tile := tileColor(i), box(0, 0, grid, grid, 4)
	full := glyph(i)
	const scale = 0.84 // o desenho dentro do quadrado
	s := func(p point) float64 {
		return full(point{(p.x-grid/2)/scale + grid/2, (p.y-grid/2)/scale + grid/2}) * scale
	}
	for y := range size {
		for x := range size {
			ink := coverage(s, x, y, size)
			mix := func(c uint8) uint8 { return uint8(math.Round(float64(c) + (255-float64(c))*ink)) }
			img.SetNRGBA(x, y, color.NRGBA{
				R: mix(bg.R), G: mix(bg.G), B: mix(bg.B),
				A: uint8(math.Round(255 * coverage(tile, x, y, size))),
			})
		}
	}
	return img
}

// iconResource põe a imagem no formato de ícone do Windows, o mesmo de dentro
// de um arquivo .ico: um cabeçalho BITMAPINFOHEADER, os pixels em BGRA de baixo
// para cima e a máscara antiga de 1 bit, que fica zerada (vale a transparência
// dos pixels).
func iconResource(img *image.NRGBA) []byte {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	mask := make([]byte, (w+31)/32*4*h)
	le := binary.LittleEndian
	out := le.AppendUint32(nil, 40)
	out = le.AppendUint32(out, uint32(w))
	out = le.AppendUint32(out, uint32(2*h)) // a altura conta também a máscara
	out = le.AppendUint16(out, 1)           // planos
	out = le.AppendUint16(out, 32)          // bits por pixel
	out = le.AppendUint32(out, 0)           // sem compressão
	out = le.AppendUint32(out, uint32(4*w*h+len(mask)))
	out = append(out, make([]byte, 16)...) // resolução e paleta: não se aplicam
	for y := h - 1; y >= 0; y-- {
		for x := range w {
			c := img.NRGBAAt(img.Rect.Min.X+x, img.Rect.Min.Y+y)
			out = append(out, c.B, c.G, c.R, c.A)
		}
	}
	return append(out, mask...)
}
