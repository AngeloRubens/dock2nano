package gen

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A package with the rt.jar of a JDK 8 gets uname.sysname Linux and a report item; one without does
// not.
func TestSysnameLinuxForJDK8(t *testing.T) {
	cases := []struct {
		name, file string
		want       bool
	}{
		{"jre", "opt/java/openjdk/lib/rt.jar", true},
		{"jdk", "usr/lib/jvm/java-8-openjdk-amd64/jre/lib/rt.jar", true},
		{"jdk17", "opt/java/openjdk/lib/modules", false},
		{"rt.jar of an application", "app/rt.jar", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			p := filepath.Join(root, filepath.FromSlash(c.file))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			in := input(t, "services:\n  web:\n    image: web\n")
			in.Services["web"].Observed.Sysroot = root
			plan := mustGen(t, in)
			got, has := plan.Services[0].Manifest.ManifestPassthrough["uname"]
			said := false
			for _, it := range plan.Report {
				if it.Key == "uname" {
					said = strings.Contains(it.Message, "/"+c.file)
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
				t.Errorf("no uname item that names the file: %v", plan.Report)
			}
		})
	}
}
