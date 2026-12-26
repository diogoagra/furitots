package audio

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Avaliação com gravações de fala de verdade (não roda por padrão):
//
//	FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run EvalRealSpeech -v
//
// Mede quanto da fala é transmitida e quanto da digitação vaza, com dois
// tipos de teclado e ruído de ventilador ao fundo, em cada modo de supressão.
func TestEvalRealSpeech(t *testing.T) {
	eachNoiseMode(t, evalRealSpeech)
}

func evalRealSpeech(t *testing.T, mode string) {
	paths := os.Getenv("FURITO_SPEECH")
	if paths == "" {
		t.Skip("defina FURITO_SPEECH com gravações de fala")
	}
	var speech []float64
	speech = append(speech, make([]float64, 2*SampleRate)...)
	for _, p := range strings.Split(paths, ",") {
		pcm, err := DecodeAudioFile(p)
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]float64, len(pcm))
		toFloat(buf, pcm)
		speech = append(speech, buf...)
		speech = append(speech, make([]float64, SampleRate)...)
	}
	n := len(speech) / FrameSize * FrameSize
	speech = speech[:n]

	// Atividade de fala pela energia do sinal limpo (blocos de 20 ms).
	nf := n / FrameSize
	energy := make([]float64, nf)
	var peak float64
	for i := range energy {
		energy[i] = rmsFloat(speech[i*FrameSize : (i+1)*FrameSize])
		peak = math.Max(peak, energy[i])
	}
	active := make([]bool, nf)
	for i := range active {
		active[i] = energy[i] > peak*0.03
	}
	// "pausa de verdade": sem fala há pelo menos 250 ms e pelos próximos 100 ms
	pause := make([]bool, nf)
	for i := range pause {
		ok := true
		for j := i - 12; j <= i+5; j++ {
			if j >= 0 && j < nf && active[j] {
				ok = false
			}
		}
		pause[i] = ok
	}

	run := func(in []float64) []float64 {
		c := &capture{}
		e, err := newEngine(c.send)
		if err != nil {
			t.Fatal(err)
		}
		defer e.Close()
		e.SetAutoGain(false)
		e.SetNoiseMode(mode)
		return runTx(e, in)
	}
	measure := func(out, ref []float64, sel []bool) float64 {
		var sum float64
		k := 0
		for i := 0; i < nf && (i+1)*FrameSize <= len(out); i++ {
			if sel[i] {
				x := rmsFloat(out[i*FrameSize : (i+1)*FrameSize])
				sum += x * x
				k++
			}
		}
		_ = ref
		return math.Sqrt(sum / float64(k+1))
	}

	clean := run(speech)
	speechRef := measure(speech, nil, active)
	t.Logf("fala limpa: %.1f dB transmitida nos trechos de fala; %.0f de nível nas pausas",
		20*math.Log10(measure(clean, nil, active)/speechRef), measure(clean, nil, pause))

	for kind, name := range []string{"notebook", "mecânico"} {
		rng := rand.New(rand.NewSource(int64(50 + kind)))
		typing := make([]float64, n)
		SynthKeyboard(typing, kind, rng)
		fan := make([]float64, n)
		lp := 0.0
		for i := range fan {
			lp += 0.02 * (rng.NormFloat64() - lp)
			fan[i] = lp * 4000
		}
		in := make([]float64, n)
		for i := range in {
			in[i] = speech[i] + typing[i] + fan[i]
		}
		out := run(in)
		noiseIn := make([]float64, n)
		for i := range noiseIn {
			noiseIn[i] = typing[i] + fan[i]
		}
		t.Logf("teclado %s + ventilador: fala %.1f dB; nas pausas entrou %.0f e saiu %.1f (%.1f dB)",
			name,
			20*math.Log10(measure(out, nil, active)/speechRef),
			measure(noiseIn, nil, pause), measure(out, nil, pause),
			20*math.Log10((measure(out, nil, pause)+1e-9)/measure(noiseIn, nil, pause)))
	}
}

// Avaliação das bordas das frases (não roda por padrão):
//
//	FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run EvalSpeechEdges -v
//
// Para cada frase da gravação (trechos separados por 300 ms ou mais de
// silêncio) mede o que os outros ouviriam do começo e do fim dela: quanto
// tempo antes/depois da fala o microfone abre/fecha, quanto da energia dos
// primeiros e dos últimos instantes chega, e os buracos no meio da frase.
// "começo"/"fim" contam só o que o detector de voz deixou passar; "áudio" é o
// nível do que foi de fato enviado, já com o que a supressão de ruído tirou.
func TestEvalSpeechEdges(t *testing.T) {
	eachNoiseMode(t, evalSpeechEdges)
}

func evalSpeechEdges(t *testing.T, mode string) {
	paths := os.Getenv("FURITO_SPEECH")
	if paths == "" {
		t.Skip("defina FURITO_SPEECH com gravações de fala")
	}
	for _, cond := range []struct {
		name          string
		speech, noise float64 // nível da fala (RMS nos trechos ativos) e do ruído
	}{
		{"voz normal, sala quieta", 2500, 40},
		{"voz normal, ventilador", 2500, 250},
		{"voz baixa, sala quieta", 700, 40},
		{"voz baixa, ventilador", 700, 250},
	} {
		var all edgeStats
		for _, p := range strings.Split(paths, ",") {
			pcm, err := DecodeAudioFile(p)
			if err != nil {
				t.Fatal(err)
			}
			st := evalEdges(t, pcm, cond.speech, cond.noise, func(e *Engine) { e.SetNoiseMode(mode) })
			all.merge(st)
		}
		t.Logf("%-24s %s", cond.name, all.String())
	}
}

