package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/interp"
)

// maxDotEnv is the largest .env file that is read.
const maxDotEnv = 1 << 20

// betweenStatAndOpen is called by readDotEnv between the check of the file and
// its opening. It does nothing; a test replaces it to swap the file at that
// moment.
var betweenStatAndOpen = func() {}

// readDotEnv reads the .env file in dir, as docker compose does: a link is
// followed, even out of the directory (.env -> ../shared.env). It must end at a
// regular file (a pipe or a device is not opened), it is opened without waiting
// and checked again once open, and at most maxDotEnv bytes are read.
func readDotEnv(dir string) ([]byte, error) {
	p := filepath.Join(dir, ".env")
	fi, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("it is not a regular file")
	}
	betweenStatAndOpen()
	f, err := os.OpenFile(p, os.O_RDONLY|openNonblock, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// the file may have been replaced between the two calls
	if fi, err = f.Stat(); err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("it is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxDotEnv+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDotEnv {
		return nil, fmt.Errorf("it is larger than %d bytes", maxDotEnv)
	}
	return data, nil
}

// composeLookup finds a variable the way docker compose does for the values of
// a compose file: the environment first, then the .env file beside the compose
// file (an entry of the .env sees the entries above it; the environment comes
// first there too). The .env is read at the first call and once: a file that
// cannot be read or parsed is a warning, and a variable that an entry uses and
// nothing sets is named in a warning, as for an env_file. A .env that is not
// there is not said. The file named by --env-file or COMPOSE_ENV_FILES of
// docker compose is not read.
func (a *App) composeLookup(dir string) func(string) (string, bool) {
	var env map[string]string
	loaded := false
	load := func() {
		loaded = true
		env = map[string]string{}
		data, err := readDotEnv(dir)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				fmt.Fprintf(a.Stderr, "warning: the .env file beside the compose file is not read: %v\n", err)
			}
			return
		}
		kvs, unset, perr := interp.ParseEnvFile(data, a.LookupEnv)
		if perr != nil {
			fmt.Fprintf(a.Stderr, "warning: the .env file beside the compose file is not read: %v\n", perr)
			return
		}
		if len(unset) > 0 {
			fmt.Fprintf(a.Stderr, "warning: the .env file beside the compose file uses variables that are not set on this machine; they became empty: %s\n", strings.Join(unset, ", "))
		}
		for _, kv := range kvs {
			if kv.Set {
				env[kv.Name] = kv.Value
			}
		}
	}
	return func(name string) (string, bool) {
		if v, ok := a.LookupEnv(name); ok {
			return v, true
		}
		if !loaded {
			load()
		}
		v, ok := env[name]
		return v, ok
	}
}

// interpolateBuilds expands the variables ($V, ${V}, ${V:-d}, ${V-d}, ${V:?m},
// $$) in the context, dockerfile and target of the build sections, as docker
// compose does before it builds (quarkus-quickstarts:
// dockerfile: Dockerfile.${QUARKUS_MODE:-jvm}). The build args are expanded
// when the image is built, with the same lookup. As in docker compose, a $ that
// is not followed by a name, { or $ stays as it is; a ${ with a body that is not
// valid (${1}, ${}) is an error, "invalid interpolation format".
func (a *App) interpolateBuilds(p *compose.Project) error {
	for _, s := range p.Services {
		if s.Build == nil {
			continue
		}
		for _, f := range []struct {
			key string
			v   *string
		}{{"context", &s.Build.Context}, {"dockerfile", &s.Build.Dockerfile}, {"target", &s.Build.Target}} {
			if !strings.Contains(*f.v, "$") {
				continue
			}
			v, unset, err := interp.Expand(*f.v, a.composeEnv)
			if err != nil {
				return fmt.Errorf("service %s: build.%s: %w", s.Name, f.key, err)
			}
			for _, u := range unset {
				fmt.Fprintf(a.Stderr, "%s: warning: build.%s uses the variable %s, which is not set; it is replaced by an empty string\n", s.Name, f.key, u)
			}
			*f.v = v
		}
	}
	return nil
}
