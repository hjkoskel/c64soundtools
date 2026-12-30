package arrange

import (
	"cmp"
	"fmt"
	"slices"
	"testing"

	"github.com/hjkoskel/c64soundtools/score"
	"github.com/hjkoskel/c64soundtools/tune"
)

func plan(t *testing.T, s *score.Score, o Options) Plan {
	t.Helper()
	p, err := MakePlan(s, o)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPlan(t *testing.T) {
	s := band()
	p := plan(t, s, Options{})
	if len(p.Parts) != 4 || !p.Drums || !p.Arranged {
		t.Fatalf("%+v", p)
	}
	for i, want := range []string{"[lead chords] [lead chord]", "[bass] [bass]", "[lead chords] [lead chord]", "[drums] []"} {
		if q := p.Parts[i]; fmt.Sprint(q.Plays, " ", q.Sounds) != want {
			t.Errorf("part %d: %v %v, want %s", i, q.Plays, q.Sounds, want)
		}
	}
	if p.Parts[3].Drum != "" {
		t.Error("kick and snare are one drum:", p.Parts[3].Drum)
	}
	up := 5
	o := Options{Tracks: map[string]Part{"1": {Role: Lead, Sound: "bell", Transpose: &up}, "3": {Role: Off}, "4": {Role: Drums, Drum: "hat"}}}
	p = plan(t, s, o)
	if q := p.Parts[0]; q.Role != Lead || q.Sounds[0] != "bell" || q.Transpose != 5 {
		t.Errorf("%+v", q)
	}
	if q := p.Parts[2]; q.Role != Off || q.Plays != nil {
		t.Errorf("a part that is off plays %v", q.Plays)
	}
	if p.Parts[3].Drum != "hat" {
		t.Errorf("%+v", p.Parts[3])
	}
	if q := plan(t, s, Options{Reduce: MelodyBassDrums, Tracks: map[string]Part{"3": {Role: Chords}}}).Parts[2]; q.Plays != nil {
		t.Errorf("chords are heard as %v though voice 3 only plays drums", q.Plays)
	}
	if _, err := MakePlan(s, Options{Reduce: "magic"}); err == nil {
		t.Error("an unknown way was taken")
	}
}

// The grid of the plan is the one that Into uses, and one that is too fine is told.
func TestPlanGrid(t *testing.T) {
	s := band()
	s.Tempo[0].Hz = 96
	p := plan(t, s, Options{})
	var b tune.Bank
	_, rep, err := Into(&b, s, Options{})
	if err != nil || rep.TickHz != p.TickHz || p.Finest != 2 {
		t.Errorf("%v %v, plan %+v", err, rep.TickHz, p)
	}
	if _, err := MakePlan(s, Options{Grid: 1}); err == nil {
		t.Error("96 ticks per second were planned")
	}
}

// With Fixed, every part is heard in the voice of the plan and nowhere else.
func TestPlanVoices(t *testing.T) {
	first, last := 0, 2
	for _, o := range []Options{
		{Reduce: Fixed, Tracks: map[string]Part{"1": {}, "2": {}, "3": {}}},
		{Reduce: Fixed, Tracks: map[string]Part{"1": {Voice: &last}, "2": {}, "3": {Voice: &first}}},
		{Reduce: Fixed, Tracks: map[string]Part{"1": {}, "2": {}, "3": {}}, Voices: 2},
	} {
		sounds := []string{"bell", "tuba", "organ"}
		for i, n := range sounds {
			k := fmt.Sprint(i + 1)
			p := o.Tracks[k]
			p.Sound = n
			o.Tracks[k] = p
		}
		var b tune.Bank
		u, _, err := Into(&b, band(), o)
		if err != nil {
			t.Fatal(err)
		}
		for i, q := range plan(t, band(), o).Parts[:3] {
			var heard []int
			for v, l := range u.Voices {
				if slices.ContainsFunc(l, func(e tune.Event) bool { return e.Kind == tune.Note && b.Instruments[e.Ins].Name == sounds[i] }) {
					heard = append(heard, v)
				}
			}
			if want := []int{q.Voice}; q.Voice < cmp.Or(o.Voices, 3) && !slices.Equal(heard, want) || q.Voice >= cmp.Or(o.Voices, 3) && heard != nil {
				t.Errorf("%s is heard in voices %v, plan %d", sounds[i], heard, q.Voice)
			}
		}
	}
}

// Drums can be made of an instrument with a pitch.
func TestDrumsOfNotes(t *testing.T) {
	o := Options{Tracks: map[string]Part{"2": {Role: Drums}}}
	if q := plan(t, band(), o).Parts[1]; q.Drum != "kick" || !slices.Equal(q.Plays, []Role{Drums}) {
		t.Errorf("%+v", q)
	}
	var b tune.Bank
	u, rep, err := Into(&b, band(), o)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(pitches(u.Voices[1])); n != 0 || rep.Drums != 32 {
		t.Errorf("%d bass notes, %d drums", n, rep.Drums)
	}
	b = tune.Bank{} // and the other way round
	if _, rep, err = Into(&b, band(), Options{Tracks: map[string]Part{"4": {Role: Chords}}}); err != nil || rep.Drums != 0 {
		t.Errorf("%v, %d drums", err, rep.Drums)
	}
}

// A piano piece on one track has a bass, too: its low notes.
func TestOneTrackIsSplit(t *testing.T) {
	s := &score.Score{Beat: 12, Loop: -1, Tempo: []score.Tempo{{Hz: 24}}, Tracks: []score.Track{{Name: "piano"}}, Instruments: []score.Instrument{{Name: "piano"}}}
	for i := range 16 {
		for k, p := range []float64{36, 48, 60, 64, 72} { // the bass in octaves, a chord and a melody
			s.Notes = append(s.Notes, score.Note{Start: 12 * i, End: 12*i + 12, Pitch: p + float64(i%3*(k/4*2+1)), Vel: 1})
		}
	}
	s.End = 16 * 12
	s.Sort()
	if q := plan(t, s, Options{}).Parts[0]; fmt.Sprint(q.Plays, q.Sounds) != "[lead bass chords] [pluck bass chord]" {
		t.Errorf("%+v", q)
	}
	var b tune.Bank
	u, rep, err := Into(&b, s, Options{KeepPitch: true})
	if err != nil {
		t.Fatal(err)
	}
	mel, bass := pitches(u.Voices[0]), pitches(u.Voices[1])
	if len(mel) != 16 || len(bass) != 16 || len(pitches(u.Voices[2])) != 16 || rep.Dropped != 0 {
		t.Fatalf("%d melody and %d bass notes, %d left out", len(mel), len(bass), rep.Dropped)
	}
	for i := range 16 {
		if mel[i] != 72-12+i%3*3 || bass[i] != 36-12+i%3 {
			t.Errorf("beat %d: melody %d, bass %d", i, mel[i], bass[i])
		}
	}
	// one voice alone goes on as before: a low melody is no chord
	one := band()
	one.Notes = slices.DeleteFunc(one.Notes, func(n score.Note) bool { return n.Track != 0 })
	if q := plan(t, one, Options{}).Parts[0]; slices.Contains(q.Plays, Bass) {
		t.Errorf("a melody is split: %+v", q)
	}
}

func TestPlayed(t *testing.T) {
	s := band()
	if Played(s) {
		t.Error("one tempo is a performance")
	}
	s.Tempo = nil
	for i := range 40 {
		s.Tempo = append(s.Tempo, score.Tempo{Tick: 9 * i, Hz: 24 + float64(i*7%5-2)})
	}
	if !Played(s) {
		t.Error("a tempo that changes by 8 % all the time is none")
	}
	for i := range s.Tempo[:20] {
		s.Tempo[i].Hz *= 2
	}
	if Played(s) {
		t.Error("a piece with a fast and a slow half would lose them")
	}
}

// An instrument without a name is the bass on every channel where it is low, not only on one.
func TestBassOnTwoChannels(t *testing.T) {
	s := &score.Score{Beat: 12, Loop: -1, End: 192, Tempo: []score.Tempo{{Hz: 24}}, Tracks: make([]score.Track, 3),
		Instruments: []score.Instrument{{Program: -1}, {Program: -1}, {Program: -1}}}
	for i := range 16 {
		s.Notes = append(s.Notes, score.Note{Track: 0, Ins: 1, Start: 12 * i, End: 12*i + 12, Pitch: float64(72 + i%4), Vel: 1},
			score.Note{Track: 1 + i/8, Ins: 2, Start: 12 * i, End: 12*i + 12, Pitch: float64(40 - i/8), Vel: 1})
	}
	s.Sort()
	if q := plan(t, s, Options{}).Parts[1]; q.Ins != 2 || q.Role != Bass {
		t.Errorf("%+v", q)
	}
	var b tune.Bank
	u, rep, err := Into(&b, s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(pitches(u.Voices[1])); n != 16 || rep.Dropped != 0 {
		t.Errorf("%d of 16 bass notes, %d left out", n, rep.Dropped)
	}
}
