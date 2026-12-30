package c64soundtools

import (
	"errors"
	"fmt"
	"math"
	"path"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/hjkoskel/c64soundtools/arrange"
	"github.com/hjkoskel/c64soundtools/digi"
	"github.com/hjkoskel/c64soundtools/emit"
	"github.com/hjkoskel/c64soundtools/emu"
	"github.com/hjkoskel/c64soundtools/module"
	"github.com/hjkoskel/c64soundtools/notes"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/player"
	"github.com/hjkoskel/c64soundtools/psid"
	"github.com/hjkoskel/c64soundtools/score"
	"github.com/hjkoskel/c64soundtools/sfx"
	"github.com/hjkoskel/c64soundtools/sid"
	"github.com/hjkoskel/c64soundtools/tune"
)

// Project describes all sounds of a game: tunes, effects and samples. It is usually kept in a TOML
// file.
type Project struct {
	Title    string `toml:"title,omitempty"`
	Author   string `toml:"author,omitempty"`
	Released string `toml:"released,omitempty"`

	Tunes   []Tune   `toml:"tune,omitempty"`
	Effects []Effect `toml:"effect,omitempty"`
	Samples *Samples `toml:"samples,omitempty"`
	Output  Output   `toml:"output,omitempty"`
}

// Tune is a music file with the settings for its arrangement.
type Tune struct {
	File  string `toml:"file"`
	First int    `toml:"first,omitempty"` // modules: the first position to play, from 0
	Last  int    `toml:"last,omitempty"`  // and the position before which to stop; 0 is the end
	// for recordings
	pcm.Range
	BPM       float64 `toml:"bpm,omitempty"`
	Free      bool    `toml:"free,omitempty"`
	Threshold float64 `toml:"threshold,omitempty"` // how sure a note must be, 0 to 1; 0.3 if not given
	// Score, if set, is used instead of reading File: for music that was read or made already.
	Score *score.Score `toml:"-"`
	arrange.Options
}

// Effect is a sound effect: written out, a preset, fitted to a recording, or read from a file that
// holds it written out.
type Effect struct {
	Name      string        `toml:"name"`
	Priority  *int          `toml:"priority,omitempty"`
	File      string        `toml:"file,omitempty"`
	pcm.Range               // the part of a recording to use
	Preset    string        `toml:"preset,omitempty"`
	Fit       int           `toml:"fit,omitempty"` // segments for a recording, 1 to 4
	Segments  []sfx.Segment `toml:"segment,omitempty"`
}

// Samples are the clips that play through the volume register.
type Samples struct {
	Codec  string `toml:"codec,omitempty"`
	Rate   int    `toml:"rate,omitempty"`
	Length int    `toml:"length,omitempty"`
	Budget int    `toml:"budget,omitempty"`
	Clips  []Clip `toml:"clip"`
}

// Clip is a recording.
type Clip struct {
	Name string `toml:"name,omitempty"`
	File string `toml:"file"`
	pcm.Range
}

// Output tells what Files makes.
type Output struct {
	Dir       string       `toml:"dir,omitempty"`       // where the command line tool puts the files
	Assembler emit.Dialect `toml:"assembler,omitempty"` // ca65 if empty
	Sid       bool         `toml:"sid,omitempty"`       // .sid files to listen to
	Prg       bool         `toml:"prg,omitempty"`       // a program for the first tune
	Bin       bool         `toml:"bin,omitempty"`       // plain data
	Name      string       `toml:"name,omitempty"`      // of the files and in the data's labels, if one program has more than one project
	Segment   string       `toml:"segment,omitempty"`   // of the data for ca65; RODATA if empty
	NoParts   bool         `toml:"no_parts,omitempty"`  // repeats written out, for a music player without MUS_PARTS
}

// ParseProject reads a project in TOML form. Settings it does not know are errors, as they are
// usually spelling mistakes.
func ParseProject(data []byte) (*Project, error) {
	var p Project
	m, err := toml.Decode(string(data), &p)
	if err != nil {
		var pe toml.ParseError
		if errors.As(err, &pe) {
			return nil, errors.New(pe.ErrorWithPosition())
		}
		return nil, err
	}
	if u := m.Undecoded(); len(u) > 0 {
		return nil, fmt.Errorf("unknown setting %q", u[0].String())
	}
	return &p, nil
}

