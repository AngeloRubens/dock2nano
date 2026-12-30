package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/carry"
	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
	"github.com/AngeloRubens/dock2nano/internal/gen"
	"github.com/AngeloRubens/dock2nano/internal/jvmswap"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// maxCarryListed is how many added files the report names for one instruction.
const maxCarryListed = 20

// copyDest is one COPY or ADD of a built stage.
type copyDest struct {
	verb string
	line int
	// written is the destination as written; path is it as an absolute path of
	// the image, "" when it could not be resolved, and why says why.
	written, path, why string
	// names are the files, relative to path, that the instruction puts there
	// when path is a directory; nil when they cannot be told.
	names []string
}

// copyContext is what the destinations of a Dockerfile are resolved with.
type copyContext struct {
	in prebuildInput
	// image is the built image.
	image *docker.ImageConfig
	// dockerfile is the path of the Dockerfile, for the .dockerignore beside it.
	dockerfile string
	// baseDir gives the working directory of an image, false when it is not known.
	baseDir func(image string) (string, bool)
}

// stageChain returns the stage that is built and the stages it is built FROM,
// the first one first.
func stageChain(in prebuildInput) []*dockerfile.Stage {
	st := in.File.Final()
	if in.Target != "" {
		st = in.File.Stage(in.Target)
	}
	var chain []*dockerfile.Stage
	for st != nil && !slices.Contains(chain, st) {
		chain = append(chain, st)
		st = baseStageOf(in, st)
	}
	slices.Reverse(chain)
	return chain
}

// baseStageOf is File.BaseStage that also reads a FROM with a variable of an
// ARG before the first FROM.
func baseStageOf(in prebuildInput, st *dockerfile.Stage) *dockerfile.Stage {
	if !strings.Contains(st.Base, "$") {
		return in.File.BaseStage(st)
	}
	base, ok := expandWords(st.Base, func(name string) (string, bool) {
		for _, a := range in.File.Args {
			if a.Name == name {
				if v, given := in.Args[name]; given {
					return v, true
				}
				return a.Default, a.HasDefault
			}
		}
		return "", false
	}, 0, nil)
	if !ok {
		return nil
	}
	c := *st
	c.Base = base
	i := slices.Index(in.File.Stages, st)
	for _, prev := range in.File.Stages[:max(i, 0)] {
		if prev.Name != "" && strings.EqualFold(prev.Name, c.Base) {
			return prev
		}
	}
	return nil
}

// expand gives the value of a word of the instruction at a line of stage
// chain[i]. A name that the Dockerfile does not set, or sets once before the
// line with a value that refers to another one, has the value of the built
// image (the ENV of the base image).
func (c copyContext) expand(chain []*dockerfile.Stage, i, line int, word string, refAt []int) (string, bool) {
	st := chain[i]
	return expandWords(word, func(name string) (string, bool) {
		r := lookupValue(c.in, st, line, name)
		if r.known {
			return r.v, true
		}
		if r.ok && r.fromArg {
			return "", false
		}
		sets, later := 0, false
		for j, s := range chain {
			for k, e := range s.Env {
				if e.Name == name {
					sets++
					later = later || j > i || j == i && (k >= len(s.EnvLines) || s.EnvLines[k] >= line)
				}
			}
		}
		if sets > 1 || later || c.image == nil {
			return "", false
		}
		for _, e := range c.image.Env {
			if k, v, ok := strings.Cut(e, "="); ok && k == name {
				return v, true
			}
		}
		return "", false
	}, 0, func(pos int) bool { return slices.Contains(refAt, pos) })
}

// workDir is the working directory at a line of chain[i], false when it is not known.
func (c copyContext) workDir(chain []*dockerfile.Stage, i, line int) (string, bool) {
	dir, known, any := "", false, false
	for j, st := range chain {
		for _, r := range st.Reads {
			if r.Verb != "WORKDIR" {
				continue
			}
			any = true
			if j > i || j == i && r.Line >= line {
				continue
			}
			v, refAt, err := dockerfile.Value(r.Text)
			ok := err == nil
			if ok {
				v, ok = c.expand(chain, j, r.Line, v, refAt)
			}
			switch {
			case !ok:
				dir, known = "?", false
			case path.IsAbs(v):
				dir, known = path.Clean(v), true
			case known:
				dir = path.Join(dir, v)
			case dir == "":
				// relative to the directory of the base image
				base, ok := c.base(chain[0])
				if !ok {
					dir = "?"
					continue
				}
				dir, known = path.Join(base, v), true
			}
		}
	}
	if known {
		return dir, true
	}
	if dir != "" {
		return "", false
	}
	// with no WORKDIR at all the built image has the one of the base
	if !any && c.image != nil {
		return path.Join("/", c.image.WorkingDir), true
	}
	return c.base(chain[0])
}

