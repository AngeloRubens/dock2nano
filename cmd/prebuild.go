package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
	"github.com/AngeloRubens/dock2nano/internal/textclean"
)

// prebuildFS is what the pre-build checks read from the disk. The methods
// with In read inside a directory: a link whose target is outside it is an
// error.
type prebuildFS interface {
	// Stat follows links.
	Stat(name string) (fs.FileInfo, error)
	// Glob matches a slash separated pattern against the tree under dir.
	Glob(dir, pattern string) ([]string, error)
	// StatIn is Stat of rel inside dir.
	StatIn(dir, rel string) (fs.FileInfo, error)
	// OpenIn opens the regular file rel inside dir, following links that stay
	// inside dir; a pipe, a device or a directory is an error and is never
	// opened.
	OpenIn(dir, rel string) (io.ReadCloser, error)
	// ReadDirIn lists the directory rel inside dir, sorted by name.
	ReadDirIn(dir, rel string) ([]os.DirEntry, error)
}

// osFS is prebuildFS on the real disk.
type osFS struct{}

func (osFS) Stat(name string) (fs.FileInfo, error) {
	return os.Stat(name)
}

func (osFS) Glob(dir, pattern string) ([]string, error) {
	return fs.Glob(os.DirFS(dir), pattern)
}

func (osFS) StatIn(dir, rel string) (fs.FileInfo, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Stat(rel)
}

// OpenIn looks at the file before it opens it, so that a device is not
// opened, opens it without waiting (a pipe without a writer does not block the
// open) and checks the opened file, not the name, so that the answer is the one
// of the file that is read.
func (osFS) OpenIn(dir, rel string) (io.ReadCloser, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	fi, err := root.Stat(rel)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	f, err := root.OpenFile(rel, os.O_RDONLY|openNonblock, 0)
	if err != nil {
		return nil, err
	}
	fi, err = f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		f.Close()
		return nil, errors.New("not a regular file")
	}
	return f, nil
}

