package gen

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// Snapshots of the branches of the report-only notes (.NET, launchers, supervisors, init, and what
// the observation passed over) that the other snapshots do not reach.

func TestSnapshotLauncherBranches(t *testing.T) {
	node := "/usr/local/bin/node"
	npm := func(a ...string) []string { return append([]string{"node", "/usr/local/bin/npm"}, a...) }
	type c struct {
		name    string
		program string
		argv    []string
		pkg     string
	}
	cases := []c{
		{"script found", node, npm("start"), `{"scripts":{"start":"node a.js"}}`},
		{"script unreadable", node, npm("start"), ""},
		{"package json that is not json", node, npm("start"), `{`},
		{"empty script", node, npm("start"), `{"scripts":{"start":""}}`},
		{"script of another directory", node, npm("--prefix", "web", "start"), `{"scripts":{"start":"node a.js"}}`},
		{"no script", node, npm("install"), `{"scripts":{}}`},
		{"npx without a script", node, []string{"node", "/usr/local/bin/npx", "serve"}, ""},
		{"pnpx without a script", node, []string{"node", "/usr/local/bin/pnpx", "serve"}, ""},
		{"npm run of a script that is not there", node, npm("run", "foo"), `{"scripts":{}}`},
		{"busybox runs npm", "/bin/busybox", []string{"busybox", "sh", "-c", "npm start"}, `{"scripts":{"start":"node a.js"}}`},
	}
	for _, sh := range []string{"sh", "bash", "dash", "ash", "zsh", "ksh", "mksh"} {
		cases = append(cases, c{sh + " runs npm", "/bin/" + sh, []string{sh, "-c", "npm run dev"}, ""})
	}
	for i, tt := range cases {
		in, _ := launcherInput(t, tt.program, tt.argv, tt.pkg)
		snapGen(t, fmt.Sprintf("launcher-branch-%02d-%s", i, slug(tt.name)), in)
	}
}

func TestSnapshotLauncherIgnoreScripts(t *testing.T) {
	for i, c := range []struct {
		name           string
		exit, children int
		early          bool
		npmrc          string
		argv           []string
	}{
		{"stopped with status 0", 0, 0, true, "ignore-scripts=true\n", []string{"node", "/usr/local/bin/npm", "start"}},
		{"stopped with status 1", 1, 0, true, "ignore-scripts=true\n", []string{"node", "/usr/local/bin/npm", "start"}},
		{"with a child process", 0, 1, true, "ignore-scripts=true\n", []string{"node", "/usr/local/bin/npm", "start"}},
		{"still running", 0, 0, false, "ignore-scripts=true\n", []string{"node", "/usr/local/bin/npm", "start"}},
		{"set to false", 0, 0, true, "ignore-scripts=false\n", []string{"node", "/usr/local/bin/npm", "start"}},
		{"under a section", 0, 0, true, "[x]\nignore-scripts=true\n", []string{"node", "/usr/local/bin/npm", "start"}},
		{"yarn", 0, 0, true, "ignore-scripts=true\n", []string{"node", "/usr/local/bin/yarn", "start"}},
	} {
		in, root := launcherInput(t, "/usr/local/bin/node", c.argv, `{"scripts":{"start":"node a.js"}}`)
		if err := os.WriteFile(filepath.Join(root, "usr/src/app/.npmrc"), []byte(c.npmrc), 0o644); err != nil {
			t.Fatal(err)
		}
		o := in.Services["web"].Observed
		o.StoppedEarly, o.ExitCode, o.Children = c.early, c.exit, c.children
		snapGen(t, fmt.Sprintf("launcher-npmrc-%02d-%s", i, slug(c.name)), in)
	}
}

