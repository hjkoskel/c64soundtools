package c64soundtools_test

import (
	"bytes"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	snd "github.com/hjkoskel/c64soundtools"
	"github.com/hjkoskel/c64soundtools/dsp"
	"github.com/hjkoskel/c64soundtools/midi"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/player"
	"github.com/hjkoskel/c64soundtools/score"
	"github.com/hjkoskel/c64soundtools/sfx"
	"github.com/hjkoskel/c64soundtools/sid"
	"github.com/hjkoskel/c64soundtools/tune"
)

// files are made here, so that the tests need nothing from outside.
func files(t testing.TB) map[string][]byte {
	s := &score.Score{Title: "Song", Beat: 24, Loop: -1, Tempo: []score.Tempo{{Tick: 0, Hz: 48}}, Tracks: []score.Track{{Name: "melody"}, {Name: "bass"}},
		Instruments: []score.Instrument{{Name: "melody", Program: 80}, {Name: "bass", Program: 33}}}
	for i := range 32 {
		s.Notes = append(s.Notes, score.Note{Track: 0, Ins: 0, Start: i * 12, End: i*12 + 11, Pitch: float64(60 + i*5%12), Vel: 1})
		if i%4 == 0 {
			s.Notes = append(s.Notes, score.Note{Track: 1, Ins: 1, Start: i * 12, End: i*12 + 40, Pitch: float64(36 + i%7), Vel: 1})
		}
	}
	s.End = 32 * 12
	s.Sort()
	m, err := midi.Write(s)
	if err != nil {
		t.Fatal(err)
	}
	voice := pcm.Sound{Rate: 11025, Samples: make([]float64, 8000)}
	for i := range voice.Samples {
		x := float64(i) / 11025
		voice.Samples[i] = .5 * math.Sin(2*math.Pi*200*x+3*math.Sin(30*x)) * math.Sin(12*x)
	}
	shot, _ := sfx.Preset("shot")
	return map[string][]byte{"music/song.mid": m, "voice.wav": voice.WAV(), "shot.wav": shot.Render(sid.PAL, 22050).WAV(),
		"hit.toml": []byte(snd.FormatEffect(sfx.Presets[3], false))}
}

func opener(f map[string][]byte) func(string) ([]byte, error) {
	return func(n string) ([]byte, error) {
		if d, ok := f[n]; ok {
			return d, nil
		}
		return nil, errors.New(n + " is missing")
	}
}

const project = `
title = "Test"
[output]
sid = true
prg = true
bin = true

[[tune]]
file = "music/song.mid"
loop = true
[tune.track.melody]
sound = "mine"
[tune.sound.mine]
wave = 0x20
ad = 0x09
sr = 0xA9

[[effect]]
name = "shot"
file = "shot.wav"
fit = 1
priority = 90
[[effect]]
name = "hit"
file = "hit.toml"
[[effect]]
name = "laser"
preset = "laser"
[[effect]]
name = "own"
[[effect.segment]]
wave = 0x40
ad = 0x08
sr = 0x00
freq = 0x2000
sweep = -100
pulse = 0x80
on = 10

[samples]
codec = "pcm4"
rate = 5000
[[samples.clip]]
file = "voice.wav"
`

func TestBuild(t *testing.T) {
	p, err := snd.ParseProject([]byte(project))
	if err != nil {
		t.Fatal(err)
	}
	f := files(t)
	b, err := p.Build(opener(f), nil)
	if err != nil {
		t.Fatal(err)
	}
	checks, err := b.Check()
	if err != nil {
		t.Fatal(err)
	}
	t.Log(strings.Join(append(b.Notes, checks...), "\n"))
	if b.Effects[0].Priority != 90 || b.Effects[1].Name != "hit" || len(b.Effects) != 4 {
		t.Errorf("%+v", b.Effects)
	}
	if !slices.ContainsFunc(b.Bank.Instruments, func(i tune.Instrument) bool { return i.Name == "mine" && i.Wave == sid.Saw|sid.Gate && i.SR == 0xA9 }) {
		t.Errorf("the project's own sound is not used: %+v", b.Bank.Instruments)
	}
	out, err := b.Files()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"sound.s", "sound.h", "music.sid", "effects.sid", "samples.sid", "music.prg", "music.bin", "effects.bin", "samples.bin"} {
		if len(out[n]) == 0 {
			t.Errorf("%s is missing", n)
		}
	}
	for _, n := range []string{"TUNE_SONG 0", "SFX_LASER 2", "CLIP_VOICE 0", "snd_music["} {
		if !strings.Contains(string(out["sound.h"]), n) {
			t.Errorf("sound.h has no %q", n)
		}
	}
	// the same again gives the same bytes
	p, _ = snd.ParseProject([]byte(project))
	b, err = p.Build(opener(f), nil)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := b.Files()
	for n := range out {
		if !bytes.Equal(out[n], again[n]) {
			t.Errorf("%s changes from build to build", n)
		}
	}
	linkWithC(t, out)
}

