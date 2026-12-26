package audio

import (
	"math"
	"testing"

	"gopkg.in/hraban/opus.v2"
)

// netRig é uma pessoa falando sem parar do outro lado de uma rede: cada quadro de
// 20 ms chega na hora que arrive disser, e a saída é tocada em blocos de 10 ms.
type netRig struct {
	out   []float64
	queue []float64 // ms na fila depois de cada bloco
}

func runNet(t *testing.T, seconds float64, arrive func(sentMs float64) float64) netRig {
	t.Helper()
	enc, err := opus.NewEncoder(SampleRate, 1, opus.AppVoIP)
	if err != nil {
		t.Fatal(err)
	}
	enc.SetBitrate(64000)
	e, _ := newTestEngine(t)
	e.SetNormalizeVoices(false)
	v := &voiceSynth{f0: 140, amp: 6000}
	key := voiceKey{0, 3}
	type packet struct {
		at   float64
		data []byte
	}
	var packets []packet
	buf := make([]byte, 1500)
	for ms := 0.0; ms < seconds*1000; ms += 20 {
		n, err := enc.Encode(v.nextPCM(FrameSize), buf)
		if err != nil {
			t.Fatal(err)
		}
		packets = append(packets, packet{arrive(ms), append([]byte(nil), buf[:n]...)})
	}
	var rig netRig
	block := make([]int16, FrameSize/2)
	next := 0
	for now := 0.0; now < seconds*1000; now += 10 {
		for next < len(packets) && packets[next].at <= now {
			e.PushVoice(0, 3, uint16(next), packets[next].data)
			next++
		}
		e.fillPlayback(block)
		for _, s := range block {
			rig.out = append(rig.out, float64(s))
		}
		if st := e.streams[key]; st != nil {
			rig.queue = append(rig.queue, float64(len(st.pcm))/48)
		} else {
			rig.queue = append(rig.queue, 0)
		}
	}
	return rig
}

// stall segura tudo o que seria entregue entre from e from+length: chega junto.
func stall(ms, from, length float64) float64 {
	if ms >= from && ms < from+length {
		return from + length
	}
	return ms
}

// queueAt é o tamanho médio da fila (ms) no segundo que começa em sec.
func (r netRig) queueAt(sec int) float64 {
	var sum float64
	for _, q := range r.queue[sec*100 : (sec+1)*100] {
		sum += q
	}
	return sum / 100
}

// silent conta os ms sem som nenhum depois de from segundos.
func (r netRig) silent(from float64) int {
	n := 0
	x := r.out[int(from*SampleRate):]
	for i := 0; i+48 <= len(x); i += 48 {
		if rmsFloat(x[i:i+48]) == 0 {
			n++
		}
	}
	return n
}

// A rede travou uma vez: o atraso que sobra na fila volta ao normal com a pessoa
// ainda falando, sem sumir com um pedaço da fala nem mudar o tom.
func TestSingleStallDrains(t *testing.T) {
	r := runNet(t, 12, func(ms float64) float64 { return stall(ms, 3000, 200) })
	before, after, later := r.queueAt(2), r.queueAt(3), r.queueAt(10)
	t.Logf("fila: %.0f ms antes da travada, %.0f logo depois, %.0f sete segundos depois", before, after, later)
	if after < before+60 {
		t.Fatalf("a travada não encheu a fila (%.0f → %.0f ms): o teste não vale", before, after)
	}
	if later > before+45 {
		t.Errorf("a fila não voltou: %.0f ms, eram %.0f", later, before)
	}
	// Tom: a voz sintética é uma vogal de 140 Hz; o período continua o mesmo
	// enquanto a fila é devolvida.
	for _, at := range []float64{2, 4.5, 5, 6, 10} {
		x := r.out[int(at*SampleRate) : int(at*SampleRate)+4096]
		lag, match := bestPeriodOf(x)
		if hz := SampleRate / float64(lag); math.Abs(hz-140) > 8 || match < 0.85 {
			t.Errorf("em %.1f s a vogal soa a %.0f Hz (semelhança %.2f), deveria ser 140", at, hz, match)
		}
	}
}

