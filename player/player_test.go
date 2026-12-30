package player_test

import (
	"bytes"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/hjkoskel/c64soundtools/emu"
	"github.com/hjkoskel/c64soundtools/player"
	"github.com/hjkoskel/c64soundtools/sid"
	"github.com/hjkoskel/c64soundtools/tune"
)

// randomBank makes tunes that use every feature of the format, with repeats to pack.
func randomBank(r *rand.Rand) *tune.Bank {
	b := &tune.Bank{
		Instruments: []tune.Instrument{
			{Wave: sid.Pulse, AD: 0x09, SR: 0xA0, Pulse: 0x80, Sweep: 0x20},
			{Wave: sid.Saw, AD: 0x00, SR: 0xF0},
			{Wave: sid.Triangle, AD: 0x0A, SR: 0x80, Attack: sid.Noise, Pitch: 0x40},
		},
		Arps:  []tune.Arp{{0, 4, 7}, {0, 3, 7, 12}, {0, 5}},
		Drums: []tune.Drum{{Name: "kick", AD: 0, SR: 0xF0, Frames: []tune.DrumFrame{{Wave: sid.Noise, Freq: 0x30}, {Wave: sid.Triangle, Freq: 0x10}, {Wave: sid.Triangle, Freq: 8}}}},
	}
	for t := range 2 {
		u := tune.Tune{Name: "t", Hz: []float64{50.1, 31}[r.IntN(2)], Loop: -1}
		for v := range 3 {
			var phrase []tune.Event
			for range 6 {
				e := tune.Event{Kind: tune.Note, Ticks: 4 + r.IntN(9), Note: 20 + r.IntN(30), Ins: r.IntN(3)}
				switch r.IntN(6) {
				case 0:
					e = tune.Event{Kind: tune.Rest, Ticks: 4 + r.IntN(80)}
				case 1:
					e.Arp = 1 + r.IntN(3)
				case 2:
					e.Tie = len(phrase) > 0
				case 3:
					e.Drum = 1
				}
				phrase = append(phrase, e)
			}
			for range 5 {
				move := r.IntN(3) * 5
				for _, e := range phrase {
					if e.Kind == tune.Note {
						e.Note += move
					}
					u.Voices[v] = append(u.Voices[v], e)
				}
				u.Voices[v] = append(u.Voices[v], tune.Event{Kind: tune.Note, Ticks: 5, Note: r.IntN(80), Ins: 1})
			}
		}
		if t == 1 {
			u.Loop = r.IntN(40)
		}
		b.Tunes = append(b.Tunes, u)
	}
	return b
}

// TestPlayerPlaysTheTune runs the real 6502 player and compares the SID registers with the tune.
func TestPlayerPlaysTheTune(t *testing.T) {
	for seed := range uint64(200) {
		t.Run("", func(t *testing.T) { t.Parallel(); playTune(t, seed) })
	}
}

