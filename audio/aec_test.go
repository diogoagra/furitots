package audio

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"
)

// room é o caminho do alto-falante ao microfone.
type room struct {
	delayMs float64 // dos dispositivos, mais o ar
	decayMs float64 // tempo para a reverberação cair 60 dB
	drive   float64 // distorção do alto-falante: 0 é nenhuma
	seed    int64
}

// echoOf é o que o microfone ouve quando o alto-falante toca x.
func echoOf(x []float64, r room) []float64 {
	y := append([]float64(nil), x...)
	if r.drive > 0 {
		peak := 1.0
		for _, v := range y {
			peak = math.Max(peak, math.Abs(v))
		}
		for i, v := range y { // a caixa satura nos picos, mais para um lado que para o outro
			u := r.drive * v / peak
			y[i] = peak / r.drive * (math.Tanh(u) + 0.1*u*u)
		}
	}
	hp, lp, peak := newHighpass(220, 0.8), newLowpass(11000, 0.7), newPeaking(900, 1.2, 5) // um alto-falante pequeno
	for i, v := range y {
		y[i] = peak.step(lp.step(hp.step(v)))
	}
	rng := rand.New(rand.NewSource(r.seed))
	n := int(r.decayMs * SampleRate / 1000)
	ir := make([]float64, n+int(0.004*SampleRate))
	ir[0] = 1
	for i := 1; i < 6; i++ {
		ir[rng.Intn(int(0.004*SampleRate))] += 0.5 * rng.NormFloat64()
	}
	for i := range ir {
		ir[i] += 0.03 * rng.NormFloat64() * math.Exp(-6.9*float64(i)/float64(n))
	}
	out := convolve(y, ir)
	d := int(r.delayMs * SampleRate / 1000)
	return append(make([]float64, d), out[:max(0, len(x)-d)]...)
}

func convolve(x, h []float64) []float64 {
	n := 1
	for n < 2*len(h) {
		n <<= 1
	}
	f, step := newFFT(n), n-len(h)+1
	hr, hi := make([]float64, n), make([]float64, n)
	copy(hr, h)
	f.transform(hr, hi, false)
	out := make([]float64, len(x)+n)
	for s := 0; s < len(x); s += step {
		re, im := make([]float64, n), make([]float64, n)
		copy(re, x[s:min(len(x), s+step)])
		f.transform(re, im, false)
		for k := range re {
			re[k], im[k] = re[k]*hr[k]-im[k]*hi[k], re[k]*hi[k]+im[k]*hr[k]
		}
		f.transform(re, im, true)
		for i, v := range re {
			out[s+i] += v
		}
	}
	return out[:len(x)]
}

func dbOf(a, b float64) float64 { return 20 * math.Log10((a+1e-3)/(b+1e-3)) }

