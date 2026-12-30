package cmd

import (
	"errors"
	"io/fs"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/interp"
)

// composeProjectName is the project name as docker compose takes it without -p:
// COMPOSE_PROJECT_NAME of the environment or of the .env beside the compose file, then the
// name: of the file with its variables expanded, then the folder. from says which one it was;
// why, when not empty, says why it cannot be determined.
func (a *App) composeProjectName(fileName, dir string) (name, from, why string) {
	const variable = "COMPOSE_PROJECT_NAME"
	if v, ok := a.LookupEnv(variable); ok && v != "" {
		return v, variable + " of the environment", ""
	} else if !ok {
		if f, _ := a.LookupEnv("COMPOSE_ENV_FILES"); f != "" {
			return "", "", "COMPOSE_ENV_FILES names other .env files, which are not read"
		}
		data, err := readDotEnv(dir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", "", "the .env file beside the compose file cannot be read, and it may set " + variable
		}
		kvs, unset, err := interp.ParseEnvFile(data, a.LookupEnv)
		if err != nil {
			return "", "", "the .env file beside the compose file cannot be parsed, and it may set " + variable
		}
		set, value := false, ""
		for _, kv := range kvs {
			if kv.Name == variable && kv.Set {
				set, value = true, kv.Value
			}
		}
		if value != "" {
			if len(unset) > 0 {
				return "", "", "the .env file sets " + variable + " and uses variables that are not set (" + strings.Join(unset, ", ") + ")"
			}
			return value, variable + " of the .env file", ""
		}
		if set && len(unset) > 0 {
			return "", "", "the .env file sets " + variable + " from variables that are not set (" + strings.Join(unset, ", ") + ")"
		}
	}
	if fileName != "" {
		v, unset, err := interp.Expand(fileName, a.valueLookup())
		switch {
		case err != nil:
			return "", "", "name: of the compose file cannot be expanded"
		case len(unset) > 0:
			return "", "", "name: of the compose file uses variables that are not set (" + strings.Join(unset, ", ") + ")"
		case v != "":
			return v, "name: of the compose file", ""
		}
	}
	return projectNameOf(dir), "the folder of the compose file", ""
}
