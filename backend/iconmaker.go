package backend

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"

	"furito-ts/ts3"
)

// Ícones do TeamSpeak têm 16×16 pontos, e o servidor recusa os que passam de
// 8 KB. Quem envia uma imagem qualquer a vê reduzida aqui.

const (
	iconSide      = 16
	maxIconSource = 20 << 20 // bytes do arquivo escolhido
	maxIconPixels = 50 << 20 // pontos: uma imagem pequena no disco pode abrir em gigabytes
)

// makeIcon transforma uma imagem num ícone. A que já serve vai como está (um
// GIF animado continua animado).
func makeIcon(data []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("use uma imagem PNG, JPG ou GIF")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxIconPixels {
		return nil, errors.New("imagem grande demais")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("a imagem está danificada")
	}
	if cfg.Width <= iconSide && cfg.Height <= iconSide && len(data) <= ts3.MaxIconSize {
		return data, nil
	}
	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&out, shrink(img, iconSide)); err != nil {
		return nil, err
	}
	return out.Bytes(), nil // 16×16 em PNG não chega a 2 KB
}

// shrink reduz uma imagem para caber em side×side, centralizada e sem
// distorcer. Cada ponto é a média da área que ele cobre (com o peso da
// transparência), que é o que mantém legível um desenho reduzido 30 vezes.
func shrink(img image.Image, side int) *image.NRGBA {
	b := img.Bounds()
	src := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy())) // cor já multiplicada pela opacidade
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)

	scale := float64(max(b.Dx(), b.Dy())) / float64(side)
	if scale < 1 {
		scale = 1 // nunca amplia
	}
	w := min(side, max(1, int(float64(b.Dx())/scale+0.5)))
	h := min(side, max(1, int(float64(b.Dy())/scale+0.5)))
	out := image.NewNRGBA(image.Rect(0, 0, side, side))
	stepX, stepY := float64(b.Dx())/float64(w), float64(b.Dy())/float64(h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := areaMean(src, float64(x)*stepX, float64(y)*stepY, float64(x+1)*stepX, float64(y+1)*stepY)
			out.Set(x+(side-w)/2, y+(side-h)/2, c)
		}
	}
	return out
}

// areaMean é a cor média de um retângulo, contando os pontos das bordas só
// pela parte que está dentro.
func areaMean(src *image.RGBA, x0, y0, x1, y1 float64) color.NRGBA {
	var r, g, b, a, total float64
	for y := int(y0); y < src.Rect.Dy() && float64(y) < y1; y++ {
		wy := min(float64(y+1), y1) - max(float64(y), y0)
		for x := int(x0); x < src.Rect.Dx() && float64(x) < x1; x++ {
			w := wy * (min(float64(x+1), x1) - max(float64(x), x0))
			p := src.Pix[y*src.Stride+x*4:]
			r += w * float64(p[0])
			g += w * float64(p[1])
			b += w * float64(p[2])
			a += w * float64(p[3])
			total += w
		}
	}
	if a <= 0 || total <= 0 {
		return color.NRGBA{}
	}
	round := func(v float64) uint8 { return uint8(min(max(v+0.5, 0), 255)) }
	return color.NRGBA{R: round(r / a * 255), G: round(g / a * 255), B: round(b / a * 255), A: round(a / total)}
}
