package cmd

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/interp"
)

// The files docker compose reads without -f, in its order (compose-go DefaultFileNames and
// DefaultOverrideFileNames). The order of composeNames is not this one.
var (
	dockerComposeNames  = []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"}
	dockerOverrideNames = []string{"compose.override.yml", "compose.override.yaml", "docker-compose.override.yml", "docker-compose.override.yaml"}
)

// envFileDisabled tells whether COMPOSE_DISABLE_ENV_FILE makes docker compose ignore .env.
func (a *App) envFileDisabled() bool {
	v, _ := a.LookupEnv("COMPOSE_DISABLE_ENV_FILE")
	disabled, _ := strconv.ParseBool(v)
	return disabled
}

// projectDotEnv reads the entries of the .env beside the compose file, as far as docker compose
// takes the variables of the project from it. unset are the variables it uses that are not set;
// why, when not empty, says why it is not known what docker compose would read.
func (a *App) projectDotEnv(dir string) (kvs []interp.KV, unset []string, why string) {
	if f, _ := a.LookupEnv("COMPOSE_ENV_FILES"); f != "" {
		return nil, nil, "COMPOSE_ENV_FILES names other .env files, which are not read"
	}
	if a.envFileDisabled() {
		return nil, nil, ""
	}
	data, err := readDotEnv(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, "the .env file beside the compose file cannot be read, and it may set COMPOSE_ variables"
	}
	kvs, unset, err = interp.ParseEnvFile(data, a.LookupEnv)
	if err != nil {
		return nil, nil, "the .env file beside the compose file cannot be parsed, and it may set COMPOSE_ variables"
	}
	for _, kv := range kvs {
		if kv.Name == "COMPOSE_ENV_FILES" && kv.Set && kv.Value != "" {
			return nil, nil, "the .env file sets COMPOSE_ENV_FILES, which names other .env files, which are not read"
		}
		if kv.Name == "COMPOSE_DISABLE_ENV_FILE" && kv.Set && kv.Value != "" {
			return nil, nil, "the .env file sets COMPOSE_DISABLE_ENV_FILE, so it is not known whether docker compose takes its other variables"
		}
	}
	return kvs, unset, ""
}

// otherComposeFiles says why docker compose, run without -f, would not read just the file the
// tool reads: COMPOSE_FILE, another default file that it takes first, or an override file.
// Such a file can change the project name and add services that mount a volume. "" when there is
// none. It is not asked when -f is given: docker compose -f reads only the files it names (see
// unreadBesideF).
func (a *App) otherComposeFiles(file, dir string) string {
	const unknown = ", which the tool does not read, so it is not known what the project name is and whether a volume is shared"
	if _, ok := a.LookupEnv("COMPOSE_FILE"); ok {
		return "COMPOSE_FILE of the environment names the files that docker compose reads" + unknown
	}
	kvs, _, why := a.projectDotEnv(dir)
	if why != "" {
		return why
	}
	for _, kv := range kvs {
		if kv.Name == "COMPOSE_FILE" && kv.Set {
			return "COMPOSE_FILE of the .env file names the files that docker compose reads" + unknown
		}
	}
	exists := func(name string) bool {
		_, err := a.Stat(filepath.Join(dir, name))
		return err == nil
	}
	if i := slices.IndexFunc(dockerComposeNames, exists); i >= 0 && dockerComposeNames[i] != file {
		return "docker compose without -f reads " + dockerComposeNames[i] + " and not " + file + unknown
	}
	if i := slices.IndexFunc(dockerOverrideNames, exists); i >= 0 {
		return "docker compose without -f also reads the override file " + dockerOverrideNames[i] + unknown
	}
	return ""
}

// unreadBesideF says what docker compose without -f would read and -f does not, when -f names
// one of the default files: the volume is kept for docker compose run with that -f.
func (a *App) unreadBesideF(file, dir string) []string {
	if !slices.Contains(dockerComposeNames, file) {
		return nil
	}
	const unread = " is not read, since -f is given; docker compose without -f reads it, and it can change the project name and add services that mount a volume"
	var out []string
	if _, ok := a.LookupEnv("COMPOSE_FILE"); ok {
		out = append(out, "COMPOSE_FILE of the environment"+unread)
	}
	// an .env that cannot be taken is not reported here: it does not refuse the volume with -f
	kvs, _, _ := a.projectDotEnv(dir)
	if slices.ContainsFunc(kvs, func(kv interp.KV) bool { return kv.Name == "COMPOSE_FILE" && kv.Set }) {
		out = append(out, "COMPOSE_FILE of the .env file"+unread)
	}
	for _, name := range dockerOverrideNames {
		if _, err := a.Stat(filepath.Join(dir, name)); err == nil {
			// docker compose takes the first one only
			out = append(out, "the override file "+name+unread)
			break
		}
	}
	return out
}

// normalProjectName is a project name as docker compose makes it: lower case, only a-z, 0-9,
// _ and -, not starting with _ or -.
func normalProjectName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return -1
	}, strings.ToLower(s))
	return strings.TrimLeft(s, "_-")
}

// composeProjectName is the project name as docker compose takes it without -p:
// COMPOSE_PROJECT_NAME of the environment or of the .env beside the compose file, then the
// name: of the file with its variables expanded, then the folder. from says which one it was;
// why, when not empty, says why it cannot be determined.
func (a *App) composeProjectName(fileName, dir string) (name, from, why string) {
	const variable = "COMPOSE_PROJECT_NAME"
	// docker compose refuses a COMPOSE_PROJECT_NAME that it would have to change
	given := func(v, from string) (string, string, string) {
		if normalProjectName(v) != v {
			return "", "", from + " is not a project name that docker compose accepts (a-z, 0-9, _ and -, starting with a letter or a digit)"
		}
		return v, from, ""
	}
	// an empty one in the environment hides the one of the .env, but not what else .env says
	env, inEnv := a.LookupEnv(variable)
	if env != "" {
		return given(env, variable+" of the environment")
	}
	kvs, unset, why := a.projectDotEnv(dir)
	if why != "" {
		return "", "", why
	}
	if !inEnv {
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
			return given(value, variable+" of the .env file")
		}
		if set && len(unset) > 0 {
			return "", "", "the .env file sets " + variable + " from variables that are not set (" + strings.Join(unset, ", ") + ")"
		}
	}
	// name: and the folder are changed by docker compose to a name it accepts
	made := func(v, from string) (string, string, string) {
		if n := normalProjectName(v); n != "" {
			return n, from, ""
		}
		return "", "", from + " has no character that docker compose keeps in a project name"
	}
	if fileName != "" {
		lookup := a.valueLookup()
		if a.envFileDisabled() {
			lookup = a.LookupEnv
		}
		v, unset, err := interp.Expand(fileName, lookup)
		switch {
		case err != nil:
			return "", "", "name: of the compose file cannot be expanded"
		case len(unset) > 0:
			return "", "", "name: of the compose file uses variables that are not set (" + strings.Join(unset, ", ") + ")"
		case v == "":
			return "", "", "name: of the compose file expands to nothing"
		}
		return made(v, "name: of the compose file")
	}
	return made(filepath.Base(dir), "the folder of the compose file")
}
