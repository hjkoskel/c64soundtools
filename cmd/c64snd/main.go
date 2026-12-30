// Command c64snd converts music and sounds for the Commodore 64. It is a thin layer over the
// package github.com/hjkoskel/c64soundtools, which does all the work.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	snd "github.com/hjkoskel/c64soundtools"
	"github.com/hjkoskel/c64soundtools/emit"
	"github.com/hjkoskel/c64soundtools/midi"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/sfx"
	"github.com/hjkoskel/c64soundtools/sid"
)

const usage = `c64snd converts music and sounds for the Commodore 64.

One file at a time:
  c64snd inspect    FILE...               show what is in files and how large they would become
  c64snd music      FILE -o OUT           tune from mod, s3m, mid, or from a recording
  c64snd sfx        FILE -o OUT           sound effect that comes close to a recording
  c64snd digi       FILE... -o OUT        samples
  c64snd transcribe FILE -o OUT.mid       notes of any music as MIDI, to look at and correct
  c64snd render     FILE -o OUT.wav       listen to a .sid file or an effect (.toml)

All sounds of a game:
  c64snd init       FILE...               write c64snd.toml with a first guess, to be edited
  c64snd build      [c64snd.toml]         convert everything in it, and check it
  c64snd check      [c64snd.toml]         the same without writing files
  c64snd player     -o DIR                write the 6502 players (ca65) and their C header

OUT can be .s (ca65), .asm (see -asm), .h, .bin, .sid, .prg, .wav or, for an effect, .toml.
-o can be given more than once. -start 1400ms -end 3s picks a part of a recording. c64snd COMMAND -h shows the options of a command.
`

type command func(args []string) error

func main() {
	commands := map[string]command{"inspect": inspect, "music": music, "sfx": effect, "digi": samples,
		"transcribe": transcribe, "render": render, "init": initProject, "build": func(a []string) error { return build(a, true) },
		"check": func(a []string) error { return build(a, false) }, "player": writePlayer}
	if len(os.Args) < 2 || os.Args[1] == "-h" || os.Args[1] == "--help" || os.Args[1] == "help" {
		fmt.Print(usage)
		return
	}
	run, ok := commands[os.Args[1]]
	if !ok {
		fmt.Fprintf(os.Stderr, "c64snd: there is no command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	if err := run(os.Args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "c64snd:", err)
		os.Exit(1)
	}
}

// list is a flag that can be given more than once.
type list []string

func (l *list) String() string     { return strings.Join(*l, " ") }
func (l *list) Set(s string) error { *l = append(*l, s); return nil }

// parse allows flags after file names, too.
func parse(f *flag.FlagSet, args []string) ([]string, error) {
	f.SetOutput(os.Stderr)
	var files []string
	for {
		if err := f.Parse(args); err != nil {
			return nil, err
		}
		if f.NArg() == 0 {
			return files, nil
		}
		files = append(files, f.Arg(0))
		args = f.Args()[1:]
	}
}

func one(files []string, what string) (string, error) {
	if len(files) != 1 {
		return "", fmt.Errorf("give one file: %s", what)
	}
	return files[0], nil
}

// progress shows a line that is rewritten, if someone is watching.
func progress(file string, done float64) {
	if s, err := os.Stderr.Stat(); err != nil || s.Mode()&os.ModeCharDevice == 0 {
		return
	}
	if done >= 1 {
		fmt.Fprint(os.Stderr, "\r\033[K")
		return
	}
	fmt.Fprintf(os.Stderr, "\r\033[K%s: %.0f %%", file, 100*done)
}

// inputs are the files that were read. They are never overwritten.
var inputs []os.FileInfo

func read(name string) ([]byte, error) {
	if st, err := os.Stat(name); err == nil {
		inputs = append(inputs, st)
	}
	return os.ReadFile(name)
}

func write(name string, data []byte) error {
	if st, err := os.Stat(name); err == nil {
		for _, in := range inputs {
			if os.SameFile(st, in) {
				return fmt.Errorf("%s was just read; writing would destroy it, so give another name", name)
			}
		}
	}
	if name == "-" {
		_, err := os.Stdout.Write(data)
		return err
	}
	if err := os.WriteFile(name, data, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "%s: %d bytes\n", name, len(data))
	return nil
}

func inspect(args []string) error {
	files, err := parse(flag.NewFlagSet("inspect", flag.ContinueOnError), args)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("give files to look at")
	}
	for _, f := range files {
		d, err := read(f)
		if err != nil {
			return err
		}
		s, err := snd.Inspect(d)
		if err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		if len(files) > 1 {
			fmt.Printf("%s\n", f)
		}
		fmt.Println(s)
	}
	return nil
}