func (osFS) ReadDirIn(dir, rel string) ([]os.DirEntry, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	d, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	ents, err := d.ReadDir(-1)
	slices.SortFunc(ents, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return ents, err
}

// prebuildInput is what the checks before docker build need.
type prebuildInput struct {
	// File is the parsed Dockerfile.
	File *dockerfile.File
	// Target is the stage that is built; empty for the last one.
	Target string
	// ContextDir is the absolute build context.
	ContextDir string
	// Args are the build arguments that are passed to docker build.
	Args map[string]string
	// Single is true when the project has one service only.
	Single bool
	// CommandSet is true when the command of the service is given by the
	// compose file or by --command: it replaces the CMD of the Dockerfile.
	CommandSet bool
	// EntrypointSet is true when the compose file gives an entrypoint, which
	// replaces the ENTRYPOINT of the Dockerfile.
	EntrypointSet bool
	// ContextNames are the names of build.additional_contexts of the service.
	// The tool does not pass them to docker.
	ContextNames []string
	// FS reads the disk; nil means the real disk.
	FS prebuildFS
}

// predefinedArgs are the names of build arguments that are not warned about:
// the ones docker gives a value to, written as docker spells them, and
// SOURCE_DATE_EPOCH, which BuildKit reads when it is given, so that a
// Dockerfile may declare it without a default. The BUILDKIT_ names are
// covered in isPredefinedArg.
var predefinedArgs = map[string]bool{
	"TARGETPLATFORM": true, "TARGETOS": true, "TARGETARCH": true, "TARGETVARIANT": true,
	"BUILDPLATFORM": true, "BUILDOS": true, "BUILDARCH": true, "BUILDVARIANT": true,
	"SOURCE_DATE_EPOCH": true,
}

// proxyArgs are the predefined proxy arguments, which docker also accepts in
// lower case.
var proxyArgs = map[string]bool{
	"HTTP_PROXY": true, "HTTPS_PROXY": true, "FTP_PROXY": true, "NO_PROXY": true, "ALL_PROXY": true,
}

// isPredefinedArg tells whether the build argument is one that docker or
// BuildKit defines or reads (the names above, the proxy names in either case,
// and every name that starts with BUILDKIT_), so that it is not warned about.
func isPredefinedArg(name string) bool {
	return predefinedArgs[name] || strings.HasPrefix(name, "BUILDKIT_") || proxyArgs[strings.ToUpper(name)]
}

// prebuildChecks reads the Dockerfile and the context before docker build and
// returns what is likely to fail or to give an image that does not run. It
// never blocks: docker decides. Every text is a warning for the caller to
// print.
func prebuildChecks(in prebuildInput) []string {
	if in.File == nil || len(in.File.Stages) == 0 {
		return nil
	}
	if in.FS == nil {
		in.FS = osFS{}
	}
	target := in.File.Final()
	if in.Target != "" {
		target = in.File.Stage(in.Target)
	}
	if target == nil {
		return nil
	}
	built := builtStages(in.File, target)
	var out []string
	out = append(out, checkArgs(in, built)...)
	out = append(out, checkSources(in, built)...)
	out = append(out, checkEntrypointOnly(in, target)...)
	out = append(out, checkLoopback(in, target)...)
	out = append(out, checkContextNames(in, built)...)
	return out
}

// checkContextNames warns about a FROM NAME or COPY --from=NAME of a built
// stage where NAME is a key of build.additional_contexts and not the name of a
// stage of the Dockerfile. The tool does not pass named contexts to docker
// (there is no --build-context), so docker takes NAME as an image: it pulls
// it (the build fails when the registry has no such image, and succeeds with
// the content of the registry when it has, as it has for node or alpine).
// Only the name as written is compared: a FROM with a variable or a tag
// (FROM node:20) is not matched.
func checkContextNames(in prebuildInput, built []*dockerfile.Stage) []string {
	if len(in.ContextNames) == 0 {
		return nil
	}
	var out []string
	warn := func(name, how string, line int) {
		out = append(out, fmt.Sprintf("the %s of the Dockerfile (line %d) names %q, which is a named build context of this service (build.additional_contexts): "+
			"this tool does not pass named contexts to docker, so docker takes %q as an image and pulls it from the registry: "+
			"the build fails, or it succeeds with the content of that image instead of the context. "+
			"Build the image yourself (docker compose build) and convert from that image",
			how, line, clean(name), clean(name)))
	}
	for _, st := range built {
		if slices.Contains(in.ContextNames, st.Base) && in.File.BaseStage(st) == nil {
			warn(st.Base, "FROM", st.Line)
		}
		for _, c := range st.Copies {
			if c.From != "" && slices.Contains(in.ContextNames, c.From) && in.File.Stage(c.From) == nil {
				warn(c.From, c.Instruction+" --from", c.Line)
			}
		}
	}
	return out
}

// builtStages are the stages that docker builds for the target: the target,
// the stages it builds on and the stages it copies from, in file order.
func builtStages(f *dockerfile.File, target *dockerfile.Stage) []*dockerfile.Stage {
	seen := map[*dockerfile.Stage]bool{}
	var visit func(s *dockerfile.Stage)
	visit = func(s *dockerfile.Stage) {
		if s == nil || seen[s] {
			return
		}
		seen[s] = true
		visit(f.BaseStage(s))
		for _, c := range s.Copies {
			if c.From != "" {
				visit(f.Stage(c.From))
			}
		}
	}
	visit(target)
	var out []*dockerfile.Stage
	for _, s := range f.Stages {
		if seen[s] {
			out = append(out, s)
		}
	}
	return out
}

// checkArgs warns about an ARG that has no default and is not given. An ARG
// before the first FROM counts only when a built stage uses it in its FROM,
// without a default written in the reference (${V:-x}, ${V-x}, ${V:+x},
// ${V+x}). An empty default (${V:-}, ${V-}) is such a default too: it is the
// choice of the author, like ARG V= . An ARG of a stage is warned about only
// when a later instruction of the stage reads it without a default written in
// the reference (before an ENV of the same name replaces it), and not when a
// later ARG of the same name has a default.
func checkArgs(in prebuildInput, built []*dockerfile.Stage) []string {
	var out []string
	warned := map[string]bool{}
	warn := func(name, where string) {
		if warned[name] || isPredefinedArg(name) {
			return
		}
		if _, ok := in.Args[name]; ok {
			return
		}
		warned[name] = true
		out = append(out, fmt.Sprintf("the Dockerfile has ARG %s without a default (%s) and it is not given: docker build gets an empty value. "+
			"Give it in the compose file (build.args) or, with --dockerfile, with --build-arg %s=VALUE", name, where, name))
	}
	globalDefault := map[string]bool{}
	for _, a := range in.File.Args {
		if a.HasDefault {
			globalDefault[a.Name] = true
		}
	}
	for _, a := range in.File.Args {
		if a.HasDefault {
			continue
		}
		q := regexp.QuoteMeta(a.Name)
		use := regexp.MustCompile(`\$` + q + `\b|\$\{` + q + `(?:\}|:?\?)`)
		for _, st := range built {
			if use.MatchString(st.Base) {
				warn(a.Name, fmt.Sprintf("before the first FROM, used in the FROM of line %d", st.Line))
				break
			}
		}
	}
	for _, st := range built {
		for i, a := range st.Args {
			if a.HasDefault || globalDefault[a.Name] || !argIsRead(in.File, built, st, i) {
				continue
			}
			warn(a.Name, fmt.Sprintf("in the stage of line %d", st.Line))
		}
	}
	return out
}

// hasGlobMeta tells whether p holds a character of a glob pattern.
func hasGlobMeta(p string) bool { return strings.ContainsAny(p, "*?[") }

// checkSources warns about the COPY and ADD sources that are not in the
// context, and adds what is found there that looks like the build step. A
// source with "**" is not checked: Go's pattern match reads it as "*".
func checkSources(in prebuildInput, built []*dockerfile.Stage) []string {
	var out []string
	seen := map[string]bool{}
	missing := false
	for _, st := range built {
		for ci, c := range st.Copies {
			if c.From != "" {
				continue
			}
			var refs [][]int
			if ci < len(st.CopyRefs) {
				refs = st.CopyRefs[ci]
			}
			for k, written := range c.Sources {
				src := written
				var usedArgs []argUse
				// a $ that is escaped or in single quotes is a character of the name
				if strings.Contains(src, "$") && (k >= len(refs) || len(refs[k]) > 0) {
					var ok bool
					var at []int
					if k < len(refs) {
						at = refs[k]
					}
					if src, usedArgs, ok = expandSource(in, st, c.Line, src, at, k >= len(refs)); !ok {
						// the value is not known (a platform name such as
						// TARGETPLATFORM, or an ARG without a default), but the
						// directory before the first variable does not depend on it
						if dir := directoryBeforeVariable(written, at); dir != "" && !seen["dir:"+dir] {
							seen["dir:"+dir] = true
							if !sourceExists(in, dir) {
								missing = true
								out = append(out, fmt.Sprintf("%s source %q (line %d) has a variable with no known value (a platform name such as TARGETPLATFORM, or an ARG without a default), "+
									"but its directory %q is not in the build context %s whatever the value is; .dockerignore is not checked here. "+
									"docker build will fail unless a step before it makes the directory", c.Instruction, written, c.Line, dir, in.ContextDir))
							}
						}
						continue
					}
				}
				if src == "" || strings.Contains(src, "$") || strings.Contains(src, "://") || strings.HasPrefix(src, "git@") || strings.Contains(src, "**") {
					continue
				}
				rel := filepath.Clean(filepath.FromSlash(strings.TrimLeft(src, "/")))
				if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					continue
				}
				if seen[rel] {
					continue
				}
				seen[rel] = true
				if sourceExists(in, rel) {
					continue
				}
				missing = true
				w := fmt.Sprintf("%s source %q (line %d) is not in the build context %s; .dockerignore is not checked here. "+
					"docker build will fail unless a step before it makes the file", c.Instruction, src, c.Line, in.ContextDir)
				if src != written {
					w += fmt.Sprintf(". The source is written %q and is expanded with the values of the Dockerfile and the build arguments given", written)
					var defaults, given []string
					for _, u := range usedArgs {
						if u.given {
							given = append(given, u.name)
						} else {
							defaults = append(defaults, u.name)
						}
					}
					if len(defaults) > 0 {
						w += "; it uses ARG " + strings.Join(defaults, ", ") + " with the default of the Dockerfile, which the compose file (build.args) or --build-arg NAME=VALUE can change"
					}
					if len(given) > 0 {
						w += "; the value of ARG " + strings.Join(given, ", ") + " was given with build.args or --build-arg"
					}
				}
				out = append(out, w)
			}
		}
	}
	if missing {
		lines, notes := buildHints(in)
		if len(lines) > 0 {
			out = append(out, "candidates for the step that makes the missing files, found in the context (not run by this tool, a hint only):\n  "+strings.Join(lines, "\n  "))
		}
		out = append(out, notes...)
	}
	return out
}

