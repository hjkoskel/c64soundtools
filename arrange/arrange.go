// Package arrange fits music with any number of channels into the three voices of the SID.
package arrange

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"

	"github.com/hjkoskel/c64soundtools/score"
	"github.com/hjkoskel/c64soundtools/sid"
	"github.com/hjkoskel/c64soundtools/tune"
)

// Role is the part a track or instrument plays.
type Role string

const (
	Auto    Role = ""
	Lead    Role = "lead"
	Harmony Role = "harmony"
	Bass    Role = "bass"
	Chords  Role = "chords"
	Drums   Role = "drums"
	Off     Role = "off"
)

// Strategies for Options.Reduce.
const (
	MelodyBassArp     = "melody-bass-arp"     // the rest is played as arpeggios; the default
	MelodyBassDrums   = "melody-bass-drums"   // voice 2 only plays drums
	MelodyBassHarmony = "melody-bass-harmony" // voice 2 plays a second line
	Fixed             = "fixed"               // every channel has its voice
	Dynamic           = "dynamic"             // a note takes a free voice, else that of the oldest note
)

// Strategies lists the values of Options.Reduce.
var Strategies = []string{MelodyBassArp, MelodyBassDrums, MelodyBassHarmony, Fixed, Dynamic}

// Part changes how one track or instrument is used.
type Part struct {
	Role      Role   `toml:"role,omitempty" json:"role,omitempty"`
	Sound     string `toml:"sound,omitempty" json:"sound,omitempty"`         // name of a SID sound
	Drum      string `toml:"drum,omitempty" json:"drum,omitempty"`           // kick, snare, hat, tom, crash or none
	Transpose *int   `toml:"transpose,omitempty" json:"transpose,omitempty"` // semitones; replaces the measured tuning
	Priority  int    `toml:"priority,omitempty" json:"priority,omitempty"`   // a lead with a higher one is preferred
	Voice     *int   `toml:"voice,omitempty" json:"voice,omitempty"`         // for "fixed": 0, 1 or 2
}

// Options are the settings of one tune. The zero value works for most music.
type Options struct {
	Name      string  `toml:"name,omitempty" json:"name,omitempty"`
	Reduce    string  `toml:"reduce,omitempty" json:"reduce,omitempty"`
	Voices    int     `toml:"voices,omitempty" json:"voices,omitempty"` // 2 leaves voice 2 free for effects
	Transpose int     `toml:"transpose,omitempty" json:"transpose,omitempty"`
	KeepPitch bool    `toml:"keep_pitch,omitempty" json:"keep_pitch,omitempty"` // no moving by octaves to a good range
	Grid      int     `toml:"grid,omitempty" json:"grid,omitempty"`             // source ticks per tune tick; 0 finds it
	Steady    bool    `toml:"steady,omitempty" json:"steady,omitempty"`         // one tempo, the average; played MIDI files can have hundreds of changes
	Loop      bool    `toml:"loop,omitempty" json:"loop,omitempty"`
	NoDrums   bool    `toml:"no_drums,omitempty" json:"no_drums,omitempty"`
	Hold      float64 `toml:"hold,omitempty" json:"hold,omitempty"` // seconds of silence before a lead with lower priority takes over

	Instruments map[string]Part            `toml:"instrument,omitempty" json:"instrument,omitempty"` // by number or name
	Tracks      map[string]Part            `toml:"track,omitempty" json:"track,omitempty"`
	Sounds      map[string]tune.Instrument `toml:"sound,omitempty" json:"sound,omitempty"` // new or changed SID sounds
}

// Report tells what became of the notes.
type Report struct {
	Notes, Dropped int     // tonal notes in the source, and those that are never heard
	Drums          int     // drum hits played
	TickHz         float64 // ticks per second of the tune
	WorstTiming    float64 // largest shift of a note's start by the grid, in seconds
	Roles          []Role  // of every track, as used
}

// note is a source note on the tune's grid.
type note struct {
	start, end int
	pitch      int // tune note number
	part       int // index into parts
	arp        [2]int8
	tie        bool
	used       bool
	low        bool // plays the bass of a part that is split
	track      int
}

