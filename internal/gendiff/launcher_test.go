package gendiff

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/trace"
	old "github.com/AngeloRubens/dock2nano/internal/traceold"
)

func TestOldAndNewLauncherAreTheSame(t *testing.T) {
	progs := append([]string{"/bin/busybox", "busybox", "/bin/fish", "/opt/x", "", "/usr/bin/env"}, programs...)
	ws := append([]string{"busybox", "dash", "ash", "zsh", "ksh", "mksh", "/bin/sh", "-ec", "-o", "exec npm start", "env -i npm run dev", "npm start && x", "--", "x.sh"}, words...)
	launched := 0
	for i := 0; i < 2000000; i++ {
		r := rand.New(rand.NewSource(int64(i)))
		p := pick(r, progs)
		var argv []string
		for n := r.Intn(6); n > 0; n-- {
			argv = append(argv, pick(r, ws))
		}
		show := func(name string, rest []string, ok bool) string { return fmt.Sprint(name, rest, ok) }
		a := show(trace.Launcher(p, argv))
		b := show(old.Launcher(p, argv))
		x, xok := trace.ShellCommand(p, argv)
		y, yok := old.ShellCommand(p, argv)
		if a != b || x != y || xok != yok || trace.Label(p, argv) != old.Label(p, argv) || trace.Supervisor(p, argv) != old.Supervisor(p, argv) {
			t.Fatalf("case %d differs: %q %q", i, p, argv)
		}
		if _, _, ok := trace.Launcher(p, argv); ok {
			launched++
		}
	}
	t.Logf("DIFF launcher: 2000000 cases, no difference; %d launchers", launched)
	if launched < 1000 {
		t.Error("too few launchers")
	}
}
