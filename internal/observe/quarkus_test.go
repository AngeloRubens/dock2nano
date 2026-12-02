package observe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const quarkusTestDir = "/deployments"

func quarkusScene(t *testing.T) *scene {
	t.Helper()
	s := javaScene(t)
	s.o.NoJDKLibs = true
	s.d.traceTxt = strings.Replace(s.d.traceTxt, `"x.jar"`, `"quarkus-run.jar"`, 1)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/deployments/quarkus-run.jar", O_RDONLY) = 9` + "\n"
	s.d.traceTxt += `11 openat(AT_FDCWD, "/deployments/lib/main/startup.jar", O_RDONLY) = 10` + "\n"
	s.d.cfg.WorkingDir = quarkusTestDir
	s.d.exec["readlink /proc/11/cwd"] = quarkusTestDir + "\n"
	s.d.exec["cat /proc/11/cmdline"] = "java\x00-jar\x00quarkus-run.jar\x00"
	jdkFiles(s, quarkusTestDir, "quarkus-run.jar", "quarkus/", "quarkus/quarkus-application.dat",
		"quarkus/generated-bytecode.jar", "lib/", "lib/main/", "lib/main/startup.jar",
		"lib/main/lazy.jar", "lib/boot/", "lib/boot/bootstrap.jar", "app/", "app/endpoint.jar",
		"lib/main/deep/", "lib/main/deep/nested.jar", "lib/main/linked.jar", "lib/main/token.txt",
		"beside.jar")
	s.d.files[quarkusTestDir+"/lib/main/linked.jar"] = entry{link: "/elsewhere.jar"}
	s.d.files["/elsewhere.jar"] = entry{data: "would leak through the link"}
	return s
}

func TestObserveQuarkusFastJarIncludesLateDependencies(t *testing.T) {
	s := quarkusScene(t)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lib/main/startup.jar", "lib/main/lazy.jar", "lib/boot/bootstrap.jar", "app/endpoint.jar", "quarkus/generated-bytecode.jar"} {
		got, err := os.ReadFile(filepath.Join(res.Sysroot, "deployments", filepath.FromSlash(name)))
		if err != nil {
			t.Error(err)
			continue
		}
		equal(t, name, string(got), name)
	}
	for _, name := range []string{"lib/main/deep/nested.jar", "lib/main/linked.jar", "lib/main/token.txt", "beside.jar", "quarkus/quarkus-application.dat"} {
		if carriedFile(t, res.Sysroot, "deployments/"+name) {
			t.Errorf("%s was carried", name)
		}
	}
	if carriedFile(t, res.Sysroot, "elsewhere.jar") {
		t.Error("the link target was carried")
	}
	if !slices.Contains(res.Warnings, `Quarkus fast-jar at "/deployments": added 4 application JARs outside the trace for code paths that may run later`) {
		t.Errorf("no approximation note in %q", res.Warnings)
	}
}

func TestObserveQuarkusFastJarSkipsUnverifiedLayout(t *testing.T) {
	s := quarkusScene(t)
	delete(s.d.files, quarkusTestDir+"/quarkus/quarkus-application.dat")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "deployments/lib/main/lazy.jar") {
		t.Error("a dependency was added without the metadata marker")
	}
	if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "required regular launcher and application metadata") }) {
		t.Errorf("no layout warning in %q", res.Warnings)
	}
}

func TestObserveQuarkusFastJarSkipsOverlappingMount(t *testing.T) {
	s := quarkusScene(t)
	s.o.Binds = []string{"/host:/deployments/app:ro"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "deployments/app/endpoint.jar") {
		t.Error("file from an overlapping bind was carried")
	}
	if !slices.Contains(res.Warnings, `Quarkus fast-jar at "/deployments": dependency scan skipped because a mount overlaps the application directory`) {
		t.Errorf("no mount warning in %q", res.Warnings)
	}
}

func TestObserveQuarkusFastJarReportsCountLimit(t *testing.T) {
	s := quarkusScene(t)
	dir := s.d.files[quarkusTestDir]
	for i := 0; i <= 1024; i++ {
		name := fmt.Sprintf("lib/main/dependency-%04d.jar", i)
		dir.names = append(dir.names, name)
		s.d.files[quarkusTestDir+"/"+name] = entry{data: name}
	}
	s.d.files[quarkusTestDir] = dir
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "deployments/lib/main/lazy.jar") {
		t.Error("an over-limit scan added a dependency")
	}
	if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "exceed the limit of 1024 files") }) {
		t.Errorf("no limit warning in %q", res.Warnings)
	}
}

type quarkusLateCopyError struct{ Docker }

func (d quarkusLateCopyError) CopyTar(ctx context.Context, id, name string, w io.Writer) error {
	err := d.Docker.CopyTar(ctx, id, name, w)
	if name == quarkusTestDir && err == nil {
		if _, err := w.Write(make([]byte, 512)); err != nil {
			return err
		}
		return errors.New("docker copy failed after the tar")
	}
	return err
}

func TestObserveQuarkusFastJarRequiresSuccessfulDockerCopy(t *testing.T) {
	s := quarkusScene(t)
	res, err := Observe(context.Background(), quarkusLateCopyError{s.d}, s.o)
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "deployments/lib/main/lazy.jar") {
		t.Error("added a JAR from a failed Docker copy")
	}
	if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.Contains(w, "docker copy failed after the tar") }) {
		t.Errorf("no Docker copy warning in %q", res.Warnings)
	}
}

func TestObserveQuarkusFastJarIgnoresModuleArguments(t *testing.T) {
	s := quarkusScene(t)
	s.d.traceTxt = strings.Replace(s.d.traceTxt, `"java", "-jar"`, `"java", "--module=example/com.example.Main", "-jar"`, 1)
	s.d.exec["cat /proc/11/cmdline"] = "java\x00--module=example/com.example.Main\x00-jar\x00quarkus-run.jar\x00"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "deployments/lib/main/lazy.jar") {
		t.Error("treated a Java module's arguments as the Java launcher mode")
	}
}

func TestObserveQuarkusFastJarSkipsImageVolume(t *testing.T) {
	s := quarkusScene(t)
	s.d.cfg.Volumes = []string{"/deployments/app"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if carriedFile(t, res.Sysroot, "deployments/app/endpoint.jar") {
		t.Error("added a JAR from an image volume")
	}
	if !slices.Contains(res.Warnings, `Quarkus fast-jar at "/deployments": dependency scan skipped because a mount overlaps the application directory`) {
		t.Errorf("no mount warning in %q", res.Warnings)
	}
}