// directoryBeforeVariable is the directory of a COPY or ADD source that comes
// before the first variable reference, as a path relative to the context, or
// "" when there is none that can be checked (the source starts with the
// variable, is a URL, has a pattern in that part, or leaves the context). at
// are the offsets of the $ that are references (nil: every $).
func directoryBeforeVariable(written string, at []int) string {
	i := strings.Index(written, "$")
	if len(at) > 0 {
		i = slices.Min(at)
	}
	if i <= 0 || i > len(written) {
		return ""
	}
	head := written[:i]
	j := strings.LastIndex(head, "/")
	if j < 0 {
		return ""
	}
	head = head[:j]
	if head == "" || strings.Contains(head, "$") || hasGlobMeta(head) || strings.Contains(head, "://") || strings.HasPrefix(head, "git@") {
		return ""
	}
	rel := filepath.Clean(filepath.FromSlash(strings.TrimLeft(head, "/")))
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return rel
}

func sourceExists(in prebuildInput, rel string) bool {
	if hasGlobMeta(rel) {
		m, err := in.FS.Glob(in.ContextDir, filepath.ToSlash(rel))
		// a pattern that cannot be read is not reported as missing
		return err != nil || len(m) > 0
	}
	_, err := in.FS.Stat(filepath.Join(in.ContextDir, rel))
	return err == nil
}

