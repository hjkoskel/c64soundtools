package c64soundtools

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/hjkoskel/c64soundtools/arrange"
	"github.com/hjkoskel/c64soundtools/dsp"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/psid"
	"github.com/hjkoskel/c64soundtools/score"
	"github.com/hjkoskel/c64soundtools/tune"
)

// Inspect describes a file for people: what is in it and what to expect from a conversion.
func Inspect(data []byte) (string, error) {
	switch k := KindOf(data); k {
	case Module, MIDI:
		sc, _, err := ReadMusic(data, ReadOptions{})
		if err != nil {
			return "", err
		}
		return inspectScore(string(k), sc), nil
	case Sound:
		s, err := pcm.Decode(data)
		if err != nil {
			return "", err
		}
		return inspectSound(data, s), nil
	case SID:
		f, err := psid.Parse(data)
		if err != nil {
			return "", err
		}
		how := "raster interrupt"
		if f.Real {
			how = "its own program"
		} else if f.TimerSpeed(f.Start - 1) {
			how = "timer"
		}
		return fmt.Sprintf("SID file: %q by %q, %s\n%d songs, %d bytes at $%04X, played by %s; %v, %v\n", f.Title, f.Author, f.Released, f.Songs, len(f.Data), f.Load, how, f.Systems, f.Chips), nil
	}
	return "", errors.New("unknown format")
}

func inspectSound(data []byte, s pcm.Sound) string {
	var b strings.Builder
	t := s.Trim(.045)
	fmt.Fprintf(&b, "%s: %.2f s at %d Hz", pcm.Format(data), s.Seconds(), s.Rate)
	if t.Seconds() < s.Seconds()*.98 {
		fmt.Fprintf(&b, " (%.2f s without silence)", t.Seconds())
	}
	b.WriteString("\n")
	n := int(math.Min(float64(len(t.Samples)), float64(s.Rate)*.2))
	if n > 256 {
		if hz, ap := dsp.Pitch(t.Samples[:n], s.Rate, 50, 2000); ap < .25 {
			fmt.Fprintf(&b, "it starts with a tone of %.0f Hz\n", hz)
		}
	}
	sec := t.Seconds()
	fmt.Fprintf(&b, "as a sample about %.0f bytes at 8 kHz with a codebook, %.0f as pcm4 at 6 kHz\n", sec*2000+1024, sec*3000)
	if sec <= 1.5 {
		b.WriteString("as a sound effect 13 to 45 bytes\n")
	}
	if sec > 15 {
		b.WriteString("transcribe finds melody, bass and chords in it\n")
	}
	return b.String()
}

func inspectScore(kind string, sc *score.Score) string {
	var b strings.Builder
	most, avg := sc.Polyphony()
	fmt.Fprintf(&b, "%s: %q, %.0f s, %d notes, up to %d at once (%.1f on average)", kind, sc.Title, sc.Seconds(sc.End), len(sc.Notes), most, avg)
	if sc.Loop >= 0 {
		fmt.Fprintf(&b, ", loops to %.0f s", sc.Seconds(sc.Loop))
	}
	b.WriteString("\n")
	for _, d := range describeParts(sc) {
		fmt.Fprintf(&b, "%s\n", d)
	}
	for _, r := range []string{arrange.MelodyBassArp, arrange.MelodyBassDrums} {
		var bank tune.Bank
		_, rep, err := arrange.Into(&bank, sc, arrange.Options{Reduce: r, Loop: sc.Loop >= 0})
		if err != nil {
			fmt.Fprintf(&b, "%s: %v\n", r, err)
			continue
		}
		data, _, err := bank.Encode()
		if err != nil {
			fmt.Fprintf(&b, "%s: %v\n", r, err)
			continue
		}
		fmt.Fprintf(&b, "%-18s %5d bytes, %s\n", r, len(data), DescribeTune(rep))
	}
	return b.String()
}

type partInfo struct {
	number   int // as used in a project file
	ins      int
	name     string
	notes    int
	lo, hi   float64
	original score.Instrument
	tracks   []int
	byTrack  bool
}

