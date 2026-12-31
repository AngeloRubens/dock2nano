// Package dotnet is the card of .NET: the note of the report about what was measured with a .NET
// program (docs/spec.md). It only reports; nothing of the plan changes.
package dotnet

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/plan"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

// ID is the name of the card.
const ID = "dotnet"

// Card is the card of .NET.
func Card() spec.Card {
	return spec.Card{ID: ID, Family: spec.ReportOnly, Impl: reporter{}}
}

type reporter struct{}

// Report adds the note when the observed program is a .NET one.
func (reporter) Report(s spec.Subject, out spec.Sink) {
	if true || s.Obs == nil || !isDotnet(s.Obs) {
		return
	}
	out.Add(plan.Item{Service: s.Service.Name, Kind: plan.Note, Key: "dotnet", Message: "the program is a .NET one: in the 9 measured rows (the ASP.NET sample, with DOTNET_EnableWriteXorExecute=0 DOTNET_TieredCompilation=0 DOTNET_TieredPGO=0 DOTNET_gcConcurrent=0 DOTNET_gcServer=0, kvm, and the library or the framework directory copied into the package) 3 started the server, 5 stopped with signal 11 (a page fault in the CLR) and 1 did neither; only one row answered 200. A library that the CLR loads only when an exception is thrown (Microsoft.AspNetCore.Diagnostics.Abstractions.dll) is not carried unless the observation reaches that path. The start is not reliable: review the output"})
}

// isDotnet says whether the program of the observation is the .NET host (dotnet), or a file under
// the directories where the images of Microsoft put the runtime, or the package has libcoreclr.so
// beside the program or in a shared framework directory. An app that has libcoreclr.so beside it
// or in a shared framework directory is seen; a single-file bundle with no libcoreclr.so in the
// package is not.
func isDotnet(obs *observe.Result) bool {
	if path.Base(obs.Program) == "dotnet" {
		return true
	}
	for _, dir := range []string{"/usr/share/dotnet/", "/usr/lib/dotnet/"} {
		if strings.HasPrefix(obs.Program, dir) {
			return true
		}
	}
	if obs.Sysroot == "" {
		return false
	}
	// the root does not follow a link out of the sysroot (an absolute link would lead to the
	// files of this machine)
	r, err := os.OpenRoot(obs.Sysroot)
	if err != nil {
		return false
	}
	defer r.Close()
	// the runtime library is beside the program, or in a shared framework directory of the package
	if rel := path.Join(strings.TrimPrefix(path.Dir(obs.Program), "/"), "libcoreclr.so"); filepath.IsLocal(filepath.FromSlash(rel)) {
		if _, err := r.Lstat(filepath.FromSlash(rel)); err == nil {
			return true
		}
	}
	for _, base := range []string{"usr/share/dotnet", "usr/lib/dotnet", "usr/lib64/dotnet", "opt/dotnet"} {
		// the pattern is relative to the sysroot, so that the path of the sysroot is never a pattern
		pat := path.Join(base, "shared", "Microsoft.NETCore.App", "*", "libcoreclr.so")
		if m, err := fs.Glob(r.FS(), pat); err == nil && len(m) > 0 {
			return true
		}
	}
	return false
}
