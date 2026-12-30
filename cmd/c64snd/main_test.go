package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hjkoskel/c64soundtools/pcm"
)

// recording writes a short falling tone.
func recording(t *testing.T, name string) string {
	s := pcm.Sound{Rate: 11025, Samples: make([]float64, 3000)}
	for i := range s.Samples {
		x := float64(i) / 3000
		s.Samples[i] = .7 * (1 - x) * math.Sin(400*x*(2-x))
	}
	name = filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(name, s.WAV(), 0o644); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestInputIsNotOverwritten(t *testing.T) {
	in := recording(t, "boom.wav")
	before, _ := os.ReadFile(in)
	for _, out := range []string{in, filepath.Join(filepath.Dir(in), ".", "x", "..", "boom.wav")} {
		os.Mkdir(filepath.Join(filepath.Dir(in), "x"), 0o755)
		if err := samples([]string{in, "-o", out}); err == nil || !strings.Contains(err.Error(), "another name") {
			t.Errorf("writing over the input gives %v", err)
		}
	}
	if after, _ := os.ReadFile(in); string(after) != string(before) {
		t.Error("the recording was changed")
	}
	if err := samples([]string{in, "-o", filepath.Join(filepath.Dir(in), "other.wav")}); err != nil {
		t.Error(err)
	}
}

func TestStartAndEnd(t *testing.T) {
	in := recording(t, "boom.wav") // 272 ms
	out := filepath.Join(filepath.Dir(in), "part.bin")
	if err := samples([]string{in, "-codec", "pcm4", "-rate", "5000", "-start", "50ms", "-end", "150ms", "-o", out}); err != nil {
		t.Fatal(err)
	}
	d, _ := os.ReadFile(out)
	if n := len(d) - 12; n < 235 || n > 251 { // 100 ms are 500 samples in 250 bytes; the ends may be silent
		t.Errorf("%d bytes for 100 ms", n)
	}
	for _, c := range []struct {
		args []string
		want string
	}{{[]string{"-start", "1400"}, "with its unit"}, {[]string{"-start", "1400ms"}, "0.27 s long"}, {[]string{"-start", "200ms", "-end", "100ms"}, "after the start"}} {
		for name, run := range map[string]command{"digi": samples, "sfx": effect, "music": music, "transcribe": transcribe} {
			o := map[string]string{"transcribe": "x.mid"}[name]
			if o == "" {
				o = "x.s"
			}
			if err := run(append([]string{in, "-o", filepath.Join(filepath.Dir(in), o)}, c.args...)); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s %v gives %v, want %q", name, c.args, err, c.want)
			}
		}
	}
}

func TestInitAndBuild(t *testing.T) {
	voice, boom := recording(t, "hello.wav"), recording(t, "boom.wav")
	project := filepath.Join(t.TempDir(), "c64snd.toml")
	if err := initProject([]string{voice, "-effect", boom, "-o", project}); err != nil {
		t.Fatal(err)
	}
	if err := initProject([]string{voice, "-o", project}); err == nil {
		t.Error("an existing project was replaced")
	}
	if err := build([]string{project}, true); err != nil {
		t.Fatal(err)
	}
	h, _ := os.ReadFile(filepath.Join(filepath.Dir(project), "sound.h"))
	for _, n := range []string{"SFX_BOOM", "CLIP_HELLO"} {
		if !strings.Contains(string(h), n) {
			t.Errorf("sound.h has no %s:\n%s", n, h)
		}
	}
}
