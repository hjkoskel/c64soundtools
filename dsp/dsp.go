// Package dsp has the signal processing the converters need, without outside libraries.
package dsp

import (
	"math"
	"math/bits"
	"runtime"
	"sync"
)

// FFT is a reusable transform of a power-of-two size. It is safe for use by several goroutines.
type FFT struct {
	n        int
	cos, sin []float64
}

// NewFFT prepares a transform of n points; n must be a power of two.
func NewFFT(n int) *FFT {
	if n < 2 || n&(n-1) != 0 {
		panic("dsp: FFT size must be a power of two")
	}
	f := &FFT{n: n, cos: make([]float64, n/2), sin: make([]float64, n/2)}
	for i := range f.cos {
		a := -2 * math.Pi * float64(i) / float64(n)
		f.cos[i], f.sin[i] = math.Cos(a), math.Sin(a)
	}
	return f
}

// Size is the number of points.
func (f *FFT) Size() int { return f.n }

// Transform replaces re and im with their transform.
func (f *FFT) Transform(re, im []float64) {
	n := f.n
	shift := 64 - uint(bits.TrailingZeros(uint(n)))
	for i := range n {
		if j := int(bits.Reverse64(uint64(i)) >> shift); i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for l := 2; l <= n; l <<= 1 {
		half, step := l/2, n/l
		for k := range half {
			c, s := f.cos[k*step], f.sin[k*step]
			for i := k; i < n; i += l {
				j := i + half
				x := re[j]*c - im[j]*s
				y := re[j]*s + im[j]*c
				re[j], im[j] = re[i]-x, im[i]-y
				re[i] += x
				im[i] += y
			}
		}
	}
}

// Hann is a Hann window of n points.
func Hann(n int) []float64 {
	w := make([]float64, n)
	for i := range w {
		w[i] = .5 - .5*math.Cos(2*math.Pi*float64(i)/float64(n))
	}
	return w
}

// NextPow2 is the smallest power of two that is at least n.
func NextPow2(n int) int {
	p := 1
	for p < n {
		p <<= 1
	}
	return p
}

// Spectrum is the magnitude spectrum of x under a Hann window, zero padded to at least pad points.
// Bin k is k*rate/size Hz; the second result is the size.
func Spectrum(x []float64, pad int) ([]float64, int) {
	n := NextPow2(max(len(x), pad, 2))
	re, im := make([]float64, n), make([]float64, n)
	for i, w := range Hann(len(x)) {
		re[i] = x[i] * w
	}
	NewFFT(n).Transform(re, im)
	m := make([]float64, n/2+1)
	for i := range m {
		m[i] = math.Hypot(re[i], im[i])
	}
	return m, n
}

// Resample changes the sample rate with a windowed-sinc filter. The pass band ends at cutoff times
// the lower of the two rates (0.45 is a good value).
func Resample(x []float64, from, to int, cutoff float64) []float64 {
	if from == to || len(x) == 0 {
		return append([]float64(nil), x...)
	}
	n := int(math.Round(float64(len(x)) * float64(to) / float64(from)))
	y := make([]float64, n)
	fc := cutoff * float64(min(from, to)) / float64(from) // in cycles per input sample
	const lobes = 24
	half := int(math.Ceil(lobes / (2 * fc)))
	// a table of the kernel, interpolated linearly
	const fine = 256
	tab := make([]float64, half*fine+2)
	for i := range tab {
		t := float64(i) / fine
		w := 0.
		if t < float64(half) {
			w = .42 + .5*math.Cos(math.Pi*t/float64(half)) + .08*math.Cos(2*math.Pi*t/float64(half))
		}
		s := 2 * fc
		if t > 0 {
			s = math.Sin(2*math.Pi*fc*t) / (math.Pi * t)
		}
		tab[i] = s * w
	}
	ratio := float64(from) / float64(to)
	Parallel(n, 2048, func(a, b int) {
		for i := a; i < b; i++ {
			c := float64(i) * ratio
			k0 := max(int(math.Ceil(c-float64(half))), 0)
			k1 := min(int(c+float64(half)), len(x)-1)
			sum := 0.
			for k := k0; k <= k1; k++ {
				p := math.Abs(c-float64(k)) * fine
				j := int(p)
				sum += x[k] * (tab[j] + (tab[j+1]-tab[j])*(p-float64(j)))
			}
			y[i] = sum
		}
	})
	return y
}

// Biquad is a second-order filter.
type Biquad struct{ b0, b1, b2, a1, a2 float64 }

func biquad(b0, b1, b2, a0, a1, a2 float64) Biquad {
	return Biquad{b0 / a0, b1 / a0, b2 / a0, a1 / a0, a2 / a0}
}

// HighPass removes what is below hz.
func HighPass(hz float64, rate int) Biquad {
	w := 2 * math.Pi * hz / float64(rate)
	c, al := math.Cos(w), math.Sin(w)/math.Sqrt2
	return biquad((1+c)/2, -(1 + c), (1+c)/2, 1+al, -2*c, 1-al)
}

// HighShelf raises what is above hz by db.
func HighShelf(hz, db float64, rate int) Biquad {
	hz = min(hz, .45*float64(rate))
	A := math.Pow(10, db/40)
	w := 2 * math.Pi * hz / float64(rate)
	c, al := math.Cos(w), math.Sin(w)/math.Sqrt2
	r := 2 * math.Sqrt(A) * al
	return biquad(A*((A+1)+(A-1)*c+r), -2*A*((A-1)+(A+1)*c), A*((A+1)+(A-1)*c-r),
		(A+1)-(A-1)*c+r, 2*((A-1)-(A+1)*c), (A+1)-(A-1)*c-r)
}

// Apply filters x in place.
func (q Biquad) Apply(x []float64) {
	var x1, x2, y1, y2 float64
	for i, v := range x {
		y := q.b0*v + q.b1*x1 + q.b2*x2 - q.a1*y1 - q.a2*y2
		x2, x1, y2, y1 = x1, v, y1, y
		x[i] = y
	}
}

// Compress evens out loudness in place: levels above threshold rise only 1/ratio as fast.
func Compress(x []float64, rate int, threshold, ratio, attack, release float64) {
	at := math.Exp(-1 / (attack * float64(rate)))
	rel := math.Exp(-1 / (release * float64(rate)))
	env := 0.
	for i, v := range x {
		a := v * v
		if a > env {
			env = at*env + (1-at)*a
		} else {
			env = rel*env + (1-rel)*a
		}
		if env > threshold*threshold {
			x[i] = v * math.Pow(env/(threshold*threshold), (1/ratio-1)/2)
		}
	}
}

// Percentile is the value below which the share p (0 to 1) of the absolute values lies.
func Percentile(x []float64, p float64) float64 {
	if len(x) == 0 {
		return 0
	}
	a := make([]float64, len(x))
	for i, v := range x {
		a[i] = math.Abs(v)
	}
	return selectK(a, min(int(p*float64(len(a))), len(a)-1))
}

func selectK(a []float64, k int) float64 {
	lo, hi := 0, len(a)-1
	for lo < hi {
		p := a[(lo+hi)/2]
		i, j := lo, hi
		for i <= j {
			for a[i] < p {
				i++
			}
			for a[j] > p {
				j--
			}
			if i <= j {
				a[i], a[j] = a[j], a[i]
				i++
				j--
			}
		}
		if k <= j {
			hi = j
		} else if k >= i {
			lo = i
		} else {
			return a[k]
		}
	}
	return a[k]
}

// RMS is the root mean square of x without its mean.
func RMS(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	m, s := 0., 0.
	for _, v := range x {
		m += v
	}
	m /= float64(len(x))
	for _, v := range x {
		s += (v - m) * (v - m)
	}
	return math.Sqrt(s / float64(len(x)))
}

// Pitch estimates the pitch of a steady tone in Hz with the YIN method. The second result is the
// aperiodicity: near 0 for a clear tone, near 1 for noise.
func Pitch(x []float64, rate int, lo, hi float64) (hz, aperiodicity float64) {
	tmax := int(float64(rate) / lo)
	w := len(x) - tmax - 1
	if w < tmax/2 || w < 16 {
		tmax = len(x) / 2
		w = len(x) - tmax - 1
	}
	tmin := max(int(float64(rate)/hi), 2)
	if w < 8 || tmin >= tmax-1 {
		return 0, 1
	}
	d := make([]float64, tmax+1)
	sum := 0.
	for t := 1; t <= tmax; t++ {
		s := 0.
		for i := range w {
			e := x[i] - x[i+t]
			s += e * e
		}
		sum += s
		d[t] = 1
		if sum > 0 {
			d[t] = s * float64(t) / sum
		}
	}
	best := -1
	for t := tmin; t < tmax; t++ {
		if d[t] < .15 {
			for t+1 < tmax && d[t+1] < d[t] {
				t++
			}
			best = t
			break
		}
	}
	if best < 0 {
		best = tmin
		for t := tmin; t < tmax; t++ {
			if d[t] < d[best] {
				best = t
			}
		}
	}
	p := float64(best)
	if best > 1 && best < tmax {
		a, b, c := d[best-1], d[best], d[best+1]
		if q := a - 2*b + c; q > 0 {
			p += (a - c) / (2 * q)
		}
	}
	return float64(rate) / p, d[best]
}

// Parallel calls f for slices of [0,n) on all processors. Pieces are at least grain long.
func Parallel(n, grain int, f func(a, b int)) {
	w := min(runtime.GOMAXPROCS(0), (n+grain-1)/max(grain, 1))
	if w <= 1 {
		if n > 0 {
			f(0, n)
		}
		return
	}
	var wg sync.WaitGroup
	for i := range w {
		wg.Go(func() { f(i*n/w, (i+1)*n/w) })
	}
	wg.Wait()
}