type part struct {
	role     Role
	sound    string
	prio     int
	voice    int
	tune     int
	drum     score.DrumKind
	ins      int  // bank instrument, -1 until needed
	num      int  // of the instrument
	split    bool // its low notes play the bass, as the left hand on a piano
	original score.Instrument
}

type arranger struct {
	sc    *score.Score
	o     Options
	bank  *tune.Bank
	parts []part
	index map[[2]int]int // track, instrument -> part
	notes []note
	hits  []note // drums: part holds the kind
	end   int
	hz    float64
	err   error
}

// prepare checks the options and gives every part its role.
func prepare(bank *tune.Bank, sc *score.Score, o Options) (*arranger, error) {
	a := &arranger{sc: sc, o: o, bank: bank, index: map[[2]int]int{}}
	if o.Reduce == "" {
		a.o.Reduce = MelodyBassArp
	} else if !slices.Contains(Strategies, o.Reduce) {
		return nil, fmt.Errorf("arrange: unknown way to reduce %q; there are %v", o.Reduce, Strategies)
	}
	if o.Voices == 0 {
		a.o.Voices = 3
	} else if o.Voices < 1 || o.Voices > 3 {
		return nil, fmt.Errorf("arrange: voices must be 1 to 3")
	}
	if len(sc.Notes) == 0 || len(sc.Tempo) == 0 || sc.End <= 0 {
		return nil, fmt.Errorf("arrange: the score is empty")
	}
	if s := sc.Seconds(sc.End); o.Steady && s > 0 {
		one := *sc
		one.Tempo = []score.Tempo{{Hz: float64(sc.End) / s}}
		a.sc = &one
	}
	return a, a.makeParts()
}

// Into arranges a score and adds the tune, with the sounds it needs, to a bank.
func Into(bank *tune.Bank, sc *score.Score, o Options) (*tune.Tune, Report, error) {
	var rep Report
	a, err := prepare(bank, sc, o)
	if err != nil {
		return nil, rep, err
	}
	sc = a.sc
	q := o.Grid
	if q <= 0 {
		q = findGrid(sc)
	}
	a.hz = sc.MaxHz() / float64(q)
	if a.hz > sid.PAL.FrameRate()+.05 {
		return nil, rep, fmt.Errorf("arrange: grid %d gives %.1f ticks per second; at most 50 are possible", q, a.hz)
	}
	rep.WorstTiming = a.quantize(q)
	rep.TickHz = a.hz

	var v [3][]tune.Event
	switch a.o.Reduce {
	case Fixed:
		v = a.fixed()
	case Dynamic:
		v = a.dynamic()
	default:
		v = a.lines()
	}
	if a.err != nil {
		return nil, rep, a.err
	}
	drumVoice := min(2, a.o.Voices-1)
	if !o.NoDrums {
		v[drumVoice], rep.Drums = a.addDrums(v[drumVoice])
	}
	t := tune.Tune{Name: o.Name, Hz: sc.Tempo[0].Hz / float64(q), Loop: -1, Voices: v}
	if t.Name == "" {
		t.Name = sc.Title
	}
	if o.Loop {
		t.Loop = 0
		if sc.Loop > 0 {
			t.Loop = min(roundDiv(sc.Loop, q), a.end-1)
		}
	}
	for i := range t.Voices { // tempo changes go into the first voice
		if len(t.Voices[i]) == 0 {
			continue
		}
		for _, c := range sc.Tempo[1:] {
			t.Voices[i] = setTempo(t.Voices[i], roundDiv(c.Tick, q), c.Hz/float64(q))
		}
		break
	}
	for i := range t.Voices {
		t.Voices[i] = tune.Normalize(t.Voices[i])
	}
	for i := range a.notes {
		rep.Notes++
		if !a.notes[i].used {
			rep.Dropped++
		}
	}
	rep.Roles = make([]Role, len(sc.Tracks))
	seen := make([]int, len(sc.Tracks)) // the role of the instrument with the most notes counts
	count := map[[2]int]int{}
	for _, n := range sc.Notes {
		k := [2]int{n.Track, n.Ins}
		if count[k]++; count[k] > seen[n.Track] {
			seen[n.Track] = count[k]
			rep.Roles[n.Track] = a.parts[a.index[k]].role
		}
	}
	bank.Tunes = append(bank.Tunes, t)
	return &bank.Tunes[len(bank.Tunes)-1], rep, nil
}

