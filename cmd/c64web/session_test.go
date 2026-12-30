package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	snd "github.com/hjkoskel/c64soundtools"
	"github.com/hjkoskel/c64soundtools/arrange"
	"github.com/hjkoskel/c64soundtools/emit"
	"github.com/hjkoskel/c64soundtools/midi"
	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/score"
	"github.com/hjkoskel/c64soundtools/tune"
)

// recording is a tone that falls and fades.
func recording(seconds float64) []byte {
	s := pcm.Sound{Rate: 11025, Samples: make([]float64, int(11025*seconds))}
	for i := range s.Samples {
		x := float64(i) / 3000
		s.Samples[i] = .7 * math.Exp(-x) * math.Sin(400*x*(2-x/4))
	}
	return s.WAV()
}

func on(float64) bool { return true }

func files(t *testing.T, data []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		d, _ := io.ReadAll(r)
		m[f.Name] = string(d)
	}
	return m
}

func TestSamples(t *testing.T) {
	var s session
	o, err := s.open("dir/my boom.wav", recording(1))
	if err != nil || o.Kind != "sound" || o.Rate != 11025 || math.Abs(o.Seconds-1) > .001 {
		t.Fatal(o, err)
	}
	part := pcm.Range{Start: pcm.Time(200 * time.Millisecond), End: pcm.Time(700 * time.Millisecond)}
	r, err := s.convert(options{As: "samples", Range: part, Codec: "pcm4", Rate: 6000}, on)
	if err != nil {
		t.Fatal(err)
	}
	if r.Bytes < 1500 || r.Bytes > 1520 {
		t.Errorf("half a second at 6000 Hz takes %d bytes", r.Bytes)
	}
	z, err := s.export(".zip", snd.Form{Assembler: emit.ACME})
	if err != nil {
		t.Fatal(err)
	}
	m := files(t, z)
	for _, n := range []string{"my_boom.s", "my_boom.h", "my_boom.asm", "my_boom.bin", "my_boom.sid", "my_boom.prg", "my_boom.wav", "main.c", "snd.h", "snd.s", "digi.s", "LICENSE"} {
		if m[n] == "" {
			t.Errorf("%s is not in the zip", n)
		}
	}
	if len(m["my_boom.bin"]) != r.Bytes || !strings.Contains(m["LICENSE"], "MIT") {
		t.Error("the zip has something else in it")
	}
	// what the program uses must exist
	for _, w := range []string{"my_boom", "CLIP_MY_BOOM"} {
		if !strings.Contains(m["main.c"], w) || !strings.Contains(m["my_boom.h"], w) {
			t.Errorf("%s is not in both main.c and the header:\n%s\n%s", w, m["main.c"], m["my_boom.h"])
		}
	}
	if p, err := s.listen(snd.Form{}); err != nil || p.Seconds() < .7 || p.Seconds() > .9 {
		t.Error(p.Seconds(), err)
	}
}

func TestEffectStops(t *testing.T) {
	var s session
	if _, err := s.open("boom.wav", recording(.3)); err != nil {
		t.Fatal(err)
	}
	calls := 0
	r, err := s.convert(options{As: "effect", Name: "Big boom", Fit: 1, Priority: 7}, func(float64) bool { calls++; return calls < 3 })
	if err != nil {
		t.Fatal(err)
	}
	if calls > 10 || r.Bytes < 8 || r.Bytes > 40 {
		t.Errorf("%d calls, %d bytes", calls, r.Bytes)
	}
	d, err := s.export(".toml", snd.Form{})
	if err != nil {
		t.Fatal(err)
	}
	if e, err := snd.ParseEffect(d); err != nil || e.Priority != 7 {
		t.Errorf("%v\n%s", err, d)
	}
	if _, err := s.export(".mid", snd.Form{}); err == nil {
		t.Error("an effect was written as MIDI")
	}
}