type edgeStats struct {
	sentences int
	openLate  []float64 // ms entre o começo da fala e a abertura (negativo = abriu antes)
	closeLate []float64 // ms entre o fim da fala e o fechamento (negativo = fechou antes)
	headDB    []float64 // dB transmitidos dos primeiros 60 ms
	tailDB    []float64 // dB transmitidos dos últimos 150 ms
	headAudio []float64 // nível do áudio enviado nos primeiros 60 ms, em dB sobre a fala limpa (conta o que a supressão tira)
	tailAudio []float64 // idem, nos últimos 150 ms
	holeMs    []float64 // ms de fala audível sem transmissão, por frase
	bodyDB    []float64 // dB transmitidos da frase inteira
	lagMean   []float64 // ms de atraso extra (fila de envio), média enquanto transmite
	lagMax    []float64 // idem, o maior
}

func (s *edgeStats) merge(o edgeStats) {
	s.sentences += o.sentences
	s.openLate = append(s.openLate, o.openLate...)
	s.closeLate = append(s.closeLate, o.closeLate...)
	s.headDB = append(s.headDB, o.headDB...)
	s.tailDB = append(s.tailDB, o.tailDB...)
	s.headAudio = append(s.headAudio, o.headAudio...)
	s.tailAudio = append(s.tailAudio, o.tailAudio...)
	s.holeMs = append(s.holeMs, o.holeMs...)
	s.bodyDB = append(s.bodyDB, o.bodyDB...)
	s.lagMean = append(s.lagMean, o.lagMean...)
	s.lagMax = append(s.lagMax, o.lagMax...)
}

func meanWorst(x []float64, high bool) (mean, worst float64) {
	if len(x) == 0 {
		return 0, 0
	}
	worst = x[0]
	for _, v := range x {
		mean += v
		if (high && v > worst) || (!high && v < worst) {
			worst = v
		}
	}
	return mean / float64(len(x)), worst
}

func countIf(x []float64, f func(float64) bool) int {
	n := 0
	for _, v := range x {
		if f(v) {
			n++
		}
	}
	return n
}

func (s edgeStats) String() string {
	om, ow := meanWorst(s.openLate, true)
	cm, cw := meanWorst(s.closeLate, false)
	hm, hw := meanWorst(s.headDB, false)
	tm, tw := meanWorst(s.tailDB, false)
	ham, haw := meanWorst(s.headAudio, false)
	tam, taw := meanWorst(s.tailAudio, false)
	lm, lw := meanWorst(s.holeMs, true)
	bm, _ := meanWorst(s.bodyDB, false)
	gm, _ := meanWorst(s.lagMean, true)
	_, gw := meanWorst(s.lagMax, true)
	return fmt.Sprintf("%d frases | abre %+.0f ms (pior %+.0f, %d cortadas) | começo %.1f dB (pior %.1f), áudio %+.1f dB (pior %+.1f) | fecha %+.0f ms (pior %+.0f, %d cortadas) | fim %.1f dB (pior %.1f), áudio %+.1f dB (pior %+.1f) | buracos %.0f ms/frase (pior %.0f) | frase %.1f dB | atraso extra %.0f ms (pico %.0f)",
		s.sentences, om, ow, countIf(s.openLate, func(v float64) bool { return v > 5 }),
		hm, hw, ham, haw, cm, cw, countIf(s.closeLate, func(v float64) bool { return v < -5 }),
		tm, tw, tam, taw, lm, lw, bm, gm, gw)
}

