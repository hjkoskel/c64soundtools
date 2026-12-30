// Package midi reads and writes standard MIDI files.
package midi

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/hjkoskel/c64soundtools/score"
	"gitlab.com/gomidi/midi/v2"
	"gitlab.com/gomidi/midi/v2/smf"
)

// drumOf maps General MIDI percussion keys.
func drumOf(key uint8) score.DrumKind {
	switch key {
	case 35, 36, 41:
		return score.Kick
	case 37, 38, 39, 40:
		return score.Snare
	case 42, 44, 46, 51, 53, 54, 59, 69, 70, 82:
		return score.Hat
	case 43, 45, 47, 48, 50, 60, 61, 62, 63, 64, 65, 66:
		return score.Tom
	case 49, 52, 55, 57:
		return score.Crash
	}
	return score.Hat
}

var drumKey = map[score.DrumKind]uint8{score.Kick: 36, score.Snare: 38, score.Hat: 42, score.Tom: 45, score.Crash: 49}

// Read makes a score of a MIDI file. Every track and channel with notes becomes a track.
func Read(data []byte) (sc *score.Score, err error) {
	defer func() { // the parser may panic on damaged files
		if r := recover(); r != nil {
			sc, err = nil, fmt.Errorf("midi: damaged file: %v", r)
		}
	}()
	f, err := smf.ReadFrom(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("midi: %w", err)
	}
	tf, ok := f.TimeFormat.(smf.MetricTicks)
	if !ok || tf == 0 {
		return nil, errors.New("midi: files with SMPTE time are not supported")
	}
	sc = &score.Score{Beat: int(tf), Loop: -1}
	type key struct{ track, ch int }
	index := map[key]int{}
	for ti, tr := range f.Tracks {
		at, name := 0, ""
		prog := [16]int{}
		type open struct{ ch, key uint8 }
		on := map[open][]int{}
		end := func(k open) {
			if l := on[k]; len(l) > 0 {
				sc.Notes[l[0]].End = max(at, sc.Notes[l[0]].Start+1)
				on[k] = l[1:]
			}
		}
		for _, ev := range tr {
			at += int(ev.Delta)
			var ch, k, vel, p uint8
			var bpm float64
			var text string
			switch m := ev.Message; {
			case m.GetMetaTempo(&bpm):
				if bpm > 0 {
					sc.Tempo = append(sc.Tempo, score.Tempo{Tick: at, Hz: bpm / 60 * float64(tf)})
				}
			case m.GetMetaTrackName(&text):
				name = strings.TrimRight(strings.TrimSpace(text), "\x00")
				if ti == 0 && sc.Title == "" {
					sc.Title = name
				}
			case m.GetProgramChange(&ch, &p):
				prog[ch] = int(p)
			case m.GetNoteStart(&ch, &k, &vel):
				id, ok := index[key{ti, int(ch)}]
				if !ok {
					id = len(sc.Tracks)
					index[key{ti, int(ch)}] = id
					in := score.Instrument{Name: name, Program: prog[ch]}
					if ch == 9 {
						in.Program = -1
					}
					sc.Tracks = append(sc.Tracks, score.Track{Name: name})
					sc.Instruments = append(sc.Instruments, in)
				}
				n := score.Note{Track: id, Ins: id, Start: at, End: -1, Pitch: float64(k), Vel: float64(vel) / 127}
				if ch == 9 {
					n.Drum = drumOf(k)
				}
				if len(on[open{ch, k}]) > 0 { // struck again while it sounds
					end(open{ch, k})
				}
				on[open{ch, k}] = append(on[open{ch, k}], len(sc.Notes))
				sc.Notes = append(sc.Notes, n)
			case m.GetNoteEnd(&ch, &k):
				end(open{ch, k})
			}
		}
		for k, l := range on {
			for range l {
				end(k)
			}
		}
	}
	if len(sc.Notes) == 0 {
		return nil, errors.New("midi: no notes")
	}
	for i := range sc.Tracks {
		if sc.Tracks[i].Name == "" {
			sc.Tracks[i].Name = fmt.Sprintf("track %d", i+1)
			sc.Instruments[i].Name = sc.Tracks[i].Name
		}
	}
	for _, n := range sc.Notes {
		sc.End = max(sc.End, n.End)
	}
	sc.Sort()
	var tempo []score.Tempo
	for _, t := range sc.Tempo { // the last change on a tick counts
		if l := len(tempo); l > 0 && tempo[l-1].Tick == t.Tick {
			tempo[l-1] = t
		} else if l == 0 || tempo[l-1].Hz != t.Hz {
			tempo = append(tempo, t)
		}
	}
	if len(tempo) == 0 || tempo[0].Tick > 0 {
		tempo = append([]score.Tempo{{Tick: 0, Hz: 2 * float64(tf)}}, tempo...)
	}
	sc.Tempo = tempo
	return sc, nil
}

// Write makes a MIDI file of a score, one track per track, to be looked at and corrected.
func Write(sc *score.Score) ([]byte, error) {
	beat := sc.Beat
	if beat <= 0 {
		beat = 24
	}
	f := smf.New()
	f.TimeFormat = smf.MetricTicks(beat)
	var tempo smf.Track
	if sc.Title != "" {
		tempo.Add(0, smf.MetaTrackSequenceName(sc.Title))
	}
	at := 0
	for _, t := range sc.Tempo {
		tempo.Add(uint32(t.Tick-at), smf.MetaTempo(t.Hz*60/float64(beat)))
		at = t.Tick
	}
	tempo.Close(0)
	if err := f.Add(tempo); err != nil {
		return nil, fmt.Errorf("midi: %w", err)
	}
	for ti, t := range sc.Tracks {
		type ev struct {
			at, order int
			m         midi.Message
		}
		var evs []ev
		ch := uint8(ti % 15)
		if ch >= 9 {
			ch++
		}
		prog := -1
		for _, n := range sc.Notes {
			if n.Track != ti {
				continue
			}
			c, k := ch, int(math.Round(n.Pitch))
			if n.Drum != score.NoDrum {
				c, k = 9, int(drumKey[n.Drum])
			} else if n.Ins < len(sc.Instruments) {
				if p := sc.Instruments[n.Ins].Program; p >= 0 && p != prog {
					prog = p
					evs = append(evs, ev{n.Start, 1, midi.ProgramChange(ch, uint8(p))})
				}
			}
			if k < 0 || k > 127 {
				continue
			}
			v := uint8(min(max(n.Vel*127, 1), 127))
			evs = append(evs, ev{n.Start, 2, midi.NoteOn(c, uint8(k), v)}, ev{max(n.End, n.Start+1), 0, midi.NoteOff(c, uint8(k))})
		}
		if len(evs) == 0 {
			continue
		}
		sortStable(evs, func(a, b ev) bool { return a.at < b.at || a.at == b.at && a.order < b.order })
		var tr smf.Track
		tr.Add(0, smf.MetaTrackSequenceName(t.Name))
		at := 0
		for _, e := range evs {
			tr.Add(uint32(e.at-at), e.m)
			at = e.at
		}
		tr.Close(0)
		if err := f.Add(tr); err != nil {
			return nil, fmt.Errorf("midi: %w", err)
		}
	}
	var b bytes.Buffer
	if _, err := f.WriteTo(&b); err != nil {
		return nil, fmt.Errorf("midi: %w", err)
	}
	return b.Bytes(), nil
}

func sortStable[T any](x []T, less func(a, b T) bool) {
	slices.SortStableFunc(x, func(a, b T) int {
		if less(a, b) {
			return -1
		}
		if less(b, a) {
			return 1
		}
		return 0
	})
}