// Built is the result of Build.
type Built struct {
	Project *Project
	Notes   []string // what happened to every file, and warnings

	Scores  []*score.Score // the music as it was read, before it was arranged
	Bank    tune.Bank
	Music   []byte // for mus_bank; nil without tunes
	Effects []sfx.Effect
	Sfx     []byte // for sfx_bank
	Samples *digi.Bank
	Digi    []byte // for digi_bank
}

func base(file string) string {
	b := path.Base(strings.ReplaceAll(file, "\\", "/"))
	return strings.TrimSuffix(b, path.Ext(b))
}

// Build converts everything in the project. open gives the contents of a file that the project
// names. progress, if not nil, is called with the file being converted and 0 to 1.
func (p *Project) Build(open func(name string) ([]byte, error), progress func(file string, done float64)) (*Built, error) {
	if progress == nil {
		progress = func(string, float64) {}
	}
	b := &Built{Project: p}
	say := func(format string, a ...any) { b.Notes = append(b.Notes, fmt.Sprintf(format, a...)) }

	for i, t := range p.Tunes {
		if t.Name == "" {
			t.Name = base(t.File)
			p.Tunes[i].Name = t.Name
		}
		sc, heard, err := t.read(open, func(d float64) { progress(t.File, d) })
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.File, err)
		}
		progress(t.File, 1)
		if heard != nil {
			say("%s: %s", t.File, DescribeNotes(*heard))
		}
		b.Scores = append(b.Scores, sc)
		u, rep, err := arrange.Into(&b.Bank, sc, t.Options)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.File, err)
		}
		say("%s: %.0f s, %s", t.File, u.Seconds(), DescribeTune(rep))
	}
	if len(p.Tunes) > 0 {
		b.Bank.NoParts = p.Output.NoParts
		data, st, err := b.Bank.Encode()
		if err != nil {
			return nil, err
		}
		b.Music = data
		shared := ""
		if !p.Output.NoParts {
			shared = fmt.Sprintf(" (%d without shared parts)", st.Tables+st.Plain+len(p.Tunes)*3)
		}
		say("music: %d bytes for %s%s", st.Bytes, count(len(p.Tunes), "tune"), shared)
	}

	for _, e := range p.Effects {
		x, note, err := e.make(open, progress)
		if err != nil {
			return nil, fmt.Errorf("effect %q: %w", e.Name, err)
		}
		if note != "" {
			say("%s", note)
		}
		b.Effects = append(b.Effects, x)
	}
	if len(b.Effects) > 0 {
		data, err := sfx.Encode(b.Effects)
		if err != nil {
			return nil, err
		}
		b.Sfx = data
		say("effects: %d bytes for %s", len(data), count(len(b.Effects), "effect"))
	}

	if s := p.Samples; s != nil && len(s.Clips) > 0 {
		codec, err := digi.ParseCodec(s.Codec)
		if err != nil {
			return nil, err
		}
		var clips []digi.Clip
		for i, c := range s.Clips {
			if c.Name == "" {
				c.Name = base(c.File)
				s.Clips[i].Name = c.Name
			}
			data, err := open(c.File)
			if err != nil {
				return nil, err
			}
			snd, err := pcm.Decode(data)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.File, err)
			}
			if snd, err = snd.Cut(c.Range); err != nil {
				return nil, fmt.Errorf("%s: %w", c.File, err)
			}
			clips = append(clips, digi.Clip{Name: c.Name, Sound: snd})
		}
		bank, rep, err := digi.Encode(clips, digi.Options{Codec: codec, Rate: s.Rate, Length: s.Length, Budget: s.Budget}, func(d float64) { progress("samples", d) })
		if err != nil {
			return nil, err
		}
		b.Samples, b.Digi = bank, bank.Bytes()
		say("samples: %s", DescribeSamples(bank, rep))
	}
	if b.Music == nil && b.Sfx == nil && b.Digi == nil {
		return nil, errors.New("the project is empty: it needs a [[tune]], an [[effect]] or [samples]")
	}
	return b, nil
}

// FitOptions are the settings with which Build fits the effect to a recording, cut to its range.
func (e Effect) FitOptions(s pcm.Sound) sfx.FitOptions {
	o := sfx.FitOptions{Segments: e.Fit}
	if e.End != 0 { // someone chose the length; 10 s is about what one segment can last
		o.Seconds = min(s.Seconds(), 10)
	}
	return o
}

