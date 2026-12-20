package gen

import "testing"

// Snapshots of the notes that the other snapshots do not reach: the .NET note, the note about the name of the
// machine, the launcher that a program started as a child, and a supervisor that python runs with an option
// that has a value.

func TestSnapshotDotnetNote(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	in.Services["web"].Observed.Program = "/usr/bin/dotnet"
	in.Services["web"].Observed.Argv = []string{"/usr/bin/dotnet", "App.dll"}
	snapGen(t, "notes-dotnet", in)
}

func TestSnapshotHostnameNote(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	in.Services["web"].Observed.HostnameMade = "web-host"
	snapGen(t, "notes-hostname-service-name", in)
	in = newInput(&fake{}, svc("web_app"))
	in.Services["web_app"].Observed.HostnameMade = "web-app-host"
	snapGen(t, "notes-hostname-package-name", in)
}

func TestSnapshotChildLauncherNote(t *testing.T) {
	labels := []string{`npm (script "start")`}
	in, _ := launcherInput(t, "/entrypoint.sh", []string{"/entrypoint.sh"}, "")
	in.Services["web"].Observed.ChildLaunchers = labels
	snapGen(t, "notes-child-launcher-script", in)
	in, _ = launcherInput(t, "/sbin/tini", []string{"tini", "--", "npm", "start"}, "")
	in.Services["web"].Observed.ChildLaunchers = labels
	snapGen(t, "notes-child-launcher-init", in)
}

func TestSnapshotSupervisorRunByPythonWithAnOption(t *testing.T) {
	in, _ := launcherInput(t, "/usr/bin/python3", []string{"python3", "-W", "ignore", "/usr/bin/supervisord"}, "")
	snapGen(t, "supervisor-python-option-with-a-value", in)
}
