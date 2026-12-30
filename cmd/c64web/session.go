// Command c64web is the converter behind the web page (index.html), as WebAssembly. web/build.sh
// builds it.
package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"

	snd "github.com/hjkoskel/c64soundtools"
	"github.com/hjkoskel/c64soundtools/arrange"
	"github.com/hjkoskel/c64soundtools/emit"
	"github.com/hjkoskel/c64soundtools/module"
	"github.com/hjkoskel/c64soundtools/notes"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/player"
	"github.com/hjkoskel/c64soundtools/score"
	"github.com/hjkoskel/c64soundtools/sfx"
	"github.com/hjkoskel/c64soundtools/sid"
)

// session is the file a page has open and what was last made of it. It knows nothing of browsers.
type session struct {
	name  string
	data  []byte
	kind  snd.Kind
	sound pcm.Sound

	// the notes of a module or MIDI file, or those found in a recording. That takes long, so they
	// are kept while only the arrangement changes
	readAs string
	score  *score.Score
	report *notes.Report // for a recording

	label string
	built *snd.Built
}

// opened tells the page about a file.
type opened struct {
	Kind    string  `json:"kind"` // module, midi or sound
	Seconds float64 `json:"seconds"`
	Rate    int     `json:"rate"`
	Text    string  `json:"text"` // what is in a module or MIDI file

	Loops     bool `json:"loops"`     // the song goes back to an earlier place
	Tempos    int  `json:"tempos"`    // changes of the tempo
	Steady    bool `json:"steady"`    // they are those of a performance: one tempo is better
	Positions int  `json:"positions"` // of a module
}

func (s *session) open(name string, data []byte) (opened, error) {
	*s = session{}
	n := session{name: path.Base(name), data: data, kind: snd.KindOf(data)}
	o := opened{Kind: string(n.kind)}
	switch n.kind {
	case snd.Sound:
		var err error
		if n.sound, err = pcm.Decode(data); err != nil {
			return o, err
		}
		o.Seconds, o.Rate = n.sound.Seconds(), n.sound.Rate
	case snd.Module, snd.MIDI:
		if err := n.read(options{}, nil); err != nil {
			return o, err
		}
		sc := n.score
		o.Seconds, o.Loops, o.Tempos, o.Steady = sc.Seconds(sc.End), sc.Loop >= 0, len(sc.Tempo)-1, arrange.Played(sc)
		var err error
		if n.kind == snd.Module {
			if o.Positions, err = module.Positions(data); err != nil {
				return o, err
			}
		}
		if o.Text, err = snd.Inspect(data); err != nil {
			return o, err
		}
	case snd.SID:
		return o, errors.New("this is a .sid file, which a C64 can play already")
	default:
		return o, errUnknown
	}
	*s = n
	return o, nil
}

// reading names what the notes depend on.
func (s *session) reading(o options) string {
	if s.kind == snd.Sound {
		return fmt.Sprint(o.Range, o.BPM, o.Free, o.Threshold)
	}
	return fmt.Sprint(o.First, o.Last)
}

// read finds the notes, if that is not done yet.
func (s *session) read(o options, progress func(float64)) error {
	as := s.reading(o)
	if s.score != nil && s.readAs == as {
		return nil
	}
	sc, rep, err := snd.ReadMusic(s.data, snd.ReadOptions{Module: module.Options{First: o.First, Last: o.Last}, Part: o.Range,
		Notes: notes.Options{BPM: o.BPM, Free: o.Free, Threshold: o.Threshold}, Progress: progress})
	if err != nil {
		return err
	}
	s.readAs, s.score, s.report = as, sc, rep
	return nil
}

var errUnknown = errors.New("this is not a sound or music file that can be read")

// options are the settings of the form.
type options struct {
	As   string `json:"as"` // samples, effect or music
	Name string `json:"name"`
	pcm.Range

	Codec  string `json:"codec"`
	Rate   int    `json:"rate"`
	Length int    `json:"length"`
	Budget int    `json:"budget"`

	Fit      int `json:"fit"`
	Priority int `json:"priority"`

	arrange.Options         // for music; its Name is not used
	First           int     `json:"first"`
	Last            int     `json:"last"`
	BPM             float64 `json:"bpm"`
	Free            bool    `json:"free"`
	Threshold       float64 `json:"threshold"`

	Segment string `json:"segment"`
	NoParts bool   `json:"no_parts"`
}

// plan is what the page shows in its table of tracks: every part of the music and what would become
// of it with the options.
type plan struct {
	By     string    `json:"by"` // what the table lists and the options call them: track or instrument
	Rows   []planRow `json:"rows"`
	Sounds []string  `json:"sounds"` // all that can be chosen
	Drums  bool      `json:"drums"`
	Grid   int       `json:"grid"` // 0 if it is not known yet, and so are the next three
	Finest int       `json:"finest"`
	Hz     float64   `json:"hz"`
	Beat   int       `json:"beat"`
	Wrong  string    `json:"wrong"` // about the grid
}