func bestPeriodOf(x []float64) (lag int, match float64) {
	n := len(x) - 700
	for l := 200; l <= 700; l++ {
		var ab, aa, bb float64
		for i := 0; i < n; i++ {
			ab += x[i] * x[i+l]
			aa += x[i] * x[i]
			bb += x[i+l] * x[i+l]
		}
		if r := ab / math.Sqrt(aa*bb+1); r > match+0.01 {
			lag, match = l, r
		}
	}
	return lag, match
}

// A rede trava de tempos em tempos: devolver a fila faria de cada travada um
// buraco novo. Depois da segunda, ela fica e cobre as seguintes.
func TestRepeatedStallsKeepTheQueue(t *testing.T) {
	r := runNet(t, 40, func(ms float64) float64 {
		return stall(ms, math.Floor(ms/8000)*8000+4000, 160)
	})
	if s := r.silent(14); s > 20 { // travadas em 4 s e 12 s; daí em diante, cobertas
		t.Errorf("%d ms de silêncio depois da segunda travada", s)
	}
}

// Quando a fila seca no meio de uma vogal, a voz some aos poucos em vez de parar
// com um estalo, e volta do mesmo jeito.
func TestDryQueueDoesNotClick(t *testing.T) {
	for _, length := range []float64{60, 100, 200, 400, 700} {
		r := runNet(t, 6, func(ms float64) float64 { return stall(ms, 3000, length) })
		var usual float64
		for i := 2 * SampleRate; i < 5*SampleRate/2; i++ {
			usual = math.Max(usual, math.Abs(r.out[i]-r.out[i-1]))
		}
		worst, at := 0.0, 0
		for i := 5 * SampleRate / 2; i < len(r.out); i++ {
			if d := math.Abs(r.out[i] - r.out[i-1]); d > worst {
				worst, at = d, i
			}
		}
		if worst > 1.6*usual {
			t.Errorf("travada de %.0f ms: degrau de %.0f em %.3f s; na voz normal o maior é %.0f", length, worst, float64(at)/SampleRate, usual)
		}
	}
}

// Com a fala em andamento o microfone sai com 40 ms de atraso (20 da supressão de
// ruído e 20 de antecipação), em qualquer modo, e as pausas não o acumulam.
func TestSpeechDelay(t *testing.T) {
	for _, mode := range []string{VADAuto, VADLevel, VADPTT} {
		e, _ := newTestEngine(t)
		e.SetVADMode(mode)
		e.SetAutoGain(false)
		e.SetMicTest(true)
		v := &voiceSynth{f0: 130, amp: 6000}
		in := make([]float64, 12*SampleRate)
		for start := SampleRate; start+SampleRate <= len(in); start += 3 * SampleRate / 2 { // 1 s de fala, 0,5 s de pausa
			copy(in[start:], v.next(SampleRate))
		}
		for i := range in { // marca que não se repete: o volume oscila devagar, sem período comum com o tom
			t := float64(i) / SampleRate
			in[i] *= 0.65 + 0.35*math.Sin(2*math.Pi*(2.3*t+0.21*t*t))
		}
		var out []float64
		mic, block := make([]int16, FrameSize), make([]int16, FrameSize)
		e.SetPTT(true)
		for s := 0; s+FrameSize <= len(in); s += FrameSize {
			toInt16(mic, in[s:s+FrameSize])
			e.txFrame(mic)
			e.fillPlayback(block)
			for _, x := range block {
				out = append(out, float64(x))
			}
		}
		for _, sec := range []float64{3.0, 6.0, 9.0} { // 500 ms finais de um trecho de fala
			at := int((sec - 1) / 1.5)
			from := int((1 + 1.5*float64(at) + 0.5) * SampleRate)
			best, lag := -1.0, 0
			for l := 0; l <= SampleRate/5; l += 8 {
				var ab, bb float64
				for i := 0; i < SampleRate*4/10; i += 3 {
					ab += in[from+i] * out[from+l+i]
					bb += out[from+l+i] * out[from+l+i]
				}
				if r := ab / math.Sqrt(bb+1); r > best {
					best, lag = r, l
				}
			}
			ms := float64(lag) / 48
			t.Logf("%s, trecho em %.1f s: %.0f ms", mode, float64(from)/SampleRate, ms)
			if ms > 50 {
				t.Errorf("%s: a fala sai %.0f ms depois de entrar", mode, ms)
			}
		}
	}
}
