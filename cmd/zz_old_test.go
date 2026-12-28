package cmd

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/gen"
	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/oldtrace"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// replacedStartMode is the row of the table whose command replaces the observed one: the command
// is the one trace.SingleProcess builds, for the server it names, or the observed command line
// rewritten by the rule of a row with start_command: rewrite. A row exists only for the programs
// that were measured; when the command line is not one the rule can rebuild, the result is a
// start mode that says so and carries no command. byOption is true when the observed options
// themselves show several processes (haproxy -W), so that no child process has to be seen.
func replacedStartMode(res *observe.Result) (*gen.StartMode, []string, hub.StartMode, bool) {
	if sm, words, m, byOption := rewrittenStartMode(res); sm != nil {
		return sm, words, m, byOption
	}
	adv, ok := oldtrace.SingleProcessIn(res.Program, res.Argv, res.WorkingDir, oldtrace.FileReader(sysrootReader(res.Sysroot)))
	if !ok {
		return nil, nil, hub.StartMode{}, false
	}
	m, ok := hub.StartModeFor(adv.Server)
	if !ok || m.Command != hub.StartCommandSingleProcess {
		return nil, nil, hub.StartMode{}, false
	}
	assumed := ""
	if adv.Server == "gunicorn" && len(adv.Command) > 0 && !adv.Withheld {
		withhold := func(why string) {
			adv.Command = nil
			adv.Withheld = true
			adv.Unknown = why
		}
		if hasEnvValue(res.Env, "GUNICORN_CMD_ARGS") {
			// gunicorn reads options from this variable as if they were on its command line
			// (--certfile, -e, ...) and uvicorn does not: they are not carried, and the value is not told
			withhold("the environment variable GUNICORN_CMD_ARGS (its options are not carried)")
		} else if name := uvicornEnvName(res.Env); name != "" {
			// uvicorn reads UVICORN_* (UVICORN_SSL_CERTFILE, UVICORN_ROOT_PATH, ...) and gunicorn does not
			withhold("the environment variable " + name + " (the replacement reads it, gunicorn does not)")
		} else if dir := adv.Chdir; dir != "" && !sameDir(dir, res.WorkingDir) {
			// gunicorn changes the working directory to DIR; uvicorn --app-dir only adds DIR to
			// sys.path, so the relative paths of the application would be read from another directory
			withhold("--chdir or chdir " + dir + " (gunicorn changes the working directory to it, observed " + res.WorkingDir + "; uvicorn --app-dir does not)")
		} else if adv.Assumed != "" {
			// no bind was given: gunicorn binds 0.0.0.0:$PORT when PORT is in the environment (even
			// empty, and then it fails: "is not a valid port number"), else its default 127.0.0.1:8000
			if port, set := lastEnv(res.Env, "PORT"); set {
				if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 || port != strconv.Itoa(n) {
					withhold("the environment variable PORT (empty or not a port number: gunicorn does not start with it)")
				} else {
					adv.Command = slices.Clone(adv.Command)
					for i, w := range adv.Command {
						if w == "--port" && i+1 < len(adv.Command) {
							adv.Command[i+1] = port
						}
					}
					assumed = "the bind was assumed 0.0.0.0:" + port + " (the PORT of the environment: gunicorn binds it when no bind is given); it was not found in the command line or the configuration file"
				}
			} else {
				assumed = "the bind was assumed 0.0.0.0:8000: gunicorn's default is 127.0.0.1:8000, loopback only, which no other service can reach, and the command binds 0.0.0.0:8000 so that other services can reach it; no bind was found in the command line or the configuration file"
			}
		}
		if _, set := nonEmptyEnv(res.Env, "WEB_CONCURRENCY"); set && !adv.Withheld {
			adv.Reason += "; WEB_CONCURRENCY in the environment sets the number of workers of gunicorn, and the command runs one worker (--workers 1)"
		}
	}
	sm := &gen.StartMode{Program: m.Program, Evidence: m.Evidence, Reason: adv.Reason, Replace: adv.Command, Assumed: assumed}
	switch {
	case adv.Withheld:
		sm.Skipped = trace.WithheldWith(adv.Unknown)
	case len(adv.Command) == 0:
		sm.Skipped = "no command that runs it in one process can be built from the observed command line"
	}
	return sm, adv.Command, m, false
}

// sameDir says whether dir (absolute, or relative to cwd) is the directory cwd.
func sameDir(dir, cwd string) bool {
	if cwd == "" || !path.IsAbs(cwd) {
		return false
	}
	if !path.IsAbs(dir) {
		dir = path.Join(cwd, dir)
	}
	return path.Clean(dir) == path.Clean(cwd)
}

// lastEnv gives the value of name in env (NAME=VALUE entries) and whether it is set, even to an
// empty value. A name that is given twice has its FIRST value: CPython builds os.environ with
// PyDict_SetDefault and glibc getenv returns the first match. (The name is kept for its callers.)
func lastEnv(env []string, name string) (string, bool) {
	for _, kv := range env {
		if x, ok := strings.CutPrefix(kv, name+"="); ok {
			return x, true
		}
	}
	return "", false
}

// nonEmptyEnv gives the value of name in env when it is set to a value that is not empty (the first
// one when it is given twice).
func nonEmptyEnv(env []string, name string) (string, bool) {
	v, set := lastEnv(env, name)
	return v, set && v != ""
}

// uvicornEnvName is the first UVICORN_ variable of env whose first value is not empty, or "".
func uvicornEnvName(env []string) string {
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, "UVICORN_") {
			if _, set := nonEmptyEnv(env, k); set {
				return k
			}
		}
	}
	return ""
}

// hasEnvValue says whether env sets name to a value that is not empty.
func hasEnvValue(env []string, name string) bool {
	_, set := nonEmptyEnv(env, name)
	return set
}

// sysrootReader reads files of the observed image from the copy of it, without following a link
// out of the copy.
func sysrootReader(sysroot string) trace.FileReader {
	if sysroot == "" {
		return nil
	}
	return func(p string) ([]byte, bool) {
		root, err := os.OpenRoot(sysroot)
		if err != nil {
			// the copy of the image cannot be opened: nothing says the file is not there
			return []byte{}, false
		}
		defer root.Close()
		f, err := root.Open(strings.TrimPrefix(path.Clean(p), "/"))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, false
			}
			// there is something, and it cannot be read (a link out of the copy, no permission)
			return []byte{}, false
		}
		defer f.Close()
		// one byte more than the limit: a file that is larger is not read at all, because the part
		// that was read would be taken for the whole file
		data, err := io.ReadAll(io.LimitReader(f, maxReadFile+1))
		return data, err == nil && len(data) <= maxReadFile
	}
}

// maxReadFile is the size above which sysrootReader does not read a file.
const maxReadFile = 1 << 20