// Avaliação do cancelador próprio (não roda por padrão):
//
//	FURITO_SPEECH=a.wav,b.wav,… go test ./audio/ -run EvalEchoCanceller -v
func TestEvalEchoCanceller(t *testing.T) {
	paths := strings.Split(os.Getenv("FURITO_SPEECH"), ",")
	if len(paths) < 2 {
		t.Skip("defina FURITO_SPEECH com pelo menos duas gravações de fala")
	}
	const normal, part = 1500, 8 * SampleRate
	for _, c := range []struct {
		name string
		room
		level float64 // do eco, em dB em relação à nossa voz
		event string  // o que muda aos 5 s: "" nada, "sala" (outra sala, 6 dB mais alta), "caixa" (até ali era fone)
	}{
		{"fone (sem eco)", room{30, 200, 0, 1}, -200, ""},
		{"a sala muda aos 5 s", room{40, 250, 0.5, 2}, -6, "sala"},
		{"o fone sai aos 5 s", room{40, 250, 0.5, 2}, -6, "caixa"},
		{"quarto, eco 18 dB abaixo", room{40, 250, 0, 2}, -18, ""},
		{"quarto, eco 6 dB abaixo", room{40, 250, 0, 2}, -6, ""},
		{"idem, distorcendo pouco", room{40, 250, 0.5, 2}, -6, ""},
		{"idem, distorcendo muito", room{40, 250, 1.5, 2}, -6, ""},
		{"eco 6 dB acima, distorcendo", room{60, 300, 0.7, 3}, 6, ""},
		{"sala viva, 500 ms", room{60, 500, 0.5, 4}, -6, ""},
		{"caixa Bluetooth, 220 ms", room{220, 250, 0.5, 5}, -6, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var early, mid, late, alone, both, bothSDR, level, first, firstSDR float64
			var spent time.Duration
			for i, p := range paths {
				rng := rand.New(rand.NewSource(int64(i)))
				me, other := loadFloat(t, p), loadFloat(t, paths[(i+1)%len(paths)])
				scaleActive(me, normal)
				scaleActive(other, 3000)
				near, ref := make([]float64, 3*part), make([]float64, 3*part)
				copy(ref[:part], other)        // só os outros
				copy(near[part:2*part], me)    // só nós
				copy(near[2*part:], me[part:]) // os dois juntos
				copy(ref[2*part:], other[part:])
				echo := echoOf(ref, c.room)
				scaleActive(echo, normal*math.Pow(10, c.level/20))
				if c.event != "" {
					was := c.room
					was.seed += 100
					before := echoOf(ref, was)
					scaleActive(before, normal*math.Pow(10, (c.level-6)/20))
					for k := range before[:5*SampleRate] {
						if echo[k] = before[k]; c.event == "caixa" {
							echo[k] = 0
						}
					}
				}
				mic := make([]float64, len(near))
				for k := range mic {
					mic[k] = near[k] + echo[k] + rng.NormFloat64()*12
				}
				ec := newEchoCanceller()
				out := make([]float64, 0, len(mic))
				start := time.Now()
				for s := 0; s+aecBlock <= len(mic); s += aecBlock {
					b := append([]float64(nil), mic[s:s+aecBlock]...)
					ec.run(b, ref[s:s+aecBlock])
					out = append(out, b...)
				}
				spent += time.Since(start)
				out = append(out[aecDelay:], make([]float64, aecDelay)...)
				early += dbOf(rmsFloat(out[SampleRate/4:3*SampleRate/2]), rmsFloat(echo[SampleRate/4:3*SampleRate/2]))
				mid += dbOf(rmsFloat(out[5*SampleRate+SampleRate/4:13*SampleRate/2]), rmsFloat(echo[5*SampleRate+SampleRate/4:13*SampleRate/2]))
				late += dbOf(rmsFloat(out[13*SampleRate/2:part]), rmsFloat(echo[13*SampleRate/2:part]))
				level += 20 * math.Log10(rmsFloat(out[13*SampleRate/2:part])/32768)
				// de fone, falando junto com os outros desde o primeiro instante
				if c.level < -100 {
					ec, now := newEchoCanceller(), append([]float64(nil), near[2*part:]...)
					ec.run(now, ref[2*part:])
					g, sdr := keptOf(near[2*part:3*part-aecDelay], now[aecDelay:])
					first += g
					firstSDR += sdr
				}
				g, _ := keptOf(near[part:2*part], out[part:2*part])
				alone += g
				g, sdr := keptOf(near[2*part:], out[2*part:])
				both += g
				bothSDR += sdr
			}
			n := float64(len(paths))
			t.Logf("%-28s eco sozinho %6.1f dB no começo, %6.1f aos 5 s, %6.1f no fim (sai a %.0f dBFS) | nossa voz: sozinhos %5.2f dB, junto %5.2f dB (SDR %4.1f dB) | %.1f%% de um núcleo",
				c.name, early/n, mid/n, late/n, level/n, alone/n, both/n, bothSDR/n, 100*spent.Seconds()/(n*24))
			if c.level < -100 {
				t.Logf("%-28s falando junto desde o começo: nossa voz %.2f dB (SDR %.1f dB) núcleo", c.name, first/n, firstSDR/n)
			}
		})
	}
	_ = fmt.Sprint
}

// keptOf compara a nossa voz com o que saiu, em trechos de 20 ms com voz: quanto
// dela ficou (dB) e a relação entre ela e o resto.
func keptOf(near, out []float64) (kept, sdr float64) {
	n := 0.0
	for s := 0; s+FrameSize <= len(near); s += FrameSize {
		a, b := near[s:s+FrameSize], out[s:s+FrameSize]
		if rmsFloat(a) < 200 {
			continue
		}
		var aa, ab, rr float64
		for i := range a {
			aa, ab = aa+a[i]*a[i], ab+a[i]*b[i]
		}
		g := math.Max(0.01, ab/aa)
		for i := range a {
			rr += (b[i] - g*a[i]) * (b[i] - g*a[i])
		}
		kept += 20 * math.Log10(g)
		sdr += 10 * math.Log10(g*g*aa/(rr+1))
		n++
	}
	return kept / n, sdr / n
}

