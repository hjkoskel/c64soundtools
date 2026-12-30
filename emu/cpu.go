package emu

// CPU is a 6502 with its documented instructions.
type CPU struct {
	A, X, Y, S, P byte
	PC            uint16
	Cycles        int
	Bus           Bus
	Jammed        bool // met an instruction that stops or is not documented
}

// Bus is what the CPU reads and writes.
type Bus interface {
	Read(a uint16) byte
	Write(a uint16, b byte)
}

const (
	fC = 1 << iota
	fZ
	fI
	fD
	fB
	fU
	fV
	fN
)

type mode byte

const (
	imp mode = iota
	acc
	imm
	zp
	zpx
	zpy
	abs
	abx
	aby
	ind
	izx
	izy
	rel
)

type op struct {
	name string
	m    mode
	cyc  int
	page bool // one more cycle when a page is crossed
}

var ops [256]op

func init() {
	add := func(name string, defs ...int) { // opcode, mode, cycles, page
		for i := 0; i < len(defs); i += 4 {
			ops[defs[i]] = op{name, mode(defs[i+1]), defs[i+2], defs[i+3] != 0}
		}
	}
	for i, n := range []string{"ORA", "AND", "EOR", "ADC", "", "LDA", "CMP", "SBC"} {
		if n == "" {
			continue
		}
		b := i << 5
		add(n, b|0x09, int(imm), 2, 0, b|0x05, int(zp), 3, 0, b|0x15, int(zpx), 4, 0, b|0x0D, int(abs), 4, 0,
			b|0x1D, int(abx), 4, 1, b|0x19, int(aby), 4, 1, b|0x01, int(izx), 6, 0, b|0x11, int(izy), 5, 1)
	}
	add("STA", 0x85, int(zp), 3, 0, 0x95, int(zpx), 4, 0, 0x8D, int(abs), 4, 0, 0x9D, int(abx), 5, 0, 0x99, int(aby), 5, 0, 0x81, int(izx), 6, 0, 0x91, int(izy), 6, 0)
	for i, n := range []string{"ASL", "ROL", "LSR", "ROR"} {
		b := i << 5
		add(n, b|0x0A, int(acc), 2, 0, b|0x06, int(zp), 5, 0, b|0x16, int(zpx), 6, 0, b|0x0E, int(abs), 6, 0, b|0x1E, int(abx), 7, 0)
	}
	add("DEC", 0xC6, int(zp), 5, 0, 0xD6, int(zpx), 6, 0, 0xCE, int(abs), 6, 0, 0xDE, int(abx), 7, 0)
	add("INC", 0xE6, int(zp), 5, 0, 0xF6, int(zpx), 6, 0, 0xEE, int(abs), 6, 0, 0xFE, int(abx), 7, 0)
	add("LDX", 0xA2, int(imm), 2, 0, 0xA6, int(zp), 3, 0, 0xB6, int(zpy), 4, 0, 0xAE, int(abs), 4, 0, 0xBE, int(aby), 4, 1)
	add("LDY", 0xA0, int(imm), 2, 0, 0xA4, int(zp), 3, 0, 0xB4, int(zpx), 4, 0, 0xAC, int(abs), 4, 0, 0xBC, int(abx), 4, 1)
	add("STX", 0x86, int(zp), 3, 0, 0x96, int(zpy), 4, 0, 0x8E, int(abs), 4, 0)
	add("STY", 0x84, int(zp), 3, 0, 0x94, int(zpx), 4, 0, 0x8C, int(abs), 4, 0)
	add("CPX", 0xE0, int(imm), 2, 0, 0xE4, int(zp), 3, 0, 0xEC, int(abs), 4, 0)
	add("CPY", 0xC0, int(imm), 2, 0, 0xC4, int(zp), 3, 0, 0xCC, int(abs), 4, 0)
	add("BIT", 0x24, int(zp), 3, 0, 0x2C, int(abs), 4, 0)
	add("JMP", 0x4C, int(abs), 3, 0, 0x6C, int(ind), 5, 0)
	add("JSR", 0x20, int(abs), 6, 0)
	for i, n := range []string{"BPL", "BMI", "BVC", "BVS", "BCC", "BCS", "BNE", "BEQ"} {
		add(n, i<<5|0x10, int(rel), 2, 1)
	}
	for _, d := range []struct {
		c, n int
		s    string
	}{{0x00, 7, "BRK"}, {0x40, 6, "RTI"}, {0x60, 6, "RTS"}, {0x08, 3, "PHP"}, {0x28, 4, "PLP"}, {0x48, 3, "PHA"}, {0x68, 4, "PLA"},
		{0x18, 2, "CLC"}, {0x38, 2, "SEC"}, {0x58, 2, "CLI"}, {0x78, 2, "SEI"}, {0xB8, 2, "CLV"}, {0xD8, 2, "CLD"}, {0xF8, 2, "SED"},
		{0xAA, 2, "TAX"}, {0xA8, 2, "TAY"}, {0x8A, 2, "TXA"}, {0x98, 2, "TYA"}, {0xBA, 2, "TSX"}, {0x9A, 2, "TXS"},
		{0xE8, 2, "INX"}, {0xC8, 2, "INY"}, {0xCA, 2, "DEX"}, {0x88, 2, "DEY"}, {0xEA, 2, "NOP"}} {
		add(d.s, d.c, int(imp), d.n, 0)
	}
}