func (c copyContext) base(first *dockerfile.Stage) (string, bool) {
	if strings.EqualFold(first.Base, "scratch") {
		return "/", true
	}
	if c.baseDir == nil || strings.Contains(first.Base, "$") {
		return "", false
	}
	return c.baseDir(first.Base)
}

// dests lists the COPY and ADD of the stages that are built, in order.
func (c copyContext) dests() []copyDest {
	var out []copyDest
	chain := stageChain(c.in)
	for i, st := range chain {
		var mine []copyDest
		for ci, cp := range st.Copies {
			d := copyDest{verb: cp.Instruction, line: cp.Line, written: cp.Dest}
			var refs [][]int
			if ci < len(st.CopyRefs) {
				refs = st.CopyRefs[ci]
			}
			var destRefs []int
			if n := len(cp.Sources); n < len(refs) {
				destRefs = refs[n]
			}
			d.path, d.why = c.resolve(chain, i, cp.Line, cp.Dest, destRefs)
			d.names = c.names(chain, i, cp, refs)
			mine = append(mine, d)
		}
		for _, r := range st.Reads {
			if r.Verb != "COPY" && r.Verb != "ADD" {
				continue
			}
			d := copyDest{verb: r.Verb, line: r.Line}
			cp, refs, names, err := dockerfile.HeredocCopy(r.Text)
			if err != nil {
				d.written, d.why = r.Text, "the line of the heredoc could not be read"
			} else {
				cp.Instruction, cp.Line = r.Verb, r.Line
				d.written, d.names = cp.Dest, names
				d.path, d.why = c.resolve(chain, i, r.Line, cp.Dest, refs[len(cp.Sources)])
				// the sources that are not heredocs
				if len(cp.Sources) > 0 {
					if more := c.names(chain, i, cp, refs); more == nil {
						d.names = nil
					} else {
						d.names = append(d.names, more...)
					}
				}
			}
			mine = append(mine, d)
		}
		slices.SortStableFunc(mine, func(a, b copyDest) int { return a.line - b.line })
		out = append(out, mine...)
	}
	return out
}

func (c copyContext) resolve(chain []*dockerfile.Stage, i, line int, written string, refAt []int) (string, string) {
	v, ok := c.expand(chain, i, line, written, refAt)
	if !ok || v == "" {
		return "", "the destination holds a variable whose value is not known"
	}
	if !path.IsAbs(v) {
		wd, ok := c.workDir(chain, i, line)
		if !ok {
			return "", "the destination is relative and the working directory at that line is not known"
		}
		v = path.Join(wd, v)
	}
	return path.Clean(v), ""
}

