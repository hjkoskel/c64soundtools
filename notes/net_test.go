package notes

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"testing"
)

func floats(t *testing.T, name string) []float32 {
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	r := make([]float32, len(b)/4)
	for i := range r {
		r[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return r
}

// TestNetworkMatchesOnnxruntime compares the plain Go network with outputs that onnxruntime gave.
func TestNetworkMatchesOnnxruntime(t *testing.T) {
	g, err := loadNet()
	if err != nil {
		t.Fatal(err)
	}
	out, err := g.run(floats(t, "testdata/input.bin"))
	if err != nil {
		t.Fatal(err)
	}
	for i, o := range out {
		want := floats(t, fmt.Sprintf("testdata/output%d.bin", i))
		if len(o.data) != len(want) {
			t.Fatalf("output %d has %d values, want %d", i, len(o.data), len(want))
		}
		worst := 0.
		for k := range want {
			worst = max(worst, math.Abs(float64(o.data[k]-want[k])))
		}
		if worst > .001 {
			t.Errorf("output %d (%s %v) differs by %g", i, g.output[i], o.shape, worst)
		}
	}
}

func BenchmarkWindow(b *testing.B) {
	g, _ := loadNet()
	x := make([]float32, netWindow)
	for b.Loop() {
		g.run(x)
	}
}
