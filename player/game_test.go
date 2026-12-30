package player_test

import (
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/hjkoskel/c64soundtools/emu"
	"github.com/hjkoskel/c64soundtools/player"
	"github.com/hjkoskel/c64soundtools/psid"
	"github.com/hjkoskel/c64soundtools/sid"
)

// program assembles a small program around the player, as a game has one.
func program(t *testing.T, source string) []byte {
	t.Helper()
	if _, err := exec.LookPath("ca65"); err != nil {
		t.Skip("cc65 is not installed")
	}
	o := filepath.Join(t.TempDir(), "x")
	if err := os.WriteFile(o+".s", []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("ca65", "-I", "src", "-o", o+".o", o+".s").CombinedOutput(); err != nil {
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

// A game can include music.s alone, without snd_init, and give the player memory that holds
// something else in between: mus_play has to set every variable it needs.
func TestDirtyMemory(t *testing.T) {
	bin := program(t, `
        .import __BSS_RUN__, __BSS_SIZE__
        .segment "HEAD"
        jmp init
        jmp mus_frame
SID = $D400
SND_SFX = 0
HARD = 2
SND_NTSC = 0
MUS_TABLE = 0
MUS_HELD = 0
        .define SND_CODE "CODE"
        .define SND_RODATA "RODATA"
        .define SND_BSS "BSS"
        .segment "RODATA"
vreg:   .byte 0, 7, 14
        .segment "BSS"
tmp:    .res 1
tmp2:   .res 1
        .segment "CODE"
init:   pha
        ldx #0
@dirt:  txa
        asl
        eor #$B7
        sta __BSS_RUN__,x
        inx
        cpx #<__BSS_SIZE__
        bne @dirt
        lda #$0F
        sta SID+$18
        lda #<data
        ldx #>data
        jsr mus_bank
        pla
        jmp mus_play
        .include "music.s"
        .segment "TAIL"
data:
`)
	r := rand.New(rand.NewPCG(5, 6))
	b := randomBank(r)
	for i := range b.Instruments {
		b.Instruments[i].Vibrato = 0 // it differs a little without the table
	}
	data, _, err := b.Encode()
	if err != nil {
		t.Fatal(err)
	}
	whole, err := player.Music(data, player.Info{})
	if err != nil {
		t.Fatal(err)
	}
	small := *whole
	small.Data = append(bin, data...)
	for song := range b.Tunes {
		same(t, whole, &small, song, true)
	}
}

// With SFX_FIXED the program chooses the voice.
func TestFixedVoices(t *testing.T) {
	bin := program(t, `
        .segment "HEAD"
        jmp init
        jmp snd_frame
        jmp on
SND_MUSIC = 0
SND_SFX = 1
SFX_FIXED = 1
SFX_VOICES = 2
init:   jsr snd_init
        lda #<data
        ldx #>data
        jmp sfx_bank
; bits 0-3: effect, 4-5: voice; $02 = voice afterwards
on:     pha
        lsr
        lsr
        lsr
        lsr
        tax
        pla
        and #15
        jsr sfx_on
        stx $02
        rts
        .include "snd.s"
        .segment "TAIL"
data:
`)
	seg := func(ctrl, freq, on, off byte) []byte {
		return []byte{ctrl, 0x09, 0xA4, 0, freq, 0x20, 0, 0x80, on, off}
	}
	low := append(append([]byte{2}, append(seg(0x81, 0x20, 9, 5), seg(0x41, 0x10, 7, 0)...)...), 0)
	high := append(append([]byte{5}, seg(0x21, 0x30, 12, 6)...), 0)
	data := []byte{4, 0, byte(4 + len(low)), 0}
	data = append(append(data, low...), high...)
	load := func(d []byte) *emu.Player {
		p, err := emu.NewPlayer(&psid.File{Load: 0x1000, Init: 0x1000, Play: 0x1003, Songs: 1, Data: append(d[:len(d):len(d)], data...)}, 0, sid.MOS6581, sid.PAL, 0)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	on := func(p *emu.Player, effect, voice byte) {
		t.Helper()
		if _, err := p.Call(0x1006, voice<<4|effect, 5000); err != nil {
			t.Fatal(err)
		}
		if p.RAM[2] != voice {
			t.Errorf("X is %d after voice %d", p.RAM[2], voice)
		}
	}
	regs := func(p *emu.Player, voice int) [7]byte { return [7]byte(p.SID.Reg[7*voice : 7*voice+7]) }

	for _, voice := range []byte{1, 2} {
		f, err := player.Effects(data, 2, player.Info{})
		if err != nil {
			t.Fatal(err)
		}
		for effect := range byte(2) { // like the player that chooses itself: it takes voice 3
			p := load(bin)
			q, err := emu.NewPlayer(f, int(effect), sid.MOS6581, sid.PAL, 0)
			if err != nil {
				t.Fatal(err)
			}
			on(p, effect, voice)
			heard := false
			for fr := range 40 {
				if p.Frame() != nil || q.Frame() != nil {
					t.Fatal("a frame fails")
				}
				if a, b := regs(p, int(voice)), regs(q, 2); a != b {
					t.Fatalf("effect %d voice %d frame %d: % x, want % x", effect, voice, fr, a, b)
				}
				heard = heard || regs(p, int(voice))[4]&1 != 0
				for v := range 3 {
					if v != int(voice) && regs(p, v) != [7]byte{} {
						t.Fatalf("voice %d is touched", v)
					}
				}
			}
			if !heard || regs(p, int(voice))[4] != 0 {
				t.Errorf("effect %d: heard %v, ends with % x", effect, heard, regs(p, int(voice)))
			}
		}
		p := load(bin)
		step := func() byte {
			if err := p.Frame(); err != nil {
				t.Fatal(err)
			}
			return regs(p, int(voice))[4]
		}
		on(p, 1, voice)
		step()
		on(p, 0, voice)
		if c := step(); c != 0x21 {
			t.Errorf("a less important effect takes the voice: control %02x", c)
		}
		on(p, 0, 3-voice)
		if step(); regs(p, int(3-voice))[4] != 0x81 {
			t.Error("the other voice is free, but the effect does not start")
		}
		on(p, 1, 3-voice)
		if step(); regs(p, int(3-voice))[4] != 0x21 {
			t.Error("a more important effect does not take the voice")
		}
	}
}