var (
	makeTarget  = regexp.MustCompile(`^((?:build|all|dist|release|package|binary|binaries|compile)[A-Za-z0-9_.-]*)\s*:($|[^=])`)
	taskKey     = regexp.MustCompile(`^tasks:\s*(?:#.*)?$`)
	blockScalar = regexp.MustCompile(`^[|>](?:[0-9][+-]?|[+-][0-9]?)?\s*(?:#.*)?$`)
	taskName    = regexp.MustCompile(`^(build[A-Za-z0-9_.:-]*):\s*$`)
	runKey      = regexp.MustCompile(`^(\s*)(-\s+)?run:\s*(.*)$`)
	buildCmd    = regexp.MustCompile(`\bmake\b|go build|npm run build|yarn build|pnpm (?:run )?build|goreleaser|cargo build|\bmvn\b|gradlew?\b`)
)

const (
	// maxHints is the number of candidate lines that are printed.
	maxHints = 3
	// maxHintFile is the most that is read of a file of the context.
	maxHintFile = 1 << 20
	// maxWorkflowFiles is the number of workflow files that are read.
	maxWorkflowFiles = 20
)

// hintSource is one source of hints: lines, and a note for a file that could
// not be read as a whole.
type hintSource func(prebuildInput) (lines []string, note string)