// partList sums up the instruments of a module or the tracks of a MIDI file.
func partList(sc *score.Score) []partInfo {
	module := sc.Instruments[0].Name == "" && sc.Instruments[0].Program < 0
	var out []partInfo
	for i, in := range sc.Instruments {
		p := partInfo{number: i, ins: i, name: in.Name, original: in, lo: 200, hi: -200, byTrack: !module}
		if !module {
			p.number++
		}
		seen := map[int]bool{}
		for _, n := range sc.Notes {
			if n.Ins != i {
				continue
			}
			p.notes++
			if !seen[n.Track] {
				seen[n.Track] = true
				p.tracks = append(p.tracks, n.Track+1)
			}
			if n.Drum == score.NoDrum {
				p.lo, p.hi = min(p.lo, n.Pitch), max(p.hi, n.Pitch)
			} else if p.byTrack {
				p.original.Drum = n.Drum
			}
		}
		if p.notes > 0 {
			out = append(out, p)
		}
	}
	return out
}

var noteNames = []string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

func noteName(midi float64) string {
	n := int(math.Round(midi))
	return fmt.Sprintf("%s%d", noteNames[(n%12+12)%12], n/12-1)
}

func (p partInfo) describe() string {
	s := fmt.Sprintf("%d notes", p.notes)
	in := p.original
	if p.hi >= p.lo {
		s += fmt.Sprintf(" from %s to %s", noteName(p.lo), noteName(p.hi))
	}
	switch {
	case in.Drum != score.NoDrum && p.byTrack:
		s += ", drums"
	case in.Drum != score.NoDrum:
		s += ", taken for a " + in.Drum.String()
	case in.Tuned && math.Abs(in.Tune) >= .5:
		s += fmt.Sprintf(", sounds %+.1f semitones from its written note", in.Tune)
	}
	if !p.byTrack {
		s += fmt.Sprintf(", on channel %s", strings.Trim(fmt.Sprint(p.tracks), "[]"))
	}
	return s
}

// PartInfo is one part of a score: an instrument of a module, or a track of a MIDI file or a
// recording.
type PartInfo struct {
	Number    int // as used in a project file, for [tune.track.N] or [tune.instrument.N]
	ByTrack   bool
	Ins       int // in Score.Instruments
	Name      string
	Notes     int
	Low, High string // names of the lowest and highest note; empty for drums
}

// Parts lists the parts that have notes.
func Parts(sc *score.Score) []PartInfo {
	var out []PartInfo
	for _, p := range partList(sc) {
		x := PartInfo{Number: p.number, ByTrack: p.byTrack, Ins: p.ins, Name: p.name, Notes: p.notes}
		if p.hi >= p.lo {
			x.Low, x.High = noteName(p.lo), noteName(p.hi)
		}
		out = append(out, x)
	}
	return out
}

func describeParts(sc *score.Score) []string {
	var out []string
	for _, p := range partList(sc) {
		what := "instrument"
		if p.byTrack {
			what = "track"
		}
		out = append(out, fmt.Sprintf("  %s %2d %-24q %s", what, p.number, p.name, p.describe()))
	}
	return out
}

// Input is a file for Draft.
type Input struct {
	Name string
	Data []byte
	As   string // for sounds: "tune", "effect" or "sample"; empty decides by length
}