func roundDiv(a, b int) int { return (2*a + b) / (2 * b) }

func (a *arranger) option(m map[string]Part, number int, name string) (Part, bool) {
	if p, ok := m[strconv.Itoa(number)]; ok {
		return p, true
	}
	p, ok := m[name]
	return p, ok && name != ""
}

// makeParts decides the role and sound of every pair of track and instrument that has notes.
func (a *arranger) makeParts() error {
	sc := a.sc
	type stat struct {
		n    int
		sum  float64
		long int
	}
	stats := map[int]*stat{}
	hits := map[int]bool{} // the notes tell the drum
	for _, n := range sc.Notes {
		k := [2]int{n.Track, n.Ins}
		id, ok := a.index[k]
		if !ok {
			id = len(a.parts)
			a.index[k] = id
			in := sc.Instruments[n.Ins]
			p := part{original: in, num: n.Ins, voice: -1, ins: -1}
			if in.Tuned {
				p.tune = int(math.Round(in.Tune))
			}
			to, _ := a.option(a.o.Tracks, n.Track+1, sc.Tracks[n.Track].Name)
			// modules number their samples from 1 with an empty 0; MIDI instruments follow the tracks
			num := n.Ins
			if sc.Instruments[0].Name != "" || sc.Instruments[0].Program >= 0 {
				num++
			}
			io, _ := a.option(a.o.Instruments, num, in.Name)
			for _, x := range []Part{to, io} {
				if x.Role != Auto {
					switch x.Role {
					case Lead, Harmony, Bass, Chords, Drums, Off:
					default:
						return fmt.Errorf("arrange: unknown role %q", x.Role)
					}
					p.role = x.Role
				}
				if x.Sound != "" {
					p.sound = x.Sound
				}
				if x.Transpose != nil {
					p.tune = *x.Transpose
				}
				if x.Priority != 0 {
					p.prio = x.Priority
				}
				if x.Voice != nil {
					p.voice = *x.Voice
				}
				if x.Drum == "none" {
					p.drum = -1
				} else if x.Drum != "" {
					d, ok := score.ParseDrum(x.Drum)
					if !ok {
						return fmt.Errorf("arrange: unknown drum %q", x.Drum)
					}
					p.drum = d
				}
			}
			a.parts = append(a.parts, p)
			stats[id] = &stat{}
		}
		if n.Drum == score.NoDrum {
			s := stats[id]
			s.n++
			s.sum += n.Pitch + float64(a.parts[id].tune)
			s.long += n.End - n.Start
		} else {
			hits[id] = true
		}
	}
	for i := range a.parts { // someone wants drums of an instrument that is none
		if p, s := &a.parts[i], stats[i]; p.role == Drums && p.drum == 0 && !hits[i] {
			p.drum = drumFor(p.original, s.sum/float64(max(s.n, 1)))
		}
	}
	for i := range a.parts { // names and programs tell a lot
		p := &a.parts[i]
		if p.role != Auto {
			continue
		}
		n, g := p.original.Name, p.original.Program
		switch {
		case p.drum > 0:
			p.role = Drums
		case hasAny(n, "bass", "tuba", "contrabas") && !hasAny(n, "drum"), g >= 32 && g < 40, g == 43, g == 58:
			p.role = Bass
		case hasAny(n, "melody", "lead", "vocal", "solo"):
			p.role = Lead
		}
	}
	// without a named bass, the lowest part that is low enough plays it, or if that one plays
	// chords, too, only its low notes
	bass := slices.ContainsFunc(a.parts, func(p part) bool { return p.role == Bass })
	if bass {
		return nil
	}
	best, low := -1, 52.
	for i, p := range a.parts {
		if s := stats[i]; p.role == Auto && s.n > 0 && s.sum/float64(s.n) < low {
			best, low = i, s.sum/float64(s.n)
		}
	}
	chords := a.chordShare()
	if best >= 0 && chords[best] < .3 {
		a.parts[best].role = Bass
		for i, p := range a.parts { // the same instrument on other channels, too
			if b := a.parts[best]; p.role == Auto && (p.num == b.num || p.original.Name != "" && p.original.Name == b.original.Name) && stats[i].n > 0 && stats[i].sum/float64(stats[i].n) < 52 {
				a.parts[i].role = Bass
			}
		}
		return nil
	}
	for i := range a.parts {
		p := &a.parts[i]
		p.split = p.role == Auto && chords[i] >= .3
	}
	return nil
}

