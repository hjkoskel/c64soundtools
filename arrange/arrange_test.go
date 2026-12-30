package arrange

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hjkoskel/c64soundtools/module"
	"github.com/hjkoskel/c64soundtools/score"
	"github.com/hjkoskel/c64soundtools/tune"
)

// band is a small song: melody, bass, three-note chords and drums, 24 ticks per second.
func band() *score.Score {
	s := &score.Score{Title: "band", Beat: 12, Loop: -1, Tempo: []score.Tempo{{Tick: 0, Hz: 24}}}
	for _, n := range []string{"tune", "deep", "keys", "drums"} {
		s.Tracks = append(s.Tracks, score.Track{Name: n})
		s.Instruments = append(s.Instruments, score.Instrument{Name: n, Program: -1})
	}
	for bar := range 8 {
		at, root := bar*48, []float64{0, 5, 7, 0}[bar%4]
		for i, p := range []float64{12, 16, 19, 16} {
			s.Notes = append(s.Notes, score.Note{Track: 0, Ins: 0, Start: at + 12*i, End: at + 12*i + 12, Pitch: 64 + root + p, Vel: 1})
		}
		s.Notes = append(s.Notes, score.Note{Track: 1, Ins: 1, Start: at, End: at + 48, Pitch: 36 + root, Vel: 1})
		for _, p := range []float64{0, 4, 7} {
			s.Notes = append(s.Notes, score.Note{Track: 2, Ins: 2, Start: at, End: at + 48, Pitch: 60 + root + p, Vel: .6})
		}
		for i := range 4 {
			s.Notes = append(s.Notes, score.Note{Track: 3, Ins: 3, Start: at + 12*i, End: at + 12*i + 2, Vel: 1, Drum: []score.DrumKind{score.Kick, score.Snare}[i%2]})
		}
	}
	s.End = 8 * 48
	s.Sort()
	return s
}

func pitches(v []tune.Event) (p []int) {
	for _, e := range v {
		if e.Kind == tune.Note {
			p = append(p, e.Note)
		}
	}
	return p
}

