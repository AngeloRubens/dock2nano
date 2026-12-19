package output

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/goldentest"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// Golden file of the writer: every file that Write makes for a fixed plan (path, mode and content),
// compared byte for byte with testdata/golden/write-tree.golden. DOCK2NANO_UPDATE_GOLDEN=1 rewrites it
// (see docs/golden.md). The paths are relative to the directory of the test.

var golden = goldentest.New()

func TestMain(m *testing.M) { golden.Main(m) }

func checkGolden(t *testing.T, name, got string) { t.Helper(); golden.Check(t, name, got) }

// writeTree writes the plan that mk makes (it is given the directory of the test) and returns the
// files of the result.
func writeTree(t *testing.T, mk func(dir string) *plan.Plan) string {
	t.Helper()
	// the modes of the directories depend on the umask of the process
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)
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

// A package of the hub that is not in the local packages of ops: the keys local and arch are left out of
// compose.yaml.
func TestGoldenWriteTreeHubPackage(t *testing.T) {
	checkGolden(t, "write-tree-hub-package", writeTree(t, func(dir string) *plan.Plan {
		src := filepath.Join(dir, "src")
		put(t, filepath.Join(src, "web"), "web", 0o755)
		return &plan.Plan{
			Arch: "amd64",
			Compose: plan.ComposeFile{Packages: []plan.ComposePackage{
				{Pkg: "eyberg/ops-dns:0.0.1", Name: "ops-dns"},
				{Pkg: "web", Name: "web", Local: true, Arch: "amd64"},
				{Pkg: "eyberg/nginx:1.28.3", Name: "proxy", Arch: "amd64", BaseVolumeSz: "200m"},
			}},
			Services: []plan.Service{{Name: "web", PackageName: "web", Sysroot: src, Manifest: plan.Manifest{Program: "/web"}}},
		}
	}))
}