func TestMusic(t *testing.T) {
	sc := &score.Score{Instruments: []score.Instrument{{Name: "lead"}}, End: 4 * 480, Tempo: []score.Tempo{{Hz: 960}}, Beat: 480, Loop: -1, Tracks: []score.Track{{Name: "lead"}}}
	for i := range 4 {
		sc.Notes = append(sc.Notes, score.Note{Start: i * 480, End: i*480 + 400, Pitch: float64(60 + i), Vel: .8})
	}
	data, err := midi.Write(sc)
	if err != nil {
		t.Fatal(err)
	}
	var s session
	o, err := s.open("song.mid", data)
	if err != nil || o.Kind != "midi" || o.Text == "" {
		t.Fatal(o, err)
	}
	if _, err := s.convert(options{As: "samples"}, on); err == nil {
		t.Error("MIDI became samples")
	}
	if _, err := s.export(".s", snd.Form{}); err == nil {
		t.Error("something was written though the conversion failed")
	}
	if _, err := s.convert(options{As: "music", Options: arrange.Options{Voices: 3}}, on); err != nil {
		t.Fatal(err)
	}
	z, err := s.export(".zip", snd.Form{})
	if err != nil {
		t.Fatal(err)
	}
	if m := files(t, z); m["song.mid"] == "" || !strings.Contains(m["main.c"], "mus_play(TUNE_SONG)") {
		t.Errorf("%v\n%s", slices.Sorted(maps.Keys(m)), m["main.c"])
	}
}

func TestOpenRefuses(t *testing.T) {
	var s session
	for _, d := range []string{"", "hello", "RIFF\x04\x00\x00\x00WAVE", "PSID"} {
		if _, err := s.open("x", []byte(d)); err == nil {
			t.Errorf("%q was opened", d)
		}
	}
	if _, err := s.convert(options{As: "samples"}, on); err == nil {
		t.Error("nothing was converted")
	}
}