// lowNote is where the bass of a part that is split ends: the G below the middle C.
const lowNote = 55

// chordShare is the part of its time for which every part plays more than one note, without
// doubled octaves.
func (a *arranger) chordShare() []float64 {
	type edge struct{ part, tick, class, on int }
	var edges []edge
	for _, n := range a.sc.Notes {
		if n.Drum == score.NoDrum {
			i, c := a.index[[2]int{n.Track, n.Ins}], (int(math.Round(n.Pitch))%12+12)%12
			edges = append(edges, edge{i, n.Start, c, 1}, edge{i, n.End, c, -1})
		}
	}
	slices.SortFunc(edges, func(x, y edge) int {
		return cmp.Or(cmp.Compare(x.part, y.part), cmp.Compare(x.tick, y.tick), cmp.Compare(x.on, y.on))
	})
	out := make([]float64, len(a.parts))
	for k := 0; k < len(edges); {
		part, one, more := edges[k].part, 0, 0
		var on [12]int
		for ; k < len(edges) && edges[k].part == part; k++ {
			on[edges[k].class] += edges[k].on
			if k+1 < len(edges) && edges[k+1].part == part {
				classes, long := 0, edges[k+1].tick-edges[k].tick
				for _, c := range on {
					classes += min(c, 1)
				}
				if classes > 0 {
					one += long
				}
				if classes > 1 {
					more += long
				}
			}
		}
		out[part] = float64(more) / float64(max(one, 1))
	}
	return out
}

// instrument gives the bank's number of a part's sound.
func (a *arranger) instrument(pi int, role Role) int {
	p := &a.parts[pi]
	name := p.sound
	if name == "" {
		name = soundFor(p.original, role)
	} else if p.ins >= 0 {
		return p.ins
	}
	in, ok := a.o.Sounds[name]
	if !ok {
		in, ok = Sounds[name]
	}
	if !ok {
		a.err = fmt.Errorf("arrange: unknown sound %q; there are %v", name, SoundNames())
		return 0
	}
	in.Name = name
	i, err := a.bank.Instrument(in)
	if err != nil {
		a.err = err
	}
	if p.sound != "" {
		p.ins = i
	}
	return i
}

// findGrid finds the coarsest grid that keeps the rhythm: note starts move by less than 10 ms,
// and there are 20 to 50 ticks per second.
func findGrid(sc *score.Score) int {
	hz := sc.MaxHz()
	lo := max(int(math.Ceil(hz/(sid.PAL.FrameRate()+.05)-1e-9)), 1)
	hi := max(int(hz/20), lo)
	bestQ, bestE := lo, math.Inf(1)
	for q := hi; q >= lo; q-- {
		bad, sum := 0, 0.
		for _, n := range sc.Notes {
			d := math.Abs(float64(n.Start-roundDiv(n.Start, q)*q)) / hz
			sum += d
			if d > .010 {
				bad++
			}
		}
		e := sum / float64(len(sc.Notes))
		if bad*50 <= len(sc.Notes) && e < .003 {
			return q
		}
		if e < bestE {
			bestQ, bestE = q, e
		}
	}
	return bestQ
}

