package observe

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Many deep .so files of a directory that is not an arch fill the buffer of deep files; the two
// files of the arch amd64 that come after them are under the cap of 200 carried files and must be
// carried, and no warning may say that more than 200 files exist.
func TestRVHArchFilesUnderTheCapAreCarriedAfterManyNonArchDeepFiles(t *testing.T) {
	s := javaScene(t)
	lib := jdkHome + "/lib"
	names := []string{"ext/"}
	for i := 0; i < 4*maxJDKLibs+5; i++ {
		names = append(names, fmt.Sprintf("ext/lib%04d.so", i))
	}
	names = append(names, "amd64/", "amd64/libnet.so", "amd64/server/", "amd64/server/libjvm.so")
	jdkFiles(s, lib, names...)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/amd64/libnet.so") {
		t.Errorf("amd64/libnet.so is not carried although fewer than %d files are carried (JDKLibs %d)", maxJDKLibs, res.JDKLibs)
	}
	if slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "more .so files than the 200") }) {
		t.Errorf("a warning says more than 200 files while %d are carried: %q", res.JDKLibs, res.Warnings)
	}
}