// filepath is the last part of a name, without anything that leads elsewhere.
func filepath(n string) string {
	if n = path.Base(strings.ReplaceAll(n, "\\", "/")); n == "." || n == ".." || n == "/" {
		return ""
	}
	return n
}

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

func (t Tune) read(open func(string) ([]byte, error), progress func(float64)) (*score.Score, *notes.Report, error) {
	if t.Score != nil {
		return t.Score, nil, nil
	}
	data, err := open(t.File)
	if err != nil {
		return nil, nil, err
	}
	return ReadMusic(data, ReadOptions{Module: module.Options{First: t.First, Last: t.Last}, Part: t.Range,
		Notes: notes.Options{BPM: t.BPM, Free: t.Free, Threshold: t.Threshold}, Progress: progress})
}

func (e Effect) make(open func(string) ([]byte, error), progress func(string, float64)) (sfx.Effect, string, error) {
	x := sfx.Effect{Segments: e.Segments, Priority: 50}
	note := ""
	part := e.Range != (pcm.Range{})
	if part && (len(e.Segments) > 0 || e.Preset != "") {
		return x, "", errPart
	}
	switch {
	case len(e.Segments) > 0:
	case e.Preset != "":
		p, ok := sfx.Preset(e.Preset)
		if !ok {
			return x, "", fmt.Errorf("there is no preset %q", e.Preset)
		}
		x = p
	case e.File != "":
		data, err := open(e.File)
		if err != nil {
			return x, "", err
		}
		if KindOf(data) != Sound {
			if part {
				return x, "", errPart
			}
			f, err := ParseEffect(data)
			if err != nil {
				return x, "", fmt.Errorf("%s: %w", e.File, err)
			}
			x = f
			break
		}
		s, err := pcm.Decode(data)
		if err != nil {
			return x, "", err
		}
		if s, err = s.Cut(e.Range); err != nil {
			return x, "", err
		}
		f, rep, err := sfx.Fit(s, e.FitOptions(s), func(d float64, _ sfx.Effect) bool { progress(e.File, d); return true })
		if err != nil {
			return x, "", err
		}
		x = f
		note = fmt.Sprintf("%s: fitted, %.1f dB from the recording", e.File, rep.Distance)
	default:
		return x, "", errors.New("it needs a file, a preset or segments")
	}
	x.Name = e.Name
	if x.Name == "" {
		x.Name = base(e.File + e.Preset)
	}
	if e.Priority != nil {
		x.Priority = *e.Priority
	}
	return x, note, nil
}

// ParseEffect reads an effect that is written out in TOML form.
func ParseEffect(data []byte) (sfx.Effect, error) {
	var e sfx.Effect
	m, err := toml.Decode(string(data), &e)
	if err != nil {
		return e, err
	}
	if u := m.Undecoded(); len(u) > 0 {
		return e, fmt.Errorf("unknown setting %q", u[0].String())
	}
	if len(e.Segments) == 0 {
		return e, errors.New("no sound and no effect")
	}
	return e, nil
}

// FormatEffect writes an effect in TOML form, for ParseEffect or, with table "effect.", for a
// project.
func FormatEffect(e sfx.Effect, inProject bool) string {
	var b strings.Builder
	pre := ""
	if inProject {
		pre = "effect."
		b.WriteString("[[effect]]\n")
	}
	fmt.Fprintf(&b, "name = %q\npriority = %d\n", e.Name, e.Priority)
	for _, s := range e.Segments {
		fmt.Fprintf(&b, "\n[[%ssegment]]\nwave = 0x%02X   # %s\nad = 0x%02X\nsr = 0x%02X\nfreq = 0x%04X # %.0f Hz\n", pre, s.Wave&0xFE, waveName(s.Wave), s.AD, s.SR, s.Freq, sid.RegHz(s.Freq, sid.PAL))
		if s.Sweep != 0 {
			fmt.Fprintf(&b, "sweep = %d\n", s.Sweep)
		}
		if s.Wave&sid.Pulse != 0 {
			fmt.Fprintf(&b, "pulse = 0x%02X\n", s.Pulse)
		}
		fmt.Fprintf(&b, "on = %d\noff = %d\n", s.On, s.Off)
	}
	return b.String()
}