// O que sai pelo alto-falante e o que chega do microfone continuam lado a lado,
// com os dois dispositivos chamando em passos irregulares e relógios um pouco
// diferentes: o par anda no máximo uma amostra por vez.
func TestEchoRefStaysAligned(t *testing.T) {
	for _, ppm := range []float64{0, 100, -100} {
		rng := rand.New(rand.NewSource(3))
		var r echoRef
		r.reset()
		played, off, jumps, lo, hi := 0.0, math.NaN(), 0, math.Inf(1), math.Inf(-1)
		out := make([]float64, FrameSize)
		for f := 1; f <= 60*50; f++ { // 1 min
			// a saída já entregou tudo até agora, mais ou menos 4 ms
			for now := float64(f)*FrameSize*(1+ppm/1e6) + rng.Float64()*400 - 200; played+480 <= now; {
				b := make([]float64, 480)
				for i := range b {
					played++
					b[i] = played
				}
				r.push(b)
			}
			r.next(out)
			if out[0] == 0 {
				continue // a folga do começo
			}
			d := float64((f-1)*FrameSize) - out[0]
			if math.Abs(d-off) > 1 {
				jumps++
			}
			off = d
			if f > 500 {
				lo, hi = math.Min(lo, d), math.Max(hi, d)
			}
		}
		t.Logf("%+.0f ppm: par entre %.0f e %.0f amostras, %d saltos", ppm, lo, hi, jumps)
		if jumps > 2 {
			t.Errorf("%+.0f ppm: o par saltou %d vezes em 1 min", ppm, jumps)
		}
		if hi-lo > 700+math.Abs(ppm)*2.88 {
			t.Errorf("%+.0f ppm: o par variou %.0f amostras", ppm, hi-lo)
		}
	}
}

// Por caixas de som, com o cancelador próprio: a voz dos outros não volta para
// eles, a nossa passa junto com a deles, e a música deixa de sair em estéreo.
func TestOwnEchoCanceller(t *testing.T) {
	me := func(amp float64) *voiceSynth { return &voiceSynth{f0: 130, amp: amp} }
	r := newSpeakerRig(t, 0.5)
	r.e.useOwnEcho(true)
	if !r.e.EchoActive() {
		t.Error("o cancelador deveria constar como ligado")
	}
	r.run(150, false, me(5000))
	r.run(holdMax+20, false, nil)
	r.run(100, true, nil) // aprende
	if !r.e.echoHeard.Load() || !r.e.OnSpeakers() {
		t.Error("2 s de eco e o cancelador não percebeu que o som sai por caixas")
	}
	if n, level := r.run(300, true, nil); n > 15 {
		t.Errorf("eco transmitido em %d de 300 quadros (nível %.0f)", n, level)
	}
	if n, _ := r.run(200, true, me(5000)); n < 185 {
		t.Errorf("falando junto com os outros: só %d de 200 quadros transmitidos", n)
	}

	// De fone não há o que cancelar.
	r = newSpeakerRig(t, 0)
	r.e.useOwnEcho(true)
	r.run(300, true, me(5000))
	if r.e.echoHeard.Load() {
		t.Error("de fone: ouviu um eco que não existe")
	}
}

// Sem eco o microfone sai como entrou, só atrasado.
func TestEchoCancellerIsTransparent(t *testing.T) {
	v, o := &voiceSynth{f0: 130, amp: 5000}, &voiceSynth{f0: 210, amp: 6000}
	for _, others := range []bool{false, true} {
		c := newEchoCanceller()
		in := v.next(4 * SampleRate)
		out := append([]float64(nil), in...)
		ref := make([]float64, len(in))
		if others {
			copy(ref, o.next(len(ref)))
		}
		c.run(out, ref)
		kept, sdr := keptOf(in[SampleRate:3*SampleRate], out[SampleRate+aecDelay:3*SampleRate+aecDelay])
		t.Logf("outros falando: %v: %.2f dB, SDR %.0f dB", others, kept, sdr)
		if want := map[bool]float64{false: 80, true: 15}[others]; math.Abs(kept) > 1 || sdr < want {
			t.Errorf("outros falando: %v: a voz mudou %.2f dB, SDR %.0f dB", others, kept, sdr)
		}
	}
}

// O custo de 10 ms com os outros falando.
func BenchmarkEchoCanceller(b *testing.B) {
	v, o := &voiceSynth{f0: 130, amp: 3000}, &voiceSynth{f0: 210, amp: 6000}
	mic, ref := v.next(SampleRate), o.next(SampleRate)
	c := newEchoCanceller()
	for i := 0; b.Loop(); i++ {
		s := i % 100 * aecBlock
		block := [aecBlock]float64{}
		copy(block[:], mic[s:])
		c.run(block[:], ref[s:s+aecBlock])
	}
}
