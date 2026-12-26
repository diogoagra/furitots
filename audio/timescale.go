package audio

import "math"

// Encurtar e prolongar o som sem estalo e sem mudar o tom: é o que permite
// recuperar atraso (no envio e na recepção) e cobrir um buraco da rede.

const (
	mergeMaxLag = SampleRate * 15 / 1000 // 15 ms: maior período de tom fundido ou repetido
	mergeMinLag = SampleRate / 400       // 2,5 ms: menor período
	mergeWindow = SampleRate / 100       // 10 ms comparados para achar o período
	mergeMatch  = 0.9                    // semelhança mínima entre dois períodos para fundi-los
	quietShare  = 0.05                   // abaixo desta fração do nível da fala é ambiente, não voz
	breathMatch = 0.75                   // abaixo desta semelhança não há tom de voz: num sussurro ela fica entre 0,3 e 0,65…
	steadyRatio = 2.0                    // …e só é fundido se o nível variar menos que 6 dB no trecho

	// tailSamples é quanto do som já tocado um extender precisa conhecer.
	tailSamples = mergeWindow + mergeMaxLag
	extendMatch = 0.6                // semelhança a partir da qual o som tem um período para repetir
	mirrorSpan  = SampleRate / 50    // sem período: 20 ms tocados de trás para a frente e de volta
	seamDecay   = SampleRate / 500.0 // 2 ms: em quanto tempo some a diferença na emenda
)

// bestPeriod procura o período de b em que o trecho a mais se repete: compara a
// com o que está lag amostras adiante (dir = 1) ou atrás (dir = -1) dele em buf.
func bestPeriod(buf []float64, at, dir, minLag, maxLag int) (lag int, match float64) {
	a := buf[at : at+mergeWindow]
	var ea float64
	for _, v := range a {
		ea += v * v
	}
	match = -1
	for l := minLag; l <= maxLag; l++ {
		b := buf[at+dir*l : at+dir*l+mergeWindow]
		var ab, eb float64
		for i, v := range a {
			ab += v * b[i]
			eb += b[i] * b[i]
		}
		if r := ab / math.Sqrt(ea*eb+1e-9); r > match {
			lag, match = l, r
		}
	}
	return lag, match
}

// findMerge procura no começo de q um período de tom, de até maxLag amostras, que
// pode sair sem deixar marca, e diz o quanto ele se parece com o seguinte. peak é
// o nível recente da fala. Se não há o que tirar, lag é 0.
//
// breath aceita também o som de sopro forte (um sussurro inteiro é isso): não tem
// tom, então não há período que se repita, mas ruído emendado com ruído do mesmo
// nível não deixa marca. Serve para a nossa voz; numa música, o trecho em que
// nada se repete não é ruído.
func findMerge(q []float64, maxLag int, peak float64, breath bool) (lag int, match float64) {
	maxLag = min(maxLag, mergeMaxLag, len(q)-mergeWindow, len(q)/2)
	if maxLag < mergeMinLag {
		return 0, 0
	}
	lag, match = bestPeriod(q, 0, 1, mergeMinLag, maxLag)
	switch {
	case match >= mergeMatch: // os dois períodos são quase iguais: uma vogal sustentada
	case rmsFloat(q[:lag+mergeWindow]) < quietShare*peak: // fraco: ambiente, respiração
	case breath && match < breathMatch && steady(q[:2*lag]):
	default:
		return 0, match
	}
	return lag, match
}

// steady diz se o nível de q não muda no caminho: não há um ataque nem uma
// parada no meio, que a emenda borraria.
func steady(q []float64) bool {
	low, high := math.Inf(1), 0.0
	for i := 0; i+mergeMinLag <= len(q); i += mergeMinLag {
		lvl := rmsFloat(q[i : i+mergeMinLag])
		low, high = math.Min(low, lvl), math.Max(high, lvl)
	}
	return high <= steadyRatio*low
}

// fuse tira de q as lag primeiras amostras, fundindo os dois primeiros períodos
// em um só (a técnica que os buffers de jitter usam para acelerar a reprodução).
// match é a semelhança entre eles: quanto menos se parecem, mais a soma dos dois
// perderia volume no meio da emenda, e isso é compensado.
func fuse(q []float64, lag int, match float64) []float64 {
	match = math.Max(0, match)
	for i := 0; i < lag; i++ {
		t := (float64(i) + 0.5) / float64(lag)
		q[i] = (q[i]*(1-t) + q[lag+i]*t) / math.Sqrt((1-t)*(1-t)+t*t+2*match*t*(1-t))
	}
	return q[:lag+copy(q[lag:], q[2*lag:])]
}

// extender prolonga um som a partir do que acabou de tocar: uma vogal continua
// repetindo o último período de tom; o que não tem tom continua como o mesmo
// ruído, tocado de trás para a frente e de volta (repetir um pedaço de ruído em
// ciclo curto soaria como um zumbido).
type extender struct {
	loop []float64
	pos  int
	seam float64 // o degrau entre o último som tocado e o começo do ciclo, que some aos poucos
}

// newExtender recebe o fim do que já tocou (tailSamples amostras); com menos
// que isso devolve nil, e o som simplesmente não é prolongado.
func newExtender(tail []float64) *extender {
	n := len(tail)
	if n < tailSamples {
		return nil
	}
	lag, match := bestPeriod(tail, n-mergeWindow, -1, mergeMinLag, mergeMaxLag)
	if match < extendMatch {
		loop := make([]float64, 0, 2*mirrorSpan)
		for i := n - 2; i > n-mirrorSpan; i-- {
			loop = append(loop, tail[i])
		}
		return &extender{loop: append(loop, tail[n-mirrorSpan:]...)}
	}
	loop := append([]float64(nil), tail[n-lag:]...)
	// O fim do ciclo vai se transformando no que vinha antes do começo dele.
	q := lag / 4
	for i := 0; i < q; i++ {
		t := (float64(i) + 1) / float64(q)
		if k := n - lag - q + i; k >= 0 {
			loop[lag-q+i] += t * (tail[k] - loop[lag-q+i])
		}
	}
	return &extender{loop: loop, seam: tail[n-1] - tail[max(0, n-lag-1)]}
}

func (x *extender) next() float64 {
	v := x.loop[x.pos] + x.seam
	x.seam *= 1 - 1/seamDecay
	if x.pos++; x.pos == len(x.loop) {
		x.pos = 0
	}
	return v
}

// keepTail guarda em tail as últimas tailSamples amostras do que tocou.
func keepTail(tail, played []float64) []float64 {
	if len(played) >= tailSamples {
		return append(tail[:0], played[len(played)-tailSamples:]...)
	}
	if over := len(tail) + len(played) - tailSamples; over > 0 {
		tail = tail[:copy(tail, tail[over:])]
	}
	return append(tail, played...)
}
