package jvmswap

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"unicode"
)

// Spec is everything the Dockerfile of the derived image says.
type Spec struct {
	// Base is the glibc JVM image; Original the image the files are copied from.
	Base, Original string
	Account        *Account
	// Copies are the paths copied from the original, to the same path.
	Copies []string
	// Links are links of the original that lie outside the copied paths and lead into them: each is made with ln -s
	// after the copies (a COPY of the path would put a copy of the target there).
	Links []Link
	// Chown is "uid:gid" for the COPY lines, "" for none.
	Chown string
	Env   []EnvVar
	// WorkDir, User, Expose, Entrypoint and Cmd are those of the original.
	WorkDir, User string
	Expose        []string
	Entrypoint    []string
	Cmd           []string
}

// Link is a symbolic link to make in the derived image: Path points to Target.
type Link struct{ Path, Target string }

func jsonList(l []string) (string, error) {
	b, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// checkToken refuses a value that is written as one word of a Dockerfile line
// (an image, a WORKDIR, a USER, an EXPOSE, a path of a COPY): a control
// character, a unicode space (the vertical tab and the form feed among them,
// which the parser takes as blanks), a quote or a backslash, and the characters
// that docker expands or takes as a pattern ($ * ? [ ]).
func checkToken(what, v string) error {
	if v == "" {
		return nil
	}
	for _, r := range v {
		if unicode.IsControl(r) || unicode.IsSpace(r) || strings.ContainsRune("$*?[]\"'\\`", r) {
			return fmt.Errorf("%s %q has the character %U, which cannot be written in a Dockerfile line", what, v, r)
		}
	}
	return nil
}

// Dockerfile writes the Dockerfile of the derived image. The order is: the
// base, the user, the copies, the links, the environment, WORKDIR, USER, EXPOSE,
// ENTRYPOINT and CMD. The base has an ENTRYPOINT of its own
// (/__cacert_entrypoint.sh for eclipse-temurin) and the CMD jshell: when the
// original has no entrypoint, ENTRYPOINT is emptied, and when it has neither
// entrypoint nor command, CMD is emptied too.
func Dockerfile(s Spec) (string, error) {
	if s.Base == "" || s.Original == "" {
		return "", errors.New("no base or no original image")
	}
	for _, f := range []struct{ what, v string }{{"the base image", s.Base}, {"the original image", s.Original}, {"WORKDIR", s.WorkDir}, {"USER", s.User}, {"the owner of the copies", s.Chown}} {
		if err := checkToken(f.what, f.v); err != nil {
			return "", err
		}
	}
	for _, v := range s.Copies {
		if err := checkToken("the path to copy", v); err != nil {
			return "", err
		}
	}
	for _, l := range s.Links {
		if err := checkToken("the path of a link", l.Path); err != nil {
			return "", err
		}
		if err := checkToken("the target of a link", l.Target); err != nil {
			return "", err
		}
	}
	for _, v := range s.Expose {
		if err := checkToken("EXPOSE", v); err != nil {
			return "", err
		}
	}
	if a := s.Account; a != nil {
		if a.Home != "" && !homeOK.MatchString(a.Home) {
			return "", fmt.Errorf("the home %q of the user cannot be written in a RUN line", a.Home)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "FROM %s\n", s.Base)
	if a := s.Account; a != nil {
		fmt.Fprintf(&b, "RUN set -e; \\\n")
		fmt.Fprintf(&b, "    for n in \"$(getent passwd %d | cut -d: -f1)\" %s; do if [ -n \"$n\" ] && getent passwd \"$n\" >/dev/null; then userdel \"$n\"; fi; done; \\\n", a.UID, a.User)
		// the group of the base that holds the gid under another name is renamed to the group of the original
		// (it may be the primary group of a base user, and then it cannot be removed); when the name is taken
		// by another group, the one that holds the gid is removed, and a failure of that stops the build
		fmt.Fprintf(&b, "    n=\"$(getent group %d | cut -d: -f1)\"; if [ -n \"$n\" ] && [ \"$n\" != %s ]; then if getent group %s >/dev/null; then groupdel \"$n\"; else groupmod -n %s \"$n\"; fi; fi; \\\n", a.GID, a.Group, a.Group, a.Group)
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
	for _, l := range s.Links {
		fmt.Fprintf(&b, "RUN mkdir -p %s && ln -sfn %s %s\n", path.Dir(l.Path), l.Target, l.Path)
	}
	for _, e := range s.Env {
		if !ValidEnvName(e.Name) {
			return "", fmt.Errorf("the name %q cannot be written in an ENV line", e.Name)
		}
		if err := CheckEnvValue(e.Raw); err != nil {
			return "", fmt.Errorf("ENV %s: %w", e.Name, err)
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
	} else {
		// the entrypoint of the base must not run the command of the original
		b.WriteString("ENTRYPOINT []\n")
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