// Draft writes a project file for some files, with comments that show what can be changed.
func Draft(files []Input) (string, error) {
	var tunes, effects, clips strings.Builder
	for _, f := range files {
		switch k := KindOf(f.Data); k {
		case Module, MIDI:
			sc, _, err := ReadMusic(f.Data, ReadOptions{})
			if err != nil {
				return "", fmt.Errorf("%s: %w", f.Name, err)
			}
			draftTune(&tunes, f.Name, sc)
		case Sound:
			s, err := pcm.Decode(f.Data)
			if err != nil {
				return "", fmt.Errorf("%s: %w", f.Name, err)
			}
			as := f.As
			if as == "" {
				if as = "sample"; s.Seconds() > 20 {
					as = "tune"
				}
			}
			part := fmt.Sprintf("#start = \"0s\"          # use only a part of the recording\n#end = \"%.0fms\"\n", math.Floor(s.Seconds()*1000))
			switch as {
			case "tune":
				fmt.Fprintf(&tunes, "\n[[tune]]\nname = %q\nfile = %q   # a recording: the notes are found by ear, so listen to the result\n%s#bpm = 120             # if you know the tempo\n#free = true           # keep the timing as played\n", base(f.Name), f.Name, part)
			case "effect":
				fmt.Fprintf(&effects, "\n[[effect]]\nname = %q\nfile = %q\n%spriority = 50\n#fit = 3               # up to this many segments (2 if not given)\n", base(f.Name), f.Name, part)
			case "sample":
				fmt.Fprintf(&clips, "\n[[samples.clip]]\nname = %q\nfile = %q\n%s", base(f.Name), f.Name, part)
			default:
				return "", fmt.Errorf("a sound can be a tune, an effect or a sample, not %q", as)
			}
		default:
			return "", fmt.Errorf("%s: unknown format", f.Name)
		}
	}
	var b strings.Builder
	b.WriteString("# Sounds for c64snd: change this file, then run  c64snd build\n\ntitle = \"\"\nauthor = \"\"\nreleased = \"\"\n\n[output]\n#dir = \"build\"          # where the files go; next to this file if not given\n#assembler = \"64tass\"   # ca65 if not given; also acme and kickass\nsid = true              # .sid files to listen to\n#prg = true             # programs to run on a C64\n#bin = true             # plain data\n")
	b.WriteString(tunes.String())
	b.WriteString(effects.String())
	if clips.Len() > 0 {
		b.WriteString("\n[samples]\n#codec = \"vq\"           # vq, step2 or pcm4; chosen if not given\n#rate = 6000            # samples per second\n#budget = 20000         # bytes for all clips together; picks codec and rate that fit\n")
		b.WriteString(clips.String())
	}
	if _, err := ParseProject([]byte(b.String())); err != nil {
		return "", fmt.Errorf("the draft is wrong, please report this: %w", err)
	}
	return b.String(), nil
}

func draftTune(b *strings.Builder, file string, sc *score.Score) {
	var bank tune.Bank
	_, rep, err := arrange.Into(&bank, sc, arrange.Options{})
	fmt.Fprintf(b, "\n[[tune]]\nname = %q\nfile = %q\n", base(file), file)
	if sc.Loop >= 0 {
		b.WriteString("loop = true\n")
	} else {
		b.WriteString("#loop = true\n")
	}
	fmt.Fprintf(b, "#reduce = %q   # %s\n#voices = 2              # leave voice 2 to sound effects\n#transpose = 0\n", arrange.MelodyBassArp, strings.Join(arrange.Strategies[1:], ", "))
	fmt.Fprintf(b, "# Uncomment a table to change how an instrument is used. role: lead, harmony, bass, chords, drums, off.\n# sound: %s\n# drum: kick, snare, hat, tom, crash, none\n", strings.Join(arrange.SoundNames(), ", "))
	for _, p := range partList(sc) {
		table := "instrument"
		if p.byTrack {
			table = "track"
		}
		fmt.Fprintf(b, "#[tune.%s.%d]          # %q: %s\n", table, p.number, p.name, p.describe())
		if p.original.Drum != score.NoDrum {
			if !p.byTrack {
				fmt.Fprintf(b, "#drum = %q\n", p.original.Drum)
			}
			continue
		}
		role := ""
		if err == nil && len(p.tracks) > 0 {
			role = string(rep.Roles[p.tracks[0]-1])
		}
		if role == "" {
			role = "lead"
		}
		fmt.Fprintf(b, "#role = %q\n", role)
		if p.original.Tuned && math.Abs(p.original.Tune) >= .5 {
			fmt.Fprintf(b, "#transpose = %.0f\n", math.Round(p.original.Tune))
		}
	}
}
