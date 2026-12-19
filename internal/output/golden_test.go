package output

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// Golden file of the writer: every file that Write makes for a fixed plan (path, mode and content),
// compared byte for byte with testdata/golden/write-tree.golden. DOCK2NANO_UPDATE_GOLDEN=1 rewrites it
// (see docs/golden.md). The paths are relative to the directory of the test.

const goldenUpdateEnv = "DOCK2NANO_UPDATE_GOLDEN"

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

func TestGoldenWriteTree(t *testing.T) {
	dir := t.TempDir()
	src1, src2 := filepath.Join(dir, "src1"), filepath.Join(dir, "src2")
	put(t, filepath.Join(src1, "usr/sbin/nginx"), "binary", 0o755)
	put(t, filepath.Join(src1, "etc/nginx/nginx.conf"), "events {}\n", 0o644)
	if err := os.Symlink("nginx", filepath.Join(src1, "usr/sbin/web")); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(src2, "app/server"), "server", 0o755)
	p := &plan.Plan{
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
	got := b.String()
	path := filepath.Join("testdata", "golden", "write-tree.golden")
	if os.Getenv(goldenUpdateEnv) == "1" {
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
