package tune

import (
	"math/rand/v2"
	"testing"

	"github.com/hjkoskel/c64soundtools/sid"
)

func bank(voices ...[]Event) *Bank {
	b := &Bank{Instruments: []Instrument{{Wave: sid.Pulse, AD: 9, SR: 0xA0, Pulse: 0x80}, {Wave: sid.Saw, SR: 0xF0}}, Arps: []Arp{{0, 4, 7}},
		Drums: []Drum{{Name: "kick", SR: 0xF0, Frames: []DrumFrame{{Wave: sid.Noise, Freq: 0x30}, {Wave: sid.Triangle, Freq: 8}}}}}
	t := Tune{Name: "t", Hz: 25, Loop: -1}
	copy(t.Voices[:], voices)
	b.Tunes = []Tune{t}
	return b
}

func scale(from, n, ticks int) (v []Event) {
	for i := range n {
		v = append(v, Event{Kind: Note, Ticks: ticks, Note: from + []int{0, 2, 4, 5, 7, 9, 11, 12}[i%8]})
	}
	return v
}

// Encode checks its own result by reading it back, so it only has to be fed many kinds of tunes.
func TestEncodeAnything(t *testing.T) {
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 5))
		var vs [][]Event
		for range 1 + r.IntN(3) {
			var v []Event
			for range 1 + r.IntN(60) {
				e := Event{Kind: Kind(r.IntN(3)), Ticks: 1 + r.IntN(150), Note: r.IntN(80), Ins: r.IntN(2), Arp: r.IntN(8) / 7, Tie: r.IntN(4) == 0, Drum: r.IntN(6) / 5}
				if r.IntN(10) == 0 {
					e.Hz = 10 + 40*r.Float64()
				}
				v = append(v, e)
			}
			if r.IntN(2) == 0 {
				v = append(v, v...)
			}
			vs = append(vs, v)
		}
		b := bank(vs...)
		if r.IntN(2) == 0 {
			b.Tunes[0].Loop = r.IntN(b.Tunes[0].Ticks())
		}
		if _, _, err := b.Encode(); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
	}
}

func TestRepeatsAreStoredOnce(t *testing.T) {
	once, _, err := bank(scale(20, 32, 4)).Encode()
	if err != nil {
		t.Fatal(err)
	}
	var v []Event
	for _, up := range []int{0, 5, 7, 0, 12} { // the same again at other pitches
		v = append(v, scale(20+up, 32, 4)...)
	}
	many, st, err := bank(v).Encode()
	if err != nil {
		t.Fatal(err)
	}
	if len(many) > len(once)+30 { // five calls of 4 bytes, and a little
		t.Errorf("five times takes %d bytes, once %d (%+v)", len(many), len(once), st)
	}
}

func TestMistakesAreFound(t *testing.T) {
	for name, change := range map[string]func(*Bank){
		"note too high":       func(b *Bank) { b.Tunes[0].Voices[0][0].Note = 95 },
		"no such instrument":  func(b *Bank) { b.Tunes[0].Voices[0][0].Ins = 2 },
		"arpeggio out of use": func(b *Bank) { b.Tunes[0].Voices[0][0].Arp = 2 },
		"no length":           func(b *Bank) { b.Tunes[0].Voices[0][0].Ticks = 0 },
		"too fast":            func(b *Bank) { b.Tunes[0].Hz = 100 },
		"loop after the end":  func(b *Bank) { b.Tunes[0].Loop = 1000 },
		"empty":               func(b *Bank) { b.Tunes[0].Voices[0] = nil },
	} {
		b := bank(scale(20, 8, 4))
		change(b)
		if _, _, err := b.Encode(); err == nil {
			t.Error(name, "was accepted")
		}
	}
}

func TestDecodeSurvivesDamage(t *testing.T) {
	data, _, err := bank(scale(20, 40, 4), append(scale(30, 40, 4), scale(35, 40, 4)...)).Encode()
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(1, 1))
	for range 3000 {
		d := append([]byte(nil), data[:1+r.IntN(len(data))]...)
		for range 3 {
			d[r.IntN(len(d))] = byte(r.IntN(256))
		}
		Decode(d) // must not panic or run forever
	}
}

func TestSeconds(t *testing.T) {
	v := scale(20, 10, 10)
	v[5].Hz = 50
	if s := (&Tune{Hz: 25, Voices: [3][]Event{v}}).Seconds(); s != 3 {
		t.Errorf("%.2f seconds, want 3", s)
	}
}
