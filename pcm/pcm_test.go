package pcm

import (
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func tone() Sound {
	s := Sound{Rate: 22050, Samples: make([]float64, 22050)}
	for i := range s.Samples {
		s.Samples[i] = .5 * math.Sin(2*math.Pi*440*float64(i)/22050)
	}
	return s
}

func TestWAV(t *testing.T) {
	a := tone()
	b, err := Decode(a.WAV())
	if err != nil || b.Rate != a.Rate || len(b.Samples) != len(a.Samples) {
		t.Fatal(err, b.Rate, len(b.Samples))
	}
	for i := range a.Samples {
		if math.Abs(a.Samples[i]-b.Samples[i]) > 1e-4 {
			t.Fatalf("sample %d is %f, want %f", i, b.Samples[i], a.Samples[i])
		}
	}
}

// TestFormats lets ffmpeg write every format and reads it back.
func TestFormats(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "in.wav")
	os.WriteFile(in, tone().WAV(), 0o644)
	const half = math.Sqrt2 / 4 // ffmpeg lowers mono by 3 dB when it makes it stereo
	for name, args := range map[string][]string{
		"a.mp3": {"-ac", "2", "-b:a", "128k"}, "b.ogg": {"-c:a", "libvorbis"}, "c.flac": {"-ac", "2"},
		"8bit.wav": {"-c:a", "pcm_u8"}, "24bit.wav": {"-c:a", "pcm_s24le", "-ac", "2"}, "float.wav": {"-c:a", "pcm_f32le"},
	} {
		out := filepath.Join(dir, name)
		if o, err := exec.Command(ff, append(append([]string{"-v", "error", "-i", in}, args...), out)...).CombinedOutput(); err != nil {
			t.Logf("ffmpeg cannot write %s: %s", name, o)
			continue
		}
		d, _ := os.ReadFile(out)
		s, err := Decode(d)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		periods, up, peak, want := 0, false, 0., .5
		if slices.Contains(args, "-ac") {
			want = half
		}
		for _, v := range s.Samples {
			if v > .1 && !up {
				up = true
				periods++
			}
			up = up && v > -.1
			peak = max(peak, v)
		}
		if math.Abs(s.Seconds()-1) > .12 || math.Abs(float64(periods)-440) > 3 || math.Abs(peak-want) > .03 {
			t.Errorf("%s: %.2f s, %d periods, peak %.2f, want %.2f", name, s.Seconds(), periods, peak, want)
		}
	}
}

func TestDecodeSurvivesDamage(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 1))
	w := tone().WAV()[:2000]
	for _, head := range []string{"", "fLaC", "OggS", "ID3", "\xff\xfb"} {
		for range 200 {
			d := append([]byte(head), w[len(head):50+r.IntN(1900)]...)
			for range 6 {
				d[len(head)+r.IntN(40)] = byte(r.IntN(256))
			}
			Decode(d) // must not panic
		}
	}
}

func TestTrim(t *testing.T) {
	s := Sound{Rate: 10, Samples: []float64{0, .01, 0, .5, 0, -.5, .01, 0}}
	if got := s.Trim(.05).Samples; len(got) != 3 || got[0] != .5 || got[2] != -.5 {
		t.Error(got)
	}
}
