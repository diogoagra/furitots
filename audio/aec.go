package audio

import (
	"math"
	"sync"
)

// Cancelamento de eco próprio, para onde o sistema não oferece um (Windows). O
// app sabe exatamente o que mandou para o alto-falante; o cancelador aprende como
// esse som chega ao microfone (o atraso, a sala, a caixa) e o subtrai.
//
// São duas etapas. A primeira é um filtro adaptativo longo, calculado no domínio
// da frequência em blocos de 10 ms; o passo de cada frequência sai da incerteza
// que o próprio filtro tem sobre a sala (um filtro de Kalman): ele aprende depressa
// no começo e quase para quando os dois falam juntos, sem precisar de um detector
// de fala simultânea. Justamente por quase parar, demoraria a perceber que a sala
// mudou (o fone saiu da tomada, o volume subiu); disso cuida um segundo filtro, que
// aprende depressa o tempo todo e, quando acerta mais que o primeiro, é copiado
// para ele. A segunda etapa tira o que sobra — a distorção do alto-falante, o fim
// da reverberação, o que ainda não foi aprendido —, baixando as faixas em que o
// resíduo do eco é maior que a voz.
//
// Sem eco (fone de ouvido) as duas não encontram nada, e o som passa como veio.
const (
	aecBlock = SampleRate / 100 // 10 ms
	aecFFT   = 1024
	aecBins  = aecFFT/2 + 1
	aecParts = 36       // 360 ms: até onde o eco é procurado (uma caixa Bluetooth atrasa uns 200)
	aecLong  = 14       // 140 ms: o quanto dele é aprendido com cuidado, a partir de onde começa
	aecDelay = aecBlock // o quanto a segunda etapa atrasa o microfone
	aecShare = float64(aecBlock) / aecFFT

	// primeira etapa
	aecUnsure    = 0.1    // incerteza inicial, por bloco do filtro
	aecKeep      = 0.9995 // quanto dela resta por bloco, mais uma parte do próprio filtro (a sala muda devagar)
	aecSmooth    = 0.8    // médias da potência, por bloco
	aecQuickStep = 1.5    // passo do filtro rápido
	aecSpread    = 0.5    // o quanto a potência de uma frequência conta para a vizinha
	aecFaint     = 3e6    // potência do alto-falante que já não ensina nada ao filtro rápido
	aecTrial     = 30     // 300 ms: de quanto em quanto tempo o filtro rápido é posto à prova…
	aecTrims     = 2      // partes de cada filtro aparadas por bloco, em rodízio
	aecBetter    = 0.5    // …e toma o lugar do outro se deixa passar 3 dB menos
	aecSilent    = 1.0    // nível (RMS) abaixo do qual nada saiu pelo alto-falante
	aecHeardFor  = 1000   // 10 s de som sem confirmar: não há mais eco

	// segunda etapa
	aecTail   = 0.8   // a reverberação além do filtro, por bloco (−1 dB)
	aecLeakUp = 1.005 // o quanto a medida do resíduo sobe por bloco enquanto não vê um menor
	aecOver   = 2.0   // folga sobre a medida
	aecMiss   = 1.5   // idem, do que o filtro ainda pode estar errando

	// alinhamento entre a saída e o microfone (echoRef)
	refCushion = aecBlock     // 10 ms na fila, em média: os dois dispositivos não chamam no mesmo passo
	refSettle  = 10           // quadros: 200 ms para o primeiro acerto, antes de o filtro aprender…
	refMean    = 50           // …e 1 s de média daí em diante…
	refSlack   = aecBlock / 2 // …e 5 ms fora dela para acertar, uma amostra por vez: é o relógio de um que anda mais
	refJump    = 2 * aecBlock // mais que 20 ms não é o relógio, foi uma travada: acerta de uma vez
	refEvery   = 5            // quadros entre uma amostra e outra
	refMax     = SampleRate   // 1 s
)

// halfSpec é a metade que basta do espectro de um sinal real.
type halfSpec struct{ re, im [aecBins]float64 }

func (h *halfSpec) power(k int) float64 { return h.re[k]*h.re[k] + h.im[k]*h.im[k] }

// echoPath é o caminho do alto-falante ao microfone, em partes de 10 ms.
type echoPath [aecLong]halfSpec