// names tells which files a COPY or ADD puts in a destination directory, from
// its sources: the files of the build context for a source of the context, and
// the last element of the path for a source of another stage, of an image or of
// a URL, which counts only if the image has a file of that name there. With
// --parents the path of the source is kept. It returns nil when a source does
// not tell, with --exclude, and when a directory or a pattern of the context is
// copied and the .dockerignore cannot be applied exactly.
func (c copyContext) names(chain []*dockerfile.Stage, i int, cp dockerfile.Copy, refs [][]int) []string {
	if len(cp.Excludes) > 0 {
		return nil
	}
	var out []string
	var ctxDir fs.FS
	var ignored ignoreList
	ignoreKnown := false
	if cp.From == "" && c.in.ContextDir != "" {
		if root, err := os.OpenRoot(c.in.ContextDir); err == nil {
			defer root.Close()
			ctxDir = root.FS()
			ignored, ignoreKnown = readIgnore(c.dockerfile, ctxDir)
		}
	}
	for k, src := range cp.Sources {
		var refAt []int
		if k < len(refs) {
			refAt = refs[k]
		}
		src, ok := c.expand(chain, i, cp.Line, src, refAt)
		if !ok {
			return nil
		}
		remote := strings.Contains(src, "://") || strings.HasPrefix(src, "git@")
		// the part of the path before /./ is not kept by --parents
		pivot := ""
		if cp.Parents && !remote {
			if before, _, found := strings.Cut(src, "/./"); found {
				pivot = strings.TrimPrefix(path.Clean("/"+before), "/")
			}
		}
		kept := func(p string) string {
			if pivot == "" {
				return p
			}
			return strings.TrimPrefix(p, pivot+"/")
		}
		if cp.From != "" || remote {
			if remote {
				src, _, _ = strings.Cut(src, "?")
			}
			if src == "" || strings.HasSuffix(src, "/") || hasGlobMeta(src) || path.Base(src) == "." || path.Base(src) == "/" || path.Base(src) == ".." {
				return nil
			}
			if cp.Parents && !remote {
				out = append(out, kept(strings.TrimPrefix(path.Clean("/"+src), "/")))
			} else {
				out = append(out, path.Base(src))
			}
			continue
		}
		if ctxDir == nil {
			return nil
		}
		rel := path.Clean(strings.TrimLeft(src, "/"))
		if rel == "" {
			rel = "."
		}
		matches := []string{rel}
		glob := hasGlobMeta(rel)
		if glob {
			var err error
			if matches, err = fs.Glob(ctxDir, rel); err != nil {
				return nil
			}
		}
		for _, m := range matches {
			info, err := fs.Stat(ctxDir, m)
			if err != nil {
				return nil
			}
			// a file that is named is there, or the build fails; what a pattern
			// or a directory holds depends on the .dockerignore
			if (glob || info.IsDir()) && !ignoreKnown {
				return nil
			}
			if !info.IsDir() {
				switch {
				case glob && ignored.match(m):
				case cp.Parents:
					out = append(out, kept(m))
				default:
					out = append(out, path.Base(m))
				}
				continue
			}
			err = fs.WalkDir(ctxDir, m, func(p string, d fs.DirEntry, err error) error {
				if err != nil || len(out) > carry.DefaultMaxFiles {
					return fs.ErrInvalid
				}
				if d.IsDir() || ignored.match(p) {
					return nil
				}
				switch {
				case cp.Parents:
					out = append(out, kept(p))
				case m == ".":
					out = append(out, p)
				default:
					out = append(out, strings.TrimPrefix(p, m+"/"))
				}
				return nil
			})
			if err != nil {
				return nil
			}
		}
	}
	return out
}

// ignoreList are the patterns of a .dockerignore.
type ignoreList []string

// maxIgnore bounds a .dockerignore that is read.
const maxIgnore = 1 << 20

// readIgnore reads the .dockerignore of a build: the one beside the Dockerfile
// (<Dockerfile>.dockerignore), else the one of the context. ok is false when it
// cannot be applied exactly.
func readIgnore(dockerfilePath string, ctxDir fs.FS) (ignoreList, bool) {
	if dockerfilePath != "" {
		beside := dockerfilePath + ".dockerignore"
		if info, err := os.Stat(beside); err == nil {
			if !info.Mode().IsRegular() || info.Size() > maxIgnore {
				return nil, false
			}
			data, err := os.ReadFile(beside)
			if err != nil {
				return nil, false
			}
			return parseIgnore(data)
		} else if !os.IsNotExist(err) {
			return nil, false
		}
	}
	info, err := fs.Stat(ctxDir, ".dockerignore")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxIgnore {
		return nil, false
	}
	data, err := fs.ReadFile(ctxDir, ".dockerignore")
	if err != nil {
		return nil, false
	}
	return parseIgnore(data)
}

// parseIgnore takes plain paths, the wildcards * and ?, and a leading **/.
// ok is false for anything else (an exception with !, ** elsewhere, a class, an
// escape).
func parseIgnore(data []byte) (ignoreList, bool) {
	var out ignoreList
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line[0] == '!' || strings.ContainsAny(line, `\[`) {
			return nil, false
		}
		line = strings.TrimLeft(path.Clean(line), "/")
		rest := line
		for strings.HasPrefix(rest, "**/") {
			rest = rest[3:]
		}
		if strings.Contains(rest, "**") {
			return nil, false
		}
		if line != "" && line != "." {
			out = append(out, line)
		}
	}
	return out, true
}

