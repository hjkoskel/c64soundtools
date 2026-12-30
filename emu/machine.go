package emu

import (
	"errors"

	"github.com/hjkoskel/c64soundtools/pcm"
	"github.com/hjkoskel/c64soundtools/psid"
	"github.com/hjkoskel/c64soundtools/sid"
)

// Machine is a C64 without a picture or ROMs: 64 KB of memory, the SID, the raster counter, the
// timers of both CIA chips and the interrupts of their timer A.
type Machine struct {
	CPU    CPU
	SID    *SID
	System sid.System
	RAM    [65536]byte
	// OnWrite, if set, sees every write to the SID with the cycle it happened.
	OnWrite func(cycle int, reg int, b byte)
	// Screen stops the CPU for about 40 cycles on every eighth line of the picture, as the video
	// chip does when it fetches text. It matters to programs that play samples.
	Screen bool

	timer  [2]cia
	nmi    bool // the state of the NMI line
	timed  int  // cycles the timers have been run to
	rate   int
	per    float64 // cycles per output sample
	acc    float64
	sum    float64
	n      int
	at     int // cycles the SID has been run to
	Output []float64
}

type cia struct {
	latch, count int
	on           bool
	mask, flag   byte
	// timer B
	latchB, countB int
	onB, chained   bool // chained: it counts the underflows of timer A
}

func (t *cia) runB(n int) {
	if t.countB -= n; t.countB < 0 {
		t.countB += (t.latchB + 1) * ((-t.countB + t.latchB) / (t.latchB + 1))
		t.flag |= 2
	}
}

// NewMachine makes a machine that records sound at rate samples per second. With rate 0 it only
// keeps the SID's registers, which is much faster; the envelopes stand still then.
func NewMachine(chip sid.Chip, sys sid.System, rate int) *Machine {
	m := &Machine{SID: NewSID(chip, sys), System: sys, rate: rate}
	if rate > 0 {
		m.per = sys.Clock() / float64(rate)
	}
	m.CPU.Bus = m
	m.CPU.S = 0xFF
	m.CPU.P = fU | fI
	for i := range m.timer {
		m.timer[i].latch, m.timer[i].latchB = 0xFFFF, 0xFFFF
	}
	// the KERNAL's interrupt entries, enough for programs that use the vectors at $0314 and $0318
	copy(m.RAM[0xFF48:], []byte{0x48, 0x8A, 0x48, 0x98, 0x48, 0x6C, 0x14, 0x03}) // save registers, jmp ($0314)
	copy(m.RAM[0xEA31:], []byte{0x4C, 0x81, 0xEA})
	copy(m.RAM[0xEA81:], []byte{0x68, 0xA8, 0x68, 0xAA, 0x68, 0x40})
	copy(m.RAM[0xFE43:], []byte{0x78, 0x6C, 0x18, 0x03})
	m.RAM[0xFE47] = 0x40
	m.poke16(0x0314, 0xEA31)
	m.poke16(0x0318, 0xFE47)
	m.poke16(0xFFFA, 0xFE43)
	m.poke16(0xFFFE, 0xFF48)
	m.RAM[1] = 0x37
	if sys == sid.PAL {
		m.RAM[0x02A6] = 1
	}
	return m
}

func (m *Machine) poke16(a int, v uint16) { m.RAM[a], m.RAM[a+1] = byte(v), byte(v>>8) }

func (m *Machine) io() bool { return m.RAM[1]&3 != 0 && m.RAM[1]&4 != 0 }

// line gives the raster line and the cycle in it.
func (m *Machine) line() (line, cycle int) {
	if m.System == sid.NTSC {
		return m.CPU.Cycles / 65 % 263, m.CPU.Cycles % 65
	}
	return m.CPU.Cycles / 63 % 312, m.CPU.Cycles % 63
}

