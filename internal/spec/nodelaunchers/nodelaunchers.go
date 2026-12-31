// Package nodelaunchers is the card of the package manager launchers of node (npm, npx, yarn,
// pnpm, corepack): what the report says when the program is one, passed one over or started one
// as a child (docs/spec.md). It only reports. Which program is a launcher is told by
// internal/trace, which needs it to choose the program.
package nodelaunchers

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/plan"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// ID is the name of the card.
const ID = "node-launchers"

// Card is the card of the launchers of node.
func Card() spec.Card {
	return spec.Card{ID: ID, Family: spec.Supervisor, Impl: reporter{}}
}

type reporter struct{}

// add puts an item about the service of the subject in the report.
func add(out spec.Sink, s spec.Subject, kind plan.Kind, key, msg string) {
	out.Add(plan.Item{Service: s.Service.Name, Kind: kind, Key: key, Message: msg})
}

// maxImageFile is the largest file of the image that is read here (package.json, .npmrc).
const maxImageFile = 1 << 20

// Report says, for a program that is a package manager launcher (npm, npx, yarn, pnpm), that
// it cannot run on nanos as it is: it starts the script as a child process, and nanos has no fork.
// When the script is named and package.json was carried with the package, the command of the script
// is quoted. Nothing is changed.
func (reporter) Report(s spec.Subject, out spec.Sink) {
	obs := s.Obs
	if obs == nil {
		return
	}
	name, rest, ok := trace.Launcher(obs.Program, obs.Argv)
	if !ok {
		return
	}
	verb := "is"
	if runsThroughShell(obs) {
		verb = "runs"
	}
	msg := fmt.Sprintf("the observed program %s %s, a launcher that starts your command as a child process; nanos has no fork, so it cannot run on nanos as it is", verb, name)
	advice := "if the script runs a single node program, run that program directly (node <file>) and give it to the image as its command; a script that starts other launchers or several commands needs the same at each step"
	if name == "npx" || name == "pnpx" {
		advice = "if the package it runs is a single node program, run its file directly (node <file>) and give it to the image as its command"
	}
	script, elsewhere, viaRun := trace.ScriptRun(name, rest)
	switch {
	case script == "":
		msg += ". " + advice
	case elsewhere:
		msg += fmt.Sprintf(". It was asked to run the script %q of another package or directory (an option of the command line points there), which was not read. %s", script, advice)
	default:
		_, state := packageScript(obs.Sysroot, obs.WorkingDir, script)
		const option = "; if that word is the value of an option, it is not a script"
		switch {
		case state == scriptFound:
			msg += fmt.Sprintf(". It was asked to run the package.json script %q: read its command in package.json, under scripts. %s", script, advice)
		case state == scriptMissing && name == "npm" && script == "start":
			msg += ". npm start was asked and package.json has no start script: npm then runs node server.js if that file exists; run that directly"
		case state == scriptMissing && name == "npm" && script == "restart":
			msg += ". npm restart was asked and package.json has no restart script: npm then runs its stop and start scripts. " + advice
		case state == scriptMissing && name == "npm":
			msg += fmt.Sprintf(". It was asked to run the script %q, which package.json does not have: npm run fails for it%s", script, option)
		case state == scriptMissing && script == "start":
			msg += fmt.Sprintf(". It was asked to run the script \"start\", which package.json does not have: %s then may run node server.js if that file exists%s", name, option)
		case state == scriptMissing && name == "pnpm" && viaRun:
			msg += fmt.Sprintf(". It was asked to run the script %q, which package.json does not have: pnpm run fails for it%s", script, option)
		case state == scriptMissing && name == "pnpm":
			msg += fmt.Sprintf(". It was asked to run the script %q, which package.json does not have: pnpm then falls back to running a command of that name (pnpm exec)%s", script, option)
		case state == scriptMissing:
			msg += fmt.Sprintf(". It was asked to run the script %q, which package.json does not have: %s then runs the binary of that name from node_modules/.bin if there is one%s", script, name, option)
		default:
			msg += fmt.Sprintf(". It was asked to run the package.json script %q, which could not be read from the files of the package: read it in package.json. %s", script, advice)
		}
	}
	if name == "npm" && script != "" && !elsewhere && obs.StoppedEarly && obs.ExitCode == 0 && obs.Children == 0 && npmrcIgnoresScripts(obs.Sysroot, obs.WorkingDir) {
		msg += ". Give the image the node program as its command (node <file>), which nanos needs anyway. The container also stopped with status 0 before the end of the observation and npm started no child process, and the .npmrc of the working directory sets ignore-scripts=true: npm 6 and older skip even npm start when it does, which is the likely reason (it was seen with npm 6.14.13, where the same image also exits with status 0 under plain Docker). The setting may be there on purpose, so it is not the fix"
	}
	add(out, s, plan.Unsupported, "launcher", msg)
}

