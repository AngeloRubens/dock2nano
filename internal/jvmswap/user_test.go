package jvmswap

import (
	"reflect"
	"strings"
	"testing"
)

const alpinePasswd = `root:x:0:0:root:/root:/bin/ash
nobody:x:65534:65534:nobody:/:/sbin/nologin
camelbee:x:10001:65533:Linux User,,,:/home/camelbee:/sbin/nologin
svc:x:1000:1000::/:/bin/sh
bad:x:x:1::/:/bin/sh
`

const alpineGroup = `root:x:0:root
nogroup:x:65533:
camelbee:x:1000:
svc:x:1000:
`

func TestParsePasswdAndGroup(t *testing.T) {
	pw := ParsePasswd(alpinePasswd)
	if len(pw) != 4 || pw[2] != (PasswdEntry{Name: "camelbee", UID: 10001, GID: 65533, Home: "/home/camelbee", Shell: "/sbin/nologin"}) {
		t.Errorf("passwd = %+v", pw)
	}
	gr := ParseGroup(alpineGroup)
	if len(gr) != 4 || gr[1] != (GroupEntry{Name: "nogroup", GID: 65533}) {
		t.Errorf("group = %+v", gr)
	}
}

func TestResolveUser(t *testing.T) {
	for _, tc := range []struct {
		user string
		want *Account
	}{
		{"camelbee", &Account{User: "camelbee", Group: "nogroup", UID: 10001, GID: 65533, Home: "/home/camelbee", Shell: "/usr/sbin/nologin"}},
		{"10001", &Account{User: "camelbee", Group: "nogroup", UID: 10001, GID: 65533, Home: "/home/camelbee", Shell: "/usr/sbin/nologin"}},
		{"10001:65533", &Account{User: "camelbee", Group: "nogroup", UID: 10001, GID: 65533, Home: "/home/camelbee", Shell: "/usr/sbin/nologin"}},
		{"camelbee:camelbee", &Account{User: "camelbee", Group: "camelbee", UID: 10001, GID: 1000, Home: "/home/camelbee", Shell: "/usr/sbin/nologin"}},
		{"svc", &Account{User: "svc", Group: "camelbee", UID: 1000, GID: 1000, Shell: "/bin/sh"}},
		{"", nil}, {"root", nil}, {"0", nil}, {"root:root", nil}, {"20000", nil},
	} {
		got, err := ResolveUser(tc.user, alpinePasswd, alpineGroup)
		if err != nil {
			t.Errorf("%q: %v", tc.user, err)
			continue
		}
		if !reflect.DeepEqual(got.Create, tc.want) {
			t.Errorf("%q: create %+v, want %+v", tc.user, got.Create, tc.want)
		}
		if got.Note == "" {
			t.Errorf("%q: no note", tc.user)
		}
	}
}

func TestResolveUserNotes(t *testing.T) {
	got, _ := ResolveUser("20000", alpinePasswd, alpineGroup)
	if !strings.Contains(got.Note, "USER 20000 has no line in /etc/passwd of the original") {
		t.Errorf("note = %q", got.Note)
	}
	got, _ = ResolveUser("camelbee", alpinePasswd, alpineGroup)
	if got.Note != "user camelbee (uid 10001) and group nogroup (gid 65533) of the original are created" {
		t.Errorf("note = %q", got.Note)
	}
}

func TestResolveUserErrors(t *testing.T) {
	for _, tc := range []struct{ user, passwd, group, want string }{
		{"ghost", alpinePasswd, alpineGroup, "ghost of the image is not in /etc/passwd"},
		{"camelbee:ghost", alpinePasswd, alpineGroup, "group ghost of the image is not in /etc/group"},
		{"Bad_Name", "Bad_Name:x:5:5::/:/bin/sh\n", "", "cannot be created by useradd"},
	} {
		_, err := ResolveUser(tc.user, tc.passwd, tc.group)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: err = %v, want %q", tc.user, err, tc.want)
		}
	}
}

func TestResolveUserWithoutAGroupLineUsesTheUserName(t *testing.T) {
	got, err := ResolveUser("app", "app:x:500:600::/:/bin/sh\n", "")
	if err != nil || got.Create == nil || got.Create.Group != "app" || got.Create.GID != 600 || got.Create.Home != "" {
		t.Errorf("got %+v, %v", got.Create, err)
	}
}

// R3 of the review: the home of the user goes unquoted into the RUN line; a > in it is a
// shell redirection.
func TestHomeWithShellRedirectionIsNotUsed(t *testing.T) {
	for _, home := range []string{"/h>/etc/hostname", "/h<x", "/h(x)", "/h*", "/h?", "/h[x]", "/h#x", "/h~", "/h!x", "/h{x}", "/h\u00a0x", "/h\vx"} {
		r, err := ResolveUser("app", "app:x:1000:1000::"+home+":/bin/sh\n", "app:x:1000:\n")
		if err != nil {
			t.Fatal(err)
		}
		if r.Create == nil || r.Create.Home != "" {
			t.Errorf("home %q goes into the RUN line: %+v", home, r.Create)
		}
	}
	r, _ := ResolveUser("app", "app:x:1000:1000::/home/a-b_c.d:/bin/sh\n", "app:x:1000:\n")
	if r.Create == nil || r.Create.Home != "/home/a-b_c.d" {
		t.Errorf("a plain home was refused: %+v", r.Create)
	}
}