type echoCanceller struct {
	fft     *fft
	re, im  [aecFFT]float64 // rascunho das transformadas
	x, y, z halfSpec        // idem

	// o que saiu pelo alto-falante
	ref    [aecFFT]float64    // o fim dele
	past   [aecParts]halfSpec // o espectro em cada um dos últimos blocos; head é o atual
	head   int
	quiet  int              // blocos seguidos em que nada saiu
	refPow [aecBins]float64 // a potência, somada em todo o filtro

	// o filtro
	at     int                       // a parte em que o eco começa, menos uma folga
	w      echoPath                  // o caminho aprendido a partir dela…
	p      [aecLong][aecBins]float64 // …e a incerteza sobre ele
	near   [aecBins]float64          // potência do resíduo
	micPow [aecBins]float64          // potência do microfone
	miss   [aecBins]float64          // o eco que o filtro ainda pode estar errando
	heard  int                       // blocos em que ainda se conta com o eco (0: não há eco, é um fone)

	// o filtro rápido
	quick [aecParts]halfSpec
	trim  int // próxima parte a aparar

	// a prova do rápido (judge)
	trial                    echoPath // ele como estava no começo do trecho, a partir de trialAt
	trialAt                  int
	blocks                   int     // blocos do trecho já medidos…
	errSum, trialSum, micSum float64 // …e a energia de cada resíduo neles

	// segunda etapa
	win          [2 * aecBlock]float64
	errs, echoes [2 * aecBlock]float64 // os últimos 20 ms do resíduo e do eco calculado
	over         [aecBlock]float64     // metade da janela anterior, esperando a soma
	errPow       [aecBins]float64
	echoPow      [aecBins]float64
	leak         [aecBins]float64 // resíduo por eco calculado
	floor        [aecBins]float64 // ruído de fundo do microfone
	gain         [aecBins]float64
}

func newEchoCanceller() *echoCanceller {
	c := &echoCanceller{fft: newFFT(aecFFT), quiet: farAway}
	for i := range c.win {
		c.win[i] = math.Sin(math.Pi * (float64(i) + 0.5) / float64(len(c.win)))
	}
	c.forget()
	for k := range c.leak {
		c.leak[k], c.gain[k] = 1, 1
	}
	return c
}

func (c *echoCanceller) forget() {
	for p := range c.p {
		for k := range c.p[p] {
			c.p[p][k] = aecUnsure
		}
	}
}

// run tira de mic, no lugar, o eco de ref (o que saiu pelo alto-falante no mesmo
// tempo). Os dois têm um número inteiro de blocos de 10 ms; mic sai atrasado em
// aecDelay.
func (c *echoCanceller) run(mic, ref []float64) {
	for s := 0; s < len(mic); s += aecBlock {
		m := mic[s : s+aecBlock]
		c.subtract(m, ref[s:s+aecBlock])
		c.suppress(m)
	}
}

// subtract é a primeira etapa: guarda em errs o microfone sem o eco calculado, e
// em echoes o eco.
func (c *echoCanceller) subtract(mic, ref []float64) {
	copy(c.errs[:], c.errs[aecBlock:])
	copy(c.echoes[:], c.echoes[aecBlock:])
	err, echo := c.errs[aecBlock:], c.echoes[aecBlock:]
	copy(c.ref[:], c.ref[aecBlock:])
	copy(c.ref[aecFFT-aecBlock:], ref)
	c.head = (c.head + aecParts - 1) % aecParts
	c.quiet++
	if rmsFloat(ref) > aecSilent {
		c.quiet = 0
	}
	if c.quiet > aecParts+aecFFT/aecBlock { // não há eco a esperar
		c.past[c.head] = halfSpec{}
		copy(err, mic)
		clear(echo)
		clear(c.miss[:])
		return
	}
	now := &c.past[c.head]
	c.toFreq(c.ref[:], nil, now, nil)

	// o eco calculado por cada filtro
	y, z, v := &c.y, &c.z, &c.x
	*y, *z, *v, c.refPow = halfSpec{}, halfSpec{}, halfSpec{}, [aecBins]float64{}
	for p := range c.quick {
		x, q := c.played(p), &c.quick[p]
		for k := range z.re {
			xr, xi := x.re[k], x.im[k]
			z.re[k] += q.re[k]*xr - q.im[k]*xi
			z.im[k] += q.re[k]*xi + q.im[k]*xr
			c.refPow[k] += xr*xr + xi*xi
		}
	}
	for p := range c.w {
		x, w := c.played(c.at+p), &c.w[p]
		for k := range y.re {
			xr, xi := x.re[k], x.im[k]
			y.re[k] += w.re[k]*xr - w.im[k]*xi
			y.im[k] += w.re[k]*xi + w.im[k]*xr
		}
		x, w = c.played(c.trialAt+p), &c.trial[p]
		for k := range v.re {
			xr, xi := x.re[k], x.im[k]
			v.re[k] += w.re[k]*xr - w.im[k]*xi
			v.im[k] += w.re[k]*xi + w.im[k]*xr
		}
	}
	c.toTime(y, z)
	var errs, mics float64
	var qerr [aecBlock]float64
	for i, m := range mic {
		echo[i] = c.re[aecFFT-aecBlock+i]
		err[i], qerr[i] = m-echo[i], m-c.im[aecFFT-aecBlock+i]
		errs, mics = errs+err[i]*err[i], mics+m*m
	}
	c.toTime(v, v)
	var trials float64
	for i, m := range mic {
		d := m - c.re[aecFFT-aecBlock+i]
		trials += d * d
	}
	c.judge(errs, trials, mics)

	var pad, padMic, padQuick [aecFFT]float64
	copy(pad[aecFFT-aecBlock:], err)
	copy(padMic[aecFFT-aecBlock:], mic)
	copy(padQuick[aecFFT-aecBlock:], qerr[:])
	e, m, q := &c.x, &c.y, &c.z
	c.toFreq(pad[:], padMic[:], e, m)
	c.toFreq(padQuick[:], nil, q, nil)
	c.learn(e, m, q)
	if c.heard == 0 { // nada prova que há eco: o som passa como veio
		copy(err, mic)
		clear(echo)
	}
}

