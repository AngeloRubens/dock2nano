package jvmswap

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Spec is everything the Dockerfile of the derived image says.
type Spec struct {
	// Base is the glibc JVM image; Original the image the files are copied from.
	Base, Original string
	Account        *Account
	// Copies are the paths copied from the original, to the same path.
	Copies []string
	// Chown is "uid:gid" for the COPY lines, "" for none.
	Chown string
	Env   []EnvVar
	// WorkDir, User, Expose, Entrypoint and Cmd are those of the original.
	WorkDir, User string
	Expose        []string
	Entrypoint    []string
	Cmd           []string
}

func jsonList(l []string) (string, error) {
	b, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func checkLine(what, v string) error {
	if strings.ContainsAny(v, "\n\r\x00") {
		return fmt.Errorf("%s has a line break", what)
	}
	return nil
}

// Dockerfile writes the Dockerfile of the derived image. The order is: the
// base, the user, the copies, the environment, WORKDIR, USER, EXPOSE,
// ENTRYPOINT and CMD. When the original has neither entrypoint nor command, CMD
// is emptied so that the CMD of the base (jshell) does not stay.
func Dockerfile(s Spec) (string, error) {
	if s.Base == "" || s.Original == "" {
		return "", errors.New("no base or no original image")
	}
	for _, v := range append(append([]string{s.Base, s.Original, s.WorkDir, s.User, s.Chown}, s.Copies...), s.Expose...) {
		if err := checkLine("a value", v); err != nil {
			return "", err
		}
		if strings.ContainsAny(v, " \t") {
			return "", fmt.Errorf("the value %q has a blank", v)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "FROM %s\n", s.Base)
	if a := s.Account; a != nil {
		fmt.Fprintf(&b, "RUN set -e; \\\n")
		fmt.Fprintf(&b, "    for n in \"$(getent passwd %d | cut -d: -f1)\" %s; do if [ -n \"$n\" ] && getent passwd \"$n\" >/dev/null; then userdel \"$n\"; fi; done; \\\n", a.UID, a.User)
		fmt.Fprintf(&b, "    n=\"$(getent group %d | cut -d: -f1)\"; if [ -n \"$n\" ] && [ \"$n\" != %s ]; then groupdel \"$n\" || true; fi; \\\n", a.GID, a.Group)
		fmt.Fprintf(&b, "    if getent group %s >/dev/null; then groupmod -o -g %d %s; else groupadd -o -g %d %s; fi; \\\n", a.Group, a.GID, a.Group, a.GID, a.Group)
		home := "-M"
		if a.Home != "" {
			home = "-d " + a.Home + " -m"
		}
		fmt.Fprintf(&b, "    useradd -u %d -g %d %s -s %s %s\n", a.UID, a.GID, home, a.Shell, a.User)
	}
	for _, c := range s.Copies {
		chown := ""
		if s.Chown != "" {
			chown = " --chown=" + s.Chown
		}
		fmt.Fprintf(&b, "COPY --from=%s%s %s %s\n", s.Original, chown, c, c)
	}
	for _, e := range s.Env {
		if err := checkLine("ENV "+e.Name, e.Raw); err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "ENV %s=\"%s\"\n", e.Name, e.Raw)
	}
	if s.WorkDir != "" {
		fmt.Fprintf(&b, "WORKDIR %s\n", s.WorkDir)
	}
	if s.User != "" {
		fmt.Fprintf(&b, "USER %s\n", s.User)
	}
	for _, p := range s.Expose {
		fmt.Fprintf(&b, "EXPOSE %s\n", p)
	}
	if len(s.Entrypoint) > 0 {
		l, err := jsonList(s.Entrypoint)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "ENTRYPOINT %s\n", l)
	}
	switch {
	case len(s.Cmd) > 0:
		l, err := jsonList(s.Cmd)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "CMD %s\n", l)
	case len(s.Entrypoint) == 0:
		b.WriteString("CMD []\n")
	}
	return b.String(), nil
}
