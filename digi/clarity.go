package digi

import (
	"math"

	"github.com/hjkoskel/c64soundtools/dsp"
	"github.com/hjkoskel/c64soundtools/pcm"
)

// Clarity compares a sound with its original and tells how well speech in it can be understood,
// from 0 to 1. It follows STOI (Taal, Hendriks, Heusdens and Jensen, 2011). The result is NaN when
// there is less than 0.4 seconds of sound.
func Clarity(original, got pcm.Sound) float64 {
	const (
		rate  = 10000
		frame = 256
		hop   = 128
		size  = 512
		bands = 15
		span  = 30
	)
	x, y := original.Resample(rate).Samples, got.Resample(rate).Samples
	n := min(len(x), len(y))
	x, y = x[:n], y[:n]
	win := make([]float64, frame)
	for i := range win {
		win[i] = .5 - .5*math.Cos(2*math.Pi*float64(i+1)/(frame+1))
	}
	// leave out frames in which the original is silent
	var keep []int
	var level []float64
	top := math.Inf(-1)
	for a := 0; a+frame < n; a += hop {
		e := 0.
		for i, w := range win {
			e += x[a+i] * w * x[a+i] * w
		}
		l := 10 * math.Log10(e+1e-20)
		level = append(level, l)
		top = max(top, l)
	}
	for i, l := range level {
		if l > top-40 {
			keep = append(keep, i*hop)
		}
	}
	if len(keep) < span+1 {
		return math.NaN()
	}
	join := func(s []float64) []float64 {
		o := make([]float64, (len(keep)-1)*hop+frame)
		for k, a := range keep {
			for i, w := range win {
				o[k*hop+i] += s[a+i] * w
			}
		}
		return o
	}
	x, y = join(x), join(y)
	var edge [bands + 1]int
	for b := range edge {
		f := 150 * math.Pow(2, float64(b)/3) / math.Pow(2, 1./6)
		edge[b] = int(math.Round(f * size / rate))
	}
	fft := dsp.NewFFT(size)
	third := func(s []float64) (out [][bands]float64) {
		re, im := make([]float64, size), make([]float64, size)
		for a := 0; a+frame < len(s); a += hop {
			clear(re)
			clear(im)
			for i, w := range win {
				re[i] = s[a+i] * w
			}
			fft.Transform(re, im)
			var o [bands]float64
			for b := range o {
				for k := edge[b]; k < edge[b+1]; k++ {
					o[b] += re[k]*re[k] + im[k]*im[k]
				}
				o[b] = math.Sqrt(o[b])
			}
			out = append(out, o)
		}
		return out
	}
	X, Y := third(x), third(y)
	clip := 1 + math.Pow(10, 15./20)
	sum, num := 0., 0
	for m := span; m <= len(X); m++ {
		for b := range bands {
			var ex, ey float64
			for t := m - span; t < m; t++ {
				ex += X[t][b] * X[t][b]
				ey += Y[t][b] * Y[t][b]
			}
			g := math.Sqrt(ex / (ey + 1e-20))
			var p, q [span]float64
			mp, mq := 0., 0.
			for i := range p {
				p[i] = X[m-span+i][b]
				q[i] = min(Y[m-span+i][b]*g, p[i]*clip)
				mp += p[i] / span
				mq += q[i] / span
			}
			var pq, pp, qq float64
			for i := range p {
				u, v := p[i]-mp, q[i]-mq
				pq, pp, qq = pq+u*v, pp+u*u, qq+v*v
			}
			sum += pq / (math.Sqrt(pp*qq) + 1e-20)
			num++
		}
	}
	return sum / float64(num)
}