// runsThroughShell tells whether the observed program is a shell (or busybox) that runs the
// launcher, as against the launcher itself.
func runsThroughShell(obs *observe.Result) bool {
	for _, p := range []string{obs.Program, firstArg(obs.Argv)} {
		switch path.Base(p) {
		case "sh", "bash", "dash", "ash", "zsh", "ksh", "mksh", "busybox":
			return true
		}
	}
	return false
}

func firstArg(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	return argv[0]
}

// passedLauncher says whether one of the labels of the commands passed over is a package manager
// launcher (npm, npx, yarn, pnpm, corepack): a plain shell or an init is not one.
func passedLauncher(labels []string) bool {
	for _, l := range labels {
		name, _, _ := strings.Cut(l, " ")
		if trace.IsLauncherName(name) {
			return true
		}
	}
	return false
}

// ReportPassedOver says which commands the observation passed over for the program they started:
// the launcher, the shells around it, or shells alone. The commands are named, never printed: the
// arguments of a command line are user text, and the report points to where the original is.
func (reporter) ReportPassedOver(s spec.Subject, out spec.Sink) {
	obs := s.Obs
	if obs == nil {
		return
	}
	const where = "Read the original commands in the CMD or ENTRYPOINT of the Dockerfile and in the scripts of package.json"
	var passed []string
	for _, l := range obs.PassedOver {
		// the JVMs passed over (and the helper that starts the second) have a note of their own
		if obs.PassedJVM && (l == "java" || l == "jspawnhelper") {
			continue
		}
		if !trace.IsInit(l) {
			passed = append(passed, l)
		}
	}
	if len(passed) > 0 {
		launcher := passedLauncher(passed)
		started := "they started"
		if launcher {
			started = "the launcher started"
		}
		msg := fmt.Sprintf("the commands passed over were %s (outermost first), and the package runs the command %s (in package.manifest).", cappedJoin(runsCounted(passed), ", then "), started)
		if launcher {
			msg += " The npm_* variables are kept as observed, and what the launcher did around the command is lost: the pre and post scripts, if the launcher runs them, and the signals it passes to the command."
		}
		add(out, s, plan.Note, "launcher passed over", msg+" "+where)
	}
}

// runsCounted does what spec.DistinctCounted does, for the labels that repeat one after the other, which keeps the order
// of a chain.
func runsCounted(labels []string) []string {
	var out []string
	for i := 0; i < len(labels); {
		j := i
		for j < len(labels) && labels[j] == labels[i] {
			j++
		}
		if j-i > 1 {
			out = append(out, fmt.Sprintf("%s (x%d)", labels[i], j-i))
		} else {
			out = append(out, labels[i])
		}
		i = j
	}
	return out
}

// cappedJoin joins names with sep and stops after spec.MaxListed of them.
func cappedJoin(names []string, sep string) string {
	if len(names) <= spec.MaxListed {
		return strings.Join(names, sep)
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:spec.MaxListed], sep), len(names)-spec.MaxListed)
}

