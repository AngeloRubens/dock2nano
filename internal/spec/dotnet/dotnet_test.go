package dotnet

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/observe"
)

func TestIsDotnetSeesTheRuntimeLibraryOfThePackage(t *testing.T) {
	for _, c := range []struct {
		name, program, lib string
		want               bool
	}{
		{"beside the program", "/app/Web", "app/libcoreclr.so", true},
		{"shared framework in usr/share", "/app/Web", "usr/share/dotnet/shared/Microsoft.NETCore.App/8.0.1/libcoreclr.so", true},
		{"shared framework in usr/lib", "/app/Web", "usr/lib/dotnet/shared/Microsoft.NETCore.App/8.0.1/libcoreclr.so", true},
		{"shared framework in usr/lib64", "/app/Web", "usr/lib64/dotnet/shared/Microsoft.NETCore.App/8.0.1/libcoreclr.so", true},
		{"shared framework in opt", "/app/Web", "opt/dotnet/shared/Microsoft.NETCore.App/8.0.1/libcoreclr.so", true},
		{"program with a glob character in its path", "/app/[x]/Web", "app/[x]/libcoreclr.so", true},
		{"in another directory", "/app/Web", "other/libcoreclr.so", false},
		{"no library", "/app/Web", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			if c.lib != "" {
				f := filepath.Join(root, filepath.FromSlash(c.lib))
				if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(f, nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := isDotnet(&observe.Result{Program: c.program, Sysroot: root}); got != c.want {
				t.Errorf("isDotnet = %v, want %v", got, c.want)
			}
		})
	}
	if isDotnet(&observe.Result{Program: "/app/Web"}) {
		t.Error("isDotnet is true with no sysroot")
	}
}

func TestIsDotnetDoesNotFollowALinkOutOfTheSysroot(t *testing.T) {
	// the runtime is on the machine that builds, outside the sysroot: an absolute link must not lead there
	outside := t.TempDir()
	lib := filepath.Join(outside, "shared", "Microsoft.NETCore.App", "8.0.0", "libcoreclr.so")
	if err := os.MkdirAll(filepath.Dir(lib), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lib, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "libcoreclr.so"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "usr", "share"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "usr", "share", "dotnet")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "app")); err != nil {
		t.Fatal(err)
	}
	if isDotnet(&observe.Result{Program: "/srv/Web", Sysroot: root}) {
		t.Error("isDotnet follows usr/share/dotnet out of the sysroot")
	}
	// the directory of the program is the link
	if isDotnet(&observe.Result{Program: "/app/Web", Sysroot: root}) {
		t.Error("isDotnet follows the directory of the program out of the sysroot")
	}
}

func TestIsDotnetDoesNotReadTheSysrootPathAsAPattern(t *testing.T) {
	// the sysroot has glob characters in its path: only a pattern relative to it finds the library
	root := filepath.Join(t.TempDir(), "[a]*?")
	lib := filepath.Join(root, "usr", "share", "dotnet", "shared", "Microsoft.NETCore.App", "8.0.1", "libcoreclr.so")
	if err := os.MkdirAll(filepath.Dir(lib), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lib, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if !isDotnet(&observe.Result{Program: "/app/Web", Sysroot: root}) {
		t.Error("isDotnet is false for a sysroot with glob characters in its path")
	}
}