// match tells whether a path of the context, or a directory above it, is ignored.
func (l ignoreList) match(p string) bool {
	segs := strings.Split(p, "/")
	for _, pat := range l {
		rest := pat
		for strings.HasPrefix(rest, "**/") {
			rest = rest[3:]
		}
		for end := 1; end <= len(segs); end++ {
			for start := 0; start < end; start++ {
				if ok, _ := path.Match(rest, strings.Join(segs[start:end], "/")); ok {
					return true
				}
				// without **/ a pattern starts at the root of the context
				if rest == pat {
					break
				}
			}
		}
	}
	return false
}

// mountedFor says why a path of the image is hidden while the service runs.
func mountedFor(s *compose.Service) func(string) string {
	return func(p string) string {
		for _, v := range s.Volumes {
			// a named or anonymous volume is filled from the image by docker; a bind mount and a tmpfs hide it
			if v.Type != "bind" && v.Type != "tmpfs" && v.Type != "unresolved" || !path.IsAbs(v.Target) {
				continue
			}
			if t := path.Clean(v.Target); p == t || strings.HasPrefix(p, strings.TrimSuffix(t, "/")+"/") {
				return fmt.Sprintf("it is under the mount at %+q of the service, which hides what the image has there", t)
			}
		}
		for _, t := range s.Tmpfs {
			if !path.IsAbs(t) {
				continue
			}
			if t = path.Clean(t); p == t || strings.HasPrefix(p, strings.TrimSuffix(t, "/")+"/") {
				return fmt.Sprintf("it is under the tmpfs at %+q of the service, which hides what the image has there", t)
			}
		}
		return ""
	}
}

// swapExcludes says why a path of the built image is left out of the package of
// a service whose JVM was replaced: what the replacement does not copy from the
// original.
func swapExcludes(homes []string) func(string) string {
	return func(p string) string {
		why := jvmswap.ExcludedTarget(p, homes...)
		if why == "" || why == jvmswap.HoldsJavaHome || p == "/" {
			return ""
		}
		return fmt.Sprintf("the JVM of the service was replaced by a glibc one, and the replacement does not take this from the built image (%s)", why)
	}
}