func TestThreeVoices(t *testing.T) {
	var b tune.Bank
	u, rep, err := Into(&b, band(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Dropped != 0 || rep.Drums != 32 || rep.Notes != 32+8+24 {
		t.Errorf("%+v", rep)
	}
	mel, bass := pitches(u.Voices[0]), pitches(u.Voices[1])
	if len(mel) != 32 || len(bass) != 8 {
		t.Fatalf("%d melody and %d bass notes", len(mel), len(bass))
	}
	for i, p := range mel {
		if want := []int{0, 4, 7, 4}[i%4] + []int{0, 5, 7, 0}[i/4%4]; (p-mel[0]-want)%12 != 0 || (p-mel[0]) != want {
			t.Fatalf("melody note %d is %d, want %d", i, p-mel[0], want)
		}
	}
	for i, e := range slices.DeleteFunc(slices.Clone(u.Voices[2]), func(e tune.Event) bool { return e.Kind != tune.Note }) {
		if a := b.Arps[e.Arp-1]; !slices.Equal(a, tune.Arp{0, 4, 7}) {
			t.Errorf("chord %d is %v", i, a)
		}
	}
	if _, _, err := b.Encode(); err != nil {
		t.Error(err)
	}
}

// TestEveryStrategy encodes every way to reduce, with and without a voice left free.
func TestEveryStrategy(t *testing.T) {
	for _, r := range Strategies {
		for voices := 1; voices <= 3; voices++ {
			for _, loop := range []bool{false, true} {
				var b tune.Bank
				u, rep, err := Into(&b, band(), Options{Reduce: r, Voices: voices, Loop: loop})
				if err != nil {
					t.Fatal(r, voices, err)
				}
				if _, _, err := b.Encode(); err != nil {
					t.Error(r, voices, err)
				}
				for v := voices; v < 3; v++ {
					if len(u.Voices[v]) > 0 {
						t.Errorf("%s with %d voices uses voice %d", r, voices, v)
					}
				}
				if rep.Drums == 0 || len(u.Voices[0]) == 0 {
					t.Errorf("%s with %d voices: %+v", r, voices, rep)
				}
			}
		}
	}
}

func TestSettings(t *testing.T) {
	two := 2
	up := 12
	var b tune.Bank
	u, rep, err := Into(&b, band(), Options{KeepPitch: true,
		Tracks: map[string]Part{"deep": {Role: Lead, Sound: "organ", Transpose: &up}, "1": {Role: Off}, "drums": {Role: Off}, "3": {Role: Chords, Voice: &two}}})
	if err != nil {
		t.Fatal(err)
	}
	if p := pitches(u.Voices[0]); len(p) != 8 || p[0] != 36+12-12 || rep.Drums != 0 {
		t.Errorf("melody %v, %+v", p, rep)
	}
	if n := b.Instruments[u.Voices[0][0].Ins].Name; n != "organ" {
		t.Errorf("sound %q", n)
	}
	for name, o := range map[string]Options{
		"reduce": {Reduce: "x"}, "voices": {Voices: 4}, "role": {Tracks: map[string]Part{"1": {Role: "x"}}},
		"sound": {Tracks: map[string]Part{"1": {Sound: "x"}}}, "drum": {Tracks: map[string]Part{"1": {Drum: "x"}}},
	} {
		if _, _, err := Into(&tune.Bank{}, band(), o); err == nil {
			t.Errorf("a wrong %s was accepted", name)
		} else if !strings.HasPrefix(err.Error(), "arrange: ") {
			t.Error(err)
		}
	}
}

func TestFastTicksGetACoarserGrid(t *testing.T) {
	s := band()
	s.Tempo[0].Hz = 960
	for i := range s.Notes {
		s.Notes[i].Start *= 40
		s.Notes[i].End *= 40
	}
	s.End *= 40
	_, rep, err := Into(&tune.Bank{}, s, Options{})
	if err != nil || rep.TickHz < 20 || rep.TickHz > 50.2 || rep.WorstTiming > .001 {
		t.Errorf("%+v %v", rep, err)
	}
}

// TestBattle repeats the settings of melee64's own converter, whose result takes 845 bytes.
func TestBattle(t *testing.T) {
	d, err := os.ReadFile("../spikes/work/games/melee64/c64/rawmusic/battle.mod")
	if err != nil {
		t.Skip("the games are not there; spikes/setup.sh gets them")
	}
	s, err := module.Read(d, module.Options{})
	if err != nil {
		t.Fatal(err)
	}
	n := func(i int) *int { return &i }
	var b tune.Bank
	_, rep, err := Into(&b, s, Options{Reduce: Fixed, Loop: true, KeepPitch: true,
		Tracks: map[string]Part{"1": {Voice: n(0)}, "2": {Voice: n(0)}, "3": {Voice: n(2)}, "4": {Voice: n(1)}},
		Instruments: map[string]Part{"1": {Role: Bass, Transpose: n(-24)}, "2": {Role: Bass, Transpose: n(-24)},
			"3": {Role: Lead, Sound: "noise", Drum: "none"}, "4": {Sound: "lead", Transpose: n(-12)}}})
	if err != nil {
		t.Fatal(err)
	}
	data, st, err := b.Encode()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bytes, %+v, %+v", len(data), st, rep)
	if len(data) > 560 || rep.Dropped > 30 {
		t.Error("worse than before")
	}
}

func TestSteady(t *testing.T) {
	s := band()
	s.Tempo = []score.Tempo{{Tick: 0, Hz: 20}, {Tick: 100, Hz: 30}, {Tick: 200, Hz: 24}}
	want := s.Seconds(s.End)
	var b tune.Bank
	u, _, err := Into(&b, s, Options{Steady: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range u.Voices {
		for _, e := range v {
			if e.Hz != 0 {
				t.Fatal("the tempo changes")
			}
		}
	}
	if d := u.Seconds() - want; d > .1 || d < -.1 {
		t.Errorf("%.2f s, want %.2f", u.Seconds(), want)
	}
	if len(s.Tempo) != 3 {
		t.Error("the score was changed")
	}
}
