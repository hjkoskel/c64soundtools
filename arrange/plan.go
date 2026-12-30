package arrange

import (
	"errors"
	"math"

	"github.com/hjkoskel/c64soundtools/score"
	"github.com/hjkoskel/c64soundtools/sid"
)

// Plan is what Into would do with a score, for programs that let people choose.
type Plan struct {
	Grid     int     // source ticks per tick of the tune
	Finest   int     // the smallest grid the player can follow
	TickHz   float64 // ticks per second
	Parts    []Planned
	Drums    bool // there are drums in it
	Arranged bool // the arrangement chooses melody and chords by itself; false for Fixed and Dynamic
}

// Planned is one instrument of a score. In MIDI files and recordings every track has its own.
type Planned struct {
	Ins       int
	Role      Role     // as set, or as found; Auto if the notes decide from moment to moment
	Plays     []Role   // what it can be heard as; Auto means simply its notes. Empty: it is not heard
	Sounds    []string // the SID sound for each of Plays; empty for drums
	Drum      string   // for drums: the kind, or empty if the notes have several
	Transpose int      // semitones
	Voice     int      // for Fixed: 0 to 2, or -1 if it is not always the same
}

// MakePlan tells which roles, sounds and voices the options lead to, without arranging anything.
func MakePlan(sc *score.Score, o Options) (Plan, error) {
	var p Plan
	a, err := prepare(nil, sc, o)
	if err != nil {
		return p, err
	}
	p.Finest = max(int(math.Ceil(a.sc.MaxHz()/(sid.PAL.FrameRate()+.05)-1e-9)), 1)
	if p.Grid = o.Grid; p.Grid <= 0 {
		p.Grid = findGrid(a.sc)
	}
	p.TickHz = a.sc.MaxHz() / float64(p.Grid)
	p.Arranged = a.o.Reduce != Fixed && a.o.Reduce != Dynamic

	// an instrument on several channels: the one with the most notes speaks for it
	count, drums := make([]int, len(a.parts)), make([]int, len(a.parts))
	kinds := make([]map[score.DrumKind]bool, len(a.parts))
	for _, n := range a.sc.Notes {
		i := a.index[[2]int{n.Track, n.Ins}]
		count[i]++
		if d := a.drum(n, &a.parts[i]); d != score.NoDrum {
			drums[i]++
			if kinds[i] == nil {
				kinds[i] = map[score.DrumKind]bool{}
			}
			kinds[i][d] = true
			p.Drums = true
		}
	}
	best := make([]int, len(a.sc.Instruments))
	for i := range best {
		best[i] = -1
	}
	named, second := false, false
	voices := map[int]int{}
	voice := a.voices()
	for k, i := range a.index {
		if b := best[k[1]]; b < 0 || count[i] > count[b] || count[i] == count[b] && i < b {
			best[k[1]] = i
		}
		named = named || a.parts[i].role == Lead
		second = second || a.parts[i].role == Harmony
		v, ok := voice[k]
		if !ok {
			continue
		}
		if old, ok := voices[k[1]]; ok && old != v {
			v = -1
		}
		voices[k[1]] = v
	}
	for ins, i := range best {
		if i < 0 {
			continue
		}
		x := &a.parts[i]
		q := Planned{Ins: ins, Role: x.role, Transpose: x.tune, Voice: -1}
		if v, ok := voices[ins]; ok {
			q.Voice = v
		}
		if drums[i]*2 > count[i] {
			q.Role = Drums
			if len(kinds[i]) == 1 {
				for d := range kinds[i] {
					q.Drum = d.String()
				}
			}
			if !o.NoDrums {
				q.Plays = []Role{Drums}
			}
		} else {
			q.Plays = a.plays(x, named, second)
			for _, r := range q.Plays {
				s := x.sound
				if s == "" {
					s = soundFor(x.original, r)
				}
				q.Sounds = append(q.Sounds, s)
			}
		}
		p.Parts = append(p.Parts, q)
	}
	if a.sc.MaxHz()/float64(p.Grid) > sid.PAL.FrameRate()+.05 {
		return p, errors.New("arrange: this grid is finer than the 50 ticks per second that are possible")
	}
	return p, nil
}

// plays tells how the notes of a role can be heard.
func (a *arranger) plays(p *part, named, second bool) []Role {
	r := p.role
	if r == Off {
		return nil
	}
	if a.o.Reduce == Fixed || a.o.Reduce == Dynamic {
		if r == Bass {
			return []Role{Bass}
		}
		return []Role{Auto}
	}
	var out []Role
	if r == Bass {
		if a.o.Voices > 1 {
			out = append(out, Bass)
		}
		return out
	}
	if r == Lead || r == Auto && !named {
		out = append(out, Lead)
	}
	if p.split && a.o.Voices > 1 {
		out = append(out, Bass)
	}
	if a.o.Voices > 2 {
		switch a.o.Reduce {
		case MelodyBassArp:
			out = append(out, Chords)
		case MelodyBassHarmony:
			if !second || r == Harmony {
				out = append(out, Harmony)
			}
		}
	}
	return out
}

// Played tells whether the tempo of a score changes all the time but only a little, as in a
// performance that someone recorded. Options.Steady suits such music.
func Played(sc *score.Score) bool {
	total := sc.Seconds(sc.End)
	if len(sc.Tempo) <= 16 || total <= 0 {
		return false
	}
	mean, near := float64(sc.End)/total, 0.
	for i, t := range sc.Tempo {
		end := sc.End
		if i+1 < len(sc.Tempo) {
			end = min(end, sc.Tempo[i+1].Tick)
		}
		if end > t.Tick && math.Abs(t.Hz/mean-1) < .2 {
			near += float64(end-t.Tick) / t.Hz
		}
	}
	return near > .9*total
}