// drum gives the kind of drum a note of a part is played as, or NoDrum for a note with a pitch.
func (a *arranger) drum(n score.Note, p *part) score.DrumKind {
	switch p.role {
	case Lead, Bass, Harmony, Chords, Off:
		return score.NoDrum
	}
	if p.drum != 0 {
		return max(p.drum, 0)
	}
	return n.Drum
}

func (a *arranger) quantize(q int) (worst float64) {
	a.end = max(roundDiv(a.sc.End, q), 1)
	hz := a.sc.MaxHz()
	for _, n := range a.sc.Notes {
		pi := a.index[[2]int{n.Track, n.Ins}]
		p := a.parts[pi]
		if p.role == Off {
			continue
		}
		x := note{start: roundDiv(n.Start, q), end: roundDiv(n.End, q), part: pi, arp: n.Arp, tie: n.Tie, track: n.Track}
		if x.start >= a.end {
			continue
		}
		worst = max(worst, math.Abs(float64(n.Start-x.start*q))/hz)
		x.end = min(max(x.end, x.start+1), a.end)
		if d := a.drum(n, &p); d != score.NoDrum {
			if !n.Tie {
				x.part = int(d)
				a.hits = append(a.hits, x)
			}
			continue
		}
		x.pitch = int(math.Round(n.Pitch)) + p.tune
		x.low = p.split && x.pitch < lowNote
		x.pitch += a.o.Transpose - sid.MIDIToNote
		a.notes = append(a.notes, x)
	}
	slices.SortStableFunc(a.notes, func(x, y note) int { return x.start - y.start })
	return worst
}

// octaves moves a line by whole octaves so that its middle comes near a target, and forces every
// note into the range of the chip.
func (a *arranger) octaves(ids []int, lo, hi int) int {
	if len(ids) == 0 || a.o.KeepPitch {
		return 0
	}
	var p []int
	for _, i := range ids {
		p = append(p, a.notes[i].pitch)
	}
	sort.Ints(p)
	mid, shift := p[len(p)/2], 0
	for mid+shift < lo {
		shift += 12
	}
	for mid+shift > hi {
		shift -= 12
	}
	return shift
}

func fit(n int) int {
	for n < 0 {
		n += 12
	}
	for n > sid.MaxNote {
		n -= 12
	}
	return n
}

// lines makes a melody, a bass and, if wanted, chords or a second line.
func (a *arranger) lines() (v [3][]tune.Event) {
	at := make([][]int, a.end) // the notes sounding at every tick
	named := false
	for i, n := range a.notes {
		for t := n.start; t < n.end; t++ {
			at[t] = append(at[t], i)
		}
		named = named || a.parts[n.part].role == Lead
	}
	role := func(i int) Role { return a.parts[a.notes[i].part].role }
	var mel, bass []int
	if a.o.Voices >= 2 {
		bass = a.line(at, func(i int) bool { return role(i) == Bass || a.notes[i].low }, false)
	} else {
		bass = a.line(nil, nil, false)
	}
	taken := func(i, t int) bool { return bass[t] == i }
	mel = a.line(at, func(i int) bool {
		return role(i) == Lead || role(i) == Auto && !named && !(a.notes[i].low && a.o.Voices > 1)
	}, true)
	if a.o.Voices == 3 || a.o.Voices == 2 {
		v[1] = a.events(bass, Bass, 12, 30) // C-1 to F#3
	}
	v[0] = a.events(mel, Lead, 43, 60)
	if a.o.Voices < 3 {
		return v
	}
	switch a.o.Reduce {
	case MelodyBassHarmony:
		second := make([][]int, a.end)
		for t := range at {
			for _, i := range at[t] {
				if mel[t] >= 0 && a.notes[i].pitch == a.notes[mel[t]].pitch || taken(i, t) || role(i) == Bass {
					continue
				}
				second[t] = append(second[t], i)
			}
		}
		har := slices.ContainsFunc(a.parts, func(p part) bool { return p.role == Harmony })
		l := a.line(second, func(i int) bool { return !har || role(i) == Harmony }, true)
		v[2] = a.events(l, Harmony, 36, 55)
	case MelodyBassArp:
		v[2] = a.chords(at, mel, bass)
	}
	return v
}

