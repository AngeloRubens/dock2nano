package jvmswap

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// PasswdEntry is a line of /etc/passwd.
type PasswdEntry struct {
	Name        string
	UID, GID    int
	Home, Shell string
}

// GroupEntry is a line of /etc/group.
type GroupEntry struct {
	Name string
	GID  int
}

// ParsePasswd reads the lines of /etc/passwd that can be read.
func ParsePasswd(text string) []PasswdEntry {
	var out []PasswdEntry
	for _, line := range strings.Split(text, "\n") {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) < 7 || strings.HasPrefix(f[0], "#") {
			continue
		}
		uid, err1 := strconv.Atoi(f[2])
		gid, err2 := strconv.Atoi(f[3])
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, PasswdEntry{Name: f[0], UID: uid, GID: gid, Home: f[5], Shell: f[6]})
	}
	return out
}

// ParseGroup reads the lines of /etc/group that can be read.
func ParseGroup(text string) []GroupEntry {
	var out []GroupEntry
	for _, line := range strings.Split(text, "\n") {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) < 3 || strings.HasPrefix(f[0], "#") {
			continue
		}
		gid, err := strconv.Atoi(f[2])
		if err != nil {
			continue
		}
		out = append(out, GroupEntry{Name: f[0], GID: gid})
	}
	return out
}

// Account is the user and the group the derived image creates, with the uid
// and the gid and the names of the original.
type Account struct {
	User, Group string
	UID, GID    int
	// Home is "" when the user has none that a container uses ("/", "/nonexistent").
	Home  string
	Shell string
}

// homeOK is what the home directory may be: it goes into a RUN line unquoted.
var homeOK = regexp.MustCompile(`^/[A-Za-z0-9_./-]+$`)

var nameOK = regexp.MustCompile(`^[a-z_][a-z0-9_.-]*\$?$`)

// UserResult is what ResolveUser found.
type UserResult struct {
	// Create is nil when nothing is created: no user (root), or a numeric user
	// that the original does not list.
	Create *Account
	// Note says what was decided.
	Note string
}

// ResolveUser reads the USER of the image (name, uid, name:group, uid:gid)
// against the passwd and group files of the original. The USER line of the
// derived image is the one of the original, so the name stays.
func ResolveUser(user, passwd, group string) (UserResult, error) {
	user = strings.TrimSpace(user)
	if user == "" || user == "root" || user == "0" || strings.HasPrefix(user, "root:") || strings.HasPrefix(user, "0:") {
		return UserResult{Note: "the image runs as root: no user is created"}, nil
	}
	uPart, gPart, _ := strings.Cut(user, ":")
	pw, gr := ParsePasswd(passwd), ParseGroup(group)
	var ent *PasswdEntry
	if uid, err := strconv.Atoi(uPart); err == nil {
		for i := range pw {
			if pw[i].UID == uid {
				ent = &pw[i]
				break
			}
		}
		if ent == nil {
			return UserResult{Note: fmt.Sprintf("USER %s has no line in /etc/passwd of the original: no user is created, the number is kept", user)}, nil
		}
	} else {
		for i := range pw {
			if pw[i].Name == uPart {
				ent = &pw[i]
				break
			}
		}
		if ent == nil {
			return UserResult{}, fmt.Errorf("the user %s of the image is not in /etc/passwd of the original", uPart)
		}
	}
	if ent.UID == 0 {
		return UserResult{Note: "the image runs as root: no user is created"}, nil
	}
	gid := ent.GID
	if gPart != "" {
		if n, err := strconv.Atoi(gPart); err == nil {
			gid = n
		} else {
			found := false
			for _, g := range gr {
				if g.Name == gPart {
					gid, found = g.GID, true
					break
				}
			}
			if !found {
				return UserResult{}, fmt.Errorf("the group %s of the image is not in /etc/group of the original", gPart)
			}
		}
	}
	gname := ent.Name
	for _, g := range gr {
		if g.GID == gid {
			gname = g.Name
			break
		}
	}
	if !nameOK.MatchString(ent.Name) || !nameOK.MatchString(gname) {
		return UserResult{}, fmt.Errorf("the name %q or %q cannot be created by useradd", ent.Name, gname)
	}
	acc := &Account{User: ent.Name, Group: gname, UID: ent.UID, GID: gid, Shell: shellOf(ent.Shell)}
	homeNote := ""
	switch ent.Home {
	case "", "/", "/nonexistent", "/dev/null":
	default:
		if homeOK.MatchString(ent.Home) {
			acc.Home = ent.Home
		} else {
			homeNote = fmt.Sprintf("; the home %s of the original cannot be written in a RUN line, so the user is created without a home", ent.Home)
		}
	}
	return UserResult{Create: acc, Note: fmt.Sprintf("user %s (uid %d) and group %s (gid %d) of the original are created%s", acc.User, acc.UID, acc.Group, acc.GID, homeNote)}, nil
}

// shellOf maps the shell of an Alpine user to one that the base has.
func shellOf(s string) string {
	switch {
	case strings.HasSuffix(s, "nologin"):
		return "/usr/sbin/nologin"
	case strings.HasSuffix(s, "/false"):
		return "/bin/false"
	}
	return "/bin/sh"
}
