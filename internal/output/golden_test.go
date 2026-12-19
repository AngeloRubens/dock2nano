package output

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// Golden file of the writer: every file that Write makes for a fixed plan (path, mode and content),
// compared byte for byte with testdata/golden/write-tree.golden. DOCK2NANO_UPDATE_GOLDEN=1 rewrites it
// (see docs/golden.md). The paths are relative to the directory of the test.

const (
	goldenUpdateEnv = "DOCK2NANO_UPDATE_GOLDEN"
	goldenCIOKEnv   = "DOCK2NANO_GOLDEN_CI_OK"
)

var (
	goldenMu   sync.Mutex
	goldenSeen = map[string]string{}
)

// goldenUpdating says whether the files are rewritten; in a CI run only the workflow golden-gen may
// (DOCK2NANO_GOLDEN_CI_OK=1), because a job that rewrites the files compares nothing.
func goldenUpdating(t *testing.T) bool {
	t.Helper()
	if os.Getenv(goldenUpdateEnv) != "1" {
		return false
	}
	if (os.Getenv("CI") != "" || os.Getenv("GITHUB_ACTIONS") != "") && os.Getenv(goldenCIOKEnv) != "1" {
		t.Fatalf("%s=1 in a CI run: the golden files would be rewritten and nothing compared; only the workflow golden-gen may do that (%s=1)", goldenUpdateEnv, goldenCIOKEnv)
	}
	return true
}

// TestMain fails the run when a file of testdata/golden was not read by any test. It is skipped when
// -run selects tests and when the files are rewritten.
func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 && os.Getenv(goldenUpdateEnv) != "1" {
		if f := flag.Lookup("test.run"); f != nil && f.Value.String() == "" {
			goldenMu.Lock()
			entries, err := os.ReadDir(filepath.Join("testdata", "golden"))
			if err != nil {
				fmt.Fprintln(os.Stderr, "golden: cannot list testdata/golden:", err)
				code = 1
			}
			for _, e := range entries {
				if _, ok := goldenSeen[strings.TrimSuffix(e.Name(), ".golden")]; !ok {
					fmt.Fprintf(os.Stderr, "golden: testdata/golden/%s is not used by any test (remove it, or restore the test)\n", e.Name())
					code = 1
				}
			}
			goldenMu.Unlock()
		}
	}
	os.Exit(code)
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	goldenMu.Lock()
	goldenSeen[name] = t.Name()
	goldenMu.Unlock()
	path := filepath.Join("testdata", "golden", name+".golden")
	if goldenUpdating(t) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no golden file %s (%v); to create it run the tests with %s=1 (docs/golden.md)", path, err, goldenUpdateEnv)
	}
	if string(want) != got {
		t.Errorf("the files differ from %s (to accept the change on purpose run with %s=1, see docs/golden.md)\n%s", path, goldenUpdateEnv, lineDiff(string(want), got))
	}
}

func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	i := 0
	for i < len(w) && i < len(g) && w[i] == g[i] {
		i++
	}
	var b strings.Builder
	fmt.Fprintf(&b, "first difference at line %d (golden: %d lines, now: %d lines)\n", i+1, len(w), len(g))
	for j := max(0, i-3); j < i; j++ {
		b.WriteString("  " + w[j] + "\n")
	}
	for j := i; j < min(len(w), i+6); j++ {
		b.WriteString("- " + w[j] + "\n")
	}
	for j := i; j < min(len(g), i+6); j++ {
		b.WriteString("+ " + g[j] + "\n")
	}
	return b.String()
}