// line follows one voice: at every tick the highest or lowest note that ok allows. A part with
// higher priority wins; a lower one has to wait until the line has been silent for a while.
func (a *arranger) line(at [][]int, ok func(int) bool, highest bool) []int {
	out := make([]int, a.end)
	for i := range out {
		out[i] = -1
	}
	if at == nil {
		return out
	}
	hold := a.o.Hold
	if hold == 0 {
		hold = .5
	}
	wait := int(hold * a.hz)
	cur, silent := math.MinInt, 1<<30
	for t := range at {
		best := -1
		for _, i := range at[t] {
			if !ok(i) {
				continue
			}
			if best < 0 {
				best = i
				continue
			}
			x, y := a.notes[i], a.notes[best]
			px, py := a.parts[x.part].prio, a.parts[y.part].prio
			switch {
			case px != py:
				if px > py {
					best = i
				}
			case x.pitch != y.pitch:
				if x.pitch > y.pitch == highest {
					best = i
				}
			case x.start > y.start: // the same pitch struck again
				best = i
			}
		}
		if best >= 0 {
			p := a.parts[a.notes[best].part].prio
			if p < cur && silent < wait {
				best = -1
			} else {
				cur, silent = p, 0
			}
		}
		if best < 0 {
			silent++
		}
		out[t] = best
	}
	return out
}

// short is the length below which rests and scraps of notes are not worth keeping.
func (a *arranger) short() int { return max(int(.07*a.hz), 1) }

