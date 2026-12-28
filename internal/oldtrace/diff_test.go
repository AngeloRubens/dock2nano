package oldtrace_test

import (
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/gendiff"
	"github.com/AngeloRubens/dock2nano/internal/oldtrace"
	"github.com/AngeloRubens/dock2nano/internal/spec/django"
	"github.com/AngeloRubens/dock2nano/internal/spec/gunicorn"
	"github.com/AngeloRubens/dock2nano/internal/spec/pyserver"
	"github.com/AngeloRubens/dock2nano/internal/spec/uvicorn"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// advice with a reader that records what it is asked: same advice and same reads
func TestZZDifferentialAdvice(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	bad := 0
	for range 3000000 {
		program, argv, cwd := gendiff.Program(r), gendiff.Argv(r), gendiff.Cwd(r)
		conf, mode := gendiff.Conf(r), r.IntN(6)
		var log *[]string
		read := func(p string) ([]byte, bool) {
			*log = append(*log, p)
			switch mode {
			case 0:
				return nil, false
			case 1:
				return []byte{}, false
			}
			return []byte(conf), true
		}
		var or oldtrace.FileReader = read
		var nr trace.FileReader = read
		if mode == 2 {
			or, nr = nil, nil
		}
		var l1, l2 []string
		log = &l1
		o, oko := oldtrace.SingleProcessIn(program, argv, cwd, or)
		log = &l2
		var n pyserver.Advice
		okn := false
		if a, ok := django.Advise(program, argv); ok {
			n, okn = a, true
		} else if a, ok := uvicorn.Advise(program, argv); ok {
			n, okn = a, true
		} else {
			n, okn = gunicorn.Advise(program, argv, cwd, nr)
		}
		if oko != okn || !reflect.DeepEqual(o, oldtrace.SingleProcessAdvice(n)) || !reflect.DeepEqual(l1, l2) {
			t.Errorf("program %q argv %q cwd %q mode %d conf %q\n old %v %#v %q\n new %v %#v %q", program, argv, cwd, mode, conf, oko, o, l1, okn, n, l2)
			if bad++; bad > 15 {
				t.FailNow()
			}
		}
	}
}

func zzSame(t *testing.T, src string) {
	s1, u1 := oldtrace.ReadGunicornConf(src)
	s2, u2 := gunicorn.ReadGunicornConf(src)
	if !reflect.DeepEqual(s1, s2) || !reflect.DeepEqual(u1, u2) {
		t.Fatalf("%q: old %v %q new %v %q", src, s1, u1, s2, u2)
	}
}

func FuzzZZConf(f *testing.F) {
	r := rand.New(rand.NewPCG(7, 8))
	for range 2000 {
		f.Add(gendiff.Conf(r))
	}
	f.Fuzz(zzSame)
}

func FuzzZZArgv(f *testing.F) {
	f.Add("/usr/local/bin/python3", "gunicorn\x01-k\x01uvicorn.workers.UvicornWorker\x01app:app", "/app", "bind=':1'\n")
	f.Add("/usr/local/bin/uvicorn", "uvicorn\x01app:app\x01--workers\x014", "", "")
	f.Add("/usr/local/bin/python3", "python\x01manage.py\x01runserver", "", "")
	f.Fuzz(func(t *testing.T, program, joined, cwd, conf string) {
		argv := strings.Split(joined, "\x01")
		read := func(string) ([]byte, bool) { return []byte(conf), true }
		o, oko := oldtrace.SingleProcessIn(program, argv, cwd, read)
		n, okn := django.Advise(program, argv)
		if !okn {
			n, okn = uvicorn.Advise(program, argv)
		}
		if !okn {
			n, okn = gunicorn.Advise(program, argv, cwd, read)
		}
		if oko != okn || !reflect.DeepEqual(o, oldtrace.SingleProcessAdvice(n)) {
			t.Fatalf("old %v %#v new %v %#v", oko, o, okn, n)
		}
	})
}