type planRow struct {
	Key       string         `json:"key"` // in the options
	Name      string         `json:"name"`
	Notes     int            `json:"notes"` // 0 if nobody has listened yet
	Low       string         `json:"low"`
	High      string         `json:"high"`
	Role      arrange.Role   `json:"role"`
	Plays     []arrange.Role `json:"plays"`
	Sounds    []string       `json:"sounds"`
	Drum      string         `json:"drum"`
	Transpose int            `json:"transpose"`
	Voice     int            `json:"voice"`
}

func (s *session) plan(o options) (plan, error) {
	p := plan{By: "track", Sounds: arrange.SoundNames()}
	sc, known := s.score, true
	switch {
	case s.data == nil:
		return p, errNoFile
	case s.kind == snd.Sound:
		if known = sc != nil && s.readAs == s.reading(o); !known { // the parts are always the same
			sc = &score.Score{End: 1, Loop: -1, Tempo: []score.Tempo{{Hz: 1}}}
			for i, n := range notes.Tracks {
				sc.Tracks = append(sc.Tracks, score.Track{Name: n})
				sc.Instruments = append(sc.Instruments, score.Instrument{Name: n, Program: -1})
				sc.Notes = append(sc.Notes, score.Note{Track: i, Ins: i, End: 1, Pitch: 60})
			}
			o.Grid = 1
		}
	default:
		if err := s.read(o, nil); err != nil {
			return p, err
		}
		sc = s.score
	}
	x, err := arrange.MakePlan(sc, o.Options)
	if err != nil && x.Grid == 0 {
		return p, err
	}
	if known {
		p.Grid, p.Finest, p.Hz, p.Beat = x.Grid, x.Finest, x.TickHz, sc.Beat
		if err != nil {
			p.Wrong = strings.TrimPrefix(err.Error(), "arrange: ")
		}
	}
	p.Drums = x.Drums
	infos := map[int]snd.PartInfo{}
	for _, i := range snd.Parts(sc) {
		infos[i.Ins] = i
		if !i.ByTrack {
			p.By = "instrument"
		}
	}
	for _, q := range x.Parts {
		i := infos[q.Ins]
		r := planRow{Key: fmt.Sprint(i.Number), Name: i.Name, Role: q.Role, Plays: q.Plays, Sounds: q.Sounds, Drum: q.Drum, Transpose: q.Transpose, Voice: q.Voice}
		if known {
			r.Notes = i.Notes
			if q.Role != arrange.Drums {
				r.Low, r.High = i.Low, i.High
			}
		}
		p.Rows = append(p.Rows, r)
	}
	return p, nil
}

var errNoFile = errors.New("there is no file")

// result tells the page what came out.
type result struct {
	Bytes int      `json:"bytes"` // on the C64, without the player
	Notes []string `json:"notes"`
	Usage string   `json:"usage"` // a small C program
	Build string   `json:"build"` // and the command to compile it
	Spare string   `json:"spare"` // what to add to the command to leave out parts of the player
}

// convert makes one thing of the open file. When progress returns false, the search for a sound
// effect ends with the best one so far; other conversions go on.
func (s *session) convert(o options, progress func(float64) bool) (result, error) {
	if s.data == nil {
		return result{}, errNoFile
	}
	s.built = nil
	if o.Name = strings.TrimSpace(o.Name); o.Name == "" {
		o.Name = strings.TrimSuffix(s.name, path.Ext(s.name))
	}
	p := &snd.Project{Title: o.Name, Output: snd.Output{Segment: o.Segment, NoParts: o.NoParts}}
	var say []string
	switch o.As {
	case "samples":
		if s.kind != snd.Sound {
			return result{}, errors.New("only recordings can become samples")
		}
		p.Samples = &snd.Samples{Codec: o.Codec, Rate: o.Rate, Length: o.Length, Budget: o.Budget, Clips: []snd.Clip{{Name: o.Name, File: s.name, Range: o.Range}}}
	case "effect":
		if s.kind != snd.Sound {
			return result{}, errors.New("only recordings can become sound effects")
		}
		part, err := s.sound.Cut(o.Range)
		if err != nil {
			return result{}, err
		}
		e := snd.Effect{Name: o.Name, Range: o.Range, Fit: o.Fit}
		best, rep, err := sfx.Fit(part, e.FitOptions(part), func(d float64, _ sfx.Effect) bool { return progress(d) })
		if err != nil {
			return result{}, err
		}
		say = append(say, fmt.Sprintf("%.1f dB from the recording (below 6 is close)", rep.Distance))
		p.Effects = []snd.Effect{{Name: o.Name, Priority: &o.Priority, Segments: best.Segments}}
	case "music":
		if err := s.read(o, func(d float64) { progress(d) }); err != nil {
			return result{}, err
		}
		t := snd.Tune{File: s.name, Score: s.score, Options: o.Options}
		t.Name = o.Name
		if s.kind == snd.Sound {
			say = append(say, snd.DescribeNotes(*s.report))
		} else if n := len(s.score.Tempo) - 1; o.Steady && n > 0 {
			say = append(say, fmt.Sprintf("one steady tempo in place of the %d changes in the file (see Advanced)", n))
		}
		p.Tunes = []snd.Tune{t}
	default:
		return result{}, fmt.Errorf("a file can become samples, an effect or music, not %q", o.As)
	}
	b, err := p.Build(func(string) ([]byte, error) { return s.data, nil }, func(_ string, d float64) { progress(d) })
	if err != nil {
		return result{}, errors.New(strings.TrimPrefix(err.Error(), s.name+": "))
	}
	s.built, s.label = b, emit.Ident(o.Name)
	r := result{Bytes: len(b.Music) + len(b.Sfx) + len(b.Digi)}
	for _, n := range append(say, b.Notes...) {
		r.Notes = append(r.Notes, strings.TrimPrefix(n, s.name+": "))
	}
	r.Usage, r.Build = s.usage()
	if b.Music != nil {
		for i, n := range b.Bank.Spare() {
			if i > 0 {
				r.Spare += " "
			}
			r.Spare += "--asm-define " + n + "=0"
		}
	}
	return r, nil
}