// carryCopied adds to the sysroot of each converted service what the COPY and
// ADD of its Dockerfile put in the built image, and returns the report items.
func (a *App) carryCopied(ctx context.Context, p *compose.Project, dir string, ordered []*compose.Service, inputs map[string]gen.ServiceInput, skipped map[string]string, rs *runState) ([]plan.Item, error) {
	var items []plan.Item
	for _, s := range ordered {
		si, ok := inputs[s.Name]
		if _, no := skipped[s.Name]; no || !ok || si.Observed == nil || si.Observed.Sysroot == "" {
			continue
		}
		add := func(kind plan.Kind, key, format string, args ...any) {
			items = append(items, plan.Item{Service: s.Name, Kind: kind, Key: key, Message: fmt.Sprintf(format, args...)})
		}
		const key = "carry-copied"
		if s.Build == nil {
			add(plan.Note, key, "the service has an image and no Dockerfile, so there is nothing to carry")
			continue
		}
		if si.HubWhole {
			add(plan.Unsupported, key, "nothing is carried: the package of the hub is used whole")
			continue
		}
		built := rs.built[s.Name]
		f, err := dockerfile.ParseFile(built.dockerfile)
		if err != nil {
			add(plan.Unsupported, key, "nothing is carried: the Dockerfile could not be read (%+q)", err.Error())
			continue
		}
		// the image that docker built, not the derived one of a JVM swap
		image := imageTag(p, dir, s)
		cfg, err := a.Docker.Inspect(ctx, image)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			add(plan.Unsupported, key, "nothing is carried: the built image %s could not be inspected (%+q)", image, err.Error())
			continue
		}
		cc := copyContext{
			in:         prebuildInput{File: f, Target: s.Build.Target, ContextDir: built.context, Args: built.args},
			image:      cfg,
			dockerfile: built.dockerfile,
			baseDir: func(base string) (string, bool) {
				c, err := a.Docker.Inspect(ctx, base)
				if err != nil || c == nil {
					return "", false
				}
				return path.Join("/", c.WorkingDir), true
			},
		}
		// what an ONBUILD of a stage that another is built from copies is not looked at
		chain := stageChain(cc.in)
		for _, st := range chain[:max(len(chain)-1, 0)] {
			for _, r := range st.Onbuild {
				add(plan.Unsupported, fmt.Sprintf("%s line %d", key, r.Line), "ONBUILD %s is not carried", r.Verb)
			}
		}
		dests := cc.dests()
		if len(dests) == 0 {
			add(plan.Note, key, "the stages of the Dockerfile that make the image have no COPY or ADD, so there is nothing to carry")
			continue
		}
		var reader ImageReader
		var src carry.Source
		why := "this run cannot read the files of an image"
		if a.Files != nil {
			// by its ID, so that a tag that moves meanwhile does not change what is read
			open := image
			if cfg.ID != "" {
				open = cfg.ID
			}
			if reader, err = a.Files.OpenImage(ctx, open); err != nil {
				if interrupted(ctx, err) {
					return nil, fmt.Errorf("interrupted while reading the image %s: %w", image, err)
				}
				why = fmt.Sprintf("the image %s could not be opened (%+q)", image, err.Error())
			} else {
				src, _ = reader.(carry.Source)
			}
		}
		if src == nil {
			if reader != nil {
				a.closeFiles(rs, s.Name, image, reader)
			}
			add(plan.Unsupported, key, "nothing is carried: %s", why)
			continue
		}
		carrier := &carry.Carrier{Source: src, Sysroot: si.Observed.Sysroot, Mounted: mountedFor(s)}
		if first, ok := rs.firstImg[s.Name]; ok && first.image != image {
			homes := rs.jvmHomes[s.Name]
			carrier.Excluded = swapExcludes(homes)
			add(plan.Note, key, "the JVM of the service was replaced by a glibc one: JAVA_HOME of the built image (%+q) and what else the replacement leaves out are not carried", strings.Join(homes, ", "))
		}
		for _, d := range dests {
			k := fmt.Sprintf("%s line %d", key, d.line)
			if d.path == "" {
				add(plan.Unsupported, k, "%s to %+q: not carried: %s", d.verb, d.written, d.why)
				continue
			}
			res, err := carrier.Dest(ctx, d.path, d.names)
			if err != nil {
				a.closeFiles(rs, s.Name, image, reader)
				return nil, fmt.Errorf("service %s: %w", s.Name, err)
			}
			for _, it := range carryLines(d, res) {
				add(it.Kind, k, "%s", it.Message)
			}
		}
		a.closeFiles(rs, s.Name, image, reader)
		add(plan.Note, key, "files made by RUN are not covered unless they are under a destination of COPY or ADD that was carried")
	}
	return items, nil
}

// carryLines are the report lines of one instruction.
func carryLines(d copyDest, res carry.Result) []plan.Item {
	head := fmt.Sprintf("%s to %+q: ", d.verb, d.path)
	var out []plan.Item
	add := func(kind plan.Kind, msg string) { out = append(out, plan.Item{Kind: kind, Message: head + msg}) }
	already := ""
	if res.Present > 0 {
		already = fmt.Sprintf("; %d were in the package already", res.Present)
	}
	switch {
	case res.Absent:
		add(plan.Note, "it is not in the built image (a later step removed or moved it), so there is nothing to carry")
	case len(res.Added) > 0:
		var total int64
		var list []string
		for i, f := range res.Added {
			total += f.Size
			if i < maxCarryListed {
				list = append(list, fmt.Sprintf("%+q (%s)", f.Path, sizeText(f.Size)))
			}
		}
		if n := len(res.Added) - len(list); n > 0 {
			list = append(list, fmt.Sprintf("and %d more", n))
		}
		of := ""
		if res.Shared {
			of = "the directory is one of the system, so only the files named by the sources are looked at; "
		}
		add(plan.Note, fmt.Sprintf("%sadded %d files, %s: %s%s", of, len(res.Added), sizeText(total), strings.Join(list, ", "), already))
	case res.Present > 0:
		add(plan.Note, fmt.Sprintf("nothing to add, %d files were in the package already", res.Present))
	case len(res.Why) == 0:
		add(plan.Note, "there is no file there")
	}
	if len(res.Why) > 0 {
		why := res.Why
		if len(why) > maxCarryListed {
			why = append(slices.Clone(why[:maxCarryListed]), fmt.Sprintf("and %d more", len(res.Why)-maxCarryListed))
		}
		add(plan.Unsupported, "not carried: "+strings.Join(why, "; "))
	}
	return out
}

func sizeText(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}