// played é o espectro do que saiu pelo alto-falante há p blocos.
func (c *echoCanceller) played(p int) *halfSpec { return &c.past[(c.head+p)%aecParts] }

// judge compara, a cada aecTrial blocos, o que o filtro deixou passar com o que
// teria deixado passar o rápido, parado como estava no começo do trecho: um filtro
// que só acompanhou a nossa voz por acaso não acerta o trecho seguinte, o que
// aprendeu a sala acerta. Se ele foi bem melhor, toma o lugar do outro.
func (c *echoCanceller) judge(err, trial, mic float64) {
	c.errSum, c.trialSum, c.micSum = c.errSum+err, c.trialSum+trial, c.micSum+mic
	if c.heard > 0 {
		c.heard--
	}
	if c.blocks++; c.blocks < aecTrial && (c.heard > 0 || c.blocks < aecTrial/3) { // enquanto não ouve eco, confere mais vezes
		return
	}
	best := math.Min(c.errSum, c.trialSum)
	if best < aecBetter*c.micSum {
		c.heard = aecHeardFor
	}
	switch {
	case c.trialSum < aecBetter*math.Min(c.errSum, c.micSum):
		c.w, c.at = c.trial, c.trialAt
		for p := range c.p { // o que ele ainda erra é a incerteza; do que ninguém ouviu ainda, ela fica como estava
			for k := range c.p[p] {
				c.p[p][k] = math.Max(c.p[p][k], c.trialSum/c.micSum*c.w[p].power(k))
			}
		}
	case c.errSum > 2*c.micSum: // piorou o som em vez de melhorar
		c.w = echoPath{}
		c.forget()
	}
	c.trialAt = c.start()
	copy(c.trial[:], c.quick[c.trialAt:])
	c.blocks, c.errSum, c.trialSum, c.micSum = 0, 0, 0, 0
}

// start é a parte em que o eco começa, pelo filtro rápido, menos 20 ms de folga.
func (c *echoCanceller) start() int {
	best, peak := 0, 0.0
	for p := range c.quick {
		var sum float64
		for k := range c.refPow {
			sum += c.quick[p].power(k)
		}
		if sum > peak {
			best, peak = p, sum
		}
	}
	return min(max(0, best-2), aecParts-aecLong)
}