func (s *session) form(f snd.Form) snd.Form {
	f.Label = s.label
	return f
}

func (s *session) export(ext string, f snd.Form) ([]byte, error) {
	if s.built == nil {
		return nil, errors.New("nothing is converted yet")
	}
	if ext == ".zip" {
		return s.zip(f)
	}
	return s.built.Export(ext, s.form(f))
}

func (s *session) listen(f snd.Form) (pcm.Sound, error) {
	if s.built == nil {
		return pcm.Sound{}, errors.New("nothing is converted yet")
	}
	return s.built.Listen(s.form(f), 44100)
}

// zip packs everything a program needs: the result in all forms, the players and their licence.
func (s *session) zip(f snd.Form) ([]byte, error) {
	exts := []string{".s", ".h", ".bin", ".sid", ".prg", ".wav"}
	if f.Assembler != "" && f.Assembler != emit.CA65 {
		exts = append(exts, ".asm")
	}
	if s.built.Sfx != nil {
		exts = append(exts, ".toml")
	}
	if s.built.Music != nil {
		exts = append(exts, ".mid")
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	add := func(name string, data []byte) error {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err == nil {
			_, err = w.Write(data)
		}
		return err
	}
	for _, x := range exts {
		d, err := s.built.Export(x, s.form(f))
		if err != nil {
			return nil, err
		}
		if err := add(s.label+x, d); err != nil {
			return nil, err
		}
	}
	c, build := s.usage()
	err := errors.Join(add("main.c", []byte("/* "+build+" */\n"+c)), add("LICENSE", []byte(snd.License)))
	src := player.Source()
	err = errors.Join(err, fs.WalkDir(src, ".", func(n string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		d, err := fs.ReadFile(src, n)
		if err != nil {
			return err
		}
		return add(path.Base(n), d)
	}), z.Close())
	return out.Bytes(), err
}

// usage is a program that plays the result, and how to compile it with cc65.
func (s *session) usage() (program, build string) {
	first := s.built.Unit().Consts[0].Name
	start, files := "", "snd.s"
	switch b := s.built; {
	case b.Music != nil:
		start = "mus_bank(" + s.label + ");\n    mus_play(" + first + ");"
	case b.Sfx != nil:
		start = "sfx_bank(" + s.label + ");\n    sfx_play(" + first + ");"
	default:
		start = "digi_bank(" + s.label + ");\n    digi_play(" + first + ");"
		files = "snd.s digi.s"
	}
	program = `#include "snd.h"
#include "` + s.label + `.h"

#define RASTER (*(volatile unsigned char *)0xD012)

void main(void) {
    snd_init();
    ` + start + `
    for (;;) {                  /* once per frame */
        while (RASTER != 100) ;
        snd_frame();
        while (RASTER == 100) ;
    }
}
`
	build = "cl65 -t c64 "
	if s.built.Digi != nil {
		build += "--asm-define SND_DIGI=1 "
	}
	return program, build + "-o game.prg main.c " + s.label + ".s " + files
}

// machine reads the choices for listening.
func machine(chip, system string) (c sid.Chip, s sid.System) {
	if chip == "8580" {
		c = sid.MOS8580
	}
	if system == "ntsc" {
		s = sid.NTSC
	}
	return c, s
}