func TestSnapshotPassedOverBranches(t *testing.T) {
	many := []string{"npm start"}
	for i := 0; i < 25; i++ {
		many = append(many, fmt.Sprintf("cmd%02d", i))
	}
	for i, c := range []struct {
		name string
		set  func(o *observe.Result)
	}{
		{"an init only", func(o *observe.Result) { o.PassedOver = []string{"tini"} }},
		{"two inits", func(o *observe.Result) { o.PassedOver = []string{"dumb-init", "tini"} }},
		{"shells only", func(o *observe.Result) { o.PassedOver = []string{"sh -c", "sh -c", "sh (script file)"} }},
		{"init and launcher", func(o *observe.Result) {
			o.PassedOver = []string{"tini", "sh -c", `npm (script "start")`, "sh -c"}
		}},
		{"each launcher", func(o *observe.Result) {
			o.PassedOver = []string{"npx", "yarn", "yarnpkg", "pnpm", "pnpx", "corepack"}
		}},
		{"more than twenty", func(o *observe.Result) { o.PassedOver = many }},
		{"a jvm that only starts the program", func(o *observe.Result) {
			o.PassedOver, o.PassedJVM = []string{"tini", "java", "jspawnhelper", "sh -c"}, true
		}},
		{"only a jvm", func(o *observe.Result) { o.PassedOver, o.PassedJVM = []string{"java"}, true }},
		{"java that is not a launcher jvm", func(o *observe.Result) { o.PassedOver = []string{"java", "jspawnhelper"} }},
		{"with what ran beside and before", func(o *observe.Result) {
			o.PassedOver = []string{"tini", "npm start"}
			o.Beside, o.BesideNear = []string{"sleep", "sleep"}, true
			o.BeforeWaiter = []string{"server", "server"}
			o.NotRun = []string{"id", "hostname"}
		}},
		{"everything at once", func(o *observe.Result) {
			o.PassedOver, o.PassedJVM = []string{"tini", "npm start", "java"}, true
			o.ChildLaunchers = []string{`npm (script "a")`, `npm (script "a")`, "yarn"}
			o.JDKLibs, o.JDKLibDir = 3, "/opt/java/lib"
			o.Children, o.TmpMade = 2, true
		}},
	} {
		in, _ := launcherInput(t, "/usr/local/bin/node", []string{"node", "server.js"}, "")
		c.set(in.Services["web"].Observed)
		snapGen(t, fmt.Sprintf("passed-over-%02d-%s", i, slug(c.name)), in)
	}
}

func TestSnapshotInitAndSupervisorBranches(t *testing.T) {
	many := []string{}
	for i := 0; i < 25; i++ {
		many = append(many, fmt.Sprintf(`npm (script "s%02d")`, i))
	}
	for i, c := range []struct {
		name     string
		program  string
		argv     []string
		children int
		child    []string
	}{
		{"tini kept", "/sbin/tini", []string{"tini", "--", "server"}, 0, nil},
		{"dumb-init with a version kept", "/usr/bin/dumb-init_1.2.5_x86_64", []string{"dumb-init"}, 0, nil},
		{"docker-init kept with children", "/sbin/docker-init", []string{"docker-init"}, 2, nil},
		{"init with a child launcher", "/sbin/catatonit", []string{"catatonit"}, 1, []string{"yarn"}},
		{"supervisor with children", "/usr/bin/supervisord", []string{"supervisord"}, 3, nil},
		{"supervisor with a child launcher", "/usr/bin/supervisord", []string{"supervisord"}, 0, []string{"npm"}},
		{"launcher with children", "/usr/local/bin/node", []string{"node", "/usr/local/bin/npm", "start"}, 2, nil},
		{"many child launchers", "/entrypoint.sh", []string{"/entrypoint.sh"}, 0, many},
		{"an ordinary program", "/usr/local/bin/node", []string{"node", "server.js"}, 0, nil},
	} {
		in, _ := launcherInput(t, c.program, c.argv, "")
		o := in.Services["web"].Observed
		o.Children, o.ChildLaunchers = c.children, c.child
		snapGen(t, fmt.Sprintf("init-supervisor-%02d-%s", i, slug(c.name)), in)
	}
}

func TestSnapshotDotnetBranches(t *testing.T) {
	for i, c := range []struct{ name, program, lib string }{
		{"usr share host", "/usr/share/dotnet/dotnet", ""},
		{"usr lib host", "/usr/lib/dotnet/dotnet", ""},
		{"library beside the program", "/app/Web", "app/libcoreclr.so"},
		{"shared framework", "/app/Web", "opt/dotnet/shared/Microsoft.NETCore.App/8.0.1/libcoreclr.so"},
		{"library elsewhere", "/app/Web", "other/libcoreclr.so"},
	} {
		in, root := launcherInput(t, c.program, []string{c.program}, "")
		if c.lib != "" {
			f := filepath.Join(root, filepath.FromSlash(c.lib))
			if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		o := in.Services["web"].Observed
		o.LocalNames, o.TmpMade = true, true
		snapGen(t, fmt.Sprintf("dotnet-%02d-%s", i, slug(c.name)), in)
	}
}