// evalEdges passa a gravação (com ruído de sala somado) pelo transmissor e
// compara, frase a frase, o que saiu com a fala limpa.
func evalEdges(t *testing.T, pcm []int16, speechLevel, noiseLevel float64, configure func(*Engine)) edgeStats {
	t.Helper()
	const blk = SampleRate / 200 // 5 ms
	lead := 3 * SampleRate
	speech := make([]float64, lead+len(pcm)+SampleRate)
	for i, s := range pcm {
		speech[lead+i] = float64(s)
	}
	n := len(speech) / FrameSize * FrameSize
	speech = speech[:n]

	nb := n / blk
	lvl := make([]float64, nb)
	var peak float64
	for i := range lvl {
		lvl[i] = rmsFloat(speech[i*blk : (i+1)*blk])
		peak = math.Max(peak, lvl[i])
	}
	// nível médio dos trechos com fala → escala para o nível pedido
	var sum float64
	k := 0
	for _, l := range lvl {
		if l > peak*0.03 {
			sum += l * l
			k++
		}
	}
	scale := speechLevel / math.Sqrt(sum/float64(k))
	for i := range speech {
		speech[i] *= scale
	}
	for i := range lvl {
		lvl[i] *= scale
	}
	peak *= scale
	// Audível: acima de -36 dB do pico e do próprio ruído da sala.
	floor := math.Max(peak*0.016, noiseLevel*0.7)
	active := make([]bool, nb)
	for i := range active {
		active[i] = lvl[i] > floor
	}

	rng := rand.New(rand.NewSource(7))
	in := make([]float64, n)
	lp := 0.0
	for i := range in {
		w := rng.NormFloat64()
		lp += 0.02 * (w - lp)
		// metade do ruído é chiado, metade é grave (ventilador)
		in[i] = speech[i] + noiseLevel*(0.7*w+0.7*lp*10)
	}

	c := &capture{}
	e, err := newEngine(c.send)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	e.SetAutoGain(false)
	if configure != nil {
		configure(e)
	}
	weight, lags, queued := traceTx(e, in)
	var lagSum, lagMax float64
	for _, l := range lags {
		lagSum += float64(l) / 48
		lagMax = math.Max(lagMax, float64(l)/48)
	}
	lagN := len(lags) - 1
	sent := make([]bool, nb) // este bloco da entrada foi transmitido?
	for i := range sent {
		var w float64
		for _, v := range weight[i*blk : (i+1)*blk] {
			w += v
		}
		sent[i] = w/blk > 0.1
	}

	ratio := func(a, b int) float64 { // dB transmitidos entre os blocos a e b
		if b > nb {
			b = nb
		}
		if a < 0 {
			a = 0
		}
		var o, s float64
		for i := a * blk; i < b*blk; i++ {
			o += speech[i] * speech[i] * weight[i] * weight[i]
			s += speech[i] * speech[i]
		}
		return math.Max(-40, 10*math.Log10((o+1e-9)/(s+1e-9))) // -40 = nada chegou
	}
	level := func(a, b int) float64 { // nível do áudio enviado entre os blocos a e b, em dB sobre a fala limpa
		if b > nb {
			b = nb
		}
		if a < 0 {
			a = 0
		}
		var o, s float64
		for i := a * blk; i < b*blk; i++ {
			o += queued[i] * queued[i]
			s += speech[i] * speech[i]
		}
		return math.Max(-40, 10*math.Log10((o+1e-9)/(s+1e-9)))
	}

	var st edgeStats
	st.lagMean = []float64{lagSum / float64(lagN+1)}
	st.lagMax = []float64{lagMax}
	const gap = 60 // 300 ms sem fala separam duas frases
	for i := 0; i < nb; {
		if !active[i] {
			i++
			continue
		}
		start, end := i, i
		for j := i; j < nb && j-end <= gap; j++ {
			if active[j] {
				end = j
			}
		}
		i = end + 1
		if end-start < 20 { // menos de 100 ms: não é uma frase
			continue
		}
		st.sentences++

		open := start + 80 // nunca abriu = 400 ms
		for j := start - 80; j < start+80 && j < nb; j++ {
			if j >= 0 && sent[j] {
				open = j
				break
			}
		}
		st.openLate = append(st.openLate, float64(open-start)*5)
		closed := end - 80
		for j := end + 160; j > end-80; j-- {
			if j < nb && sent[j] {
				closed = j
				break
			}
		}
		st.closeLate = append(st.closeLate, float64(closed-end)*5)
		st.headDB = append(st.headDB, ratio(start, start+12))
		st.tailDB = append(st.tailDB, ratio(end-29, end+1))
		st.headAudio = append(st.headAudio, level(start, start+12))
		st.tailAudio = append(st.tailAudio, level(end-29, end+1))
		st.bodyDB = append(st.bodyDB, ratio(start, end+1))
		holes := 0
		for j := start; j <= end; j++ {
			if active[j] && !sent[j] {
				holes++
			}
		}
		st.holeMs = append(st.holeMs, float64(holes)*5)
		if os.Getenv("FURITO_VERBOSE") != "" {
			t.Logf("  frase %2d em %5d ms (%4d ms): abre %+4.0f ms, começo %6.1f dB (áudio %+6.1f) | fecha %+4.0f ms, fim %6.1f dB (áudio %+6.1f) | buracos %3d ms",
				st.sentences, (start*blk-lead)/48, (end-start)*5, float64(open-start)*5, ratio(start, start+12), level(start, start+12),
				float64(closed-end)*5, ratio(end-29, end+1), level(end-29, end+1), holes*5)
		}
	}
	return st
}

