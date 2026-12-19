package cmd

import (
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// Snapshots of the glibc twin (libctwin_test.go) and of the JVM swap (jvmswap_test.go).

func TestSnapshotLibcTwinImages(t *testing.T) {
	redis := "services:\n  cache:\n    image: redis:7-alpine\n"
	tests := []struct {
		name    string
		compose string
		setup   func(h *harness)
		exit    int
		args    []string
	}{
		{"image swapped", redis, func(h *harness) { h.dock.manifests = map[string]bool{"redis:7": true, "redis:7-slim": true} }, 0, []string{"--pull"}},
		{"off", redis, func(h *harness) { h.dock.manifests = map[string]bool{"redis:7": true} }, 0, []string{"--pull", "--no-libc-swap"}},
		{"order of candidates", "services:\n  web:\n    image: nginx:1.25-alpine\n", func(h *harness) {
			h.dock.manifests = map[string]bool{"nginx:1.25-slim": true, "nginx:1.25-bookworm-slim": true}
		}, 0, []string{"--pull"}},
		{"local image needs no registry", redis, func(h *harness) { h.dock.have["redis:7"] = true }, 0, nil},
		{"none exists", "services:\n  cache:\n    image: redis:6-alpine\n", nil, 0, []string{"--pull"}},
		{"lookup fails", redis, func(h *harness) { h.dock.manifestErr = os.ErrDeadlineExceeded }, 0, []string{"--pull"}},
		{"lookup fails after attempts", redis, func(h *harness) {
			h.dock.manifestErr = &docker.LookupError{Attempts: 3, Err: errors.New("docker manifest inspect: context deadline exceeded")}
		}, 0, []string{"--pull"}},
		{"twin not pulled", redis, func(h *harness) { h.dock.manifests = map[string]bool{"redis:7": true} }, 1, nil},
		{"not for other images", "services:\n  a:\n    image: alpine:3.19\n  b:\n    image: redis:6\n  c:\n    image: redis:7-alpine\n", func(h *harness) {
			h.dock.manifests = map[string]bool{"redis:7": true}
		}, 0, []string{"--pull"}},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.write("compose.yaml", tt.compose)
			if tt.setup != nil {
				tt.setup(h)
			}
			h.snapshot(t, fmt.Sprintf("libc-image-%02d-%s", i, slug(tt.name)), tt.exit, append([]string{"convert"}, tt.args...), nil)
		})
	}
}

func TestSnapshotLibcTwinDockerfiles(t *testing.T) {
	dfArgs := []string{"--dockerfile", "app/Dockerfile", "--name", "app"}
	tests := []struct {
		name       string
		dockerfile string
		compose    string
		setup      func(h *harness)
		exit       int
		args       []string
	}{
		{"swapped", "FROM python:3.12-alpine\nCOPY . /app\nCMD [\"python\", \"/app/x.py\"]\n", "", func(h *harness) { h.dock.manifests = map[string]bool{"python:3.12": true} }, 0, dfArgs},
		{"apk kept", "FROM python:3.12-alpine\nRUN apk add --no-cache gcc\nCMD [\"python\"]\n", "", func(h *harness) { h.dock.manifests = map[string]bool{"python:3.12": true} }, 0, dfArgs},
		{"off", "FROM python:3.12-alpine\nCMD [\"python\"]\n", "", func(h *harness) { h.dock.manifests = map[string]bool{"python:3.12": true} }, 0, append(append([]string{}, dfArgs...), "--no-libc-swap")},
		{"lookup fails after attempts", "FROM php:8.3-cli-alpine\nCMD [\"php\", \"-S\", \"0.0.0.0:80\"]\n", "", func(h *harness) {
			h.dock.manifestErr = &docker.LookupError{Attempts: 3, Err: errors.New("deadline exceeded")}
		}, 0, dfArgs},
		{"target stops at the target", "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM node:20-alpine AS later\nCMD [\"x\"]\n",
			"services:\n  app:\n    build:\n      context: app\n      target: build\n", func(h *harness) { h.dock.manifests = map[string]bool{"golang:1.22": true, "node:20": true} }, 0, nil},
		{"build failure hint", "FROM python:3.12-alpine\n", "", func(h *harness) {
			h.dock.manifests = map[string]bool{"python:3.12": true}
			h.dock.buildErr = os.ErrInvalid
		}, 1, dfArgs},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			h.write("app/Dockerfile", tt.dockerfile)
			h.write("app/Dockerfile.dockerignore", "secret\n")
			if tt.compose != "" {
				h.write("compose.yaml", tt.compose)
			}
			tt.setup(h)
			h.snapshot(t, fmt.Sprintf("libc-dockerfile-%02d-%s", i, slug(tt.name)), tt.exit, append([]string{"convert"}, tt.args...), nil)
		})
	}
}

