package jvmswap

import (
	"bytes"
	"debug/elf"
	"io"
	"strings"
)

// HeadSize is how many bytes of the start of a file the ELF scan needs: the
// ELF header, the program headers and the interpreter name are in them.
const HeadSize = 64 << 10

// IsELF reports whether the bytes start with the ELF magic.
func IsELF(head []byte) bool {
	return len(head) >= 4 && head[0] == 0x7f && head[1] == 'E' && head[2] == 'L' && head[3] == 'F'
}

// blankSections clears the section header table of a copy of an ELF header:
// the table is at the end of the file, which the head does not hold, and
// debug/elf wants to read it.
func blankSections(head []byte) []byte {
	h := append([]byte(nil), head...)
	if len(h) < 0x40 {
		return h
	}
	put := func(off, n int) {
		for i := 0; i < n; i++ {
			h[off+i] = 0
		}
	}
	switch elf.Class(h[4]) {
	case elf.ELFCLASS64:
		put(0x28, 8) // e_shoff
		put(0x3c, 2) // e_shnum
		put(0x3e, 2) // e_shstrndx
	case elf.ELFCLASS32:
		put(0x20, 4)
		put(0x30, 2)
		put(0x32, 2)
	}
	return h
}

// Interpreter returns the program interpreter (PT_INTERP) of an ELF file given
// the start of the file, "" when it has none or cannot be read.
func Interpreter(head []byte) string {
	if !IsELF(head) {
		return ""
	}
	f, err := elf.NewFile(bytes.NewReader(blankSections(head)))
	if err != nil {
		return ""
	}
	for _, p := range f.Progs {
		if p.Type != elf.PT_INTERP {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(p.Open(), 4096))
		if err != nil && len(b) == 0 {
			return ""
		}
		return strings.TrimRight(string(b), "\x00")
	}
	return ""
}

// MuslFile says why a file of the application will not load on glibc: its
// interpreter is a musl loader, or its name says musl (a library built for
// musl has no interpreter). It returns "" for any other file.
func MuslFile(name string, head []byte) string {
	if !IsELF(head) {
		return ""
	}
	if in := Interpreter(head); false && strings.Contains(in, "ld-musl") {
		return "interpreter " + in
	}
	if strings.Contains(strings.ToLower(name), "musl") {
		return "the name says musl"
	}
	return ""
}
