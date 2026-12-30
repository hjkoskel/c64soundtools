package midi

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/hjkoskel/c64soundtools/score"
)

func example() *score.Score {
	s := &score.Score{Title: "example", Beat: 96, Loop: -1, Tempo: []score.Tempo{{Tick: 0, Hz: 192}, {Tick: 960, Hz: 160}},
		Tracks:      []score.Track{{Name: "melody"}, {Name: "bass"}, {Name: "drums"}},
		Instruments: []score.Instrument{{Name: "melody", Program: 56}, {Name: "bass", Program: 33}, {Name: "drums", Program: -1}}}
	for i := range 20 {
		s.Notes = append(s.Notes, score.Note{Track: 0, Ins: 0, Start: i * 96, End: i*96 + 90, Pitch: float64(60 + i%12), Vel: .8},
			score.Note{Track: 1, Ins: 1, Start: i * 96, End: i*96 + 48, Pitch: float64(36 + i%5), Vel: .6},
			score.Note{Track: 2, Ins: 2, Start: i * 96, End: i*96 + 10, Vel: 1, Drum: []score.DrumKind{score.Kick, score.Snare, score.Hat}[i%3]})
	}
	s.End = 20*96 - 6
	s.Sort()
	return s
}

func TestWriteThenRead(t *testing.T) {
	a := example()
	d, err := Write(a)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Read(d)
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != a.Title || b.Beat != a.Beat || len(b.Tracks) != 3 || len(b.Notes) != len(a.Notes) || b.End != a.End {
		t.Fatalf("got %q, beat %d, %d tracks, %d notes, end %d", b.Title, b.Beat, len(b.Tracks), len(b.Notes), b.End)
	}
	for i, n := range a.Notes {
		m := b.Notes[i]
		if n.Drum != 0 {
			n.Pitch = m.Pitch
		}
		if m.Track != n.Track || m.Start != n.Start || m.End != n.End || m.Pitch != n.Pitch || m.Drum != n.Drum || math.Abs(m.Vel-n.Vel) > .01 {
			t.Fatalf("note %d is %+v, want %+v", i, m, n)
		}
	}
	for i, x := range a.Tempo {
		if y := b.Tempo[i]; y.Tick != x.Tick || math.Abs(y.Hz/x.Hz-1) > 1e-4 {
			t.Errorf("tempo %+v, want %+v", y, x)
		}
	}
	if p := b.Instruments[0].Program; p != 56 {
		t.Errorf("program %d", p)
	}
}

func TestReadSurvivesDamage(t *testing.T) {
	d, _ := Write(example())
	r := rand.New(rand.NewPCG(1, 1))
	for range 2000 {
		x := append([]byte(nil), d[:1+r.IntN(len(d))]...)
		for range 4 {
			x[r.IntN(len(x))] = byte(r.IntN(256))
		}
		Read(x) // must not panic
	}
}