// learn corrige os dois filtros com o que sobrou de cada um. e é o resíduo, m o
// microfone e q o resíduo do rápido.
func (c *echoCanceller) learn(e, m, q *halfSpec) {
	var unsure, step [aecBins]float64
	for p := range c.p {
		x, pp := c.played(c.at+p), &c.p[p]
		for k := range unsure {
			unsure[k] += pp[k] * (x.re[k]*x.re[k] + x.im[k]*x.im[k])
		}
	}
	var shrink [aecBins]float64
	for k := range unsure {
		c.near[k] += (1 - aecSmooth) * (e.power(k) - c.near[k])
		c.micPow[k] += (1 - aecSmooth) * (m.power(k) - c.micPow[k])
		// o eco não pode ser mais que o que o microfone ouviu
		trust := math.Min(1, c.micPow[k]/(aecShare*unsure[k]+1e-9))
		shrink[k], c.miss[k] = 1, 0
		if c.heard > 0 {
			c.miss[k] = math.Min(c.micPow[k], aecShare*unsure[k])
		} else {
			shrink[k] = math.Max(0.97, trust)
		}
		step[k] = trust / (trust*unsure[k] + math.Max(c.near[k], e.power(k))/aecShare + 1e-9) // o máximo: uma sílaba nossa que começa não estraga o filtro
	}
	// Um tom puro se espalha pelas frequências vizinhas, mais no resíduo (10 ms)
	// que no som (20 ms): sem alargar a potência, o filtro cresceria nelas até
	// estourar.
	for k := 1; k < aecBins; k++ {
		c.refPow[k] = math.Max(c.refPow[k], aecSpread*c.refPow[k-1])
	}
	for k := aecBins - 2; k >= 0; k-- {
		c.refPow[k] = math.Max(c.refPow[k], aecSpread*c.refPow[k+1])
	}
	for p := range c.quick {
		x, qw := c.played(p), &c.quick[p]
		for k := range qw.re {
			xr, xi := x.re[k], x.im[k]
			g := aecQuickStep / (c.refPow[k] + aecFaint)
			qw.re[k] += g * (xr*q.re[k] + xi*q.im[k])
			qw.im[k] += g * (xr*q.im[k] - xi*q.re[k])
		}
	}
	for p := range c.w {
		x, w, pp := c.played(c.at+p), &c.w[p], &c.p[p]
		for k := range pp {
			xr, xi := x.re[k], x.im[k]
			g := step[k] * pp[k]
			w.re[k] += g * (xr*e.re[k] + xi*e.im[k])
			w.im[k] += g * (xr*e.im[k] - xi*e.re[k])
			left := aecKeep * aecKeep * (1 - aecShare*g*(xr*xr+xi*xi)) * pp[k] * shrink[k]
			pp[k] = left + (1-aecKeep*aecKeep)*(w.re[k]*w.re[k]+w.im[k]*w.im[k])
		}
	}
	// Cada parte responde só pelos seus 10 ms: em rodízio, o que passou disso é
	// aparado.
	for i := 0; i < aecTrims; i++ {
		c.trimPair(&c.w[c.trim%aecLong], &c.quick[c.trim%aecParts])
		c.trim++
	}
	c.trimPair(&c.quick[(c.trim+aecParts/2)%aecParts], &c.quick[(c.trim+aecParts/2+1)%aecParts])
}

func (c *echoCanceller) trimPair(a, b *halfSpec) {
	c.toTime(a, b)
	clear(c.re[aecBlock:])
	clear(c.im[aecBlock:])
	c.toFreq(nil, nil, a, b)
}

// toFreq calcula de uma vez o espectro de dois sinais reais (b pode ser nil). Sem
// sinais, transforma o que está no rascunho.
func (c *echoCanceller) toFreq(a, b []float64, fa, fb *halfSpec) {
	if a != nil {
		n := copy(c.re[:], a)
		clear(c.re[n:])
		clear(c.im[copy(c.im[:], b):])
	}
	c.fft.transform(c.re[:], c.im[:], false)
	for k := range fa.re {
		j := (aecFFT - k) % aecFFT
		ar, ai, br, bi := c.re[k], c.im[k], c.re[j], c.im[j]
		fa.re[k], fa.im[k] = (ar+br)/2, (ai-bi)/2
		if fb != nil {
			fb.re[k], fb.im[k] = (ai+bi)/2, (br-ar)/2
		}
	}
}

// toTime é o caminho de volta: deixa o sinal de fa em re e o de fb em im.
func (c *echoCanceller) toTime(fa, fb *halfSpec) {
	for k := range fa.re {
		ar, ai, br, bi := fa.re[k], fa.im[k], fb.re[k], fb.im[k]
		if k == 0 || k == aecFFT/2 {
			ai, bi = 0, 0
		}
		c.re[k], c.im[k] = ar-bi, ai+br
		if k > 0 && k < aecFFT/2 {
			c.re[aecFFT-k], c.im[aecFFT-k] = ar+bi, br-ai
		}
	}
	c.fft.transform(c.re[:], c.im[:], true)
}