func TestSnapshotJvmSwapCamelbee(t *testing.T) {
	h, ff := camelHarness(t)
	h.snapshot(t, "jvm-camelbee", 0, []string{"convert"}, func() []snapSection {
		return []snapSection{{"images opened", goldenJSON(ff.opened)}, {"images removed", goldenJSON(h.dock.rmi)}, {"images tagged", goldenJSON(h.dock.tagged)}}
	})
}

func TestSnapshotJvmSwapTriggerMatrix(t *testing.T) {
	for i, tc := range []struct {
		name  string
		args  []string
		cfg   func(c *docker.ImageConfig)
		files func(m map[string]string)
		open  bool
		swap  bool
		warn  bool
	}{
		{name: "java on alpine without twin", open: true, swap: true},
		{name: "java on alpine, flag off", args: []string{"--no-jvm-swap"}},
		{name: "java on alpine, libc flag off", args: []string{"--no-libc-swap"}},
		{name: "java on glibc", open: true, files: func(m map[string]string) {
			delete(m, "/etc/alpine-release")
			m["/opt/java/openjdk/bin/java"] = muslELF("/lib64/ld-linux-x86-64.so.2")
		}},
		{name: "glibc java on alpine", open: true, files: func(m map[string]string) {
			m["/opt/java/openjdk/bin/java"] = muslELF("/usr/glibc-compat/lib/ld-linux-x86-64.so.2")
		}},
		{name: "not java on alpine", cfg: func(c *docker.ImageConfig) {
			c.Env = []string{"PATH=/bin"}
			c.Entrypoint = []string{"/opt/camelbee/bin/native"}
		}},
		{name: "java by the entrypoint only, no version to read", cfg: func(c *docker.ImageConfig) {
			c.Env = []string{"PATH=/bin"}
			c.Entrypoint = []string{"java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
		}, open: true, warn: true},
		{name: "java by the command only, no version to read", cfg: func(c *docker.ImageConfig) {
			c.Env = []string{"PATH=/bin"}
			c.Entrypoint = nil
			c.Cmd = []string{"/opt/java/openjdk/bin/java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
		}, open: true, warn: true},
		{name: "musl found by the loader only, no java file to read", open: true, swap: true, files: func(m map[string]string) {
			delete(m, "/etc/alpine-release")
			delete(m, "/opt/java/openjdk/bin/java")
			m["/lib/ld-musl-x86_64.so.1"] = "x"
		}},
		{name: "musl found by the java file only", open: true, swap: true, files: func(m map[string]string) {
			delete(m, "/etc/alpine-release")
		}},
		{name: "java file is not readable and no mark of musl", open: true, files: func(m map[string]string) {
			delete(m, "/etc/alpine-release")
			delete(m, "/opt/java/openjdk/bin/java")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, ff := camelHarness(t)
			if tc.cfg != nil {
				tc.cfg(h.dock.images[camelImage])
			}
			if tc.files != nil {
				tc.files(ff.images[camelImage])
			}
			h.snapshot(t, fmt.Sprintf("jvm-matrix-%02d-%s", i, slug(tc.name)), 0, append([]string{"convert"}, tc.args...), func() []snapSection {
				return []snapSection{{"images opened", goldenJSON(ff.opened)}}
			})
		})
	}
}

func TestSnapshotJvmSwapOthers(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T) (*harness, *fakeFiles)
		args  []string
	}{
		{"after the twin", func(t *testing.T) (*harness, *fakeFiles) {
			h := newHarness(t)
			h.write("compose.yaml", "services:\n  web:\n    image: eclipse-temurin:21-jdk-alpine\n")
			h.dock.manifests = map[string]bool{"eclipse-temurin:21-jdk": true}
			h.dock.images["eclipse-temurin:21-jdk"] = &docker.ImageConfig{Env: []string{"JAVA_HOME=/opt/java/openjdk", "JAVA_VERSION=jdk-21.0.14+7"}, Cmd: []string{"jshell"}}
			ff := &fakeFiles{images: map[string]map[string]string{"eclipse-temurin:21-jdk-alpine": {"/etc/alpine-release": "3"}, "eclipse-temurin:21-jdk": {"/etc/debian_version": "12"}}}
			h.app.Files = ff
			return h, ff
		}, []string{"--pull"}},
		{"twin wording: lookup failed", func(t *testing.T) (*harness, *fakeFiles) {
			h, ff := camelHarness(t)
			h.write("compose.yaml", "services:\n  web:\n    image: acme/app:1.0-alpine\n")
			h.dock.have["acme/app:1.0-alpine"] = true
			h.dock.images["acme/app:1.0-alpine"] = h.dock.images[camelImage]
			ff.images["acme/app:1.0-alpine"] = ff.images[camelImage]
			h.dock.manifestErrs = map[string]error{"acme/app:1.0": &docker.LookupError{Attempts: 3, Err: errors.New("deadline exceeded")}}
			return h, ff
		}, nil},
		{"twin wording: the twin does not exist", func(t *testing.T) (*harness, *fakeFiles) {
			h, ff := camelHarness(t)
			h.write("compose.yaml", "services:\n  web:\n    image: acme/app:1.0-alpine\n")
			h.dock.have["acme/app:1.0-alpine"] = true
			h.dock.images["acme/app:1.0-alpine"] = h.dock.images[camelImage]
			ff.images["acme/app:1.0-alpine"] = ff.images[camelImage]
			return h, ff
		}, nil},
		{"old java home named by the start", func(t *testing.T) (*harness, *fakeFiles) {
			h, ff := camelHarness(t)
			c := h.dock.images[camelImage]
			c.Env[0] = "PATH=/usr/lib/jvm/java-17-openjdk/bin:/usr/bin"
			c.Env[1] = "JAVA_HOME=/usr/lib/jvm/java-17-openjdk"
			c.Entrypoint = []string{"/usr/lib/jvm/java-17-openjdk/bin/java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
			delete(ff.images[camelImage], "/opt/java/openjdk/release")
			return h, ff
		}, nil},
		{"openjdk package of alpine without java home", func(t *testing.T) (*harness, *fakeFiles) {
			h, ff := camelHarness(t)
			c := h.dock.images[camelImage]
			c.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
			c.Entrypoint = []string{"java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
			files := ff.images[camelImage]
			delete(files, "/opt/java/openjdk/bin/java")
			delete(files, "/opt/java/openjdk/release")
			files["/usr/bin/java"] = ""
			files["/usr/lib/jvm/default-jvm/bin/java"] = muslELF("/lib/ld-musl-x86_64.so.1")
			files["/usr/lib/jvm/default-jvm/release"] = "JAVA_VERSION=\"17.0.9\"\n"
			h.dock.manifests = map[string]bool{"eclipse-temurin:17-jre": true}
			h.dock.images[camelTag] = &docker.ImageConfig{Env: []string{"JAVA_VERSION=17.0.9"}}
			return h, ff
		}, nil},
		{"openjdk package without a release file", func(t *testing.T) (*harness, *fakeFiles) {
			h, ff := camelHarness(t)
			c := h.dock.images[camelImage]
			c.Env = []string{"PATH=/usr/bin:/bin"}
			c.Entrypoint = []string{"java", "-jar", "/opt/camelbee/app/quarkus-run.jar"}
			delete(ff.images[camelImage], "/opt/java/openjdk/bin/java")
			ff.images[camelImage]["/usr/bin/java"] = ""
			return h, ff
		}, nil},
		{"tag failure keeps the original", func(t *testing.T) (*harness, *fakeFiles) {
			h, ff := camelHarness(t)
			h.dock.tagErr = errors.New("boom")
			return h, ff
		}, nil},
		{"second observation reuses the swapped image", func(t *testing.T) (*harness, *fakeFiles) {
			h, ff := camelHarness(t)
			h.write("compose.yaml", "services:\n  web:\n    image: "+camelImage+"\n  db:\n    image: d\n")
			h.haveAll("d")
			h.dock.images[camelImage].Volumes = []string{"/var/lib/x"}
			failsUnless(h, camelTag, "d")
			return h, ff
		}, nil},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, ff := tt.setup(t)
			h.snapshot(t, fmt.Sprintf("jvm-other-%02d-%s", i, slug(tt.name)), 0, append([]string{"convert"}, tt.args...), func() []snapSection {
				return []snapSection{{"images opened", goldenJSON(ff.opened)}}
			})
		})
	}
}

func TestSnapshotJvmSwapDockerfileBuild(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "name: p\nservices:\n  web:\n    build: .\n")
	h.write("Dockerfile", "FROM scratch\n")
	tag := "dock2nano/p/web:latest"
	h.dock.images[tag] = camelConfig()
	files := camelFiles()
	ff := &fakeFiles{images: map[string]map[string]string{tag: files, camelID: files}}
	h.app.Files = ff
	h.dock.manifests = map[string]bool{"eclipse-temurin:21-jre": true}
	h.dock.images["dock2nano/jvm/web:abcdef012345"] = &docker.ImageConfig{Env: []string{"JAVA_VERSION=jdk-21.0.14+7"}}
	old := jvmRunSuffix
	jvmRunSuffix = func() string { return camelRun }
	t.Cleanup(func() { jvmRunSuffix = old })
	h.snapshot(t, "jvm-dockerfile-build", 0, []string{"convert"}, nil)
}