// plainHint is a source that has no note.
func plainHint(f func(prebuildInput) []string) hintSource {
	return func(in prebuildInput) ([]string, string) { return f(in), "" }
}

// buildHints looks in the context for what makes the files that a Dockerfile
// copies. Each source of a hint is one entry of a small table; the first lines
// found are returned, at most maxHints, and the sources after the third line
// are not read. The notes are those of the sources that were read.
func buildHints(in prebuildInput) (lines, notes []string) {
	sources := []hintSource{plainHint(hintMake), plainHint(hintTaskfile), plainHint(hintGoreleaser), hintPackageJSON, plainHint(hintWorkflows), plainHint(hintBuildFiles)}
	for _, f := range sources {
		if len(lines) >= maxHints {
			break
		}
		l, note := f(in)
		if note != "" {
			notes = append(notes, note)
		}
		for _, x := range l {
			if len(lines) < maxHints {
				lines = append(lines, x)
			}
		}
	}
	return lines, notes
}

// readSmall reads a file of the context, at most maxHintFile bytes, and tells
// whether the file is longer. A file that is not a regular file (after links
// are followed) or is not there gives nil, so that a pipe or a device cannot
// make the tool wait.
func readSmall(in prebuildInput, rel string) ([]byte, bool) {
	r, err := in.FS.OpenIn(in.ContextDir, rel)
	if err != nil {
		return nil, false
	}
	defer r.Close()
	b, _ := io.ReadAll(io.LimitReader(r, maxHintFile+1))
	if b == nil {
		b = []byte{}
	}
	if len(b) > maxHintFile {
		return b[:maxHintFile], true
	}
	return b, false
}

// readLines is readSmall cut into lines; nil when the file is not read.
func readLines(in prebuildInput, rel string) []string {
	b, _ := readSmall(in, rel)
	if b == nil {
		return nil
	}
	return strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
}

// buildFiles are the project files that name a build tool, with the command
// of that tool.
var buildFiles = []struct{ file, cmd string }{
	{"pom.xml", "mvn package"},
	{"build.gradle", "gradle build"},
	{"build.gradle.kts", "gradle build"},
	{"Cargo.toml", "cargo build"},
}

// hintBuildFiles names the build tool of a project file that is in the
// context. The command is a guess from the name of the file.
func hintBuildFiles(in prebuildInput) []string {
	var out []string
	for _, b := range buildFiles {
		fi, err := in.FS.StatIn(in.ContextDir, b.file)
		if err == nil && fi.Mode().IsRegular() {
			cmd := b.cmd
			if strings.HasPrefix(cmd, "gradle ") {
				if wi, err := in.FS.StatIn(in.ContextDir, "gradlew"); err == nil && wi.Mode().IsRegular() {
					cmd = "./gradlew build"
				}
			}
			out = append(out, fmt.Sprintf("found in %s: build file of the project (%s)", b.file, cmd))
		}
	}
	return out
}

func hintMake(in prebuildInput) []string {
	for _, name := range []string{"Makefile", "makefile", "GNUmakefile"} {
		lines := readLines(in, name)
		if lines == nil {
			continue
		}
		var out []string
		for _, l := range lines {
			if m := makeTarget.FindStringSubmatch(l); m != nil {
				out = append(out, fmt.Sprintf("found in %s: target %q (make %s)", name, m[1], m[1]))
				if len(out) >= maxHints {
					break
				}
			}
		}
		return out
	}
	return nil
}