// suppress é a segunda etapa: baixa o que sobrou do eco e devolve em out o bloco
// anterior já limpo.
func (c *echoCanceller) suppress(out []float64) {
	var a, b [2 * aecBlock]float64
	for i, w := range c.win {
		a[i], b[i] = w*c.errs[i], w*c.echoes[i]
	}
	e, y := &c.x, &c.y
	c.toFreq(a[:], b[:], e, y)
	for k := range c.gain {
		c.errPow[k] += 0.5 * (e.power(k) - c.errPow[k])
		c.echoPow[k] = math.Max(c.echoPow[k]*aecTail, c.echoPow[k]+0.5*(y.power(k)-c.echoPow[k]))
		// quanto do eco calculado sobra no resíduo: o menor visto há pouco, que é
		// o dos instantes em que ninguém falava perto
		if c.echoPow[k] > 4*c.floor[k] {
			r := c.errPow[k] / c.echoPow[k]
			if r < c.leak[k] {
				c.leak[k] += 0.2 * (r - c.leak[k])
			} else {
				c.leak[k] = math.Min(1, c.leak[k]*aecLeakUp)
			}
		} else if c.errPow[k] < c.floor[k] || c.floor[k] == 0 {
			c.floor[k] += 0.2 * (c.errPow[k] - c.floor[k])
		} else {
			c.floor[k] *= 1.003
		}
		residue := aecOver*c.leak[k]*c.echoPow[k] + aecMiss*c.miss[k]
		g := math.Max(0, 1-residue/(c.errPow[k]+1e-9))
		g = math.Max(g, math.Min(1, math.Sqrt(c.floor[k]/(c.errPow[k]+1e-9)))) // o ruído da sala continua
		c.gain[k] += 0.6 * (g - c.gain[k])
		e.re[k] *= c.gain[k]
		e.im[k] *= c.gain[k]
	}
	*y = halfSpec{}
	c.toTime(e, y)
	for i := range out {
		out[i] = c.over[i] + c.win[i]*c.re[i]
		c.over[i] = c.win[aecBlock+i] * c.re[aecBlock+i]
	}
}

// echoRef guarda o que saiu pelo alto-falante até o microfone precisar. Os dois
// dispositivos chamam cada um no seu passo, e com relógios que não são bem iguais;
// o que o filtro aprende só vale se o que sai daqui andar sempre junto do
// microfone.
type echoRef struct {
	mu     sync.Mutex
	queue  []float64
	level  float64 // quanto sobra na fila depois de cada quadro, em média
	n      int     // quadros desde o começo, ou desde o último salto
	fixing bool
}

func (r *echoRef) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.queue, r.level, r.n, r.fixing = make([]float64, refCushion, refMax), 0, 0, false
}

// push recebe o que acabou de ir para o alto-falante.
func (r *echoRef) push(played []float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.queue = append(r.queue, played...)
	if over := len(r.queue) - refMax; over > 0 {
		r.queue = r.queue[:copy(r.queue, r.queue[over:])]
	}
}

// next põe em out o que saiu junto com o próximo quadro do microfone.
func (r *echoRef) next(out []float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := copy(out, r.queue)
	clear(out[n:]) // a saída está parada, ou atrasou
	r.skip(n)
	if n == 0 {
		return
	}
	r.n++
	r.level += (float64(len(r.queue)) - r.level) / float64(min(r.n, refMean))
	off := r.level - refCushion
	switch {
	case r.n < refSettle:
	case r.n == refSettle || math.Abs(off) > refJump:
		r.skip(int(off))
		r.level, r.n = refCushion, max(r.n, refSettle+1)
	case math.Abs(off) > refSlack || (r.fixing && math.Abs(off) > refSlack/5):
		if r.fixing = true; r.n%refEvery == 0 {
			step := math.Copysign(1, off)
			r.skip(int(step))
			r.level -= step
		}
	default:
		r.fixing = false
	}
}

// skip tira as n amostras mais antigas; com n negativo, repete a primeira.
func (r *echoRef) skip(n int) {
	if n >= 0 {
		r.queue = r.queue[:copy(r.queue, r.queue[min(n, len(r.queue)):])]
		return
	}
	r.queue = append(r.queue, make([]float64, -n)...)
	copy(r.queue[-n:], r.queue)
	for i := range r.queue[:min(-n, len(r.queue)+n)] {
		r.queue[i] = r.queue[-n]
	}
}
