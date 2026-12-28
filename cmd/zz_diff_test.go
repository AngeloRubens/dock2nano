package cmd

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/gendiff"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

// the plan as startModeStep of 2d1084c made it
func zzOldPlan(res *observe.Result) (spec.StartPlan, bool) {
	kind := spec.Added
	sm, words, row := addedStartMode(res)
	byOption := false
	if sm == nil {
		sm, words, row, byOption = replacedStartMode(res)
		kind = spec.Replace
		if row.Command == "rewrite" {
			kind = spec.Rewrite
		}
	}
	if sm == nil {
		return spec.StartPlan{}, false
	}
	return startPlanOf(sm, words, row, kind, byOption), true
}

func zzNewPlan(res *observe.Result) (spec.StartPlan, bool) {
	if p, ok := tablePlan(res); ok {
		return p, true
	}
	return serverPlan(res)
}

func zzSysroot(t *testing.T, r *rand.Rand) string {
	switch r.IntN(10) {
	case 0:
		return ""
	case 1:
		return filepath.Join(t.TempDir(), "none")
	}
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "app"), 0o755)
	os.MkdirAll(filepath.Join(d, "srv"), 0o755)
	for _, f := range []string{"app/gunicorn.conf.py", "app/g.py", "gunicorn.conf.py", "srv/c.py", "srv/gunicorn.conf.py"} {
		p := filepath.Join(d, f)
		switch r.IntN(12) {
		case 0, 1, 2:
		case 3:
			os.Mkdir(p, 0o755)
		case 4:
			os.Symlink("/etc/hostname", p)
		default:
			os.WriteFile(p, []byte(gendiff.Conf(r)), 0o644)
		}
	}
	if r.IntN(3) == 0 {
		os.Mkdir(filepath.Join(d, "app", "dir"), 0o755)
		os.WriteFile(filepath.Join(d, "app", "big.py"), make([]byte, 1<<20+1), 0o644)
		os.Symlink("/etc/passwd", filepath.Join(d, "app", "out.py"))
	}
	return d
}

func TestZZDifferentialPlan(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	stats := map[string]int{}
	root := ""
	bad := 0
	for i := range 1500000 {
		if i%500 == 0 {
			root = zzSysroot(t, r)
		}
		res := &observe.Result{
			Program: gendiff.Program(r), Argv: gendiff.Argv(r), Env: gendiff.Env(r),
			WorkingDir: gendiff.Cwd(r), Sysroot: root, Children: 2,
		}
		if len(res.Argv) == 0 {
			continue
		}
		argv, env := slices.Clone(res.Argv), slices.Clone(res.Env)
		po, oko := zzOldPlan(res)
		pn, okn := zzNewPlan(res)
		if !slices.Equal(argv, res.Argv) || !slices.Equal(env, res.Env) {
			t.Fatalf("input changed: %q %q", argv, env)
		}
		if oko != okn || !reflect.DeepEqual(po, pn) {
			t.Errorf("program %q argv %q env %q cwd %q root %q\n old %v %#v\n new %v %#v", res.Program, res.Argv, res.Env, res.WorkingDir, res.Sysroot, oko, po, okn, pn)
			if bad++; bad > 15 {
				t.FailNow()
			}
		}
		if oko {
			k := po.Program + " " + string(po.Kind)
			if po.Skipped != "" {
				k += " skipped"
			}
			if po.Assumed != "" {
				k += " assumed"
			}
			stats[k]++
		}
	}
	t.Logf("plans: %v", stats)
}