// Avaliação da supressão de ruído em si, sem o detector de voz (não roda por
// padrão):
//
//	FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run EvalNoiseSuppression -v
//
// Para cada modo e cada ambiente, compara o que sai do tratamento com a fala
// limpa: quanto da fala e das consoantes de sopro ("s", "f", "ch") é mantido,
// quanto ruído sobra nas pausas e a relação sinal/distorção durante a fala:
// tudo o que não é a fala original conta como distorção, seja ruído que
// sobrou, seja fala que foi mexida. Ela é medida no espectro (só os módulos,
// janelas de 20 ms), porque os filtros passa-altas do caminho giram a fase dos
// graves sem que isso se ouça, e uma comparação amostra a amostra acusaria.
func TestEvalNoiseSuppression(t *testing.T) {
	paths := os.Getenv("FURITO_SPEECH")
	if paths == "" {
		t.Skip("defina FURITO_SPEECH com gravações de fala")
	}
	var speech []float64
	speech = append(speech, make([]float64, 3*SampleRate)...)
	for _, p := range strings.Split(paths, ",") {
		pcm, err := DecodeAudioFile(p)
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]float64, len(pcm))
		toFloat(buf, pcm)
		speech = append(speech, buf...)
		speech = append(speech, make([]float64, SampleRate)...)
	}
	n := len(speech) / FrameSize * FrameSize
	speech = speech[:n]
	nf := n / FrameSize

	// fala a 2500 de nível médio nos trechos ativos, como em evalEdges
	energy := make([]float64, nf)
	var peak float64
	for i := range energy {
		energy[i] = rmsFloat(speech[i*FrameSize : (i+1)*FrameSize])
		peak = math.Max(peak, energy[i])
	}
	var sum float64
	k := 0
	for _, e := range energy {
		if e > peak*0.03 {
			sum += e * e
			k++
		}
	}
	scale := 2500 / math.Sqrt(sum/float64(k))
	for i := range speech {
		speech[i] *= scale
	}
	peak *= scale
	highOf := func(x []float64) []float64 { // só o que está acima de ~4 kHz
		h1, h2 := newHighpass(4000, 0.707), newHighpass(4000, 0.707)
		out := make([]float64, len(x))
		for i, v := range x {
			out[i] = h2.step(h1.step(v))
		}
		return out
	}
	speechHigh := highOf(speech)
	active := make([]bool, nf)
	pause := make([]bool, nf)
	hiss := make([]bool, nf) // consoante de sopro: a maior parte da energia está nos agudos
	for i := range active {
		lvl := rmsFloat(speech[i*FrameSize : (i+1)*FrameSize])
		active[i] = lvl > peak*0.03
		hiss[i] = lvl > peak*0.01 && rmsFloat(speechHigh[i*FrameSize:(i+1)*FrameSize]) > 0.7*lvl
	}
	for i := range pause {
		pause[i] = true
		for j := i - 12; j <= i+5; j++ {
			if j >= 0 && j < nf && energy[j]*scale > peak*0.03 {
				pause[i] = false
			}
		}
	}

	type env struct {
		name  string
		noise []float64
	}
	mk := func(seed int64, fan float64, keyboard int) []float64 {
		rng := rand.New(rand.NewSource(seed))
		out := make([]float64, n)
		lp := 0.0
		for i := range out {
			w := rng.NormFloat64()
			lp += 0.02 * (w - lp)
			out[i] = fan * (0.7*w + 0.7*lp*10)
		}
		if keyboard >= 0 {
			SynthKeyboard(out, keyboard, rng)
		}
		return out
	}
	envs := []env{
		{"sala quieta", mk(1, 40, -1)},
		{"ventilador", mk(2, 250, -1)},
		{"ventilador forte", mk(3, 700, -1)},
		{"digitando (notebook)", mk(4, 40, 0)},
		{"digitando (mecânico)", mk(5, 40, 1)},
	}
	for _, ev := range envs {
		for _, mode := range []string{NoiseClassic, NoiseNeural} {
			p := NewVoiceProcessor()
			delay := NoiseDelay
			out := make([]float64, n+FrameSize)
			frame := make([]float64, FrameSize)
			for f := 0; f < nf; f++ {
				for i := range frame {
					frame[i] = math.Round(speech[f*FrameSize+i] + ev.noise[f*FrameSize+i])
				}
				p.Process(frame, mode)
				copy(out[f*FrameSize:], frame)
			}
			out = out[delay:] // alinhado com a entrada
			outHigh := highOf(out)

			var sOut, sRef, hOut, hRef, pOut, pIn float64
			var sdr []float64
			for f := 0; f < nf-1; f++ {
				a, b := f*FrameSize, (f+1)*FrameSize
				switch {
				case active[f]:
					for i := a; i < b; i++ {
						sOut += out[i] * out[i]
						sRef += speech[i] * speech[i]
					}
					ref, got := magnitudes(speech[a:b]), magnitudes(out[a:b])
					var sig, dist float64
					for k := range ref {
						sig += ref[k] * ref[k]
						dist += (got[k] - ref[k]) * (got[k] - ref[k])
					}
					sdr = append(sdr, 10*math.Log10((sig+1e-9)/(dist+1e-9)))
				case pause[f]:
					for i := a; i < b; i++ {
						pOut += out[i] * out[i]
						pIn += ev.noise[i] * ev.noise[i]
					}
				}
				if hiss[f] {
					for i := a; i < b; i++ {
						hOut += outHigh[i] * outHigh[i]
						hRef += speechHigh[i] * speechHigh[i]
					}
				}
			}
			var sdrMean float64
			for _, v := range sdr {
				sdrMean += math.Max(-10, math.Min(40, v))
			}
			sdrMean /= float64(len(sdr))
			t.Logf("%-22s %-8s fala %+5.1f dB | sopro (\"s\") %+5.1f dB | ruído nas pausas %6.1f dB | sinal/distorção na fala %5.1f dB",
				ev.name, mode, 10*math.Log10(sOut/sRef), 10*math.Log10(hOut/hRef), 10*math.Log10((pOut+1e-9)/pIn), sdrMean)
		}
	}
}

// magnitudes devolve os módulos do espectro de um quadro de 20 ms (janela de Hann).
func magnitudes(x []float64) []float64 {
	f := newFFT(nsFFT)
	re, im := make([]float64, nsFFT), make([]float64, nsFFT)
	for i, v := range x {
		re[i] = v * 0.5 * (1 - math.Cos(2*math.Pi*(float64(i)+0.5)/float64(len(x))))
	}
	f.transform(re, im, false)
	out := make([]float64, nsBins)
	for k := range out {
		out[k] = math.Hypot(re[k], im[k])
	}
	return out
}

// Avaliação do detector de voz contra o teclado (não roda por padrão):
//
//	FURITO_EVAL=1 go test ./audio/ -run EvalKeyboard -v
//
// 48 execuções de 10 s por teclado e por modo: 12 sequências de teclas, cada
// uma em 4 posições em relação aos quadros de 20 ms. Conta em quantas o
// microfone abriu sem ninguém falar.
func TestEvalKeyboard(t *testing.T) {
	if os.Getenv("FURITO_EVAL") == "" {
		t.Skip("defina FURITO_EVAL=1")
	}
	for _, mode := range []string{NoiseClassic, NoiseNeural} {
		for kind, name := range []string{"notebook", "mecânico"} {
			opened, total, frames := 0, 0, 0
			for seed := int64(0); seed < 12; seed++ {
				for _, shift := range []int{0, 240, 480, 720} {
					c := &capture{}
					e, err := newEngine(c.send)
					if err != nil {
						t.Fatal(err)
					}
					e.SetNoiseMode(mode)
					rng := rand.New(rand.NewSource(100 + seed*7 + int64(kind)))
					in := make([]float64, 10*SampleRate)
					for i := range in {
						in[i] = rng.NormFloat64() * 60
					}
					SynthKeyboard(in[SampleRate+shift:], kind, rng)
					runTx(e, in)
					e.Close()
					f, _ := c.get()
					total++
					frames += f
					if f > 0 {
						opened++
					}
				}
			}
			t.Logf("%-8s teclado %-9s abriu o microfone em %2d de %d execuções (%d quadros transmitidos em %d s de digitação)",
				mode, name, opened, total, frames, 9*total)
		}
	}
}

