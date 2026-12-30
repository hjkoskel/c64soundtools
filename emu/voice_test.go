package emu

import (
	"math"
	"math/rand/v2"
	"testing"
)

// stepByStep is RenderVoice without its shortcuts.
func stepByStep(set func(frame int, v *Voice), frameCycles int, clock float64, rate, samples int) []float64 {
	v := Voice{noise: 0x7FFFF8, hold: true}
	out := make([]float64, samples)
	const step = 8
	per := clock / float64(rate)
	at, frame, next := 0, 0, 0
	sum, n, i := 0., 0, 0
	last := 0
	for i < samples {
		if at >= next {
			set(frame, &v)
			frame++
			next += frameCycles
		}
		v.clock(step)
		at += step
		w := v.wave(nil)
		if w < 0 {
			w = last
		}
		last = w
		sum += (float64(w) - 2048) / 2048 * float64(v.env) / 255
		n++
		if float64(at) >= per*float64(i+1) {
			out[i] = sum / float64(n)
			sum, n = 0, 0
			i++
		}
	}
	return out
}

// TestRenderVoiceShortcuts compares both on random sounds.
func TestRenderVoiceShortcuts(t *testing.T) {
	for seed := range uint64(100) {
		run := func(f func(func(int, *Voice), int, float64, int, int) []float64) []float64 {
			r := rand.New(rand.NewPCG(seed, 2))
			return f(func(frame int, v *Voice) {
				if frame == 0 || r.IntN(4) == 0 {
					v.AD, v.SR, v.Freq, v.PW = byte(r.IntN(256)), byte(r.IntN(256)), uint16(r.IntN(65536)), uint16(r.IntN(4096))
					v.SetCtrl([]byte{0x10, 0x20, 0x40, 0x80, 0x00, 0x30, 0x50, 0x48}[r.IntN(8)] | byte(r.IntN(2)))
				}
			}, 19656, 985248, []int{11025, 33075, 44100}[seed%3], 9000)
		}
		a, b := run(RenderVoice), run(stepByStep)
		for i := range a {
			if math.Abs(a[i]-b[i]) > 1e-12 {
				t.Fatalf("seed %d: sample %d is %g, want %g", seed, i, a[i], b[i])
			}
		}
	}
}