// hintTaskfile lists the tasks whose name starts with build. The tasks are the
// keys of the first level under "tasks:", with whatever indentation the file
// uses.
func hintTaskfile(in prebuildInput) []string {
	for _, name := range []string{"Taskfile.yml", "Taskfile.yaml"} {
		lines := readLines(in, name)
		if lines == nil {
			continue
		}
		var out []string
		inTasks := false
		indent := -1
		for _, l := range lines {
			l = strings.TrimRight(l, " \t")
			t := strings.TrimLeft(l, " ")
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			ind := len(l) - len(t)
			if ind == 0 {
				inTasks = taskKey.MatchString(t)
				indent = -1
				continue
			}
			if !inTasks {
				continue
			}
			if indent < 0 {
				indent = ind
			}
			if ind != indent {
				continue
			}
			if m := taskName.FindStringSubmatch(t); m != nil {
				out = append(out, fmt.Sprintf("found in %s: task %q (task %s)", name, m[1], m[1]))
				if len(out) >= maxHints {
					break
				}
			}
		}
		return out
	}
	return nil
}

func hintGoreleaser(in prebuildInput) []string {
	for _, name := range []string{".goreleaser.yaml", ".goreleaser.yml"} {
		if _, err := in.FS.StatIn(in.ContextDir, name); err == nil {
			return []string{fmt.Sprintf("found in %s: a goreleaser configuration (goreleaser build --snapshot --clean)", name)}
		}
	}
	return nil
}

func hintPackageJSON(in prebuildInput) ([]string, string) {
	b, big := readSmall(in, "package.json")
	if b == nil {
		return nil, ""
	}
	if big {
		return nil, "package.json is larger than 1 MiB, not read"
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return nil, ""
	}
	if s, ok := pkg.Scripts["build"]; ok {
		return []string{fmt.Sprintf("found in package.json: script \"build\": %s", shorten(s))}, ""
	}
	return nil, ""
}

// hintWorkflows lists the lines of "run:" steps of the workflows that look
// like a build: the one line form and the lines of a "run: |" block.
func hintWorkflows(in prebuildInput) []string {
	dir := filepath.Join(".github", "workflows")
	fi, err := in.FS.StatIn(in.ContextDir, dir)
	if err != nil || !fi.IsDir() {
		return nil
	}
	ents, err := in.FS.ReadDirIn(in.ContextDir, dir)
	if err != nil {
		return nil
	}
	var out []string
	files := 0
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || (!strings.HasSuffix(n, ".yml") && !strings.HasSuffix(n, ".yaml")) {
			continue
		}
		if files == maxWorkflowFiles {
			break
		}
		lines := readLines(in, filepath.Join(dir, n))
		if lines == nil {
			continue
		}
		files++
		for i := 0; i < len(lines); i++ {
			m := runKey.FindStringSubmatch(lines[i])
			if m == nil {
				continue
			}
			rest := strings.TrimSpace(m[3])
			var cands []string
			if blockScalar.MatchString(rest) {
				keyCol := len(m[1]) + len(m[2])
				for i+1 < len(lines) {
					l := lines[i+1]
					t := strings.TrimLeft(l, " ")
					if strings.TrimSpace(l) != "" && len(l)-len(t) <= keyCol {
						break
					}
					cands = append(cands, t)
					i++
				}
			} else {
				cands = []string{rest}
			}
			for _, c := range cands {
				if strings.HasPrefix(c, "#") || !buildCmd.MatchString(c) {
					continue
				}
				out = append(out, fmt.Sprintf("found in .github/workflows/%s: run: %s", shorten(n), shorten(c)))
				if len(out) >= maxHints {
					return out
				}
			}
		}
	}
	return out
}

// clean removes the characters of a text read from a file of the context that
// can change what a terminal shows (see textclean.Clean). A tab stays, a
// newline does not.
func clean(s string) string { return textclean.Clean(s, false) }

// shorten cleans a line read from a file of the context and cuts it at 100
// characters.
func shorten(s string) string {
	s = strings.TrimSpace(clean(s))
	r := []rune(s)
	if len(r) <= 100 {
		return s
	}
	return string(r[:100]) + "..."
}