// ReportChildren says that the program started a launcher as a child process: it is probably a
// script of the image (a script is not told from a program by its name) that runs npm.
func (reporter) ReportChildren(s spec.Subject, supervisor bool, out spec.Sink) {
	obs := s.Obs
	if obs == nil || len(obs.ChildLaunchers) == 0 {
		return
	}
	who := "the program, a script of the image or an init,"
	if supervisor {
		who = "the program (an init or a supervisor)"
	}
	add(out, s, plan.Unsupported, "launcher child", fmt.Sprintf("%s started %s as a child process, and a launcher cannot run on nanos (no fork). Run the node command it leads to directly. Read the command in the CMD or ENTRYPOINT of the Dockerfile", who, spec.Listed(spec.DistinctCounted(obs.ChildLaunchers))))
}

const (
	scriptUnreadable = iota
	scriptMissing
	scriptFound
)

// packageScript reads the command of a script from the package.json in the working directory of the
// observed program, inside the sysroot: the path is resolved in the sysroot, where a link of the
// image stays, and only a regular file of at most maxImageFile bytes is read. A file that cannot
// be read or is not JSON is scriptUnreadable; a readable one without the script (or with an empty
// one) is scriptMissing.
func packageScript(sysroot, dir, script string) (string, int) {
	data, ok := readImageFile(sysroot, dir, "package.json", maxImageFile)
	if !ok {
		return "", scriptUnreadable
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return "", scriptUnreadable
	}
	cmd, ok := pkg.Scripts[script]
	if !ok || cmd == "" {
		return "", scriptMissing
	}
	return cmd, scriptFound
}

// readImageFile reads the regular file name of directory dir of the image, from the sysroot. The
// links of the image are followed inside the sysroot; os.Root refuses what still leads out of it (a
// chain of links that InSysroot gave up on, a link to a path of this machine). A file larger than
// limit, or one that cannot be read, gives false.
func readImageFile(sysroot, dir, name string, limit int64) ([]byte, bool) {
	if sysroot == "" {
		return nil, false
	}
	inside := trace.InSysroot(sysroot, path.Join("/", dir, name))
	root, err := os.OpenRoot(sysroot)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	f, err := root.Open(strings.TrimPrefix(inside, "/"))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, false
	}
	return data, true
}

// npmrcIgnoresScripts says whether the .npmrc of directory dir of the image sets ignore-scripts to
// true, the way npm reads the file: a line "key = value" (a comment line, which starts with "#" or
// ";", cannot name the key, so it needs no case of its own), a "#" or ";" after an unquoted value
// starting a comment, a value that may be quoted, a key with no "=" that is true, 1, yes and
// true in any case that count as true, the last line of the key winning, and the keys under a
// [section] header not being the plain key. Only the .npmrc of the directory is read: not the
// ignore_scripts spelling, not the variable npm_config_ignore_scripts, not the user or global npmrc,
// and not the .npmrc of a directory an option of the command line points to.
func npmrcIgnoresScripts(sysroot, dir string) bool {
	data, ok := readImageFile(sysroot, dir, ".npmrc", maxImageFile)
	if !ok {
		return false
	}
	ignores, inSection := false, false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line[0] == '[' {
			inSection = true
			continue
		}
		if inSection {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if strings.TrimSpace(key) != "ignore-scripts" {
			continue
		}
		if !found {
			ignores = true
			continue
		}
		value = strings.TrimSpace(value)
		if value != "" && (value[0] == '"' || value[0] == '\'') {
			if end := strings.IndexByte(value[1:], value[0]); end >= 0 {
				value = value[1 : 1+end]
			}
		} else if i := strings.IndexAny(value, ";#"); i >= 0 {
			value = strings.TrimSpace(value[:i])
		}
		switch strings.ToLower(value) {
		case "true", "1", "yes":
			ignores = true
		default:
			ignores = false
		}
	}
	return ignores
}