func waveName(w byte) string {
	var n []string
	for _, x := range []struct {
		b byte
		n string
	}{{sid.Triangle, "triangle"}, {sid.Saw, "sawtooth"}, {sid.Pulse, "pulse"}, {sid.Noise, "noise"}, {sid.Ring, "ring modulation"}, {sid.Sync, "sync"}} {
		if w&x.b != 0 {
			n = append(n, x.n)
		}
	}
	return strings.Join(n, " + ")
}

// DescribeNotes puts a transcription report into words.
func DescribeNotes(r notes.Report) string {
	s := fmt.Sprintf("heard %d melody, %d bass and %d chord notes at %.1f beats per minute", r.Melody, r.Bass, r.Chords, r.BPM)
	if r.Free {
		return s + "; the timing is kept as played"
	}
	return s
}

// DescribeTune puts an arrangement report into words.
func DescribeTune(r arrange.Report) string {
	s := fmt.Sprintf("%.1f ticks per second, %d of %d notes left out", r.TickHz, r.Dropped, r.Notes)
	if r.Drums > 0 {
		s += fmt.Sprintf(", %d drum hits", r.Drums)
	}
	if r.WorstTiming > .015 {
		s += fmt.Sprintf(", notes moved by up to %.0f ms", r.WorstTiming*1000)
	}
	return s
}

// DescribeSamples puts a sample report into words.
func DescribeSamples(b *digi.Bank, r digi.Report) string {
	c := b.Codec.String()
	if b.Codec == digi.VQ {
		c += fmt.Sprintf(" with %d samples per byte", b.Length)
	}
	s := fmt.Sprintf("%d bytes for %.1f s, %s at %d Hz", r.Bytes, r.Seconds, c, b.Rate)
	if m := r.Mean(); m == m {
		s += fmt.Sprintf(", clarity %.2f", m)
	}
	return s
}

func (b *Built) info() player.Info {
	return player.Info{Title: b.Project.Title, Author: b.Project.Author, Released: b.Project.Released}
}

// SIDs makes playable files: "music", "effects" and "samples", as far as there is data. Data that
// is too large for a .sid file is left out with a note.
func (b *Built) SIDs() map[string]*psid.File {
	out := map[string]*psid.File{}
	put := func(name string, f *psid.File, err error) {
		if err != nil {
			b.Notes = append(b.Notes, fmt.Sprintf("%s: no .sid file: %v", name, err))
			return
		}
		out[name] = f
	}
	if b.Music != nil {
		f, err := player.Music(b.Music, b.info())
		put("music", f, err)
	}
	if b.Sfx != nil {
		f, err := player.Effects(b.Sfx, len(b.Effects), b.info())
		put("effects", f, err)
	}
	if b.Digi != nil {
		f, err := player.Samples(b.Digi, len(b.Samples.Clips), b.info())
		put("samples", f, err)
	}
	return out
}

// Unit is the data with the numbers of all tunes, effects and clips, for package emit.
func (b *Built) Unit() emit.Unit {
	u := emit.Unit{Comment: "Made by c64snd. Changes here are lost; change the project file instead.", Segment: b.Project.Output.Segment}
	label := "snd_"
	if n := b.Project.Output.Name; n != "" {
		label = emit.Ident(n) + "_"
	}
	add := func(name, comment, prefix string, data []byte, names []string) {
		if data != nil {
			u.Blocks = append(u.Blocks, emit.Block{Name: name, Comment: comment, Data: data})
			u.Consts = append(u.Consts, emit.Names(prefix, names)...)
		}
	}
	var t, e, c []string
	for _, x := range b.Bank.Tunes {
		t = append(t, x.Name)
	}
	for _, x := range b.Effects {
		e = append(e, x.Name)
	}
	if b.Samples != nil {
		for _, x := range b.Samples.Clips {
			c = append(c, x.Name)
		}
	}
	add(label+"music", "for mus_bank", "TUNE", b.Music, t)
	add(label+"effects", "for sfx_bank", "SFX", b.Sfx, e)
	add(label+"samples", "for digi_bank", "CLIP", b.Digi, c)
	return u
}

