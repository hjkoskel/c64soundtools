package digi_test

import (
	"bytes"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/hjkoskel/c64soundtools/digi"
	"github.com/hjkoskel/c64soundtools/emu"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/player"
	"github.com/hjkoskel/c64soundtools/sid"
)

// talk is a sound with changing pitch and loudness.
func talk(seconds float64, seed uint64) pcm.Sound {
	r := rand.New(rand.NewPCG(seed, 9))
	s := pcm.Sound{Rate: 16000, Samples: make([]float64, int(seconds*16000))}
	ph := 0.
	for i := range s.Samples {
		t := float64(i) / 16000
		ph += (150 + 60*math.Sin(9*t)) / 16000
		v := 0.
		for h := 1.; h < 12; h++ {
			v += math.Sin(2*math.Pi*ph*h) / h * (1 + math.Sin(h+20*t))
		}
		s.Samples[i] = .3*v*(.6+.4*math.Sin(25*t)) + .02*r.NormFloat64()
	}
	return s
}

// TestPlayerPlaysTheLevels runs the real 6502 player and compares every write to the volume
// register with what Levels says, with the screen on and off.
func TestPlayerPlaysTheLevels(t *testing.T) {
	clips := []digi.Clip{{Name: "a", Sound: talk(.5, 1)}, {Name: "b", Sound: talk(.13, 2)}, {Name: "c", Sound: talk(.0321, 3)}}
	for _, o := range []digi.Options{{Codec: digi.PCM4, Rate: 8000}, {Codec: digi.Step2, Rate: 6000}, {Codec: digi.VQ, Rate: 6594, Length: 5}, {Codec: digi.VQ, Rate: 8000, Length: 3}, {Codec: digi.PCM4, Rate: 5000}} {
		b, rep, err := digi.Encode(clips, o, nil)
		if err != nil {
			t.Fatal(err)
		}
		if rep.SNR < 8 {
			t.Errorf("%v: %.1f dB is too noisy", o.Codec, rep.SNR)
		}
		f, err := player.Samples(b.Bytes(), len(clips), player.Info{})
		if err != nil {
			t.Fatal(err)
		}
		for run := range 4 * len(clips) {
			i, sys, screen := run/4, sid.System(run&1), run&2 != 0
			p, err := emu.NewPlayer(f, i, sid.MOS6581, sys, 0)
			if err != nil {
				t.Fatal(err)
			}
			p.Screen = screen
			var got []byte
			var at []int
			stack := p.CPU.S
			p.OnWrite = func(cycle, reg int, v byte) {
				if stack = min(stack, p.CPU.S); reg == 0x18 {
					got, at = append(got, v), append(at, cycle)
				}
			}
			for range 60 {
				if err := p.Frame(); err != nil {
					t.Fatal(err)
				}
			}
			if stack < 0xE0 {
				t.Errorf("%v clip %d: the stack goes down to %02x", b.Codec, i, stack)
			}
			want := b.Levels(i)
			if len(got) < len(want)-b.Length || len(got) < 10 {
				t.Fatalf("%v clip %d: %d samples played, want %d", b.Codec, i, len(got), len(want))
			}
			start := bytes.IndexByte(got, 8) + 2 // the starting level is set once, then played once
			if b.Codec == digi.Step2 {
				start += 4 // it prepares the first block meanwhile
			}
			got, at = got[start:], at[start:]
			n := min(len(got)-1, len(want)) // the last write sets the volume back
			if len(want)-n > 1 {
				t.Errorf("%v clip %d: %d of %d samples played", b.Codec, i, n, len(want))
			}
			for k := range n {
				if got[k]&15 != want[k] {
					t.Fatalf("%v clip %d: sample %d is %d, want %d", b.Codec, i, k, got[k], want[k])
				}
			}
			// an interrupt that takes too long delays the next one, but none may be lost
			period := math.Round(sys.Clock() / float64(b.Rate))
			early, late, sum := 0., 0., 0.
			for k := range n {
				d := float64(at[k]-at[0])/period - float64(k)
				early, late, sum = min(early, d), max(late, d), sum+d
			}
			mean, noise, level, power := sum/float64(n), 0., 0., 0.
			for k := range n {
				level += float64(want[k]) / float64(n)
			}
			for k := 1; k < n; k++ { // a late step is an error for as long as it is late
				d, step, v := float64(at[k]-at[0])/period-float64(k)-mean, float64(want[k])-float64(want[k-1]), float64(want[k])-level
				noise += math.Abs(d) * step * step
				power += v * v
			}
			snr := 10 * math.Log10(power/noise)
			if i == 0 {
				t.Logf("%v %d Hz %v screen %v: samples are up to %.2f periods late, which is %.0f dB below the sound (codec: %.0f dB)", b.Codec, b.Rate, sys, screen, late-early, snr, rep.SNR)
			}
			if late-early > 1 || snr < 12 {
				t.Errorf("%v %d Hz clip %d on %v, screen %v: samples are up to %.1f periods late", b.Codec, b.Rate, i, sys, screen, late-early)
			}
		}
	}
}

func TestBudgetIsKept(t *testing.T) {
	clips := []digi.Clip{{Name: "a", Sound: talk(2, 1)}, {Name: "b", Sound: talk(1, 2)}}
	for _, budget := range []int{4000, 6000, 12000} {
		_, rep, err := digi.Encode(clips, digi.Options{Codec: digi.Auto, Budget: budget}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Bytes > budget || rep.Bytes < budget*8/10 {
			t.Errorf("%d bytes for a budget of %d", rep.Bytes, budget)
		}
	}
	if _, _, err := digi.Encode(clips, digi.Options{Codec: digi.Auto, Budget: 500}, nil); err == nil {
		t.Error("500 bytes cannot be enough")
	}
}

func TestClarityFallsWithNoise(t *testing.T) {
	a := talk(2, 1)
	last := 1.01
	for _, noise := range []float64{0, .1, .5, 3} {
		b := a.Clone()
		r := rand.New(rand.NewPCG(1, 1))
		for i := range b.Samples {
			b.Samples[i] += noise * r.NormFloat64()
		}
		c := digi.Clarity(a, b)
		if !(c < last) {
			t.Errorf("clarity %.3f with noise %.1f, %.3f with less", c, noise, last)
		}
		last = c
	}
}