// Avaliação do vazamento de ruído com gravações de ruído de verdade (não roda
// por padrão):
//
//	FURITO_NOISE=pasta FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run EvalNoiseLeak -v -timeout 60m
//
// FURITO_NOISE é uma pasta de gravações (48 kHz, mono) chamadas
// "categoria__nome.wav": teclado, mouse, respiração, tosse, cachorro… (as do
// ESC-50, github.com/karolpiczak/ESC-50, servem; não vêm com o projeto). Para
// cada categoria e cada modo de supressão mede o que os outros ouviriam:
//
//   - só o ruído, sem ninguém falando, fraco e forte: quanto tempo o microfone
//     fica aberto e quanta energia do ruído sai (contando o silêncio);
//   - com fala (FURITO_SPEECH) e o ruído 12 dB abaixo dela: o nível do que sai
//     fora da fala e nos 200 ms antes de cada frase, em dB sobre a fala.
//
// Um sinal sintético engana: o teclado de SynthKeyboard nunca abre o microfone
// no modo neural, e o de verdade abria. É esta avaliação que diz se uma
// mudança no detector ou na supressão deixou passar mais ruído.
func TestEvalNoiseLeak(t *testing.T) {
	dir := os.Getenv("FURITO_NOISE")
	if dir == "" {
		t.Skip("defina FURITO_NOISE com uma pasta de gravações de ruído")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.wav"))
	byCat := map[string][]string{}
	for _, f := range files {
		cat, _, _ := strings.Cut(filepath.Base(f), "__")
		byCat[strings.TrimSuffix(cat, ".wav")] = append(byCat[strings.TrimSuffix(cat, ".wav")], f)
	}
	var cats []string
	for c := range byCat {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	if len(cats) == 0 {
		t.Fatalf("nenhum .wav em %s", dir)
	}
	// track monta n amostras de ruído da categoria, cada gravação no nível
	// pedido, sobre o chiado de uma sala quieta.
	track := func(cat string, n int, level float64) []float64 {
		rng := rand.New(rand.NewSource(77))
		out := make([]float64, 0, n+5*SampleRate)
		for len(out) < n {
			clip := loadFloat(t, byCat[cat][rng.Intn(len(byCat[cat]))])
			scaleActive(clip, level)
			out = append(out, clip...)
		}
		out = out[:n]
		for i := range out {
			out[i] += rng.NormFloat64() * 40
		}
		return out
	}
	modes := []string{NoiseClassic, NoiseNeural}
	engine := func(mode string) *Engine {
		e, err := newEngine(func([]byte) {})
		if err != nil {
			t.Fatal(err)
		}
		e.SetNoiseMode(mode)
		return e
	}

	// Só o ruído.
	const quietSec = 40
	total := map[string]float64{}
	for _, cat := range cats {
		line := fmt.Sprintf("%-18s", cat)
		for _, level := range []float64{400, 2500} {
			noise := track(cat, quietSec*SampleRate, level)
			line += fmt.Sprintf(" | nível %4.0f:", level)
			for _, mode := range modes {
				e := engine(mode)
				e.SetAutoGain(false)
				weight, _, sent := traceTx(e, noise)
				e.Close()
				var open, out, in float64
				for i := range noise {
					if weight[i] > 0 {
						open++
					}
					out += sent[i] * sent[i]
					in += noise[i] * noise[i]
				}
				total[mode] += open / SampleRate
				line += fmt.Sprintf(" %s %4.1f s (%6.1f dB)", mode, open/SampleRate, math.Max(-99, 10*math.Log10((out+1e-9)/in)))
			}
		}
		t.Log(line)
	}
	for _, mode := range modes {
		t.Logf("só ruído, %-8s microfone aberto %.1f s de %d s", mode, total[mode], 2*quietSec*len(cats))
	}

	// Fala + ruído.
	if os.Getenv("FURITO_SPEECH") == "" {
		return
	}
	speech := make([]float64, 3*SampleRate)
	for _, p := range strings.Split(os.Getenv("FURITO_SPEECH"), ",") {
		speech = append(speech, loadFloat(t, p)...)
		speech = append(speech, make([]float64, SampleRate)...)
	}
	speech = speech[:len(speech)/FrameSize*FrameSize]
	peak := scaleActive(speech, 2500)
	nf := len(speech) / FrameSize
	active := make([]bool, nf)
	var speechPow float64
	k := 0
	for f := range active {
		fr := speech[f*FrameSize : (f+1)*FrameSize]
		if active[f] = rmsFloat(fr) > 0.02*peak; active[f] {
			speechPow += rmsFloat(fr) * rmsFloat(fr)
			k++
		}
	}
	speechPow /= float64(k)
	off := make([]bool, nf) // a mais de 60 ms de qualquer fala
	pre := make([]bool, nf) // os 200 ms antes de uma frase que vem depois de 500 ms de pausa
	for f := range off {
		off[f] = true
		for j := f - 3; j <= f+3; j++ {
			if j >= 0 && j < nf && active[j] {
				off[f] = false
			}
		}
	}
	for f := 25; f < nf; f++ {
		if !active[f] {
			continue
		}
		quiet := true
		for j := f - 25; j < f; j++ {
			quiet = quiet && !active[j]
		}
		if quiet {
			for j := f - 10; j < f; j++ {
				pre[j] = true
			}
		}
	}
	sum := map[string][3]float64{}
	for _, cat := range cats {
		noise := track(cat, len(speech), 2500*math.Pow(10, -12.0/20))
		in := make([]float64, len(speech))
		for i := range in {
			in[i] = speech[i] + noise[i]
		}
		line := fmt.Sprintf("%-18s", cat)
		for _, mode := range modes {
			e := engine(mode)
			weight, _, sent := traceTx(e, in)
			e.Close()
			var offOut, preOut, open float64
			var offN, preN int
			for f := 0; f < nf; f++ {
				var o, w float64
				for i := f * FrameSize; i < (f+1)*FrameSize; i++ {
					o += sent[i] * sent[i]
					w += weight[i]
				}
				if off[f] {
					offN++
					offOut += o
					if w > 0 {
						open += 0.02
					}
				}
				if pre[f] {
					preN++
					preOut += o
				}
			}
			offDB := 10 * math.Log10((offOut/float64(offN*FrameSize)+1e-6)/speechPow)
			preDB := 10 * math.Log10((preOut/float64(preN*FrameSize)+1e-6)/speechPow)
			line += fmt.Sprintf(" | %-7s fora da fala: aberto %4.1f de %4.1f s, %6.1f dB; antes da frase %6.1f dB", mode, open, float64(offN)*0.02, offDB, preDB)
			a := sum[mode]
			a[0] += open
			a[1] += math.Pow(10, offDB/10)
			a[2] += math.Pow(10, preDB/10)
			sum[mode] = a
		}
		t.Log(line)
	}
	for _, mode := range modes {
		a := sum[mode]
		t.Logf("fala + ruído, %-8s fora da fala: aberto %.1f s, média %.1f dB; antes da frase %.1f dB",
			mode, a[0], 10*math.Log10(a[1]/float64(len(cats))), 10*math.Log10(a[2]/float64(len(cats))))
	}
}

// Avaliação da voz de fundo (não roda por padrão):
//
//	FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run EvalFarVoice -v
//
// As gravações viram uma voz de longe (mais sala que som direto, como a TV ou
// alguém conversando no cômodo) em vários níveis, sem ninguém falando no
// microfone: quanto tempo ela mantém o microfone aberto e com que nível sai,
// com o ganho automático ligado. Para a rede do RNNoise isso é fala; o que
// segura é o teste de nível de neuralVoice, e só para vozes fracas.
func TestEvalFarVoice(t *testing.T) {
	if os.Getenv("FURITO_SPEECH") == "" {
		t.Skip("defina FURITO_SPEECH com gravações de fala")
	}
	var src []float64
	for _, p := range strings.Split(os.Getenv("FURITO_SPEECH"), ",") {
		src = append(src, loadFloat(t, p)...)
	}
	rng := rand.New(rand.NewSource(3))
	far := farVoice(src, rng)
	for _, level := range []float64{30, 60, 120, 250, 500} {
		x := append([]float64(nil), far...)
		scaleActive(x, level)
		for i := range x {
			x[i] += rng.NormFloat64() * 40
		}
		line := fmt.Sprintf("voz de fundo a %+5.1f dB de uma voz normal:", 20*math.Log10(level/2500))
		for _, mode := range []string{NoiseClassic, NoiseNeural} {
			e, err := newEngine(func([]byte) {})
			if err != nil {
				t.Fatal(err)
			}
			e.SetNoiseMode(mode)
			weight, _, sent := traceTx(e, x)
			e.Close()
			var open, out float64
			for i := range x {
				if weight[i] > 0 {
					open++
					out += sent[i] * sent[i]
				}
			}
			line += fmt.Sprintf(" | %-7s aberto %3.0f%% do tempo, sai com nível %4.0f", mode, 100*open/float64(len(x)), math.Sqrt(out/(open+1)))
		}
		t.Log(line)
	}
}

// farVoice transforma uma gravação de fala numa voz de longe: uma sala
// sintética (cauda de ruído que cai 60 dB em meio segundo) mais forte que o
// som direto. Devolve quadros inteiros.
func farVoice(src []float64, rng *rand.Rand) []float64 {
	far := append([]float64(nil), src...)
	const tail = SampleRate / 2
	var taps [][2]float64
	var energy float64
	for i := 240; i < tail; i += 7 {
		g := rng.NormFloat64() * math.Exp(-6.9*float64(i)/tail)
		taps = append(taps, [2]float64{float64(i), g})
		energy += g * g
	}
	for _, tap := range taps {
		d, g := int(tap[0]), 1.5*tap[1]/math.Sqrt(energy)
		for j := 0; j+d < len(src); j++ {
			far[j+d] += g * src[j]
		}
	}
	return far[:len(far)/FrameSize*FrameSize]
}

// Avaliação da sensibilidade da detecção de voz (não roda por padrão):
//
//	FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run EvalSensitivity -v
//
// Cada gravação é calibrada como no app ("Calibrar com a minha voz", falando a
// um nível normal) e depois medida sem piso e com o piso calibrado:
//
//   - o que o piso custa a quem calibrou: frases com o começo cortado falando
//     no nível da calibração, 6 dB e 11 dB mais baixo;
//   - o que ele segura: quanto tempo uma voz de fundo (as mesmas gravações, de
//     longe) mantém o microfone aberto, de 6 a 26 dB abaixo da voz calibrada.
//
// É daqui que sai a folga da calibração (calibRatio): mais apertada corta quem
// fala um pouco mais baixo; mais frouxa deixa a TV passar.
func TestEvalSensitivity(t *testing.T) {
	if os.Getenv("FURITO_SPEECH") == "" {
		t.Skip("defina FURITO_SPEECH com gravações de fala")
	}
	paths := strings.Split(os.Getenv("FURITO_SPEECH"), ",")
	const normal = 2500
	floors := make([]float64, len(paths))
	var src []float64
	var meanFloor float64
	for i, p := range paths {
		x := loadFloat(t, p)
		src = append(src, x...)
		x = x[:len(x)/FrameSize*FrameSize]
		scaleActive(x, normal)
		rng := rand.New(rand.NewSource(9))
		for j := range x {
			x[j] += rng.NormFloat64() * 40
		}
		e, err := newEngine(func([]byte) {})
		if err != nil {
			t.Fatal(err)
		}
		e.BeginCalibration()
		traceTx(e, x)
		voice, floor, err := e.EndCalibration()
		e.Close()
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		floors[i] = floor
		meanFloor += floor / float64(len(paths))
		t.Logf("calibração de %s: voz %.0f, piso %.0f", filepath.Base(p), voice, floor)
	}

	for _, cond := range []struct {
		name          string
		speech, noise float64
	}{
		{"no nível da calibração, sala quieta", normal, 40},
		{"no nível da calibração, ventilador", normal, 250},
		{"6 dB mais baixo, sala quieta", normal / 2, 40},
		{"6 dB mais baixo, ventilador", normal / 2, 250},
		{"11 dB mais baixo, sala quieta", normal * 0.28, 40},
	} {
		for _, on := range []bool{false, true} {
			var all edgeStats
			for i, p := range paths {
				pcm, err := DecodeAudioFile(p)
				if err != nil {
					t.Fatal(err)
				}
				floor := 0.0
				if on {
					floor = floors[i]
				}
				all.merge(evalEdges(t, pcm, cond.speech, cond.noise, func(e *Engine) { e.SetVADFloor(floor) }))
			}
			label := "sem piso"
			if on {
				label = "calibrado"
			}
			om, _ := meanWorst(all.openLate, true)
			ham, _ := meanWorst(all.headAudio, false)
			lm, _ := meanWorst(all.holeMs, true)
			t.Logf("%-36s %-9s %d frases | abre %+4.0f ms, %2d com o começo cortado | começo %+5.1f dB | %2d com o fim cortado | buracos %3.0f ms/frase",
				cond.name, label, all.sentences, om, countIf(all.openLate, func(x float64) bool { return x > 5 }), ham,
				countIf(all.closeLate, func(x float64) bool { return x < -5 }), lm)
		}
	}

	rng := rand.New(rand.NewSource(3))
	far := farVoice(src, rng)
	for _, db := range []float64{-6, -10, -14, -20, -26} {
		x := append([]float64(nil), far...)
		scaleActive(x, normal*math.Pow(10, db/20))
		for i := range x {
			x[i] += rng.NormFloat64() * 40
		}
		line := fmt.Sprintf("voz de fundo %2.0f dB abaixo da voz calibrada: microfone aberto", -db)
		for _, floor := range []float64{0, meanFloor} {
			e, err := newEngine(func([]byte) {})
			if err != nil {
				t.Fatal(err)
			}
			e.SetVADFloor(floor)
			weight, _, _ := traceTx(e, x)
			e.Close()
			var open float64
			for _, w := range weight {
				if w > 0 {
					open++
				}
			}
			label := "sem piso"
			if floor > 0 {
				label = "calibrado"
			}
			line += fmt.Sprintf(" | %s %2.0f%% do tempo", label, 100*open/float64(len(x)))
		}
		t.Log(line)
	}
}

// loadFloat lê uma gravação (48 kHz, mono) na escala de 16 bits.
func loadFloat(t *testing.T, path string) []float64 {
	t.Helper()
	pcm, err := DecodeAudioFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]float64, len(pcm))
	toFloat(out, pcm)
	return out
}

