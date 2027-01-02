package jvmswap

import (
	"encoding/binary"
	"testing"
)

// elf64 builds the start of an ELF64 file for x86-64 with one PT_INTERP
// program header (and none when interp is empty). The section header table
// is announced and not present, as in a cut file.
func elf64(interp string) []byte {
	const phoff, phsize = 64, 56
	b := make([]byte, 4096)
	copy(b, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	le := binary.LittleEndian
	le.PutUint16(b[16:], 3)  // ET_DYN
	le.PutUint16(b[18:], 62) // EM_X86_64
	le.PutUint32(b[20:], 1)
	le.PutUint64(b[32:], phoff)
	le.PutUint64(b[40:], 1<<20) // e_shoff, beyond the head
	le.PutUint16(b[52:], 64)
	le.PutUint16(b[54:], phsize)
	le.PutUint16(b[60:], 20) // e_shnum
	le.PutUint16(b[62:], 19)
	if interp != "" {
		le.PutUint16(b[56:], 1)
		off := phoff + phsize
		le.PutUint32(b[phoff:], 3) // PT_INTERP
		le.PutUint64(b[phoff+8:], uint64(off))
		le.PutUint64(b[phoff+32:], uint64(len(interp)+1))
		le.PutUint64(b[phoff+40:], uint64(len(interp)+1))
		copy(b[off:], interp)
	}
	return b
}

func TestInterpreter(t *testing.T) {
	for _, in := range []string{"/lib/ld-musl-x86_64.so.1", "/lib64/ld-linux-x86-64.so.2"} {
		if got := Interpreter(elf64(in)); got != in {
			t.Errorf("Interpreter = %q, want %q", got, in)
		}
	}
	if got := Interpreter(elf64("")); got != "" {
		t.Errorf("no interpreter: %q", got)
	}
	if got := Interpreter([]byte("#!/bin/sh\n")); got != "" {
		t.Errorf("a script: %q", got)
	}
	if got := Interpreter(elf64("/lib/ld-musl-x86_64.so.1")[:20]); got != "" {
		t.Errorf("a cut header: %q", got)
	}
}

func TestMuslFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		head []byte
		want string
	}{
		{"/app/bin/tool", elf64("/lib/ld-musl-x86_64.so.1"), "interpreter /lib/ld-musl-x86_64.so.1"},
		{"/app/bin/glibc-tool", elf64("/lib64/ld-linux-x86-64.so.2"), ""},
		{"/app/lib/libnetty_transport_native_epoll_x86_64-linux-musl.so", elf64(""), "the name says musl"},
		{"/app/lib/libfoo.so", elf64(""), ""},
		{"/app/run.sh", []byte("#!/bin/sh\n"), ""},
		{"/app/musl-notes.txt", []byte("hello"), ""},
	} {
		if got := MuslFile(tc.name, tc.head); got != tc.want {
			t.Errorf("MuslFile(%s) = %q, want %q", tc.name, got, tc.want)
		}
	}
}
