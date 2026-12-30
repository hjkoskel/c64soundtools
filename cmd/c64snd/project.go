package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	snd "github.com/hjkoskel/c64soundtools"
	"github.com/hjkoskel/c64soundtools/emu"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/player"
	"github.com/hjkoskel/c64soundtools/psid"
)

const projectFile = "c64snd.toml"

func render(args []string) error {
	f := flag.NewFlagSet("render", flag.ContinueOnError)
	var t target
	var out string
	t.sound(f)
	f.StringVar(&out, "o", "", "WAV file to write")
	sec := f.Float64("seconds", 60, "how long to play a .sid file")
	files, err := parse(f, args)
	if err != nil {
		return err
	}
	in, err := one(files, "a .sid file or an effect (.toml)")
	if err != nil {
		return err
	}
	if out == "" {
		return errors.New("say where to write the WAV file with -o")
	}
	chip, sys, err := t.machine()
	if err != nil {
		return err
	}
	d, err := read(in)
	if err != nil {
		return err
	}
	var s pcm.Sound
	if snd.KindOf(d) == snd.SID {
		p, err := psid.Parse(d)
		if err != nil {
			return err
		}
		if t.song < 1 || t.song > p.Songs {
			return fmt.Errorf("there are %d songs, no song %d", p.Songs, t.song)
		}
		if s, err = emu.Render(p, t.song-1, chip, sys, 44100, *sec); err != nil {
			return err
		}
	} else {
		e, err := snd.ParseEffect(d)
		if err != nil {
			return fmt.Errorf("%s: %w", in, err)
		}
		s = e.Render(sys, 44100)
		for i := range s.Samples { // alone at full level it would be louder than any tune
			s.Samples[i] *= .5
		}
	}
	return write(out, s.WAV())
}

func initProject(args []string) error {
	f := flag.NewFlagSet("init", flag.ContinueOnError)
	out := f.String("o", projectFile, "project file to write")
	as := f.String("as", "", "what recordings become: tune, effect or sample; if not given, sample up to 20 s and tune above")
	var effects list
	f.Var(&effects, "effect", "recording that becomes a sound effect; may be repeated")
	force := f.Bool("f", false, "replace an existing project file")
	files, err := parse(f, args)
	if err != nil {
		return err
	}
	plain := len(files)
	files = append(files, effects...)
	if len(files) == 0 {
		return errors.New("give music and sound files")
	}
	if _, err := os.Stat(*out); err == nil && !*force {
		return fmt.Errorf("%s is there already; use -f to replace it or -o for another name", *out)
	}
	dir, err := filepath.Abs(filepath.Dir(*out))
	if err != nil {
		return err
	}
	var in []snd.Input
	for i, x := range files {
		d, err := read(x)
		if err != nil {
			return err
		}
		kind := *as
		if i >= plain {
			kind = "effect"
		}
		if abs, err := filepath.Abs(x); err == nil { // names in the file count from its folder
			if rel, err := filepath.Rel(dir, abs); err == nil {
				x = rel
			}
		}
		in = append(in, snd.Input{Name: filepath.ToSlash(x), Data: d, As: kind})
	}
	s, err := snd.Draft(in)
	if err != nil {
		return err
	}
	return write(*out, []byte(s))
}

func build(args []string, save bool) error {
	f := flag.NewFlagSet("build", flag.ContinueOnError)
	files, err := parse(f, args)
	if err != nil {
		return err
	}
	name := projectFile
	if len(files) > 0 {
		if name, err = one(files, "the project file"); err != nil {
			return err
		}
	}
	d, err := read(name)
	if errors.Is(err, fs.ErrNotExist) && len(files) == 0 {
		return fmt.Errorf("there is no %s here; c64snd init makes one", projectFile)
	} else if err != nil {
		return err
	}
	p, err := snd.ParseProject(d)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	dir := filepath.Dir(name)
	b, err := p.Build(func(x string) ([]byte, error) {
		if !filepath.IsAbs(x) {
			x = filepath.Join(dir, filepath.FromSlash(x))
		}
		return read(x)
	}, progress)
	if err != nil {
		return err
	}
	out, err := b.Files()
	if err != nil {
		return err
	}
	for _, n := range b.Notes {
		fmt.Println(n)
	}
	if n := b.Bank.Spare(); b.Music != nil && len(n) > 0 {
		fmt.Printf("music: these switches of the player can be 0 to save memory: %s\n", strings.Join(n, " "))
	}
	checks, err := b.Check()
	for _, c := range checks {
		fmt.Println("checked:", c)
	}
	if err != nil {
		return err
	}
	if !save {
		return nil
	}
	to := filepath.Join(dir, filepath.FromSlash(p.Output.Dir))
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	var names []string
	for n := range out {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		if err := write(filepath.Join(to, n), out[n]); err != nil {
			return err
		}
	}
	return nil
}

func writePlayer(args []string) error {
	f := flag.NewFlagSet("player", flag.ContinueOnError)
	dir := f.String("o", "", "folder to write to")
	if _, err := parse(f, args); err != nil {
		return err
	}
	if *dir == "" {
		return errors.New("say where with -o")
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		return err
	}
	src := player.Source()
	return fs.WalkDir(src, ".", func(n string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		d, err := fs.ReadFile(src, n)
		if err != nil {
			return err
		}
		return write(filepath.Join(*dir, n), d)
	})
}
