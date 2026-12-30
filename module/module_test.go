package module

import (
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/hjkoskel/c64soundtools/score"
)

type modCell struct{ period, sample, effect, par int }

// makeMOD builds a four-channel module with one looping sample, a sine at the written pitch.
func makeMOD(patterns [][64][4]modCell, orders []int) []byte {
	d := make([]byte, 1084)
	copy(d, "test song")
	h := d[20:50]
	copy(h, "sine")
	h[22], h[23] = 0, 128 // 256 bytes
	h[25] = 64
	h[28], h[29] = 0, 128
	d[950] = byte(len(orders))
	for i, o := range orders {
		d[952+i] = byte(o)
	}
	copy(d[1080:], "M.K.")
	for _, p := range patterns {
		for _, row := range p {
			for _, c := range row {
				d = append(d, byte(c.sample&0xF0|c.period>>8), byte(c.period), byte(c.sample&15<<4|c.effect), byte(c.par))
			}
		}
	}
	for i := range 256 { // 8 periods: 259 Hz at 8287 samples per second is a middle C
		d = append(d, byte(int8(100*math.Sin(2*math.Pi*float64(i)*8/256))))
	}
	return append(d, 1, 2, 3, 4, 5, 6, 7, 8, 9) // stray bytes at the end, as many files have
}

func TestMOD(t *testing.T) {
	var p [64][4]modCell
	p[0][0] = modCell{428, 1, 0, 0}     // C, middle octave
	p[0][1] = modCell{214, 1, 15, 3}    // an octave higher; speed 3
	p[4][0] = modCell{381, 1, 12, 32}   // D at half volume
	p[8][0] = modCell{428, 0, 3, 32}    // slide back to C
	p[12][0] = modCell{0, 0, 12, 0}     // silence
	p[16][0] = modCell{428, 1, 0, 0x47} // chord
	p[20][0] = modCell{428, 1, 14, 0xC1}
	p[24][0] = modCell{428, 1, 14, 0xD2}
	p[31][3] = modCell{0, 0, 13, 0} // on to the next pattern
	var q [64][4]modCell
	q[0][0] = modCell{428, 1, 0, 0}
	q[3][0] = modCell{0, 0, 11, 1} // back to position 1
	s, err := Read(makeMOD([][64][4]modCell{p, q}, []int{0, 1}), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Title != "test song" || s.End != 32*3+4*3 || s.Loop != 32*3 {
		t.Errorf("%q, %d ticks, loop to %d", s.Title, s.End, s.Loop)
	}
	in := s.Instruments[1]
	if !in.Tuned || math.Abs(in.Tune) > .2 || in.Drum != score.NoDrum {
		t.Errorf("the sample is described as %+v", in)
	}
	var got []score.Note
	for _, n := range s.Notes {
		if n.Track == 0 {
			n.Pitch = math.Round(n.Pitch)
			got = append(got, n)
		}
	}
	want := []score.Note{
		{Start: 0, End: 12, Pitch: 60, Vel: 1}, {Start: 12, End: 25, Pitch: 62, Vel: .5},
		{Start: 25, End: 36, Pitch: 60, Vel: .5, Tie: true}, {Start: 48, End: 60, Pitch: 60, Vel: 1, Arp: [2]int8{4, 7}},
		{Start: 60, End: 61, Pitch: 60, Vel: 1}, {Start: 74, End: 96, Pitch: 60, Vel: 1}, {Start: 96, End: 108, Pitch: 60, Vel: 1}}
	if len(got) != len(want) {
		t.Fatalf("%d notes: %+v", len(got), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Pitch != w.Pitch || g.Vel != w.Vel || g.Tie != w.Tie || g.Arp != w.Arp || abs(g.Start-w.Start) > 1 || abs(g.End-w.End) > 1 {
			t.Errorf("note %d is %+v, want %+v", i, g, w)
		}
	}
}

func abs(x int) int { return max(x, -x) }

func TestReadSurvivesDamage(t *testing.T) {
	var p [64][4]modCell
	for i := range p {
		p[i][i%4] = modCell{428, 1, i % 16, i * 3}
	}
	d := makeMOD([][64][4]modCell{p}, []int{0, 0})
	r := rand.New(rand.NewPCG(1, 1))
	for range 150 {
		x := append([]byte(nil), d[:1084+r.IntN(len(d)-1083)]...)
		for range 30 {
			if i := r.IntN(len(x)); i < 1080 || i > 1083 {
				x[i] = byte(r.IntN(256))
			}
		}
		Read(x, Options{}) // must not panic or run forever
	}
}

// TestGameModules reads all modules of the ported games, if spikes/setup.sh has got them.
func TestGameModules(t *testing.T) {
	files, _ := filepath.Glob("../spikes/work/games/melee64/c64/*/*.mod")
	if len(files) == 0 {
		t.Skip("the games are not there; spikes/setup.sh gets them")
	}
	for _, f := range files {
		d, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if s, err := Read(d, Options{}); err != nil || len(s.Notes) < 5 || s.Seconds(s.End) < 1 {
			t.Errorf("%s: %v", f, err)
		}
	}
	t.Log(len(files), "modules")
}

func TestPositions(t *testing.T) {
	var p [64][4]modCell
	p[0][0] = modCell{428, 1, 0, 0}
	if n, err := Positions(makeMOD([][64][4]modCell{p, p}, []int{0, 1, 0})); err != nil || n != 3 {
		t.Errorf("%d positions, %v", n, err)
	}
	if _, err := Positions([]byte("no module")); err == nil {
		t.Error("something else has positions")
	}
}