// song is a MIDI file with a melody, a deep part and drums, and with a tempo as someone played it.
func song(t *testing.T) []byte {
	sc := &score.Score{End: 32 * 480, Beat: 480, Loop: -1}
	for i, n := range []string{"flute", "deep", "drums"} {
		sc.Tracks = append(sc.Tracks, score.Track{Name: n})
		sc.Instruments = append(sc.Instruments, score.Instrument{Name: n, Program: []int{73, 33, -1}[i]})
	}
	for i := range 32 {
		sc.Tempo = append(sc.Tempo, score.Tempo{Tick: i * 480, Hz: 960 + float64(i%3)*20})
		sc.Notes = append(sc.Notes, score.Note{Track: 0, Ins: 0, Start: i * 480, End: i*480 + 400, Pitch: float64(72 + i%5), Vel: .8},
			score.Note{Track: 1, Ins: 1, Start: i * 480, End: i*480 + 400, Pitch: float64(40 + i%3), Vel: .8},
			score.Note{Track: 2, Ins: 2, Start: i * 480, End: i*480 + 60, Pitch: 38, Vel: .8, Drum: score.Snare})
	}
	data, err := midi.Write(sc)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPlanAndTracks(t *testing.T) {
	var s session
	if _, err := s.plan(options{}); err == nil {
		t.Error("a plan without a file")
	}
	o, err := s.open("song.mid", song(t))
	if err != nil || !o.Steady || o.Loops || o.Tempos < 20 || o.Positions != 0 {
		t.Fatalf("%+v %v", o, err)
	}
	p, err := s.plan(options{})
	if err != nil {
		t.Fatal(err)
	}
	if p.By != "track" || len(p.Rows) != 3 || p.Grid == 0 || p.Finest == 0 || p.Hz == 0 || p.Beat != 480 || !p.Drums || p.Wrong != "" || len(p.Sounds) < 10 {
		t.Fatalf("%+v", p)
	}
	if r := p.Rows[0]; r.Key != "1" || r.Name != "flute" || r.Notes != 32 || r.Low != "C5" || r.High != "E5" || r.Sounds[0] != "soft" {
		t.Errorf("%+v", r)
	}
	if r := p.Rows[1]; r.Role != arrange.Bass {
		t.Errorf("%+v", r)
	}
	if r := p.Rows[2]; r.Role != arrange.Drums || r.Drum != "snare" || r.Low != "" {
		t.Errorf("%+v", r)
	}
	if p, err := s.plan(options{Options: arrange.Options{Grid: 1}}); err != nil || p.Wrong == "" || len(p.Rows) != 3 {
		t.Errorf("a grid that is too fine: %+v %v", p, err)
	}

	// the settings of the page, as it sends them
	var x options
	if err := json.Unmarshal([]byte(`{"as":"music","name":"My song","voices":3,"steady":true,"no_drums":true,"keep_pitch":true,"no_parts":true,"segment":"MENU",
		"hold":0.25,"grid":240,"track":{"1":{"role":"off"},"2":{"role":"lead","sound":"bell","transpose":12}}}`), &x); err != nil {
		t.Fatal(err)
	}
	r, err := s.convert(x, on)
	if err != nil {
		t.Fatal(err)
	}
	u := s.built.Bank.Tunes[0]
	low, n := 200, 0
	for v, l := range u.Voices {
		for _, e := range l {
			if e.Hz != 0 || e.Drum != 0 {
				t.Fatal("there are tempo changes or drums")
			}
			if e.Kind == tune.Note {
				low, n = min(low, e.Note), n+1
				if v != 0 || s.built.Bank.Instruments[e.Ins].Name != "bell" {
					t.Fatal("something else than the deep part is heard")
				}
			}
		}
	}
	if u.Name != "My song" || n != 32 || low != 40+12-12 {
		t.Errorf("%s: %d notes from %d", u.Name, n, low)
	}
	if !slices.ContainsFunc(r.Notes, func(n string) bool { return strings.Contains(n, "steady tempo") }) {
		t.Errorf("nobody tells about the tempo: %v", r.Notes)
	}
	for _, w := range []string{"MUS_PARTS=0", "MUS_TEMPO=0", "MUS_DRUMS=0"} {
		if !strings.Contains(r.Spare, "--asm-define "+w) {
			t.Errorf("%s is missing in %q", w, r.Spare)
		}
	}
	if d, err := s.export(".s", snd.Form{}); err != nil || !strings.Contains(string(d), `.segment "MENU"`) {
		t.Errorf("%v\n%.200s", err, d)
	}
}

// The parts of a recording are known before anyone listens to it, and it is only listened to again
// when that can change the notes.
func TestPlanOfRecording(t *testing.T) {
	var s session
	if _, err := s.open("tone.wav", recording(1)); err != nil {
		t.Fatal(err)
	}
	p, err := s.plan(options{Threshold: .3})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range p.Rows {
		names = append(names, r.Name+":"+string(r.Plays[0]))
		if r.Notes != 0 {
			t.Error("notes before anyone has listened")
		}
	}
	if fmt.Sprint(names) != "[melody:lead bass:bass chords:chords]" || p.Grid != 0 || p.Wrong != "" {
		t.Errorf("%v %+v", names, p)
	}
	if s.score != nil {
		t.Error("the recording was read for the plan")
	}
	a, b := options{Threshold: .3}, options{Threshold: .3, Options: arrange.Options{Reduce: arrange.Fixed}}
	if s.reading(a) != s.reading(b) || s.reading(a) == s.reading(options{Threshold: .4}) {
		t.Error("the notes depend on something else")
	}
}

// The command in the page has to work with the source in the zip.
func TestSmallPlayerCompiles(t *testing.T) {
	if _, err := exec.LookPath("cl65"); err != nil {
		t.Skip("cc65 is not installed")
	}
	var s session
	if _, err := s.open("song.mid", song(t)); err != nil {
		t.Fatal(err)
	}
	r, err := s.convert(options{As: "music", Name: "song", NoParts: true, Options: arrange.Options{Steady: true, NoDrums: true}}, on)
	if err != nil {
		t.Fatal(err)
	}
	z, err := s.export(".zip", snd.Form{})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for n, d := range files(t, z) {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(d), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	size := map[string]int64{}
	for name, extra := range map[string]string{"whole.prg": "", "small.prg": r.Spare} {
		args := strings.Fields(strings.Replace(r.Build, "-o game.prg", extra+" -o "+name, 1))
		c := exec.Command(args[0], args[1:]...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		i, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		size[name] = i.Size()
	}
	if size["small.prg"] > size["whole.prg"]-200 {
		t.Errorf("leaving parts out saves too little: %v", size)
	}
}
