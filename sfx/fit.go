package sfx

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"

	"github.com/hjkoskel/c64soundtools/dsp"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/sid"
)

// FitOptions are the settings of Fit. The zero value is fine.
type FitOptions struct {
	Segments int // at most this many segments, 1 to 4; 0 means 2
	Rounds   int // rounds of search per segment count; 0 means 150
	Seed     uint64
	Seconds  float64 // use only this much of the recording; 0 means 1.5
}

// FitReport tells how close the effect came.
type FitReport struct {
	Distance float64 // average difference of the spectrum over time, in dB; below 6 is close
	Bytes    int
}

const (
	fitRate  = 11025
	fitHop   = 110
	fitFrame = 256
	fitBands = 24
	genes    = 9
	crowd    = 48
)

// ears compares sounds by their loudness in frequency bands over time.
type ears struct {
	fft  *dsp.FFT
	win  []float64
	edge [fitBands + 1]int
	want [][fitBands]float64
	n    int
}

func newEars(target []float64) *ears {
	e := &ears{fft: dsp.NewFFT(fitFrame), win: make([]float64, fitFrame), n: len(target)}
	for i := range e.win {
		e.win[i] = .5 - .5*math.Cos(2*math.Pi*float64(i)/fitFrame)
	}
	for b := range e.edge { // 100 to 5400 Hz
		e.edge[b] = int(100 * math.Pow(54, float64(b)/fitBands) * fitFrame / fitRate)
		if b > 0 && e.edge[b] <= e.edge[b-1] {
			e.edge[b] = e.edge[b-1] + 1
		}
	}
	e.edge[fitBands] = min(e.edge[fitBands], fitFrame/2)
	e.want = e.hear(target)
	return e
}

func (e *ears) hear(x []float64) [][fitBands]float64 {
	out := make([][fitBands]float64, max(len(x)/fitHop, 1))
	var part [2][fitFrame]float64
	top := 0.
	for t := 0; t < len(out); t += 2 { // two frames in one transform, as its real and imaginary part
		for j := range part {
			at := (t+j)*fitHop - fitFrame/2
			for i := range part[j] {
				part[j][i] = 0
				if k := at + i; k >= 0 && k < len(x) {
					part[j][i] = x[k] * e.win[i]
				}
			}
		}
		re, im := &part[0], &part[1]
		e.fft.Transform(re[:], im[:])
		for j := range min(2, len(out)-t) {
			o, sum, sign := &out[t+j], 0., float64(1-2*j)
			for b := range fitBands {
				for k := e.edge[b]; k < e.edge[b+1]; k++ { // bin k of frame j
					m := fitFrame - k
					u, v := re[k]+sign*re[m], im[k]-sign*im[m]
					o[b] += (u*u + v*v) / 4
				}
				sum += o[b]
			}
			top = max(top, sum)
		}
	}
	for t := range out {
		for b, v := range out[t] {
			out[t][b] = 10 * math.Log10(v/(top+1e-12)+1e-5)
		}
	}
	return out
}

// distance is the average difference in dB where at least one of the two can be heard.
func (e *ears) distance(x []float64) float64 {
	got := e.hear(x)
	sum, n := 0., 0
	for t := range got {
		for b, v := range got[t] {
			w := e.want[t][b]
			if v > -45 || w > -45 {
				sum += math.Abs(v - w)
				n++
			}
		}
	}
	return sum / float64(max(n, 1))
}

var fitWaves = [4]byte{sid.Triangle, sid.Saw, sid.Pulse, sid.Noise}

// effect builds the effect that a list of numbers from 0 to 1 stands for.
func effect(g []float64, frames int) Effect {
	q := func(v float64, n int) int { return min(int(v*float64(n)), n-1) }
	var e Effect
	for ; len(g) >= genes; g = g[genes:] {
		s := Segment{Wave: fitWaves[q(g[0], 4)], AD: byte(q(g[1], 16)<<4 | q(g[2], 16)), SR: byte(q(g[3], 16)<<4 | q(g[4], 16))}
		f := 0x100 * math.Pow(255, g[5])
		s.Freq = uint16(f)
		m := 2*g[6] - 1 // small changes are more likely than large ones
		s.Sweep = int(m * m * m * f * .4)
		s.On = 1 + q(g[7]*g[7], min(frames, 255))
		if s.Wave == sid.Pulse {
			s.Pulse = byte(8 + q(g[8], 121))
		}
		e.Segments = append(e.Segments, s)
	}
	// the last envelope may ring until the end of the recording
	used := 0
	for _, s := range e.Segments {
		used += s.On
	}
	l := &e.Segments[len(e.Segments)-1]
	if l.SR&15 > 0 {
		l.Off = min(max(frames-used, 0), int(sid.DecaySeconds(int(l.SR&15))*60)+1, 255)
	}
	return e
}

