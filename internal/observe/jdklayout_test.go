package observe

import (
	"context"
	"testing"
)

// The layout of a JDK 8 (and of its jre/bin/java): the .so files are in lib/amd64 and
// lib/amd64/server. They are carried like the .so files of lib and lib/server of a newer JDK. A
// directory under lib that has no server/libjvm.so is not an arch directory, and its files are
// not carried.
func TestJDK8LayoutCarriesTheSoFiles(t *testing.T) {
	s := javaScene(t)
	lib := jdkHome + "/lib"
	s.d.files[lib] = entry{dir: true, names: []string{"libjava.so", "amd64", "amd64/libnet.so", "amd64/libnio.so", "amd64/server", "amd64/server/libjvm.so", "rt.jar", "ext", "ext/libother.so"}}
	s.d.files[lib+"/amd64"] = entry{dir: true}
	s.d.files[lib+"/amd64/libnet.so"] = entry{data: "net"}
	s.d.files[lib+"/amd64/libnio.so"] = entry{data: "nio"}
	s.d.files[lib+"/amd64/server"] = entry{dir: true}
	s.d.files[lib+"/amd64/server/libjvm.so"] = entry{data: "jvm"}
	s.d.files[lib+"/rt.jar"] = entry{data: "jar"}
	s.d.files[lib+"/ext"] = entry{dir: true}
	s.d.files[lib+"/ext/libother.so"] = entry{data: "other"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"amd64/libnet.so", "amd64/libnio.so", "amd64/server/libjvm.so"} {
		if !carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/"+name) {
			t.Errorf("%s of a JDK 8 layout is not carried", name)
		}
	}
	for _, name := range []string{"ext/libother.so", "rt.jar"} {
		if carriedFile(t, res.Sysroot, "usr/lib/jvm/app-real/lib/"+name) {
			t.Errorf("%s is carried", name)
		}
	}
}
