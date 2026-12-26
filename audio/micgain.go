package audio

import "math"

// Ganho automático do microfone: leva a voz de quem fala a um volume só, seja
// qual for o microfone e a distância dele.
//
// O ganho é aplicado quando o quadro vai para a fila de envio, não quando ele
// chega: entre uma coisa e outra passam pelo menos 60 ms, e o começo da frase
// já sai com o ganho medido nela mesma. A primeira frase de quem fala baixo
// não sai baixa.
const (
	micTarget   = 3600.0 // −19 dBFS: o nível das sílabas fortes
	micMinGain  = 0.5    // −6 dB
	micMaxGain  = 20.0   // +26 dB
	micMaxNoise = 260.0  // −42 dBFS: o ganho não sobe a ponto de o ruído que sobrou passar disso
	micWarmup   = 25     // quadros de voz (500 ms) em que a medida ainda anda depressa
	// Sílabas fracas, respiração e a voz de outra pessoa ao fundo ficam bem
	// abaixo da voz de quem fala. Abaixo desta fração do nível medido (−10 dB)
	// o quadro quase não conta: senão o ganho subiria nelas e cairia na sílaba
	// forte seguinte.
	micAside = 0.3
)

type micGain struct {
	heard   int          // quadros de voz já medidos (até micWarmup)
	level   float64      // nível das sílabas fortes da voz
	floor   floorTracker // o ruído que sobra depois da supressão
	gain    float64      // o ganho pedido pela medida
	applied float64      // o ganho no fim do último quadro enviado
}

func newMicGain() *micGain { return &micGain{gain: 1, applied: 1} }

// learn mede um quadro do microfone (RMS antes do ganho). voice diz se há voz
// nele: sem ela o ganho fica como está.
func (g *micGain) learn(rms float64, voice bool) {
	if !voice {
		g.floor.update(rms)
		return
	}
	first := g.heard == 0
	warm := g.heard < micWarmup
	if warm {
		g.heard++
	}
	switch {
	case first:
		g.level = rms
	case rms > g.level:
		g.level += 0.30 * (rms - g.level) // sobe rápido: voz mais alta
	case warm:
		g.level += 0.10 * (rms - g.level)
	case rms >= micAside*g.level:
		g.level += 0.02 * (rms - g.level) // desce devagar: pausas entre sílabas
	default:
		g.level += 0.004 * (rms - g.level)
	}
	want := micTarget / math.Max(g.level, 1)
	want = math.Min(want, math.Min(micMaxGain, math.Max(1, micMaxNoise/math.Max(g.floor.level, 1))))
	want = math.Max(want, micMinGain)
	rate := 0.06
	switch {
	case first:
		rate = 1
	case warm, want < g.gain: // voz que ficou alta: abaixa logo
		rate = 0.25
	}
	g.gain += rate * (want - g.gain)
}

// voiceLevel é o nível da voz de quem fala, antes do ganho; 0 enquanto não há
// voz bastante para saber.
func (g *micGain) voiceLevel() float64 {
	if g.heard < micWarmup {
		return 0
	}
	return g.level
}

// apply põe o ganho num quadro que vai ser enviado. cont diz se ele continua o
// anterior: aí o ganho vai de um ao outro sem degrau. Com on falso o quadro sai
// como está.
func (g *micGain) apply(buf []float64, cont, on bool) {
	to := g.gain
	if !on {
		to = 1
	}
	from := g.applied
	if !cont {
		from = to
	}
	ramp(buf, from, to)
	g.applied = to
}