// Read is the CPU's view of memory.
func (m *Machine) Read(a uint16) byte {
	if a>>12 == 0xD && m.io() {
		switch {
		case a == 0xD011:
			l, _ := m.line()
			return m.RAM[a]&0x7F | byte(l>>1&0x80)
		case a == 0xD012:
			l, _ := m.line()
			return byte(l)
		case a >= 0xD400 && a < 0xD800:
			for m.rate == 0 && m.at < m.CPU.Cycles {
				m.SID.clock()
				m.at += m.SID.step
			}
			m.runSID()
			return m.SID.Read(int(a & 31))
		case a >= 0xDC00 && a < 0xDE00:
			t := &m.timer[a>>8&1]
			switch a & 15 {
			case 4:
				return byte(t.count)
			case 5:
				return byte(t.count >> 8)
			case 6:
				return byte(t.countB)
			case 7:
				return byte(t.countB >> 8)
			case 13:
				f := t.flag
				if f&t.mask != 0 {
					f |= 0x80
				}
				t.flag = 0
				if t == &m.timer[1] {
					m.nmi = false
				}
				return f
			}
		}
	}
	return m.RAM[a]
}

// Write is a write by the CPU.
func (m *Machine) Write(a uint16, b byte) {
	if a>>12 == 0xD && m.io() {
		switch {
		case a >= 0xD400 && a < 0xD800:
			m.runSID()
			m.SID.Write(int(a&31), b)
			if m.OnWrite != nil {
				m.OnWrite(m.CPU.Cycles, int(a&31), b)
			}
			return
		case a >= 0xDC00 && a < 0xDE00:
			t := &m.timer[a>>8&1]
			switch a & 15 {
			case 4:
				t.latch = t.latch&0xFF00 | int(b)
			case 5:
				t.latch = t.latch&0xFF | int(b)<<8
				if !t.on {
					t.count = t.latch
				}
			case 13:
				if b&0x80 != 0 {
					t.mask |= b & 31
				} else {
					t.mask &^= b & 31
				}
			case 14:
				t.on = b&1 != 0
				if b&0x10 != 0 {
					t.count = t.latch
				}
			case 6:
				t.latchB = t.latchB&0xFF00 | int(b)
			case 7:
				t.latchB = t.latchB&0xFF | int(b)<<8
				if !t.onB {
					t.countB = t.latchB
				}
			case 15:
				t.onB, t.chained = b&1 != 0, b&0x60 == 0x40
				if b&0x10 != 0 {
					t.countB = t.latchB
				}
			}
		}
	}
	m.RAM[a] = b
}

func (m *Machine) runSID() {
	if m.rate == 0 { // only the registers matter: skip the time
		m.at = m.CPU.Cycles
		return
	}
	for m.at < m.CPU.Cycles {
		v := m.SID.clock()
		m.at += m.SID.step
		m.sum += v
		m.n++
		m.acc += float64(m.SID.step)
		if m.acc >= m.per {
			m.acc -= m.per
			m.Output = append(m.Output, m.sum/float64(m.n)/32768)
			m.sum, m.n = 0, 0
		}
	}
}

// Step runs one instruction, the timers and any interrupt they cause.
func (m *Machine) Step() {
	m.CPU.Step()
	if m.Screen {
		if l, c := m.line(); l >= 51 && l <= 243 && l&7 == 3 && c >= 14 && c < 54 {
			m.CPU.Cycles += 54 - c
		}
	}
	passed := m.CPU.Cycles - m.timed
	m.timed = m.CPU.Cycles // entering an interrupt below counts for the next step
	for i := range m.timer {
		t := &m.timer[i]
		if t.onB && !t.chained {
			t.runB(passed)
		}
		if !t.on {
			continue
		}
		t.count -= passed
		if t.count < 0 {
			for t.count < 0 {
				t.count += t.latch + 1
				if t.onB && t.chained {
					t.runB(1)
				}
			}
			t.flag |= 1
		}
	}
	line := m.timer[1].flag&m.timer[1].mask != 0
	if line && !m.nmi { // also when a program allows an interrupt that is waiting
		m.CPU.Interrupt(0xFFFA)
	}
	m.nmi = line
	if t := &m.timer[0]; t.flag&t.mask != 0 && m.CPU.P&fI == 0 {
		m.CPU.Interrupt(0xFFFE)
	}
}