// writeTree writes the plan that mk makes (it is given the directory of the test) and returns the
// files of the result.
func writeTree(t *testing.T, mk func(dir string) *plan.Plan) string {
	t.Helper()
	dir := t.TempDir()
	p := mk(dir)
	out := filepath.Join(dir, "out")
	if _, err := Write(p, Options{OpsHome: filepath.Join(dir, "home"), ComposePath: filepath.Join(out, "compose.yaml")}); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, root := range []string{filepath.Join(dir, "home"), out} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(dir, path)
			info, err := d.Info()
			if err != nil {
				return err
			}
			switch {
			case d.IsDir():
				fmt.Fprintf(&b, "=== %s/ %v\n", rel, info.Mode().Perm())
			case info.Mode()&fs.ModeSymlink != 0:
				l, _ := os.Readlink(path)
				fmt.Fprintf(&b, "=== %s -> %s\n", rel, l)
			default:
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				fmt.Fprintf(&b, "=== %s %v\n%s", rel, info.Mode().Perm(), data)
				if len(data) > 0 && data[len(data)-1] != '\n' {
					b.WriteString("\n")
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

func TestGoldenWriteTree(t *testing.T) {
	checkGolden(t, "write-tree", writeTree(t, func(dir string) *plan.Plan {
		src1, src2 := filepath.Join(dir, "src1"), filepath.Join(dir, "src2")
		put(t, filepath.Join(src1, "usr/sbin/nginx"), "binary", 0o755)
		put(t, filepath.Join(src1, "etc/nginx/nginx.conf"), "events {}\n", 0o644)
		if err := os.Symlink("nginx", filepath.Join(src1, "usr/sbin/web")); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(src2, "app/server"), "server", 0o755)
		return &plan.Plan{
			Arch: "amd64",
			Compose: plan.ComposeFile{
				Packages: []plan.ComposePackage{
					{Pkg: "web", Name: "web", Local: true, Arch: "amd64", BaseVolumeSz: "200m"},
					{Pkg: "my-db", Name: "my-db", Local: true, Arch: "amd64"},
				},
				DNSSearch: []string{"service"},
			},
			Services: []plan.Service{
				{Name: "web", PackageName: "web", Sysroot: src1, Manifest: plan.Manifest{
					Program: "/usr/sbin/nginx", Args: []string{"nginx", "-g", "daemon off;"},
					Env: map[string]string{"B": "2", "A": "1"}, Version: "1", MapDirs: map[string]string{"/data": "/data"},
					BaseVolumeSz: "200m", DisableArgsCopy: true,
					RunConfig:           plan.RunConfig{Ports: []string{"80"}, UDPPorts: []string{"53"}},
					ManifestPassthrough: map[string]any{"cwd": "/app"},
				}},
				{Name: "my_db", PackageName: "my-db", Sysroot: src2, Manifest: plan.Manifest{Program: "/app/server"},
					PostUp: "#!/bin/sh\n" + plan.PostUpHeader + "\necho run\n", PostUpFile: plan.PostUpName("my-db"), PostUpPreserve: []string{"POSTGRES_PASSWORD"}},
			},
		}
	}))
}

// Three services in start order, with ports of both protocols in more than one service, so that the
// order of the packages of compose.yaml and the lists of ports of each manifest are fixed.
func TestGoldenWriteTreeThreeServices(t *testing.T) {
	checkGolden(t, "write-tree-three-services", writeTree(t, func(dir string) *plan.Plan {
		var services []plan.Service
		var pkgs []plan.ComposePackage
		for i, d := range []struct {
			name  string
			tcp   []string
			udp   []string
			vol   string
			extra map[string]string
		}{
			{"cache", []string{"6379"}, []string{"6380"}, "", nil},
			{"db", []string{"5432"}, []string{"5433"}, "1g", map[string]string{"PGDATA": "/var/lib/pg"}},
			{"web", []string{"80", "9000"}, []string{"53"}, "256m", map[string]string{"MODE": "prod", "A": "1"}},
		} {
			src := filepath.Join(dir, fmt.Sprintf("src%d", i))
			put(t, filepath.Join(src, d.name), d.name, 0o755)
			m := plan.Manifest{Program: "/" + d.name, Env: d.extra, BaseVolumeSz: d.vol}
			m.RunConfig.Ports, m.RunConfig.UDPPorts = d.tcp, d.udp
			services = append(services, plan.Service{Name: d.name, PackageName: fmt.Sprintf("%03d_%s", i+1, d.name), Sysroot: src, Manifest: m})
			pkgs = append(pkgs, plan.ComposePackage{Pkg: fmt.Sprintf("%03d_%s", i+1, d.name), Name: fmt.Sprintf("%03d_%s", i+1, d.name), Local: true, Arch: "amd64", BaseVolumeSz: d.vol})
		}
		return &plan.Plan{Arch: "amd64", Compose: plan.ComposeFile{Packages: pkgs, DNSSearch: []string{"service"}}, Services: services}
	}))
}