func (c *CPU) push(b byte) { c.Bus.Write(0x100|uint16(c.S), b); c.S-- }
func (c *CPU) pull() byte  { c.S++; return c.Bus.Read(0x100 | uint16(c.S)) }
func (c *CPU) word(a uint16) uint16 {
	return uint16(c.Bus.Read(a)) | uint16(c.Bus.Read(a+1))<<8
}
func (c *CPU) flag(f byte, on bool) {
	if on {
		c.P |= f
	} else {
		c.P &^= f
	}
}
func (c *CPU) nz(b byte) byte { c.flag(fZ, b == 0); c.flag(fN, b&0x80 != 0); return b }

// Interrupt enters the handler whose address is stored at vector.
func (c *CPU) Interrupt(vector uint16) {
	c.push(byte(c.PC >> 8))
	c.push(byte(c.PC))
	c.push(c.P&^fB | fU)
	c.P |= fI
	c.PC = c.word(vector)
	c.Cycles += 7
}

// Step runs one instruction.
func (c *CPU) Step() {
	o := &ops[c.Bus.Read(c.PC)]
	if o.name == "" {
		c.Jammed = true
		c.Cycles += 2
		return
	}
	c.PC++
	var a uint16
	cross := false
	switch o.m {
	case imm:
		a = c.PC
		c.PC++
	case zp:
		a = uint16(c.Bus.Read(c.PC))
		c.PC++
	case zpx:
		a = uint16(c.Bus.Read(c.PC) + c.X)
		c.PC++
	case zpy:
		a = uint16(c.Bus.Read(c.PC) + c.Y)
		c.PC++
	case abs:
		a = c.word(c.PC)
		c.PC += 2
	case abx, aby:
		b := c.word(c.PC)
		c.PC += 2
		i := c.X
		if o.m == aby {
			i = c.Y
		}
		a = b + uint16(i)
		cross = a&0xFF00 != b&0xFF00
	case ind:
		p := c.word(c.PC)
		c.PC += 2
		a = uint16(c.Bus.Read(p)) | uint16(c.Bus.Read(p&0xFF00|(p+1)&0xFF))<<8
	case izx:
		z := c.Bus.Read(c.PC) + c.X
		c.PC++
		a = uint16(c.Bus.Read(uint16(z))) | uint16(c.Bus.Read(uint16(z+1)))<<8
	case izy:
		z := c.Bus.Read(c.PC)
		c.PC++
		b := uint16(c.Bus.Read(uint16(z))) | uint16(c.Bus.Read(uint16(z+1)))<<8
		a = b + uint16(c.Y)
		cross = a&0xFF00 != b&0xFF00
	case rel:
		d := int8(c.Bus.Read(c.PC))
		c.PC++
		a = c.PC + uint16(d)
	}
	c.Cycles += o.cyc
	if cross && o.page {
		c.Cycles++
	}
	rmw := func(f func(b byte) byte) {
		if o.m == acc {
			c.A = c.nz(f(c.A))
		} else {
			c.Bus.Write(a, c.nz(f(c.Bus.Read(a))))
		}
	}
	branch := func(on bool) {
		if on {
			c.Cycles++
			if a&0xFF00 != c.PC&0xFF00 {
				c.Cycles++
			}
			c.PC = a
		}
	}
	cmp := func(r byte) { b := c.Bus.Read(a); c.flag(fC, r >= b); c.nz(r - b) }
	switch o.name {
	case "LDA":
		c.A = c.nz(c.Bus.Read(a))
	case "LDX":
		c.X = c.nz(c.Bus.Read(a))
	case "LDY":
		c.Y = c.nz(c.Bus.Read(a))
	case "STA":
		c.Bus.Write(a, c.A)
	case "STX":
		c.Bus.Write(a, c.X)
	case "STY":
		c.Bus.Write(a, c.Y)
	case "ORA":
		c.A = c.nz(c.A | c.Bus.Read(a))
	case "AND":
		c.A = c.nz(c.A & c.Bus.Read(a))
	case "EOR":
		c.A = c.nz(c.A ^ c.Bus.Read(a))
	case "ADC":
		c.adc(c.Bus.Read(a))
	case "SBC":
		c.sbc(c.Bus.Read(a))
	case "CMP":
		cmp(c.A)
	case "CPX":
		cmp(c.X)
	case "CPY":
		cmp(c.Y)
	case "BIT":
		b := c.Bus.Read(a)
		c.flag(fZ, c.A&b == 0)
		c.P = c.P&^(fN|fV) | b&(fN|fV)
	case "ASL":
		rmw(func(b byte) byte { c.flag(fC, b&0x80 != 0); return b << 1 })
	case "LSR":
		rmw(func(b byte) byte { c.flag(fC, b&1 != 0); return b >> 1 })
	case "ROL":
		rmw(func(b byte) byte { k := c.P & fC; c.flag(fC, b&0x80 != 0); return b<<1 | k })
	case "ROR":
		rmw(func(b byte) byte { k := c.P & fC; c.flag(fC, b&1 != 0); return b>>1 | k<<7 })
	case "INC":
		rmw(func(b byte) byte { return b + 1 })
	case "DEC":
		rmw(func(b byte) byte { return b - 1 })
	case "INX":
		c.X = c.nz(c.X + 1)
	case "INY":
		c.Y = c.nz(c.Y + 1)
	case "DEX":
		c.X = c.nz(c.X - 1)
	case "DEY":
		c.Y = c.nz(c.Y - 1)
	case "TAX":
		c.X = c.nz(c.A)
	case "TAY":
		c.Y = c.nz(c.A)
	case "TXA":
		c.A = c.nz(c.X)
	case "TYA":
		c.A = c.nz(c.Y)
	case "TSX":
		c.X = c.nz(c.S)
	case "TXS":
		c.S = c.X
	case "PHA":
		c.push(c.A)
	case "PLA":
		c.A = c.nz(c.pull())
	case "PHP":
		c.push(c.P | fB | fU)
	case "PLP":
		c.P = c.pull() | fU
	case "JMP":
		c.PC = a
	case "JSR":
		r := c.PC - 1
		c.push(byte(r >> 8))
		c.push(byte(r))
		c.PC = a
	case "RTS":
		lo := c.pull()
		c.PC = (uint16(lo) | uint16(c.pull())<<8) + 1
	case "RTI":
		c.P = c.pull() | fU
		lo := c.pull()
		c.PC = uint16(lo) | uint16(c.pull())<<8
	case "BRK":
		c.PC++
		c.push(byte(c.PC >> 8))
		c.push(byte(c.PC))
		c.push(c.P | fB | fU)
		c.P |= fI
		c.PC = c.word(0xFFFE)
	case "BPL":
		branch(c.P&fN == 0)
	case "BMI":
		branch(c.P&fN != 0)
	case "BVC":
		branch(c.P&fV == 0)
	case "BVS":
		branch(c.P&fV != 0)
	case "BCC":
		branch(c.P&fC == 0)
	case "BCS":
		branch(c.P&fC != 0)
	case "BNE":
		branch(c.P&fZ == 0)
	case "BEQ":
		branch(c.P&fZ != 0)
	case "CLC":
		c.P &^= fC
	case "SEC":
		c.P |= fC
	case "CLI":
		c.P &^= fI
	case "SEI":
		c.P |= fI
	case "CLV":
		c.P &^= fV
	case "CLD":
		c.P &^= fD
	case "SED":
		c.P |= fD
	}
}