// linkWithC compiles a small game with cc65, if it is installed.
func linkWithC(t *testing.T, out map[string][]byte) {
	cl, err := exec.LookPath("cl65")
	if err != nil {
		t.Log("cc65 is not installed")
		return
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, player.Source()); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"sound.s", "sound.h"} {
		os.WriteFile(filepath.Join(dir, n), out[n], 0o644)
	}
	os.WriteFile(filepath.Join(dir, "main.c"), []byte(`#include "snd.h"
#include "sound.h"
void main(void) {
    snd_init(); mus_bank(snd_music); sfx_bank(snd_effects); digi_bank(snd_samples);
    mus_play(TUNE_SONG); mus_volume(15); snd_frame(); sfx_play(SFX_OWN); sfx_stop();
    if (!mus_playing) mus_stop();
    digi_play(CLIP_VOICE); while (digi_busy) ; digi_stop();
    if (snd_ntsc || snd_8580) return;
}
`), 0o644)
	c := exec.Command(cl, "-t", "c64", "-W", "error", "--asm-define", "SND_DIGI=1", "-o", "game.prg", "main.c", "sound.s", "snd.s", "digi.s")
	c.Dir = dir
	if o, err := c.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, o)
	}
}

// A game can have more than one project, each with its own names and segment.
func TestNamedOutput(t *testing.T) {
	build := func(output string) (map[string][]byte, *snd.Built, error) {
		p, err := snd.ParseProject([]byte("[output]\n" + output + `
[[tune]]
name = "song"
file = "music/song.mid"
`))
		if err != nil {
			t.Fatal(err)
		}
		b, err := p.Build(opener(files(t)), nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.Check(); err != nil {
			t.Fatal(err)
		}
		out, err := b.Files()
		return out, b, err
	}
	out, b, err := build("name = \"menu\"\nsegment = \"MENU\"\nno_parts = true\nsid = true")
	if err != nil {
		t.Fatal(err)
	}
	for n, want := range map[string]string{"menu.s": "menu_music", "menu.h": "menu_music["} {
		if !strings.Contains(string(out[n]), want) {
			t.Errorf("%s has no %s:\n%s", n, want, out[n])
		}
	}
	if s := string(out["menu.s"]); !strings.Contains(s, `.segment "MENU"`) || strings.Contains(s, "RODATA") || strings.Contains(s, "snd_music") {
		t.Errorf("menu.s:\n%.300s", s)
	}
	if len(out["menu_music.sid"]) == 0 || len(out["sound.s"]) != 0 {
		t.Error("the files have other names")
	}
	if !slices.Contains(b.Bank.Spare(), "MUS_PARTS") {
		t.Errorf("the tune still has parts: %v", b.Bank.Spare())
	}
	for _, n := range []string{"../menu", "a/b", ".."} {
		if _, _, err := build("name = '" + n + "'"); err == nil {
			t.Errorf("%q is taken as a name", n)
		}
	}
}

func TestDraftCanBeBuilt(t *testing.T) {
	f := files(t)
	s, err := snd.Draft([]snd.Input{{Name: "music/song.mid", Data: f["music/song.mid"]}, {Name: "voice.wav", Data: f["voice.wav"]}, {Name: "shot.wav", Data: f["shot.wav"], As: "effect"}})
	if err != nil {
		t.Fatal(err)
	}
	// the settings that are only shown must be right, too
	var on []string
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "#[") || strings.HasPrefix(l, "#role") || strings.HasPrefix(l, "#transpose") || strings.HasPrefix(l, "#reduce") || strings.HasPrefix(l, "#start") || strings.HasPrefix(l, "#end") {
			l = l[1:]
		}
		on = append(on, l)
	}
	for _, x := range []string{s, strings.Join(on, "\n")} {
		p, err := snd.ParseProject([]byte(x))
		if err != nil {
			t.Fatalf("%v\n%s", err, x)
		}
		if _, err := p.Build(opener(f), nil); err != nil {
			t.Fatalf("%v\n%s", err, x)
		}
	}
}