// target are the flags that say what to write.
type target struct {
	out  list
	asm  string
	chip string
	ntsc bool
	song int
}

func (t *target) flags(f *flag.FlagSet) {
	f.Var(&t.out, "o", "file to write; may be repeated")
	f.StringVar(&t.asm, "asm", "64tass", "assembler for .asm files: 64tass, acme, kickass or ca65")
	t.sound(f)
}

// part adds the flags that pick a part of a recording.
func part(f *flag.FlagSet, r *pcm.Range) {
	f.Var(&r.Start, "start", "recordings: begin at this `time`, such as 1400ms, 2.5s or 1m10s")
	f.Var(&r.End, "end", "recordings: stop at this `time`, also counted from the beginning of the file")
}

func (t *target) sound(f *flag.FlagSet) {
	f.StringVar(&t.chip, "sid", "6581", "chip for .wav files: 6581 or 8580")
	f.BoolVar(&t.ntsc, "ntsc", false, "NTSC machine for .wav files")
	f.IntVar(&t.song, "song", 1, "song for .wav and .prg files")
}

func (t *target) machine() (sid.Chip, sid.System, error) {
	sys := sid.PAL
	if t.ntsc {
		sys = sid.NTSC
	}
	switch t.chip {
	case "6581":
		return sid.MOS6581, sys, nil
	case "8580":
		return sid.MOS8580, sys, nil
	}
	return 0, 0, fmt.Errorf("there is no SID %q, only 6581 and 8580", t.chip)
}

// convert builds a project with one thing in it and writes it in the forms asked for.
func (t *target) convert(p *snd.Project, name string) error {
	chip, sys, err := t.machine()
	if err != nil {
		return err
	}
	b, err := p.Build(read, progress)
	if err != nil {
		return err
	}
	report := func() {
		for _, n := range b.Notes {
			fmt.Fprintln(os.Stderr, n)
		}
	}
	if len(t.out) == 0 {
		report()
		return errors.New("nothing written; say where with -o")
	}
	form := snd.Form{Assembler: emit.Dialect(t.asm), Label: name, Song: t.song - 1, Chip: chip, System: sys}
	for _, o := range t.out {
		data, err := b.Export(filepath.Ext(o), form)
		if err != nil {
			return fmt.Errorf("%s: %w", o, err)
		}
		if err := write(o, data); err != nil {
			return err
		}
	}
	report()
	return nil
}

func label(file string) string {
	b := filepath.Base(file)
	return strings.TrimSuffix(b, filepath.Ext(b))
}

func music(args []string) error {
	f := flag.NewFlagSet("music", flag.ContinueOnError)
	var t target
	var u snd.Tune
	t.flags(f)
	f.StringVar(&u.Reduce, "reduce", "", "way to fit into three voices: melody-bass-arp (default), melody-bass-drums, melody-bass-harmony, fixed, dynamic")
	f.IntVar(&u.Voices, "voices", 3, "voices to use; 2 leaves voice 2 to sound effects")
	f.IntVar(&u.Transpose, "transpose", 0, "semitones")
	f.BoolVar(&u.Loop, "loop", false, "start again at the end")
	f.BoolVar(&u.NoDrums, "nodrums", false, "leave the drums out")
	f.BoolVar(&u.Steady, "steady", false, "one tempo for the whole tune, the average")
	f.IntVar(&u.Grid, "grid", 0, "source ticks per tick of the tune; found if not given")
	f.IntVar(&u.First, "first", 0, "modules: first position to play")
	f.IntVar(&u.Last, "last", 0, "modules: position before which to stop")
	part(f, &u.Range)
	f.Float64Var(&u.BPM, "bpm", 0, "recordings: the tempo, if you know it")
	f.BoolVar(&u.Free, "free", false, "recordings: keep the timing as played")
	f.Float64Var(&u.Threshold, "threshold", .3, "recordings: how sure a note must be, 0 to 1; lower finds more notes, also wrong ones")
	f.BoolVar(&u.KeepPitch, "keeppitch", false, "do not move parts by octaves")
	files, err := parse(f, args)
	if err != nil {
		return err
	}
	if u.File, err = one(files, "mod, s3m, mid, or a recording"); err != nil {
		return err
	}
	u.Name = label(u.File)
	return t.convert(&snd.Project{Title: u.Name, Tunes: []snd.Tune{u}}, u.Name)
}