// scaleActive põe o sinal no nível pedido, medido só nos quadros com som (os
// que passam de 3% do mais forte), e devolve o nível do quadro mais forte.
func scaleActive(x []float64, level float64) (peak float64) {
	for s := 0; s+FrameSize <= len(x); s += FrameSize {
		peak = math.Max(peak, rmsFloat(x[s:s+FrameSize]))
	}
	var sum float64
	k := 0
	for s := 0; s+FrameSize <= len(x); s += FrameSize {
		if l := rmsFloat(x[s : s+FrameSize]); l > 0.03*peak {
			sum += l * l
			k++
		}
	}
	if k == 0 {
		return 0
	}
	g := level / math.Sqrt(sum/float64(k))
	for i := range x {
		x[i] *= g
	}
	return peak * g
}

// Avaliação dos efeitos de voz com gravações de fala (não roda por padrão):
//
//	FURITO_SPEECH=a.wav,b.wav go test ./audio/ -run EvalEffects -v
//
// Para cada voz e cada efeito: o atraso, o volume em relação à voz original, o
// quanto o tom e os formantes (a "cor" da voz) mudaram, e a periodicidade — a
// da entrada fica perto de 1; quanto menor a da saída, mais áspera ou sem tom
// ficou a voz (de propósito no demônio e no sussurro, defeito na voz aguda).
func TestEvalEffects(t *testing.T) {
	paths := os.Getenv("FURITO_SPEECH")
	if paths == "" {
		t.Skip("defina FURITO_SPEECH com gravações de fala")
	}
	for _, p := range strings.Split(paths, ",") {
		pcm, err := DecodeAudioFile(p)
		if err != nil {
			t.Fatal(err)
		}
		in := make([]float64, SampleRate/2+len(pcm)+SampleRate)
		for i, s := range pcm {
			in[SampleRate/2+i] = float64(s)
		}
		in = in[:len(in)/FrameSize*FrameSize]
		// fala a 3000 de nível médio nos trechos com voz, perto do alvo do ganho automático
		var sum float64
		k := 0
		for s := 0; s+480 <= len(in); s += 480 {
			if l := rmsFloat(in[s : s+480]); l > 300 {
				sum += l * l
				k++
			}
		}
		g := 3000 / math.Sqrt(sum/float64(k))
		for i := range in {
			in[i] *= g
		}
		for i, info := range Effects() {
			st := measureEffect(in, applyEffect(in, VoiceEffect(info.ID)))
			if i == 0 {
				t.Logf("== %s: tom mediano %.0f Hz, periodicidade %.2f", p[strings.LastIndex(p, "/")+1:], st.inPitch, st.inPeriodicity)
			}
			t.Logf("   %-11s atraso %3d ms | volume %+5.1f dB, pico %5.0f | tom ×%.2f | formantes ×%.2f | periodicidade %.2f, com tom em %3.0f%% dos quadros vozeados",
				info.ID, st.lagMs, st.levelDB, st.peak, st.pitch, st.color, st.periodicity, 100*st.pitchedShare)
		}
	}
}