func (c *CPU) adc(b byte) {
	k := int(c.P & fC)
	s := int(c.A) + int(b) + k
	z := byte(s)
	if c.P&fD != 0 {
		lo := int(c.A&15) + int(b&15) + k
		if lo > 9 {
			lo += 6
		}
		s = int(c.A&0xF0) + int(b&0xF0) + lo&0x0F
		if lo > 15 {
			s += 16
		}
		c.flag(fN, s&0x80 != 0)
		c.flag(fV, ^(c.A^b)&(c.A^byte(s))&0x80 != 0)
		if s > 0x9F {
			s += 0x60
		}
		c.flag(fC, s > 0xFF)
		c.flag(fZ, z == 0)
		c.A = byte(s)
		return
	}
	c.flag(fC, s > 0xFF)
	c.flag(fV, ^(c.A^b)&(c.A^z)&0x80 != 0)
	c.A = c.nz(z)
}

func (c *CPU) sbc(b byte) {
	if c.P&fD == 0 {
		c.adc(^b)
		return
	}
	k := 1 - int(c.P&fC)
	bin := int(c.A) - int(b) - k
	lo := int(c.A&15) - int(b&15) - k
	hi := int(c.A>>4) - int(b>>4)
	if lo < 0 {
		lo -= 6
		hi--
	}
	if hi < 0 {
		hi -= 6
	}
	c.flag(fC, bin >= 0)
	c.flag(fV, (c.A^b)&(c.A^byte(bin))&0x80 != 0)
	c.nz(byte(bin))
	c.A = byte(hi<<4) | byte(lo&15)
}