// events turns a line into notes.
func (a *arranger) events(l []int, role Role, lo, hi int) []tune.Event {
	var ids []int
	for t, i := range l {
		if i >= 0 && (t == 0 || l[t-1] != i) {
			ids = append(ids, i)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	shift := a.octaves(ids, lo, hi)
	var out []tune.Event
	for t := 0; t < len(l); {
		i, s := l[t], t
		for t < len(l) && l[t] == i {
			t++
		}
		if i < 0 {
			if n := len(out); n > 0 && t-s <= a.short() && t < len(l) { // the player lets go before each note anyway
				out[n-1].Ticks += t - s
				continue
			}
			out = append(out, tune.Event{Kind: tune.Rest, Ticks: t - s})
			continue
		}
		n := &a.notes[i]
		if s > n.start && t-s <= a.short() && len(out) > 0 { // the scrap of a covered note
			out[len(out)-1].Ticks += t - s
			continue
		}
		if s == n.start {
			n.used = true
		}
		e := tune.Event{Kind: tune.Note, Ticks: t - s, Note: fit(n.pitch + shift), Ins: a.instrument(n.part, role)}
		if n.tie && s == n.start && len(out) > 0 && out[len(out)-1].Kind == tune.Note {
			e.Tie = true
		}
		e.Arp = a.arp(e.Note, n.arp)
		out = append(out, e)
	}
	return out
}

func (a *arranger) arp(note int, x [2]int8) int {
	if x == [2]int8{} || a.err != nil {
		return 0
	}
	c := tune.Arp{0, int(x[0]), int(x[1])}
	if note+max(c[1], c[2]) > sid.MaxNote {
		return 0
	}
	n, err := a.bank.Arp(c)
	if err != nil {
		a.err = err
	}
	return n
}

// chords plays what melody and bass leave over as arpeggios of up to three notes.
func (a *arranger) chords(at [][]int, mel, bass []int) []tune.Event {
	type chord struct {
		base    int
		o1, o2  int
		part    int
		on      bool
		sounded bool
	}
	var row []chord
	for t := range at {
		var c chord
		class := [12]bool{}
		n, low := 0, 1<<30
		var here []int
		for _, i := range at[t] {
			if i == mel[t] || i == bass[t] {
				continue
			}
			if a.parts[a.notes[i].part].role == Bass { // a second bass line counts, a doubled one does not
				if b := bass[t]; b < 0 || a.notes[b].track == a.notes[i].track || (a.notes[b].pitch-a.notes[i].pitch)%12 == 0 {
					a.notes[i].used = a.notes[i].used || b >= 0 && (a.notes[b].pitch-a.notes[i].pitch)%12 == 0
					continue
				}
			}
			if b := bass[t]; a.notes[i].low && b >= 0 && (a.notes[b].pitch-a.notes[i].pitch)%12 == 0 { // an octave with the bass
				a.notes[i].used = true
				continue
			}
			here = append(here, i)
		}
		// notes of the harmony first, then the lowest
		slices.SortFunc(here, func(x, y int) int { return cmp.Compare(a.notes[x].pitch, a.notes[y].pitch) })
		for _, i := range here {
			x := &a.notes[i]
			k := ((x.pitch % 12) + 12) % 12
			if class[k] || n == 3 {
				x.used = x.used || class[k]
				continue
			}
			class[k] = true
			n++
			x.used = true
			if x.pitch < low {
				low, c.part = x.pitch, x.part
			}
			if x.start == t {
				c.sounded = true
			}
		}
		if n > 0 {
			c.on = true
			root := ((low % 12) + 12) % 12
			c.base = 43 + ((root-43)%12+12)%12 // G-3 to F#4
			for o := 1; o < 12; o++ {
				if class[(root+o)%12] {
					if c.o1 == 0 {
						c.o1 = o
					} else {
						c.o2 = o
					}
				}
			}
		}
		row = append(row, c)
	}
	same := func(x, y chord) bool { return x.on == y.on && x.base == y.base && x.o1 == y.o1 && x.o2 == y.o2 }
	// short scraps while notes end one after the other belong to the chord before
	for t := 1; t < len(row); {
		s := t
		for t < len(row) && same(row[t], row[s]) && (t == s || !row[t].sounded) {
			t++
		}
		if t-s <= 2*a.short() && !row[s].sounded && t < len(row) {
			for k := s; k < t; k++ {
				row[k] = row[s-1]
				row[k].sounded = false
			}
		}
		if t == s {
			t++
		}
	}
	var out []tune.Event
	any := false
	for t := 0; t < len(row); {
		s := t
		for t++; t < len(row) && same(row[t], row[s]) && !row[t].sounded; t++ {
		}
		c := row[s]
		if !c.on {
			out = append(out, tune.Event{Kind: tune.Rest, Ticks: t - s})
			continue
		}
		any = true
		e := tune.Event{Kind: tune.Note, Ticks: t - s, Note: fit(c.base + a.o.Transpose%12), Ins: a.instrument(c.part, Chords)}
		if a.o.Transpose != 0 { // the pitches were moved already
			e.Note = c.base
		}
		if c.o1 != 0 && a.err == nil {
			ar := tune.Arp{0, c.o1}
			if c.o2 != 0 {
				ar = append(ar, c.o2)
			}
			var err error
			if e.Arp, err = a.bank.Arp(ar); err != nil { // out of arpeggios: two notes, else one
				if e.Arp, err = a.bank.Arp(tune.Arp{0, c.o1}); err != nil {
					e.Arp = 0
				}
			}
		}
		out = append(out, e)
	}
	if !any {
		return nil
	}
	return out
}

// place puts whole notes into voices; a new note cuts the one before.
func (a *arranger) place(by [3][]int) (v [3][]tune.Event) {
	for vi, ids := range by {
		if len(ids) == 0 {
			continue
		}
		t := 0
		for k, i := range ids {
			n := &a.notes[i]
			end := n.end
			if k+1 < len(ids) {
				if nx := a.notes[ids[k+1]].start; nx < end || nx-end <= a.short() {
					end = nx
				}
			}
			if end <= n.start {
				continue
			}
			if n.start > t {
				v[vi] = append(v[vi], tune.Event{Kind: tune.Rest, Ticks: n.start - t})
			}
			role := a.parts[n.part].role
			if role == Auto {
				role = Lead
			}
			e := tune.Event{Kind: tune.Note, Ticks: end - n.start, Note: fit(n.pitch), Ins: a.instrument(n.part, role), Tie: n.tie}
			e.Arp = a.arp(e.Note, n.arp)
			v[vi] = append(v[vi], e)
			n.used = true
			t = end
		}
		if t < a.end {
			v[vi] = append(v[vi], tune.Event{Kind: tune.Rest, Ticks: a.end - t})
		}
	}
	return v
}

// shiftParts moves every part by octaves into the range of its role.
func (a *arranger) shiftParts() {
	ids := map[int][]int{}
	var all []int
	for i, n := range a.notes {
		if a.parts[n.part].role == Bass {
			ids[1] = append(ids[1], i)
		} else {
			all = append(all, i)
		}
	}
	b, m := a.octaves(ids[1], 12, 30), a.octaves(all, 36, 60)
	for _, i := range ids[1] {
		a.notes[i].pitch += b
	}
	for _, i := range all {
		a.notes[i].pitch += m
	}
}

// voices gives every track and instrument with tones its voice for Fixed.
func (a *arranger) voices() map[[2]int]int {
	out, tracks, next := map[[2]int]int{}, map[int]int{}, 0
	for _, n := range a.sc.Notes {
		k := [2]int{n.Track, n.Ins}
		p := &a.parts[a.index[k]]
		if _, ok := out[k]; ok || p.role == Off || a.drum(n, p) != score.NoDrum {
			continue
		}
		vi := p.voice
		if vi < 0 {
			var ok bool
			if vi, ok = tracks[n.Track]; !ok {
				switch {
				case p.role == Bass && a.o.Voices > 1:
					vi = 1
				default:
					vi = []int{0, 2, 0}[min(next, 2)]
					next++
				}
				tracks[n.Track] = vi
			}
		}
		out[k] = vi
	}
	return out
}

func (a *arranger) fixed() [3][]tune.Event {
	a.shiftParts()
	var by [3][]int
	voice := a.voices()
	for i, n := range a.notes {
		vi := voice[[2]int{n.track, a.parts[n.part].num}]
		if vi < a.o.Voices {
			by[vi] = append(by[vi], i)
		}
	}
	return a.place(by)
}

func (a *arranger) dynamic() [3][]tune.Event {
	a.shiftParts()
	var by [3][]int
	var until, since [3]int
	last := map[int]int{}
	for i, n := range a.notes {
		v, ok := last[n.track]
		if ok && n.tie {
			// goes on in its voice
		} else if !ok || until[v] > n.start {
			v = -1
			for k := range a.o.Voices {
				if until[k] <= n.start {
					v = k
					break
				}
			}
			if v < 0 {
				v = 0
				for k := range a.o.Voices {
					if since[k] < since[v] {
						v = k
					}
				}
				if since[v] == n.start { // all started just now
					continue
				}
			}
		}
		by[v] = append(by[v], i)
		until[v], since[v] = n.end, n.start
		last[n.track] = v
	}
	return a.place(by)
}

// addDrums puts drum hits into a voice; they interrupt what it plays.
func (a *arranger) addDrums(v []tune.Event) ([]tune.Event, int) {
	at := map[int]score.DrumKind{}
	for _, h := range a.hits {
		if d := score.DrumKind(h.part); drumRank[d] > drumRank[at[h.start]] {
			at[h.start] = d
		}
	}
	if len(at) == 0 {
		return v, 0
	}
	if len(v) == 0 {
		v = []tune.Event{{Kind: tune.Rest, Ticks: a.end}}
	}
	for _, t := range slices.Sorted(maps(at)) {
		x, y := tune.Split(v, t)
		if len(y) == 0 {
			continue
		}
		y[0].Drum = a.bank.Drum(DrumSounds[at[t]])
		v = append(x, y...)
	}
	return v, len(at)
}

func maps(m map[int]score.DrumKind) func(func(int) bool) {
	return func(yield func(int) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func setTempo(v []tune.Event, at int, hz float64) []tune.Event {
	x, y := tune.Split(v, at)
	if len(y) == 0 {
		return v
	}
	y[0].Hz = hz
	return append(x, y...)
}
