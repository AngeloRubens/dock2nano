package gen

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// write makes the files of a sysroot, one byte each.
func write(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A package with the rt.jar of a JDK 8, with its native libraries beside it, gets uname.sysname
// Linux and a report item; one without does not.
func TestSysnameLinuxForJDK8(t *testing.T) {
	cases := []struct {
		name string
		// files[0] is the file the item has to name
		files []string
		want  bool
	}{
		{"jre", []string{"opt/java/openjdk/lib/rt.jar", "opt/java/openjdk/lib/amd64/libjava.so"}, true},
		{"jre, only libjvm", []string{"opt/java/openjdk/lib/rt.jar", "opt/java/openjdk/lib/aarch64/server/libjvm.so"}, true},
		{"jdk", []string{"usr/lib/jvm/java-8-openjdk-amd64/jre/lib/rt.jar", "usr/lib/jvm/java-8-openjdk-amd64/jre/lib/amd64/libjava.so"}, true},
		{"jdk, only libjvm", []string{"usr/lib/jvm/java-7/jre/lib/rt.jar", "usr/lib/jvm/java-7/jre/lib/amd64/server/libjvm.so"}, true},
		{"jdk17", []string{"opt/java/openjdk/lib/modules", "opt/java/openjdk/lib/libjava.so"}, false},
		{"rt.jar of an application", []string{"app/rt.jar"}, false},
		{"lib/rt.jar of an application on JDK 17", []string{"app/lib/rt.jar", "opt/java/openjdk/lib/modules", "opt/java/openjdk/lib/libjava.so", "opt/java/openjdk/lib/server/libjvm.so"}, false},
		{"lib/rt.jar of an application before the one of the JRE", []string{"opt/java/openjdk/lib/rt.jar", "opt/java/openjdk/lib/amd64/libjava.so", "app/lib/rt.jar"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, c.files...)
			in := passedOverInput(t)
			in.Services["web"].Observed.Sysroot = root
			pl := mustGen(t, in)
			got, has := pl.Services[0].Manifest.ManifestPassthrough["uname"]
			said := false
			for _, it := range pl.Report {
				if it.Key == "uname" {
					said = strings.Contains(it.Message, "/"+c.files[0])
				}
			}
			if !c.want {
				if has {
					t.Errorf("uname = %v, want none", got)
				}
				return
			}
			if want := map[string]any{"sysname": "Linux"}; !reflect.DeepEqual(got, want) {
				t.Errorf("uname = %v, want %v", got, want)
			}
			if !said {
				t.Errorf("no uname item that names the file: %v", pl.Report)
			}
		})
	}
}

// A package of the hub used whole has its own files: the JDK of the observed image says nothing
// about it.
func TestSysnameNotSetForAWholeHubPackage(t *testing.T) {
	root := t.TempDir()
	write(t, root, "opt/java/openjdk/lib/rt.jar", "opt/java/openjdk/lib/amd64/libjava.so")
	in := passedOverInput(t)
	si := in.Services["web"]
	si.HubWhole = true
	si.Observed.Sysroot = root
	in.Services["web"] = si
	p := mustGen(t, in)
	if got, has := p.Services[0].Manifest.ManifestPassthrough["uname"]; has {
		t.Errorf("uname = %v, want none", got)
	}
	if got := itemsOf(p, "web", plan.Approximated, "uname"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}