// TestPart picks parts of one recording that has a different tone in every second.
func TestPart(t *testing.T) {
	tones := []float64{300, 900, 500}
	s := pcm.Sound{Rate: 11025, Samples: make([]float64, 3*11025)}
	for i := range s.Samples {
		s.Samples[i] = .7 * math.Sin(2*math.Pi*tones[i/11025]*float64(i)/11025)
	}
	open := opener(map[string][]byte{"tones.wav": s.WAV()})
	p, err := snd.ParseProject([]byte(`
[samples]
codec = "pcm4"
rate = 6000
[[samples.clip]]
name = "second"
file = "tones.wav"
start = "1100ms"
end = "1.6s"
[[samples.clip]]
name = "last"
file = "tones.wav"
start = "2s"
[[effect]]
name = "high"
file = "tones.wav"
start = "1s"
end = "1300ms"
fit = 1
`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.Build(open, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct{ hz, sec float64 }{{900, .5}, {500, 1}} {
		l := b.Samples.Levels(i)
		x := make([]float64, 2048)
		for k := range x {
			x[k] = float64(l[k+200]) - 7.5
		}
		hz, _ := dsp.Pitch(x, 6000, 100, 1500)
		if sec := float64(len(l)) / 6000; math.Abs(hz/want.hz-1) > .01 || math.Abs(sec-want.sec) > .02 {
			t.Errorf("clip %d has %.0f Hz for %.2f s, want %.0f Hz for %.1f s", i, hz, sec, want.hz, want.sec)
		}
	}
	high := b.Effects[0]
	if hz := sid.RegHz(high.Segments[0].Freq, sid.PAL); math.Abs(math.Remainder(math.Log2(hz/900), 1)) > .06 || high.Seconds() > .6 {
		t.Errorf("the effect starts at %.0f Hz and lasts %.2f s", hz, high.Seconds())
	}
}

func TestMistakes(t *testing.T) {
	for text, want := range map[string]string{
		"":                              "empty",
		"titel = \"x\"":                 "titel",
		"[[tune]]\nfile = 3":            "",
		"[[tune]]\nfile = \"no.mid\"":   "no.mid",
		"[[tune]]\nfile = \"hit.toml\"": "not music",
		"[[effect]]\nname = \"x\"":      "needs",
		"[[tune]]\nfile = \"music/song.mid\"\nstart = \"1s\"":                  "only for recordings",
		"[[effect]]\npreset = \"laser\"\nend = \"1s\"":                         "only for recordings",
		"[[effect]]\nfile = \"hit.toml\"\nend = \"1s\"":                        "only for recordings",
		"[[effect]]\nfile = \"voice.wav\"\nstart = 1400":                       "unit",
		"[[effect]]\nfile = \"voice.wav\"\nstart = \"1400\"":                   "unit",
		"[[effect]]\nfile = \"voice.wav\"\nstart = \"5s\"":                     "0.73 s long",
		"[samples]\n[[samples.clip]]\nfile = \"voice.wav\"\nstart = \"5s\"":    "0.73 s long",
		"[[effect]]\npreset = \"x\"":                                           "preset",
		"[samples]\ncodec = \"mp3\"\n[[samples.clip]]\nfile = \"voice.wav\"":   "codec",
		"[samples]\nbudget = 100\n[[samples.clip]]\nfile = \"voice.wav\"":      "fit",
		"[[tune]]\nfile = \"music/song.mid\"\nreduce = \"x\"":                  "reduce",
		"[[tune]]\nfile = \"music/song.mid\"\n[tune.track.1]\nrole = \"boss\"": "boss",
	} {
		p, err := snd.ParseProject([]byte(text))
		if err == nil {
			_, err = p.Build(opener(files(t)), nil)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gives %v, want something about %q", text, err, want)
		}
	}
}

func TestInspect(t *testing.T) {
	for n, d := range files(t) {
		s, err := snd.Inspect(d)
		if strings.HasSuffix(n, ".toml") {
			if err == nil {
				t.Error("a text file was accepted")
			}
			continue
		}
		if err != nil || len(s) < 40 {
			t.Errorf("%s: %q %v", n, s, err)
		}
	}
}
