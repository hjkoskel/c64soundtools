package sfx_test

import (
	"math"
	"testing"

	"github.com/hjkoskel/c64soundtools/dsp"
	"github.com/hjkoskel/c64soundtools/emu"
	"github.com/hjkoskel/c64soundtools/player"
	"github.com/hjkoskel/c64soundtools/sfx"
	"github.com/hjkoskel/c64soundtools/sid"
)

// TestPlayerMatchesRender runs the real 6502 player and compares its register writes, frame by
// frame, with what Render assumes, and the sound of both.
func TestPlayerMatchesRender(t *testing.T) {
	data, err := sfx.Encode(sfx.Presets)
	if err != nil {
		t.Fatal(err)
	}
	f, err := player.Effects(data, len(sfx.Presets), player.Info{})
	if err != nil {
		t.Fatal(err)
	}
	back, err := sfx.Decode(data, len(sfx.Presets))
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range sfx.Presets {
		t.Run(e.Name, func(t *testing.T) {
			p, err := emu.NewPlayer(f, i, sid.MOS8580, sid.PAL, 0)
			if err != nil {
				t.Fatal(err)
			}
			for si, s := range back[i].Segments {
				freq := s.Freq
				for d := range s.On + s.Off {
					if err := p.Frame(); err != nil {
						t.Fatal(err)
					}
					if d > 0 && d < s.On {
						freq += uint16(s.Sweep)
					}
					r := p.SID.Reg[14:21]
					ctrl := s.Wave | sid.Gate
					if d >= s.On {
						ctrl = s.Wave
					}
					if got := uint16(r[0]) | uint16(r[1])<<8; got != freq || r[4] != ctrl || r[5] != s.AD || r[6] != s.SR {
						t.Fatalf("segment %d frame %d: registers % x, want frequency %04x, control %02x", si, d, r, freq, ctrl)
					}
					if s.Wave == sid.Pulse && (r[3]<<4|r[2]>>4) != s.Pulse {
						t.Fatalf("pulse width % x, want %02x", r[2:4], s.Pulse)
					}
				}
			}
			p.Frame()
			if p.SID.Reg[14+4] != 0 {
				t.Error("the effect does not end")
			}
			a := e.Render(sid.PAL, 11025)
			b, err := emu.Render(f, i, sid.MOS8580, sid.PAL, 11025, e.Seconds()+.05)
			if err != nil {
				t.Fatal(err)
			}
			A, _ := dsp.Spectrum(a.Samples, 32768)
			B, _ := dsp.Spectrum(b.Samples, 32768)
			var ab, aa, bb float64
			for k := 300; k < 12000; k += 30 { // energy in bands of 10 Hz
				x, y := 0., 0.
				for j := range 30 {
					x, y = x+A[k+j]*A[k+j], y+B[k+j]*B[k+j]
				}
				x, y = math.Sqrt(x), math.Sqrt(y)
				ab, aa, bb = ab+x*y, aa+x*x, bb+y*y
			}
			if c := ab / math.Sqrt(aa*bb); c < .9 {
				t.Errorf("the preview and the player sound different: %.2f", c)
			}
		})
	}
}

// TestFitFindsAnEffect lets Fit find effects again from their sound.
func TestFitFindsAnEffect(t *testing.T) {
	for _, name := range []string{"shot", "laser"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, _ := sfx.Preset(name)
			calls := 0
			got, rep, err := sfx.Fit(e.Render(sid.PAL, 22050), sfx.FitOptions{Segments: 1, Rounds: 80}, func(d float64, b sfx.Effect) bool {
				calls++
				return len(b.Segments) > 0
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%.1f dB, %+v", rep.Distance, got.Segments[0])
			if rep.Distance > 5 || calls < 10 {
				t.Errorf("distance %.1f dB after %d calls", rep.Distance, calls)
			}
			if w := got.Segments[0].Wave; name == "shot" && w != sid.Noise {
				t.Errorf("waveform %02x for noise", w)
			}
			if d := got.Seconds() / e.Seconds(); d < .6 || d > 1.5 {
				t.Errorf("%.2f times as long", d)
			}
		})
	}
}