// checkEntrypointOnly notes an ENTRYPOINT that is one bare program and no CMD
// for the only service of a project: the program then runs with no arguments.
func checkEntrypointOnly(in prebuildInput, st *dockerfile.Stage) []string {
	if !in.Single || in.CommandSet || in.EntrypointSet || st.Cmd.Set || !st.Entrypoint.Set {
		return nil
	}
	ep := st.Entrypoint
	if ep.Shell != "" || len(ep.Exec) != 1 {
		return nil
	}
	prog := ep.Exec[0]
	if prog == "" || strings.ContainsAny(prog, " \t") || strings.HasSuffix(prog, ".sh") {
		return nil
	}
	return []string{fmt.Sprintf("the Dockerfile sets ENTRYPOINT [%q] (line %d) and no CMD, so the program runs with no arguments; "+
		"if it needs a subcommand or flags, give them with --command SERVICE=ARGS", prog, st.EntrypointLine)}
}

// bindFlags are the flags that name the address a program listens on.
var bindFlags = map[string]bool{
	"-h": true, "-b": true, "-l": true,
	"--host": true, "--bind": true, "--listen": true,
	"--addr": true, "--http-addr": true, "--listen-addr": true,
	"--listen-address": true, "--bind-address": true, "--http-address": true,
}

// loopbackHost tells whether v is a loopback address, with or without a port.
func loopbackHost(v string) bool {
	v = strings.Trim(v, `"'`)
	v = strings.TrimPrefix(v, "http://")
	switch {
	case v == "::1" || strings.HasPrefix(v, "[::1]"):
		return true
	}
	if i := strings.LastIndex(v, ":"); i >= 0 {
		v = v[:i]
	}
	return v == "127.0.0.1" || strings.EqualFold(v, "localhost")
}

// loopbackFlag returns the flag and its value when argv has a bind flag with a
// loopback address, and "" otherwise.
func loopbackFlag(argv []string) string {
	for i, a := range argv {
		a = strings.Trim(a, `"'`)
		if !strings.HasPrefix(a, "-") {
			continue
		}
		if flag, val, ok := strings.Cut(a, "="); ok {
			if bindFlags[flag] && loopbackHost(val) {
				return a
			}
			continue
		}
		if bindFlags[a] && i+1 < len(argv) && loopbackHost(argv[i+1]) {
			return a + " " + strings.Trim(argv[i+1], `"'`)
		}
	}
	return ""
}

// checkLoopback warns about a CMD or ENTRYPOINT of the Dockerfile that may make
// the program listen on the loopback address only. The CMD is not read when
// the command of the service is given by the compose file or --command, or
// when the compose file gives an entrypoint (which also drops the CMD of the
// image); the ENTRYPOINT is not read when the compose file gives an entrypoint.
func checkLoopback(in prebuildInput, st *dockerfile.Stage) []string {
	var out []string
	for _, c := range []struct {
		name   string
		cmd    dockerfile.Command
		line   int
		skip   bool
		advice string
	}{
		{"ENTRYPOINT", st.Entrypoint, st.EntrypointLine, in.EntrypointSet, "set entrypoint: in the compose file (--command replaces only the CMD)"},
		{"CMD", st.Cmd, st.CmdLine, in.CommandSet || in.EntrypointSet, "give another command with --command SERVICE=CMD"},
	} {
		if c.skip {
			continue
		}
		argv := c.cmd.Exec
		if c.cmd.Shell != "" {
			argv = strings.Fields(c.cmd.Shell)
		}
		if f := loopbackFlag(argv); f != "" {
			out = append(out, fmt.Sprintf("the %s of the Dockerfile (line %d) has %q: the program may listen on the loopback address only, "+
				"and on nanos it must listen on 0.0.0.0 to be reached; change the address, or %s", c.name, c.line, f, c.advice))
		}
	}
	return out
}