// Avaliação do eco das caixas de som sem o cancelamento do sistema (não roda por
// padrão):
//
//	FURITO_SPEECH=a.wav,b.wav,… go test ./audio/ -run EvalEcho -v
//
// Cada gravação faz de nossa voz, e a seguinte, de outra pessoa saindo pelo
// alto-falante numa sala. Falamos sozinhos, os outros falam sozinhos e depois
// falamos juntos. Mede o eco que sai para os outros e a nossa fala que se perde,
// sem nada, com a proteção (Engine.echoRisk) e com o cancelador próprio (aec.go).
func TestEvalEcho(t *testing.T) {
	paths := strings.Split(os.Getenv("FURITO_SPEECH"), ",")
	if len(paths) < 2 {
		t.Skip("defina FURITO_SPEECH com pelo menos duas gravações de fala")
	}
	const normal, part = 1500, 400 // 400 quadros (8 s) por trecho
	for _, below := range []float64{0, 6, 12, 18, 26} {
		for _, how := range []string{"sem nada", "proteção", "cancelador", "cancelador e proteção"} {
			guard, cancel := strings.Contains(how, "proteção"), strings.Contains(how, "cancelador")
			t.Run(fmt.Sprintf("eco-%.0f/%s", below, how), func(t *testing.T) {
				t.Parallel()
				var open, echo, own [2]float64 // own: quanto da nossa fala chega, sozinhos e junto com os outros
				var ownAll [2]float64
				for i, p := range paths {
					rng := rand.New(rand.NewSource(int64(i)))
					me, played := loadFloat(t, p), loadFloat(t, paths[(i+1)%len(paths)])
					scaleActive(played, 3000)
					other := farVoice(played, rng)
					other = append(make([]float64, 40*SampleRate/1000), other...) // o atraso dos dispositivos
					scaleActive(me, normal)
					scaleActive(other, normal*math.Pow(10, -below/20))
					e, err := newEngine(func([]byte) {})
					if err != nil {
						t.Fatal(err)
					}
					e.useOwnEcho(cancel)
					sent := make([]float64, 3*part+1)
					e.onQueue = func(seq int, _ bool, audio []float64) {
						if seq >= 1 && seq <= len(sent) {
							sent[seq-1] = rmsFloat(audio) // o quadro seq leva a entrada seq-1 (NoiseDelay)
						}
					}
					var voice [3 * part]float64
					for f := range voice {
						mic := make([]float64, FrameSize)
						for j := range mic {
							mic[j] = rng.NormFloat64() * 12
							if k := (f%part+f/(2*part)*part)*FrameSize + j; f/part != 1 && k < len(me) {
								mic[j] += me[k]
							}
							if k := (f-part)*FrameSize + j; f >= part && k < len(other) {
								mic[j] += other[k]
							}
						}
						if k := (f%part + f/(2*part)*part) * FrameSize; f/part != 1 && k+FrameSize <= len(me) {
							voice[f] = rmsFloat(me[k : k+FrameSize])
						}
						if f >= part && guard {
							e.voicesHold.Store(localHoldFrames)
						}
						pcm := make([]int16, FrameSize)
						toInt16(pcm, mic)
						out := make([]float64, FrameSize)
						if k := (f - part) * FrameSize; k >= 0 && k < len(played) {
							copy(out, played[k:])
						}
						e.echoRef.push(out)
						e.txFrame(pcm)
					}
					for f, v := range voice {
						switch {
						case f/part == 1 && f >= part+holdMax: // depois da espera da nossa fala
							if echo[1]++; sent[f] > 0 {
								open[0]++
							}
							open[1] += sent[f] * sent[f]
						case v > 0.12*normal:
							k := f / (2 * part)
							ownAll[k]++
							if sent[f] > 30 {
								own[k]++
							}
						}
					}
					e.Close()
				}
				t.Logf("eco %2.0f dB abaixo da nossa voz, %-21s: microfone aberto %3.0f%% do tempo com os outros falando, eco a %4.0f dBFS | nossa fala chega: sozinhos %.1f%%, junto com os outros %.1f%%",
					below, how, 100*open[0]/echo[1], 20*math.Log10(math.Sqrt(open[1]/echo[1])/32768+1e-6), 100*own[0]/ownAll[0], 100*own[1]/ownAll[1])
			})
		}
	}
}