// Fit searches for the effect that sounds most like a recording, by differential evolution: many
// random effects that improve by mixing. progress, if not nil, is called with 0 to 1 and the best
// effect so far; when it returns false, the search ends early with that effect.
func Fit(s pcm.Sound, o FitOptions, progress func(done float64, best Effect) bool) (Effect, FitReport, error) {
	if o.Segments == 0 {
		o.Segments = 2
	}
	if o.Segments < 1 || o.Segments > 4 {
		return Effect{}, FitReport{}, errors.New("sfx: an effect is fitted with 1 to 4 segments")
	}
	if o.Rounds <= 0 {
		o.Rounds = 150
	}
	if o.Seconds <= 0 {
		o.Seconds = 1.5
	}
	if progress == nil {
		progress = func(float64, Effect) bool { return true }
	}
	x := s.Trim(.03).Resample(fitRate).Samples
	x = x[:min(len(x), int(o.Seconds*fitRate))]
	if len(x) < fitFrame || dsp.RMS(x) == 0 {
		return Effect{}, FitReport{}, errors.New("sfx: the recording is silent or too short")
	}
	dsp.HighPass(60, fitRate).Apply(x)
	e := newEars(x)
	sys := sid.PAL
	lead := int(fitRate / sys.FrameRate()) // the silent frame before the effect
	frames := int(math.Ceil(float64(len(x)) / fitRate * sys.FrameRate()))
	cost := func(g []float64) float64 {
		z := effect(g, frames).samples(sys, fitRate, len(x)+lead)[lead:]
		mean := 0.
		for _, v := range z {
			mean += v / float64(len(z))
		}
		for i := range z {
			z[i] -= mean
		}
		d := e.distance(z)
		if math.IsNaN(d) {
			return 1e9
		}
		return d
	}

	hint := slide(x)
	rnd := rand.New(rand.NewPCG(o.Seed, 7))
	var best []float64
	bestCost := math.Inf(1)
	stopped := false
	for segs := 1; segs <= o.Segments && !stopped; segs++ {
		dim := segs * genes
		pop := make([][]float64, crowd)
		val := make([]float64, crowd)
		for i := range pop {
			pop[i] = make([]float64, dim)
			for k := range pop[i] {
				pop[i][k] = rnd.Float64()
			}
			if hint != nil && (best == nil && i%2 == 0 || i%6 == 0) {
				at := rnd.IntN(segs) * genes
				pop[i][at] *= .75 // not noise
				pop[i][at+5] = hint[0] + .004*rnd.NormFloat64()
				pop[i][at+6] = hint[1] + .02*rnd.NormFloat64()
				if rnd.IntN(4) == 0 { // an octave off is a common mistake
					pop[i][at+5] += math.Log(2) / math.Log(255) * float64(1-2*rnd.IntN(2))
				}
				for k := at + 5; k < at+7; k++ {
					pop[i][k] = min(max(pop[i][k], 0), .9999)
				}
			}
			if best != nil && i%3 != 0 { // start near the best shorter effect, with a segment added
				cut := rnd.IntN(segs)
				copy(pop[i], best[:min(cut*genes, len(best))])
				if cut < segs-1 {
					copy(pop[i][(cut+1)*genes:], best[cut*genes:])
				}
				if cut > 0 && rnd.IntN(2) == 0 {
					pop[i][cut*genes-2] *= rnd.Float64() // the segment before gets shorter
				}
			}
		}
		each := func(f func(i int)) {
			dsp.Parallel(crowd, 1, func(a, b int) {
				for i := a; i < b; i++ {
					f(i)
				}
			})
		}
		each(func(i int) { val[i] = cost(pop[i]) })
		try := make([][]float64, crowd)
		got := make([]float64, crowd)
		for r := range o.Rounds {
			top := 0
			for i, v := range val {
				if v < val[top] {
					top = i
				}
			}
			done := (float64(segs-1) + float64(r)/float64(o.Rounds)) / float64(o.Segments)
			show := best
			if val[top] < bestCost {
				show = pop[top]
			}
			if !progress(done, effect(show, frames)) {
				stopped = true
				break
			}
			for i := range try {
				a, b := pop[rnd.IntN(crowd)], pop[rnd.IntN(crowd)]
				f, pull := .4+.5*rnd.Float64(), float64(rnd.IntN(2))
				t := append(try[i][:0], pop[i]...)
				sure := rnd.IntN(dim)
				for k := range t {
					if rnd.Float64() >= .7 && k != sure {
						continue
					}
					t[k] += f*pull*(pop[top][k]-t[k]) + f*(a[k]-b[k])
					if rnd.Float64() < .05 {
						t[k] = rnd.Float64()
					}
					if t[k] = math.Abs(t[k]); t[k] >= 1 {
						t[k] = 2 - t[k]
					}
					if t[k] < 0 || t[k] >= 1 {
						t[k] = rnd.Float64()
					}
				}
				try[i] = t
			}
			each(func(i int) { got[i] = cost(try[i]) })
			for i := range pop {
				if got[i] <= val[i] {
					val[i] = got[i]
					pop[i], try[i] = try[i], pop[i]
				}
			}
		}
		top := 0
		for i, v := range val {
			if v < val[top] {
				top = i
			}
		}
		if val[top] < bestCost*.97 { // another segment has to be worth its bytes
			best, bestCost = append([]float64(nil), pop[top]...), val[top]
		}
	}
	r := tidy(best, frames)
	progress(1, r)
	r.Priority = 50
	return r, FitReport{Distance: bestCost, Bytes: 2 + segmentSize*len(r.Segments)}, nil
}

