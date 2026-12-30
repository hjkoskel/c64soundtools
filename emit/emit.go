// Package emit writes converted data as source code for the usual C64 assemblers and for C.
package emit

import (
	"fmt"
	"strings"
)

// Dialect is an assembler.
type Dialect string

const (
	CA65  Dialect = "ca65"
	Tass  Dialect = "64tass"
	ACME  Dialect = "acme"
	KickA Dialect = "kickass"
)

// Dialects lists all of them.
var Dialects = []Dialect{CA65, Tass, ACME, KickA}

// Const is a named number, such as the number of a tune.
type Const struct {
	Name  string
	Value int
}

// Block is data with a label.
type Block struct {
	Name    string
	Comment string
	Data    []byte
}

// Unit is what goes into one file.
type Unit struct {
	Comment string
	Consts  []Const
	Blocks  []Block
	Segment string // for ca65; RODATA if empty
}

// Ident makes a name that every assembler and C accept.
func Ident(s string) string {
	var b strings.Builder
	gap := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			if b.Len() == 0 && r <= '9' {
				b.WriteByte('n')
			}
			if gap && b.Len() > 0 {
				b.WriteByte('_')
			}
			gap = false
			b.WriteRune(r)
		default:
			gap = true
		}
	}
	if b.Len() == 0 {
		return "x"
	}
	return b.String()
}

// Names makes a constant for each name: PREFIX_NAME = 0, 1, ... Names that are used twice get a
// number at the end.
func Names(prefix string, names []string) []Const {
	var out []Const
	used := map[string]bool{}
	for i, n := range names {
		id := strings.ToUpper(prefix + "_" + Ident(n))
		for k, base := 2, id; used[id]; k++ {
			id = fmt.Sprintf("%s_%d", base, k)
		}
		used[id] = true
		out = append(out, Const{id, i})
	}
	return out
}

// Asm writes the unit for an assembler. For ca65 the labels are exported, also with the underscore
// that C needs.
func (u Unit) Asm(d Dialect) (string, error) {
	var b strings.Builder
	rem, bytes, label, set := ";", ".byte", "%s:\n", "%s = %d\n"
	switch d {
	case CA65, Tass, "":
	case ACME:
		bytes, label = "!byte", "%s\n"
	case KickA:
		rem, set = "//", ".const %s = %d\n"
	default:
		return "", fmt.Errorf("emit: unknown assembler %q; there are %v", d, Dialects)
	}
	for l := range strings.Lines(u.Comment) {
		fmt.Fprintf(&b, "%s %s\n", rem, strings.TrimRight(l, "\n"))
	}
	for _, c := range u.Consts {
		fmt.Fprintf(&b, set, c.Name, c.Value)
	}
	if d == CA65 || d == "" {
		for _, x := range u.Blocks {
			fmt.Fprintf(&b, "        .export %s, _%s := %s\n", x.Name, x.Name, x.Name)
		}
		if len(u.Blocks) > 0 {
			seg := u.Segment
			if seg == "" {
				seg = "RODATA"
			}
			fmt.Fprintf(&b, "        .segment %q\n", seg)
		}
	}
	for _, x := range u.Blocks {
		b.WriteString("\n")
		if x.Comment != "" {
			fmt.Fprintf(&b, "%s %s\n", rem, x.Comment)
		}
		fmt.Fprintf(&b, label, x.Name)
		for i := 0; i < len(x.Data); i += 16 {
			fmt.Fprintf(&b, "        %s ", bytes)
			for k, v := range x.Data[i:min(i+16, len(x.Data))] {
				if k > 0 {
					b.WriteByte(',')
				}
				fmt.Fprintf(&b, "$%02x", v)
			}
			b.WriteByte('\n')
		}
	}
	return b.String(), nil
}

// Header writes a C header that belongs to the ca65 source.
func (u Unit) Header() string {
	var b strings.Builder
	for l := range strings.Lines(u.Comment) {
		fmt.Fprintf(&b, "/* %s */\n", strings.TrimRight(l, "\n"))
	}
	guard := "SND"
	for _, x := range u.Blocks {
		guard += "_" + strings.ToUpper(x.Name)
	}
	fmt.Fprintf(&b, "#ifndef %s_H\n#define %s_H\n", guard, guard)
	for _, x := range u.Blocks {
		fmt.Fprintf(&b, "extern const unsigned char %s[%d];\n", x.Name, len(x.Data))
	}
	for _, c := range u.Consts {
		fmt.Fprintf(&b, "#define %s %d\n", c.Name, c.Value)
	}
	b.WriteString("#endif\n")
	return b.String()
}
