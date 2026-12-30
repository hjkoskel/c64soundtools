package emu

import (
	"math"
	"testing"

	"github.com/hjkoskel/c64soundtools/dsp"
	"github.com/hjkoskel/c64soundtools/psid"
	"github.com/hjkoskel/c64soundtools/sid"
)

func TestCPU(t *testing.T) {
	m := NewMachine(sid.MOS8580, sid.PAL, 0)
	copy(m.RAM[0x1000:], []byte{
		0xF8,       // sed
		0x18,       // clc
		0xA9, 0x58, // lda #$58
		0x69, 0x46, // adc #$46     -> 04, carry
		0x8D, 0x00, 0x20, // sta $2000
		0xD8,       // cld
		0xA2, 0x05, // ldx #5
		0x38,             // sec (the loop starts here)
		0xBD, 0x0B, 0x20, // lda $200B,x
		0xE9, 0x01, // sbc #1
		0x9D, 0x00, 0x20, // sta $2000,x
		0xCA,       // dex
		0xD0, 0xF4, // bne
		0x20, 0x20, 0x10, // jsr $1020
		0x60,
	})
	copy(m.RAM[0x1020:], []byte{0xA0, 0x03, 0xB1, 0xFB, 0x8D, 0x10, 0x20, 0x60}) // ldy #3; lda ($fb),y; sta $2010; rts
	m.RAM[0xFB], m.RAM[0xFC] = 0x0D, 0x20
	for i := range 6 {
		m.RAM[0x200B+i] = byte(0x10 * i)
	}
	m.RAM[0x2010] = 0x50
	n, err := m.Call(0x1000, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if m.RAM[0x2000] != 0x04 || m.RAM[0x2005] != 0x4F || m.RAM[0x2001] != 0x0F || m.RAM[0x2010] != 0x50 {
		t.Errorf("% x", m.RAM[0x2000:0x2011])
	}
	if want := 2 + 2 + 2 + 2 + 4 + 2 + 2 + 5*(2+4+2+5+2+3) - 1 + 6 + 2 + 5 + 4 + 6 + 6; n != want {
		t.Errorf("%d cycles, want %d", n, want)
	}
}

// TestTone plays a note on every waveform and measures its pitch.
func TestTone(t *testing.T) {
	for _, sys := range []sid.System{sid.PAL, sid.NTSC} {
		for _, w := range []byte{sid.Triangle, sid.Saw, sid.Pulse} {
			s := NewSID(sid.MOS8580, sys)
			f := sid.FreqReg(440, sys)
			for r, v := range map[int]byte{0: byte(f), 1: byte(f >> 8), 2: 0, 3: 8, 5: 0, 6: 0xF0, 4: w | sid.Gate, 24: 15} {
				s.Write(r, v)
			}
			var x []float64
			per := sys.Clock() / 44100
			sum, n, at, next := 0., 0, 0., per
			for len(x) < 8192 {
				sum += s.clock()
				n++
				if at += float64(s.step); at >= next {
					x = append(x, sum/float64(n))
					sum, n = 0, 0
					next += per
				}
			}
			if hz, ap := dsp.Pitch(x[4096:], 44100, 100, 2000); math.Abs(hz/440-1) > .003 || ap > .1 {
				t.Errorf("%v, waveform %02x: %.1f Hz (%.2f)", sys, w, hz, ap)
			}
		}
	}
}

// TestEnvelope compares the times of the envelope with the chip's data sheet.
func TestEnvelope(t *testing.T) {
	for _, i := range []int{2, 5, 8} {
		v := Voice{hold: true, AD: byte(i<<4 | i), SR: 0}
		v.SetCtrl(sid.Saw | sid.Gate)
		up, down := 0, 0
		for v.env < 255 {
			v.clock(4)
			up += 4
		}
		for v.env > 0 {
			v.clock(4)
			down += 4
		}
		if a := float64(up) / 1e6 / sid.AttackSeconds[i]; a < .9 || a > 1.15 {
			t.Errorf("attack %d takes %.2f times as long as it should", i, a)
		}
		if d := float64(down) / 1e6 / sid.DecaySeconds(i); d < .85 || d > 1.15 {
			t.Errorf("decay %d takes %.2f times as long as it should", i, d)
		}
	}
}

// TestSIDFile writes a file, reads it back and plays it.
func TestSIDFile(t *testing.T) {
	f := &psid.File{Title: "Ääni", Author: "x", Load: 0x1000, Init: 0x1000, Play: 0x1006, Songs: 3, Start: 2,
		Systems: []sid.System{sid.PAL}, Chips: []sid.Chip{sid.MOS6581},
		Data: []byte{0x8D, 0x00, 0x20, 0x60, 0, 0, 0xEE, 0x00, 0xD4, 0x60}} // sta $2000; rts; inc $d400; rts
	g, err := psid.Parse(f.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if g.Title != f.Title || g.Load != f.Load || g.Play != f.Play || g.Songs != 3 || g.Start != 2 || string(g.Data) != string(f.Data) || len(g.Chips) != 1 || g.Chips[0] != sid.MOS6581 {
		t.Errorf("%+v", g)
	}
	p, err := NewPlayer(g, 2, sid.MOS6581, sid.PAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Frame(); err != nil || p.RAM[0x2000] != 2 {
		t.Errorf("%v, song %d", err, p.RAM[0x2000])
	}
	for n := range 124 {
		psid.Parse(f.Bytes()[:n]) // must not panic
	}
}