// slide measures a pitch that moves evenly, and gives the genes for its start and its change per
// frame, or nil if there is no clear one.
func slide(x []float64) []float64 {
	const hop, win = 110, 330
	loud := dsp.Percentile(x, .9)
	var ts, ps []float64
	n := 0
	for a := 0; a+win <= len(x); a += hop {
		w := x[a : a+win]
		if dsp.RMS(w) < .15*loud {
			continue
		}
		n++
		if hz, ap := dsp.Pitch(w, fitRate, 90, 3000); ap < .2 && hz > 0 {
			ts = append(ts, float64(a+win/2)/fitRate*sid.PAL.FrameRate())
			ps = append(ps, hz)
		}
	}
	if len(ts) < 4 || len(ts)*2 < n {
		return nil
	}
	// a line through the points that ignores strays: the median of all slopes, then of all starts
	var slopes, starts []float64
	for i := range ts {
		for j := i + 1; j < len(ts); j++ {
			slopes = append(slopes, (ps[j]-ps[i])/(ts[j]-ts[i]))
		}
	}
	slices.Sort(slopes)
	m := slopes[len(slopes)/2]
	for i := range ts {
		starts = append(starts, ps[i]-m*ts[i])
	}
	slices.Sort(starts)
	f := float64(sid.FreqReg(max(starts[len(starts)/2], 20), sid.PAL))
	d := m / sid.RegHz(1, sid.PAL)
	return []float64{math.Log(max(f/0x100, 1)) / math.Log(255), (math.Cbrt(max(min(d/(f*.4), 1), -1)) + 1) / 2}
}

// tidy shortens the silent end.
func tidy(g []float64, frames int) Effect {
	e := effect(g, frames)
	n := int(float64(e.Frames()+2) / sid.PAL.FrameRate() * fitRate)
	x := e.samples(sid.PAL, fitRate, n)
	top, last := 0., 0
	for _, v := range x {
		top = max(top, math.Abs(v))
	}
	for i, v := range x {
		if math.Abs(v) > top*.004 {
			last = i
		}
	}
	extra := e.Frames() - int(float64(last)/fitRate*sid.PAL.FrameRate()) - 1
	l := &e.Segments[len(e.Segments)-1]
	if extra > 0 {
		cut := min(extra, l.Off)
		l.Off -= cut
		l.On = max(l.On-(extra-cut), 1)
	}
	return e
}
