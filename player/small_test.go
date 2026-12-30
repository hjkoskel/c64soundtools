package player_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hjkoskel/c64soundtools/emu"
	"github.com/hjkoskel/c64soundtools/player"
	"github.com/hjkoskel/c64soundtools/psid"
	"github.com/hjkoskel/c64soundtools/sid"
)

// TestSmallPlayers builds the music player with parts left out. It must play tunes that do not need
// them exactly like the whole player.
func TestSmallPlayers(t *testing.T) {
	if _, err := exec.LookPath("ca65"); err != nil {
		t.Skip("cc65 is not installed")
	}
	names := []string{"MUS_PARTS", "MUS_TEMPO", "MUS_ARP", "MUS_DRUMS", "MUS_VIBRATO", "MUS_PULSE", "MUS_FIRST"}
	for set := range 1 << len(names) {
		t.Run(fmt.Sprint(set), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewPCG(uint64(set), 3))
			b := randomBank(r)
			var off, args []string
			for i, n := range names {
				if set>>i&1 != 0 {
					off = append(off, n)
					args = append(args, "-D", n+"=0")
				}
			}
			has := func(n string) bool { return !slices.Contains(off, n) }
			for i := range b.Instruments {
				ins := &b.Instruments[i]
				if has("MUS_VIBRATO") {
					ins.Vibrato = byte(3 + i) // from the first frame
				}
				if !has("MUS_PULSE") {
					ins.Sweep = 0
				}
				if !has("MUS_FIRST") {
					ins.Attack, ins.Pitch = 0, 0
				}
			}
			for i := range b.Tunes {
				for v := range b.Tunes[i].Voices {
					for k := range b.Tunes[i].Voices[v] {
						e := &b.Tunes[i].Voices[v][k]
						if !has("MUS_ARP") {
							e.Arp = 0
						}
						if !has("MUS_DRUMS") {
							e.Drum = 0
						}
						if has("MUS_TEMPO") && v == 0 && k%7 == 3 {
							e.Hz = 20 + 5*float64(r.IntN(5))
						}
					}
				}
			}
			b.NoParts = !has("MUS_PARTS")
			for _, n := range off {
				if !slices.Contains(b.Spare(), n) {
					t.Errorf("%s is not spare", n)
				}
			}
			if len(b.Spare()) != len(off) {
				t.Errorf("spare: %v, want %v", b.Spare(), off)
			}
			data, _, err := b.Encode()
			if err != nil {
				t.Fatal(err)
			}
			whole, err := player.Music(data, player.Info{})
			if err != nil {
				t.Fatal(err)
			}
			table := set%3 != 0
			if !table {
				args = append(args, "-D", "SND_NTSC=0", "-D", "MUS_TABLE=0")
			}
			if set%2 == 0 {
				args = append(args, "-D", "MUS_HELD=0")
			}
			bin := assemble(t, append(args, "-D", "MUSIC_IMAGE=1"))
			small := *whole
			small.Data = append(bin, data...)
			for song := range b.Tunes {
				same(t, whole, &small, song, table || !has("MUS_VIBRATO"))
			}
		})
	}
}

func assemble(t *testing.T, args []string) []byte {
	t.Helper()
	o := filepath.Join(t.TempDir(), "x")
	if out, err := exec.Command("ca65", append(args, "-o", o+".o", "src/image.s")...).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if out, err := exec.Command("ld65", "-C", "src/image.cfg", o+".o", "-o", o).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	d, err := os.ReadFile(o)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// same compares what two players write to the SID. The calculated vibrato is up to 1/16 deeper than
// the one from the table.
func same(t *testing.T, a, b *psid.File, song int, exact bool) {
	t.Helper()
	p, err := emu.NewPlayer(a, song, sid.MOS6581, sid.PAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	q, err := emu.NewPlayer(b, song, sid.MOS6581, sid.PAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	for fr := range 1500 {
		if err := p.Frame(); err != nil {
			t.Fatal(err)
		}
		if err := q.Frame(); err != nil {
			t.Fatal(err)
		}
		x, y := p.SID.Reg, q.SID.Reg
		if !exact {
			for v := range 3 {
				f, g := int(x[7*v])|int(x[7*v+1])<<8, int(y[7*v])|int(y[7*v+1])<<8
				if d := f - g; d*d > (f/300+4)*(f/300+4) {
					t.Fatalf("song %d frame %d voice %d: frequency %d, want %d", song, fr, v, g, f)
				}
				x[7*v], x[7*v+1] = y[7*v], y[7*v+1]
			}
		}
		if x != y {
			t.Fatalf("song %d frame %d: registers\n% x, want\n% x", song, fr, y, x)
		}
	}
}
