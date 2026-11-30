package cmd

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/interp"
)

// composeLookup finds a variable the way docker compose does for the values of
// a compose file: the environment first, then the .env file beside the compose
// file. A .env that cannot be parsed is a warning, not an error.
func (a *App) composeLookup(dir string) func(string) (string, bool) {
	env := map[string]string{}
	if data, err := a.ReadFile(filepath.Join(dir, ".env")); err == nil {
		kvs, _, perr := interp.ParseEnvFile(data, a.LookupEnv)
		if perr != nil {
			fmt.Fprintf(a.Stderr, "warning: the .env file beside the compose file is not read: %v\n", perr)
		} else {
			for _, kv := range kvs {
				if kv.Set {
					env[kv.Name] = kv.Value
				}
			}
		}
	}
	return func(name string) (string, bool) {
		if v, ok := a.LookupEnv(name); ok {
			return v, true
		}
		v, ok := env[name]
		return v, ok
	}
}

// interpolateBuilds expands the variables ($V, ${V}, ${V:-d}, ${V-d}, ${V:?m},
// $$) in the context, dockerfile and target of the build sections, as docker
// compose does before it builds (quarkus-quickstarts:
// dockerfile: Dockerfile.${QUARKUS_MODE:-jvm}). The build args are expanded
// when the image is built.
func (a *App) interpolateBuilds(p *compose.Project, dir string) error {
	var lookup func(string) (string, bool)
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
			if lookup == nil {
				lookup = a.composeLookup(dir)
			}
			v, unset, err := interp.Expand(*f.v, lookup)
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
