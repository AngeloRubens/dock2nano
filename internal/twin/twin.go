// Package twin finds the glibc twin of an Alpine image: the image of the same
// repository and the same version that is not built on Alpine. The tool
// observes and packages the twin, because the programs of an Alpine image are
// linked against musl and a nanos kernel runs a glibc program more reliably.
//
// The package is pure: it reads names and a parsed Dockerfile and never calls
// docker. The caller says which images exist.
package twin

import (
	"regexp"
	"strings"
)

// alpineToken is a part of a tag, between dashes, that names Alpine: "alpine"
// or "alpine3.19".
var alpineToken = regexp.MustCompile(`^alpine[0-9]*(?:\.[0-9]+)*$`)

// suffixes are the flavours tried after the same tag without the Alpine part,
// in this order.
var suffixes = []string{"bookworm", "slim", "bookworm-slim"}

// split cuts a reference into the repository and the tag. ok is false for a
// reference with a digest.
func split(ref string) (repo, tag string, ok bool) {
	if strings.Contains(ref, "@") {
		return "", "", false
	}
	repo = ref
	if i := strings.LastIndexByte(ref, ':'); i >= 0 && !strings.Contains(ref[i:], "/") {
		repo, tag = ref[:i], ref[i+1:]
	}
	return repo, tag, repo != ""
}

// IsAlpineOS reports whether ref is the image alpine itself, with any tag.
func IsAlpineOS(ref string) bool {
	repo, _, ok := split(ref)
	if !ok {
		return false
	}
	if i := strings.LastIndexByte(repo, '/'); i >= 0 {
		repo = repo[i+1:]
	}
	return strings.EqualFold(repo, "alpine")
}

// IsAlpine reports whether ref is an Alpine-based image that has a twin to
// look for: its tag has an Alpine part. The image alpine itself (the
// operating system) has none, and neither has a reference without a tag or
// with a digest.
func IsAlpine(ref string) bool {
	_, ok := Candidates(ref)
	return ok
}

// Candidates returns the references that may be the glibc twin of ref, in the
// order to try them: the same tag without the Alpine part, then with
// -bookworm, then with -slim, then with -bookworm-slim. The version is the
// one of ref and is never changed. ok is false when ref has no Alpine part in
// its tag, is the image alpine, or has a digest.
func Candidates(ref string) (cands []string, ok bool) {
	repo, tag, good := split(ref)
	if !good || tag == "" {
		return nil, false
	}
	name := repo
	if i := strings.LastIndexByte(repo, '/'); i >= 0 {
		name = repo[i+1:]
	}
	if strings.EqualFold(name, "alpine") {
		return nil, false
	}
	var rest []string
	found := false
	for _, p := range strings.Split(tag, "-") {
		if !found && alpineToken.MatchString(strings.ToLower(p)) {
			found = true
			continue
		}
		rest = append(rest, p)
	}
	if !found {
		return nil, false
	}
	has := func(word string) bool {
		for _, p := range rest {
			if strings.EqualFold(p, word) {
				return true
			}
		}
		return false
	}
	add := func(tags ...string) {
		t := strings.Join(tags, "-")
		if t == "" {
			t = "latest"
		}
		c := repo + ":" + t
		for _, have := range cands {
			if have == c {
				return
			}
		}
		cands = append(cands, c)
	}
	add(rest...)
	for _, s := range suffixes {
		// a flavour that the tag already has is not added twice
		if has("slim") && strings.Contains(s, "slim") || has("bookworm") && strings.Contains(s, "bookworm") {
			continue
		}
		add(append(append([]string(nil), rest...), s)...)
	}
	return cands, true
}