func playTune(t *testing.T, seed uint64) {
	worst := 0
	{
		sys := sid.System(seed & 1)
		b := randomBank(rand.New(rand.NewPCG(seed, 1)))
		data, st, err := b.Encode()
		if err != nil {
			t.Fatal(seed, err)
		}
		if st.PartCount == 0 {
			t.Errorf("seed %d: no repeats found", seed)
		}
		f, err := player.Music(data, player.Info{Title: "test"})
		if err != nil {
			t.Fatal(err)
		}
		for ti := range b.Tunes {
			u := &b.Tunes[ti]
			p, err := emu.NewPlayer(f, ti, sid.Chip(seed>>1&1), sys, 0)
			if err != nil {
				t.Fatal(err)
			}
			// the frame of every tick, as the player counts it
			step := int(u.Hz/sys.FrameRate()*65536 + .5)
			step = min(step, 65535)
			total := u.Ticks()
			play := total
			if u.Loop >= 0 {
				play += total - u.Loop
			}
			frames := []int{}
			for c, fr := 65535, 0; len(frames) < play; fr++ {
				c += step
				if c >= 65536 {
					c -= 65536
					frames = append(frames, fr)
				}
			}
			type want struct {
				v    int
				e    tune.Event
				last bool
			}
			wants := map[int][]want{}
			for v := range 3 {
				at, ev := 0, tune.Normalize(u.Voices[v])
				if u.Loop >= 0 { // the first note after the loop point is always started anew
					for k, tk := 0, 0; k < len(ev); k++ {
						if tk >= u.Loop && ev[k].Kind != tune.Keep {
							ev[k].Tie = false
							break
						}
						tk += ev[k].Ticks
					}
				}
				add := func(ev []tune.Event) {
					for _, e := range ev {
						if at < play {
							fr := frames[at] + player.HardFrames
							wants[fr] = append(wants[fr], want{v: v, e: e})
						}
						at += e.Ticks
					}
				}
				add(ev)
				if u.Loop >= 0 {
					at = total
					_, body := tune.Split(ev, u.Loop)
					add(body)
				}
			}
			notes := 0
			for fr := range frames[len(frames)-1] {
				if err := p.Frame(); err != nil {
					t.Fatal(err)
				}
				for _, w := range wants[fr] {
					reg := p.SID.Reg[w.v*7:]
					freq := uint16(reg[0]) | uint16(reg[1])<<8
					switch {
					case w.e.Drum > 0:
						if d := b.Drums[0].Frames[0]; reg[1] != d.Freq || reg[4] != d.Wave|1 {
							t.Fatalf("seed %d tune %d frame %d voice %d: drum expected, registers % x", seed, ti, fr, w.v, reg[:7])
						}
					case w.e.Kind == tune.Rest:
						if reg[4]&1 != 0 {
							t.Fatalf("seed %d tune %d frame %d voice %d: rest expected, registers % x", seed, ti, fr, w.v, reg[:7])
						}
					case w.e.Kind == tune.Note:
						i := b.Instruments[w.e.Ins]
						n := sid.NoteReg(w.e.Note, sys)
						if i.Attack != 0 && !w.e.Tie {
							n = uint16(i.Pitch) << 8
							freq &= 0xFF00
						}
						if d := int(freq) - int(n); d > 40 || d < -40 || reg[4]&1 == 0 {
							t.Fatalf("seed %d tune %d frame %d voice %d: %+v (register %04x) expected, registers % x", seed, ti, fr, w.v, w.e, n, reg[:7])
						}
						if !w.e.Tie && (reg[5] != i.AD || reg[6] != i.SR) {
							t.Fatalf("seed %d: envelope % x, want %02x %02x", seed, reg[5:7], i.AD, i.SR)
						}
						notes++
					}
				}
			}
			if notes < 20 {
				t.Errorf("only %d notes checked", notes)
			}
			if want := map[bool]string{true: "loops", false: "ends"}[u.Loop >= 0]; want == "ends" {
				for range 200 {
					p.Frame()
				}
				if p.SID.Reg[4]&1|p.SID.Reg[11]&1|p.SID.Reg[18]&1 != 0 {
					t.Errorf("seed %d: still sounding after the end", seed)
				}
			}
			worst = max(worst, p.WorstCycles)
		}
	}
	t.Logf("longest frame: %d cycles (%.0f raster lines)", worst, float64(worst)/63)
}

// TestImagesMatchSource assembles the players again when cc65 is there.
func TestImagesMatchSource(t *testing.T) {
	if _, err := exec.LookPath("ca65"); err != nil {
		t.Skip("cc65 is not installed")
	}
	tmp := t.TempDir()
	for _, d := range []string{"src", "bin"} {
		if err := os.CopyFS(filepath.Join(tmp, d), os.DirFS(d)); err != nil {
			t.Fatal(err)
		}
	}
	sh, _ := os.ReadFile("build.sh")
	os.WriteFile(filepath.Join(tmp, "build.sh"), sh, 0o755)
	if out, err := exec.Command(filepath.Join(tmp, "build.sh")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, n := range []string{"music.bin", "sfx.bin", "digi.bin"} {
		a, _ := os.ReadFile(filepath.Join("bin", n))
		b, _ := os.ReadFile(filepath.Join(tmp, "bin", n))
		if !bytes.Equal(a, b) {
			t.Errorf("bin/%s is older than the source: run player/build.sh", n)
		}
	}
}