// Files makes the output files by name: sound.s and sound.h (or sound.asm for other assemblers), and what else the
// project asks for.
func (b *Built) Files() (map[string][]byte, error) {
	o := b.Project.Output
	out := map[string][]byte{}
	name, prefix := "sound", ""
	if o.Name != "" {
		name, prefix = o.Name, o.Name+"_"
		if name != filepath(name) {
			return nil, fmt.Errorf("the output's name %q must be usable as a file name", name)
		}
	}
	u := b.Unit()
	src, err := u.Asm(o.Assembler)
	if err != nil {
		return nil, err
	}
	if o.Assembler == "" || o.Assembler == emit.CA65 {
		out[name+".s"] = []byte(src)
		out[name+".h"] = []byte(u.Header())
	} else {
		out[name+".asm"] = []byte(src)
	}
	if o.Bin {
		for _, x := range u.Blocks {
			out[strings.TrimPrefix(x.Name, "snd_")+".bin"] = x.Data
		}
	}
	if o.Sid || o.Prg {
		for n, f := range b.SIDs() {
			if o.Sid {
				out[prefix+n+".sid"] = f.Bytes()
			}
			if o.Prg {
				p, err := player.PRG(f, 0)
				if err != nil {
					return nil, err
				}
				out[prefix+n+".prg"] = p
			}
		}
	}
	return out, nil
}

// Check plays everything with the real 6502 players on an emulated C64 and tells how much time a
// frame needs. It gives an error if something does not play.
func (b *Built) Check() ([]string, error) {
	var out []string
	sids := b.SIDs()
	if f := sids["music"]; f != nil {
		for i := range b.Bank.Tunes {
			t := &b.Bank.Tunes[i]
			for _, sys := range []sid.System{sid.PAL, sid.NTSC} {
				p, err := emu.NewPlayer(f, i, sid.MOS8580, sys, 0)
				if err != nil {
					return out, fmt.Errorf("tune %q: %w", t.Name, err)
				}
				on := 0
				for range int(t.Seconds()*sys.FrameRate()) + 10 {
					if err := p.Frame(); err != nil {
						return out, fmt.Errorf("tune %q: %w", t.Name, err)
					}
					if (p.SID.Reg[4]|p.SID.Reg[11]|p.SID.Reg[18])&sid.Gate != 0 {
						on++
					}
				}
				if on == 0 {
					return out, fmt.Errorf("tune %q is silent", t.Name)
				}
				if sys == sid.PAL {
					out = append(out, fmt.Sprintf("tune %q: at most %d cycles per frame (%d raster lines)", t.Name, p.WorstCycles, (p.WorstCycles+62)/63))
				}
			}
		}
	}
	if f := sids["effects"]; f != nil {
		for i, e := range b.Effects {
			p, err := emu.NewPlayer(f, i, sid.MOS8580, sid.PAL, 0)
			if err != nil {
				return out, err
			}
			for range e.Frames() + 2 {
				if err := p.Frame(); err != nil {
					return out, fmt.Errorf("effect %q: %w", e.Name, err)
				}
			}
			if p.SID.Reg[18] != 0 {
				return out, fmt.Errorf("effect %q does not end", e.Name)
			}
		}
		out = append(out, fmt.Sprintf("effects: all %d play and end", len(b.Effects)))
	}
	if f := sids["samples"]; f != nil {
		for i, c := range b.Samples.Clips {
			p, err := emu.NewPlayer(f, i, sid.MOS8580, sid.PAL, 0)
			if err != nil {
				return out, err
			}
			n, first, last := 0, 0, 0
			p.OnWrite = func(cycle, reg int, v byte) {
				if reg == 0x18 && (n > 0 || v == 8) { // 8 is the level it starts from
					if n++; n == 1 {
						first = cycle
					}
					last = cycle
				}
			}
			want := float64(c.Samples) / float64(b.Samples.Rate)
			for range int((want+.1)*sid.PAL.FrameRate()) + 1 {
				if err := p.Frame(); err != nil {
					return out, fmt.Errorf("clip %q: %w", c.Name, err)
				}
			}
			if got := float64(last-first) / sid.PAL.Clock(); math.Abs(got-want) > want*.005+.01 {
				return out, fmt.Errorf("clip %q takes %.2f s instead of %.2f: the C64 cannot keep up", c.Name, got, want)
			}
		}
		out = append(out, fmt.Sprintf("samples: all %d clips play at the right speed, also with the screen on", len(b.Samples.Clips)))
	}
	return out, nil
}
