package dsp

import (
	"math"
	"testing"
)

func sine(hz float64, rate, n int) []float64 {
	x := make([]float64, n)
	for i := range x {
		x[i] = math.Sin(2 * math.Pi * hz * float64(i) / float64(rate))
	}
	return x
}

func TestSpectrumFindsATone(t *testing.T) {
	m, n := Spectrum(sine(1000, 16000, 4096), 4096)
	top := 0
	for i := range m {
		if m[i] > m[top] {
			top = i
		}
	}
	if hz := float64(top) * 16000 / float64(n); math.Abs(hz-1000) > 4 {
		t.Errorf("peak at %.0f Hz", hz)
	}
}

func TestResample(t *testing.T) {
	for _, c := range []struct {
		hz       float64
		from, to int
		level    float64
	}{{440, 44100, 11025, 1}, {440, 8000, 44100, 1}, {4000, 44100, 22050, 1}, {7000, 44100, 11025, 0}, {5400, 44100, 8000, 0}} {
		y := Resample(sine(c.hz, c.from, c.from/2), c.from, c.to, .45)
		if d := len(y) - c.to/2; d < 0 || d > 1 {
			t.Errorf("%d samples, want %d", len(y), c.to/2)
		}
		if got := RMS(y[len(y)/4:3*len(y)/4]) * math.Sqrt2; math.Abs(got-c.level) > .02 {
			t.Errorf("%.0f Hz from %d to %d: level %.3f, want %.0f", c.hz, c.from, c.to, got, c.level)
		}
	}
}

func TestPitch(t *testing.T) {
	for _, hz := range []float64{65.4, 220, 441, 1500} {
		x := sine(hz, 22050, 2048)
		for i, v := range sine(2*hz, 22050, 2048) {
			x[i] += .8 * v
		}
		if got, ap := Pitch(x, 22050, 40, 3000); math.Abs(got/hz-1) > .01 || ap > .1 {
			t.Errorf("%.1f Hz is measured as %.1f (%.2f)", hz, got, ap)
		}
	}
}

func TestFilters(t *testing.T) {
	level := func(q Biquad, hz float64) float64 {
		x := sine(hz, 16000, 8000)
		q.Apply(x)
		return 20 * math.Log10(RMS(x[4000:])*math.Sqrt2)
	}
	for _, c := range []struct {
		q        Biquad
		hz, want float64
	}{{HighPass(120, 16000), 1000, 0}, {HighPass(120, 16000), 120, -3}, {HighPass(120, 16000), 30, -24}, {HighShelf(1500, 5, 16000), 100, 0}, {HighShelf(1500, 5, 16000), 6000, 5}} {
		if got := level(c.q, c.hz); math.Abs(got-c.want) > .5 {
			t.Errorf("%.0f Hz: %.1f dB, want %.0f", c.hz, got, c.want)
		}
	}
}

func TestParallelDoesEverythingOnce(t *testing.T) {
	n := make([]int, 1000)
	Parallel(len(n), 7, func(a, b int) {
		for i := a; i < b; i++ {
			n[i]++
		}
	})
	for i, v := range n {
		if v != 1 {
			t.Fatalf("%d was done %d times", i, v)
		}
	}
}