func effect(args []string) error {
	f := flag.NewFlagSet("sfx", flag.ContinueOnError)
	var t target
	var e snd.Effect
	t.flags(f)
	part(f, &e.Range)
	f.StringVar(&e.Preset, "preset", "", "start from a ready-made effect instead of a file: "+presets())
	f.IntVar(&e.Fit, "fit", 2, "use up to this many segments, 1 to 4")
	prio := f.Int("priority", 50, "0 to 255; an effect does not stop one with a higher priority")
	files, err := parse(f, args)
	if err != nil {
		return err
	}
	if e.Preset == "" {
		if e.File, err = one(files, "a recording or an effect (.toml)"); err != nil {
			return err
		}
	}
	f.Visit(func(g *flag.Flag) {
		if g.Name == "priority" {
			e.Priority = prio
		}
	})
	e.Name = label(e.File + e.Preset)
	return t.convert(&snd.Project{Title: e.Name, Effects: []snd.Effect{e}}, e.Name)
}

func presets() string {
	var n []string
	for _, e := range sfx.Presets {
		n = append(n, e.Name)
	}
	return strings.Join(n, ", ")
}

func samples(args []string) error {
	f := flag.NewFlagSet("digi", flag.ContinueOnError)
	var t target
	var s snd.Samples
	t.flags(f)
	var r pcm.Range
	part(f, &r)
	f.StringVar(&s.Codec, "codec", "", "pcm4, vq or step2; chosen if not given")
	f.IntVar(&s.Rate, "rate", 0, "samples per second")
	f.IntVar(&s.Length, "length", 0, "vq: samples per byte")
	f.IntVar(&s.Budget, "budget", 0, "bytes for all clips together")
	files, err := parse(f, args)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("give recordings")
	}
	for _, x := range files {
		s.Clips = append(s.Clips, snd.Clip{File: x, Range: r})
	}
	name := "samples"
	if len(files) == 1 {
		name = label(files[0])
	}
	return t.convert(&snd.Project{Title: name, Samples: &s}, name)
}

func transcribe(args []string) error {
	f := flag.NewFlagSet("transcribe", flag.ContinueOnError)
	var out string
	var o snd.ReadOptions
	f.StringVar(&out, "o", "", "MIDI file to write")
	part(f, &o.Part)
	f.Float64Var(&o.Notes.BPM, "bpm", 0, "the tempo, if you know it")
	f.BoolVar(&o.Notes.Free, "free", false, "keep the timing as played")
	f.Float64Var(&o.Notes.Threshold, "threshold", .3, "how sure a note must be, 0 to 1")
	files, err := parse(f, args)
	if err != nil {
		return err
	}
	in, err := one(files, "a recording, or any other music")
	if err != nil {
		return err
	}
	if out == "" {
		return errors.New("say where to write the MIDI file with -o")
	}
	d, err := read(in)
	if err != nil {
		return err
	}
	o.Progress = func(x float64) { progress(in, x) }
	sc, rep, err := snd.ReadMusic(d, o)
	if err != nil {
		return fmt.Errorf("%s: %w", in, err)
	}
	if rep != nil {
		fmt.Fprintln(os.Stderr, snd.DescribeNotes(*rep))
	}
	m, err := midi.Write(sc)
	if err != nil {
		return err
	}
	return write(out, m)
}
