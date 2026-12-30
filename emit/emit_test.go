package emit

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func unit() Unit {
	d := make([]byte, 300)
	for i := range d {
		d[i] = byte(i * 7)
	}
	return Unit{Comment: "made by a test\nin two lines", Consts: Names("TUNE", []string{"title song", "2nd", "title-song", "ä"}), Blocks: []Block{{Name: "one", Comment: "first", Data: d}, {Name: "two", Data: d[:1]}}}
}

func TestNames(t *testing.T) {
	want := []string{"TUNE_TITLE_SONG", "TUNE_N2ND", "TUNE_TITLE_SONG_2", "TUNE_X"}
	for i, c := range unit().Consts {
		if c.Name != want[i] || c.Value != i {
			t.Errorf("%+v, want %s", c, want[i])
		}
	}
}

// TestAssemble runs the real assemblers that are installed.
func TestAssemble(t *testing.T) {
	u := unit()
	want := string(u.Blocks[0].Data) + string(u.Blocks[1].Data)
	dir := t.TempDir()
	src, bin := filepath.Join(dir, "x.s"), filepath.Join(dir, "x.bin")
	cfg := filepath.Join(dir, "x.cfg")
	os.WriteFile(cfg, []byte("MEMORY { M: start=$1000, size=$1000; }\nSEGMENTS { RODATA: load=M; }\n"), 0o644)
	for d, cmds := range map[Dialect][][]string{
		CA65: {{"ca65", "-o", src + ".o", src}, {"ld65", "-C", cfg, "-o", bin, src + ".o"}},
		Tass: {{"64tass", "-q", "-b", "-o", bin, src}},
		ACME: {{"acme", "-f", "plain", "--setpc", "4096", "-o", bin, src}},
	} {
		s, err := u.Asm(d)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := exec.LookPath(cmds[0][0]); err != nil {
			t.Logf("%s is not installed", cmds[0][0])
			continue
		}
		os.WriteFile(src, []byte(s), 0o644)
		for _, c := range cmds {
			if out, err := exec.Command(c[0], c[1:]...).CombinedOutput(); err != nil {
				t.Fatalf("%v: %v\n%s\n%s", c, err, out, s)
			}
		}
		if got, _ := os.ReadFile(bin); string(got) != want {
			t.Errorf("%s made %d other bytes", d, len(got))
		}
	}
	if _, err := u.Asm("x"); err == nil {
		t.Error("an unknown assembler was accepted")
	}
}