// RunTo runs until the clock reaches cycle.
func (m *Machine) RunTo(cycle int) error {
	for m.CPU.Cycles < cycle {
		m.Step()
		if m.CPU.Jammed {
			return errors.New("emu: the program ran into an undocumented instruction")
		}
	}
	m.runSID()
	return nil
}

const trap = 0x0002 // calls return here; nothing runs at this address

// Call runs a subroutine until it returns, for at most limit cycles, and gives the cycles it took.
func (m *Machine) Call(addr uint16, a byte, limit int) (int, error) {
	start := m.CPU.Cycles
	m.CPU.A, m.CPU.X, m.CPU.Y = a, 0, 0
	m.CPU.S = 0xFF
	m.CPU.push(byte((trap - 1) >> 8))
	m.CPU.push(byte((trap - 1) & 0xFF))
	m.CPU.PC = addr
	for m.CPU.PC != trap {
		m.Step()
		if m.CPU.Jammed {
			return 0, errors.New("emu: the program ran into an undocumented instruction")
		}
		if m.CPU.Cycles-start > limit {
			return m.CPU.Cycles - start, errors.New("emu: the routine did not return")
		}
	}
	return m.CPU.Cycles - start, nil
}

// Player runs a SID file frame by frame.
type Player struct {
	*Machine
	File *psid.File
	// WorstCycles is the longest play call so far.
	WorstCycles int
	next        int
	period      int // cycles between play calls
}

// NewPlayer loads a SID file and starts one of its songs (0 is the first).
func NewPlayer(f *psid.File, song int, chip sid.Chip, sys sid.System, rate int) (*Player, error) {
	m := NewMachine(chip, sys, rate)
	copy(m.RAM[f.Load:], f.Data)
	p := &Player{Machine: m, File: f}
	if f.Real {
		// the program keeps running on its own after init; interrupts are allowed
		m.Screen = true
		m.CPU.P &^= fI
		m.CPU.A = byte(song)
		m.CPU.S = 0xFF
		m.CPU.push(byte((trap - 1) >> 8))
		m.CPU.push(byte((trap - 1) & 0xFF))
		m.CPU.PC = f.Init
		copy(m.RAM[trap:], []byte{0x4C, trap, 0})
	} else if _, err := m.Call(f.Init, byte(song), 2_000_000); err != nil {
		return nil, err
	}
	p.next = m.CPU.Cycles
	p.period = sys.CyclesPerFrame()
	if !f.Real && f.TimerSpeed(song) {
		p.period = 16421 // what the KERNAL sets, about 60 Hz
		if sys == sid.NTSC {
			p.period = 17045
		}
		if l := m.timer[0].latch; l != 0xFFFF {
			p.period = l + 1
		}
	}
	return p, nil
}

// PlayRate is how many times a second Frame should be called.
func (p *Player) PlayRate() float64 { return p.System.Clock() / float64(p.period) }

// Frame runs one frame, or one call of the play routine if the song is timed by a timer.
func (p *Player) Frame() error {
	p.next += p.period
	if p.File.Real {
		return p.RunTo(p.next)
	}
	n, err := p.Call(p.File.Play, 0, 200_000)
	if err != nil {
		return err
	}
	p.WorstCycles = max(p.WorstCycles, n)
	p.CPU.Cycles = max(p.CPU.Cycles, p.next)
	p.runSID()
	return nil
}

// Render plays a song of a SID file for some seconds.
func Render(f *psid.File, song int, chip sid.Chip, sys sid.System, rate int, seconds float64) (pcm.Sound, error) {
	p, err := NewPlayer(f, song, chip, sys, rate)
	if err != nil {
		return pcm.Sound{}, err
	}
	for range int(seconds * p.PlayRate()) {
		if err := p.Frame(); err != nil {
			return pcm.Sound{}, err
		}
	}
	return pcm.Sound{Rate: rate, Samples: p.Output}, nil
}
