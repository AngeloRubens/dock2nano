// Package diagnose reads the console of an instance, as "ops instance logs" prints it, and
// recognises the failures that are known: it says what each one means and what to do, and for
// some of them it can copy the missing file from the image into the package (see Repair).
//
// It never runs ops. It reads text and, for a repair, asks docker for files of an image.
package diagnose

import (
	"regexp"
	"sort"
	"strings"
)

// The kinds of a Finding.
const (
	KindSharedLib   = "sharedlib"
	KindMissingFile = "missingfile"
	KindJDKLib      = "jdklib"
	KindNoProcess   = "noprocess"
	KindKernelCrash = "kernelcrash"
	KindSignal11    = "signal11"
	KindDotnetMem   = "dotnetmemory"
	KindHostname    = "hostname"
	KindNoBoot      = "noboot"

	KindGoFork        = "gofork"
	KindConfigMissing = "configmissing"
	KindEnvInvalid    = "envinvalid"

	KindPageFill     = "pagefill"
	KindCoreCLR      = "coreclr"
	KindJVMError     = "jvmerror"
	KindErlChild     = "erlchild"
	KindUserMissing  = "usermissing"
	KindOpenFailed   = "openfailed"
	KindNoFeatures   = "nofeatures"
	KindKernelAssert = "kernelassert"
)

// Finding is one known failure found in a console.
type Finding struct {
	// Kind is one of the Kind constants.
	Kind string
	// Line is the number of the line of Evidence, from 1.
	Line int
	// Evidence is the line of the console that shows the failure, as it is (without its line end).
	Evidence string
	// Path is what the failure names: a library name (sharedlib), a path of the image
	// (missingfile, jdklib, configmissing), a host name (hostname), the program that could not
	// be started (gofork) or the names of the variables (envinvalid). It is empty for the other
	// kinds.
	Path string
	// Meaning says what the failure is.
	Meaning string
	// Advice says what to do.
	Advice string
	// Repairable is true for a kind that Repair can try: the file is copied from the image when
	// the image is given and has it. It does not say that the repair will work.
	Repairable bool
}

// rule is one signature. find returns the findings of the console, in any order.
type rule struct {
	name string
	find func(lines []string) []Finding
}

// rules is the catalog, in the order of the findings of the same line.
var rules = []rule{
	{"sharedlib", findSharedLib},
	{"missingfile", findMissingFile},
	{"jdklib", findJDKLib},
	{"noprocess", findNoProcess},
	{"kernelcrash", findKernelCrash},
	{"signal11", findSignal11},
	{"dotnetmemory", findDotnetMemory},
	{"hostname", findHostname},
	{"noboot", findNoBoot},
	{"gofork", findGoFork},
	{"configmissing", findConfigMissing},
	{"envinvalid", findEnvInvalid},
	{"pagefill", findPageFill},
	{"coreclr", findCoreCLR},
	{"jvmerror", findJVMError},
	{"erlchild", findErlChild},
	{"usermissing", findUserMissing},
	{"openfailed", findOpenFailed},
	{"nofeatures", findNoFeatures},
	{"kernelassert", findKernelAssert},
}

// Analyze returns the known failures in the text of a console, in the order of their lines. A
// failure that the console shows more than once is one finding, at its first line.
func Analyze(console string) []Finding {
	console = strings.ReplaceAll(console, "\r\n", "\n")
	lines := strings.Split(console, "\n")
	var out []Finding
	for _, r := range rules {
		out = append(out, r.find(lines)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	return out
}

// firstPerKey keeps the first finding of each key; the findings are in line order.
func firstPerKey(in []Finding) []Finding {
	seen := map[string]bool{}
	var out []Finding
	for _, f := range in {
		k := f.Kind + "\x00" + f.Path
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, f)
	}
	return out
}

var sharedLibRe = regexp.MustCompile(`error while loading shared libraries: ([^:\s]+): cannot open shared object file: No such file or directory`)

func findSharedLib(lines []string) []Finding {
	var out []Finding
	for i, l := range lines {
		m := sharedLibRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		f := Finding{Kind: KindSharedLib, Line: i + 1, Evidence: l, Path: m[1], Repairable: true}
		f.Meaning = "the program started and the dynamic loader of the guest did not find the shared library " + m[1] + " in the package."
		f.Advice = "Give --package and --image with --repair to copy the library from the image to the same path in the package, then run ops again. " +
			"The directory of the library may be a link (JAVA_HOME as /usr/lib/jvm/zulu21 -> zulu21-ca-amd64): the program then reads its libraries beside the real directory, " +
			"and a copy under the name of the link is not found. See docs/limits.md, section \"A directory that is a link\"; a package made by a tool that carries the link is the real fix."
		out = append(out, f)
	}
	return firstPerKey(out)
}

var noSuchFileRe = regexp.MustCompile(`java\.nio\.file\.NoSuchFileException: (/\S+)`)

var fileNotFoundRe = regexp.MustCompile(`java\.io\.FileNotFoundException: (/.*?) \(No such file or directory\)`)

const missingFileAdvice = "Give --package and --image with --repair to copy the file from the image to the same path in the package, then run ops again. " +
	"A file that the observation only looked at (a stat) and never opened is not carried; run the conversion again with --exercise so that the program opens it. " +
	"See docs/limits.md, section \"Code never run during the observation\"."

func findMissingFile(lines []string) []Finding {
	var out []Finding
	for i, l := range lines {
		m := noSuchFileRe.FindStringSubmatch(l)
		if m == nil {
			m = fileNotFoundRe.FindStringSubmatch(l)
		}
		if m == nil {
			continue
		}
		f := Finding{Kind: KindMissingFile, Line: i + 1, Evidence: l, Path: m[1], Repairable: true}
		f.Meaning = "the program opened " + m[1] + " and the package does not have it."
		f.Advice = missingFileAdvice
		out = append(out, f)
	}
	return firstPerKey(out)
}

var jdkLibRe = regexp.MustCompile(`java\.lang\.UnsatisfiedLinkError: no (\S+) in system library path: (/\S+)`)

func findJDKLib(lines []string) []Finding {
	var out []Finding
	for i, l := range lines {
		m := jdkLibRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		p := strings.TrimRight(m[2], "/") + "/lib" + m[1] + ".so"
		f := Finding{Kind: KindJDKLib, Line: i + 1, Evidence: l, Path: p, Repairable: true}
		f.Meaning = "the JVM loads the library " + p + " by its name and the package does not have it."
		f.Advice = "The library is loaded only by a code path that the observation did not run (docs/limits.md, section \"A page of the JDK library that is loaded late (halo)\": libextnet.so is not in the trace of the observation). " +
			"Give --package and --image with --repair to copy it from the image, then run ops again; or make the observation reach that code path."
		out = append(out, f)
	}
	return firstPerKey(out)
}

var noProcessRe = regexp.MustCompile(`posix_spawn failed, error: 38 \(Function not implemented\)|OSError: \[Errno 38\] Function not implemented|Cannot run program "`)

func findNoProcess(lines []string) []Finding {
	for i, l := range lines {
		if !noProcessRe.MatchString(l) {
			continue
		}
		f := Finding{Kind: KindNoProcess, Line: i + 1, Evidence: l}
		f.Meaning = "the program starts a child process (fork, or posix_spawn of the JVM) and nanos runs one process with no fork: the call returns error 38, function not implemented (docs/limits.md, section \"No fork\"). " +
			"SonarQube (Elasticsearch as a child), GlassFish (asadmin start-domain starts a second JVM) and gunicorn (workers) are known cases."
		f.Advice = "Not repairable by copying a file. Run the program as one process. What the tool knows: --command SERVICE=COMMAND with the single-process command that the report prints for the development server of django, uvicorn with workers, gunicorn and apache2 (-DONE_PROCESS); " +
			"the table of the JVM launchers (the report note \"jvm passed over\", GlassFish asadmin); the single_process table for nginx. " +
			"SonarQube has no known single-process setting (docs/limits.md, section \"SonarQube starts a child process\", open)."
		f.Advice += gunicornNote(lines)
		return []Finding{f}
	}
	return nil
}

var gunicornWorkerRe = regexp.MustCompile(`Using worker: (\S+)`)

// gunicornNote adds to the advice of noprocess what the console shows of gunicorn, when it shows
// the banner of gunicorn; it is empty for any other console.
func gunicornNote(lines []string) string {
	seen := false
	worker := ""
	for _, l := range lines {
		if strings.Contains(l, "Starting gunicorn") {
			seen = true
		}
		if m := gunicornWorkerRe.FindStringSubmatch(l); m != nil && worker == "" {
			worker = m[1]
		}
	}
	if !seen {
		return ""
	}
	n := " Observed in this console: gunicorn started"
	if worker != "" {
		n += " with the worker class " + worker
	}
	n += ", and it forks its workers. The report of convert prints a --command only for the worker classes of uvicorn; for another worker class it says only that a single-process server has to be chosen " +
		"(docs/limits.md, section \"gunicorn, npm, nodemon\"). Which single-process server fits this application was not tried."
	return n
}

func findKernelCrash(lines []string) []Finding {
	for i, l := range lines {
		if !strings.Contains(l, "lastvector: 000000000000000d (General protection fault)") {
			continue
		}
		if !near(lines, i-10, i, "no fault handler") || !near(lines, i, i+10, "type: kernel") {
			continue
		}
		f := Finding{Kind: KindKernelCrash, Line: i + 1, Evidence: l}
		f.Meaning = "the kernel of the guest stopped with a general protection fault (no fault handler, type kernel). It is a crash of the kernel, not of the program; its cause is not known."
		f.Advice = "Not repairable. The program chosen may be a shell script (docs/limits.md, section \"A program that is a shell script\"): on wildfly the script as the program ended in this fault in 3 of 3 tries, and the process it ran (java) did not. " +
			"Read the report of the conversion: the item \"launcher passed over\" or the line \"the program started was the shell script\" says whether the script was replaced; if it was kept, run the real program with --command."
		return []Finding{f}
	}
	return nil
}

// near says whether a line from lines[from] to lines[to] (inside the slice) has sub.
func near(lines []string, from, to int, sub string) bool {
	if from < 0 {
		from = 0
	}
	for j := from; j <= to && j < len(lines); j++ {
		if strings.Contains(lines[j], sub) {
			return true
		}
	}
	return false
}

func findSignal11(lines []string) []Finding {
	for _, l := range lines {
		if strings.Contains(l, "Now listening") {
			return nil
		}
	}
	for i, l := range lines {
		if !strings.Contains(l, "*** signal 11 received") || !near(lines, i, i+20, "(Page fault)") {
			continue
		}
		f := Finding{Kind: KindSignal11, Line: i + 1, Evidence: l}
		f.Meaning = "the program was stopped by signal 11 (a page fault) and had not printed \"Now listening\". The cause is not understood."
		f.Advice = "Not repairable. See docs/limits.md, section \".NET program stops with signal 11\": seen in the .NET 11 rows with KVM, with and without the settings listed there; some rows answered 200 and others stopped, so running ops again may help but is not a fix."
		return []Finding{f}
	}
	return nil
}

func findDotnetMemory(lines []string) []Finding {
	for i, l := range lines {
		if !strings.Contains(l, "Failed to load System.Private.CoreLib.dll") || !near(lines, i, i+4, "Out Of Memory") {
			continue
		}
		f := Finding{Kind: KindDotnetMem, Line: i + 1, Evidence: l}
		f.Meaning = "the .NET runtime could not load System.Private.CoreLib.dll for lack of memory (the console says Out Of Memory)."
		f.Advice = "Not repairable by copying a file. Raise the memory of the machine in the ops configuration of the package and run ops again. " +
			"docs/limits.md, section \".NET program stops with signal 11\", records this \"Out Of Memory\" of the .NET 9 sample; its cause was not measured, so more memory is a try, not a measured fix."
		return []Finding{f}
	}
	return nil
}

var (
	unknownHostRe = regexp.MustCompile(`UnknownHostException: ([^\s:]+)`)
	resolveRe     = regexp.MustCompile(`([A-Za-z0-9][A-Za-z0-9._-]*): Temporary failure in name resolution`)
	// the forms that name the host in another place than the two above, tried first: Netty
	// ("Failed to resolve 'host' and search domain query ..."), libpq ("could not translate host
	// name "host" to address") and .NET ("... name resolution (host:5432)"). None of the three is from a
	// CI console (the jenkins console on disk has only the UnknownHostException line): the wording is
	// from the source and the documentation of the libraries.
	quotedHostRes = []*regexp.Regexp{
		regexp.MustCompile(`Failed to resolve '([^']+)'`),
		regexp.MustCompile(`host name "([^"]+)"`),
		regexp.MustCompile(`name resolution \(([^():\s]+):\d+\)`),
	}
	addressNameRe = regexp.MustCompile(`^\d+-\d+-\d+-\d+$`)
)

// upMarkers are lines that a console shows when the program is up. They are a list of markers
// that were observed in real consoles (jenkins, Open Liberty, ASP.NET), not a general rule for
// "the program works": a program can print one and fail later. It is used only by the hostname
// rule, whose lookups of the outside (the update center of jenkins) and of the machine's own
// name (Open Liberty) fail in programs that go on and answer; the lookup of a peer is still
// reported when the console is up (see isPeerName). The other rules are not silenced by it.
var upMarkers = []string{
	"Jenkins is fully up and running",
	"CWWKF0011I",
	"is ready to run a smarter planet",
	"Now listening on",
}

// consoleIsUp says whether a line of the console is one of upMarkers.
func consoleIsUp(lines []string) bool {
	for _, l := range lines {
		for _, m := range upMarkers {
			if strings.Contains(l, m) {
				return true
			}
		}
	}
	return false
}

// isPeerName says whether a looked up name can be a peer service of the compose file: a name of
// one label (postgres, db) or a name ending in .service. The name of the machine itself (the
// address with dashes) and a dotted name of the outside world (updates.jenkins.io) are not peers.
// The suffix is compared without regard to case (DNS names are not case sensitive). A peer reached
// by a dotted name that does not end in .service (a network alias such as db.internal, or a compose
// service whose name has a dot) is taken for a name of the outside: its failed lookup is dropped
// when the console is up, and reported when it is not.
func isPeerName(name string) bool {
	if addressNameRe.MatchString(name) {
		return false
	}
	return !strings.Contains(name, ".") || strings.HasSuffix(strings.ToLower(name), ".service")
}

func findHostname(lines []string) []Finding {
	up := consoleIsUp(lines)
	var out []Finding
	for i, l := range lines {
		var m []string
		for _, re := range quotedHostRes {
			if m = re.FindStringSubmatch(l); m != nil {
				break
			}
		}
		if m == nil {
			m = unknownHostRe.FindStringSubmatch(l)
		}
		if m == nil {
			m = resolveRe.FindStringSubmatch(l)
		}
		if m == nil {
			continue
		}
		if up && !isPeerName(m[1]) {
			// the program is up: the lookup of its own name or of a host outside does not stop it,
			// but the lookup of a peer that failed is the failure this rule exists for
			continue
		}
		f := Finding{Kind: KindHostname, Line: i + 1, Evidence: l, Path: m[1]}
		if addressNameRe.MatchString(m[1]) {
			f.Meaning = "the program looked up the name of its own machine, " + m[1] + ", which is the address of the guest: without /etc/hostname the guest is named after its address and nothing resolves that name."
			f.Advice = "The package needs /etc/hostname and /etc/hosts. The conversion writes them: the report has the item \"hostname\" with the name of the machine (the package name with -host added) and says when it could not write them. " +
				"Check that the package has etc/hostname, and etc/hosts with a line naming that name on 127.0.0.1, and convert again if not (docs/limits.md, section \"The name of the machine\"). A package taken whole from the hub has neither."
		} else {
			f.Meaning = "the program could not resolve the name " + m[1] + "."
			f.Advice = "If it is the name of another service, peers are reached as <package>.service (and <package> alone with an ops that includes nanovms/ops#1815): see docs/limits.md, section \"ops-dns answers only .service names\". " +
				"If it is the name of the machine itself, the package needs /etc/hostname and /etc/hosts: the conversion writes them (report item \"hostname\", docs/limits.md, section \"The name of the machine\")."
		}
		out = append(out, f)
	}
	return firstPerKey(out)
}

// opsNoiseRe matches the lines that ops itself prints around an instance that never answered.
var opsNoiseRe = regexp.MustCompile(`^(ip timeout|spawning instance\.*|ip link show .*|no sysroot in package|running local instance.*|booting .*|couldn't find mac|mac is an empty string)$`)

func findNoBoot(lines []string) []Finding {
	at := -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		if !opsNoiseRe.MatchString(t) {
			// the guest printed something: the other rules read it
			return nil
		}
		if t == "ip timeout" && at < 0 {
			at = i
		}
	}
	if at < 0 {
		return nil
	}
	f := Finding{Kind: KindNoBoot, Line: at + 1, Evidence: lines[at]}
	f.Meaning = "ops waited for the address of the instance and none came, and the file holds only lines of ops. " +
		"The rule cannot know what the guest printed: the console of the instance is not in this file."
	f.Advice = "If this file is the output of ops compose up, give diagnose the console of the instance instead (ops instance logs NAME > console.txt, saved after the ip timeout): it is often not empty after an ip timeout, and the other rules read it. " +
		"Only when that console is empty too: the guest may not have booted. Check ops (its version and that it ran with the rights it needs), the version of nanos in use, and kvm (/dev/kvm present and usable; without it qemu is slow). " +
		"See docs/limits.md, section \"ip timeout from ops\": an instance that has an address can still end in ip timeout. ops release 0.1.47 and earlier does not find a guest whose MAC address has an octet after the first with a leading zero: with such a release use an ops with the fix, or the arp wrapper of that section; with another, run ops again before looking further."
	return []Finding{f}
}

var goForkRe = regexp.MustCompile(`fork/exec (\S+): function not implemented`)

func findGoFork(lines []string) []Finding {
	var out []Finding
	for i, l := range lines {
		m := goForkRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		f := Finding{Kind: KindGoFork, Line: i + 1, Evidence: l, Path: m[1]}
		f.Meaning = "a Go program tried to start " + m[1] + " as a child process (os/exec: fork and exec) and the guest answered function not implemented: nanos runs one process and has no fork (docs/limits.md, section \"No fork\"). " +
			"Observed in the consoles of syncthing (the program started /bin/syncthing, a copy of itself, and then panicked) and of shlink (a RoadRunner plugin started /usr/local/bin/php as a worker); in both the program stopped."
		f.Advice = "Not repairable by copying a file. The program has to run as one process, and only the program knows how: " +
			"look in its documentation for a setting that keeps it from starting itself or a helper (a flag or variable that turns off its supervisor, or a worker count of zero or one that runs the work inside the main process). " +
			"What this tool knows is the --command of convert for django, uvicorn, gunicorn and apache2, the table of the JVM launchers and the single_process table for nginx (see the advice of noprocess); none of them covers a Go program. For syncthing the settings STNORESTART=1 and --no-restart were tried and did not work (0 of 3 each, docs/limits.md); no single-process setting of the RoadRunner pool of shlink was tried here."
		out = append(out, f)
	}
	return firstPerKey(out)
}

// configMissingRe is the wording of a Go error chain: the open of a path of the image that is
// wrapped by the caller ("reading P: open P: ..."). A line that is only "open P: no such file or
// directory" is not read: the guest itself prints such lines for its own log file.
// The wording of logrus (msg="open P: no such file or directory", quay-web) is read too.
var configMissingRe = regexp.MustCompile(`(?:: |msg=")open (/\S+): no such file or directory`)

func findConfigMissing(lines []string) []Finding {
	var out []Finding
	for i, l := range lines {
		m := configMissingRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		f := Finding{Kind: KindConfigMissing, Line: i + 1, Evidence: l, Path: m[1], Repairable: true}
		f.Meaning = "the program opened " + m[1] + " while it started and the package does not have it."
		f.Advice = "Give --package and --image with --repair to copy the file from the image to the same path in the package, then run ops again. " +
			"If the repair says that the image does not have the path, the file is probably not part of the image: it is a bind mount or a volume of the compose file of the project (observed with glance, whose /app/config/glance.yml is bound from the project). " +
			"Convert with the compose file (-f docker-compose.yml): a bind mount is converted by copying its files, and the report lists every volume of the service under volumes[N]; a named or anonymous volume is not kept (docs/limits.md, sections \"Volumes\" and \"Programs that need a config file, variables or another service\"). " +
			"That the file is a mount is a likely cause, not something the console shows."
		out = append(out, f)
	}
	return firstPerKey(out)
}

var (
	envInvalidRe = regexp.MustCompile(`Invalid environment variables: \[`)
	envNameRe    = regexp.MustCompile(`path: \[ '([^']+)' \]`)
)

func findEnvInvalid(lines []string) []Finding {
	for i, l := range lines {
		if !envInvalidRe.MatchString(l) {
			continue
		}
		var names []string
		for j := i + 1; j < len(lines) && j <= i+60; j++ {
			if strings.TrimSpace(lines[j]) == "]" {
				break
			}
			if m := envNameRe.FindStringSubmatch(lines[j]); m != nil {
				names = append(names, m[1])
			}
		}
		f := Finding{Kind: KindEnvInvalid, Line: i + 1, Evidence: l, Path: strings.Join(names, ",")}
		f.Meaning = "the program checked its environment at the start and stopped: the variables it lists are missing or not valid"
		if len(names) > 0 {
			f.Meaning += " (" + strings.Join(names, ", ") + ")"
		}
		f.Meaning += ". It is the program that stopped, not nanos (docs/limits.md, section \"Programs that need a config file, variables or another service\")."
		f.Advice = "Not repairable by copying a file. Give the variables in the environment of the service in the compose file of the project and convert with it (-f); the values are the user's, the tool does not make them up. " +
			"A variable that names another service (a database address) needs that service next to it; whether the program then starts was not measured here."
		return []Finding{f}
	}
	return nil
}

// The rules below were added from consoles of the corpus run v3 (docs/corpus-results-v3.md); each
// fixture in testdata names its row and run.

var pageFillRe = regexp.MustCompile(`page fill failed with \(result:out of memory\)`)

func findPageFill(lines []string) []Finding {
	for i, l := range lines {
		if !pageFillRe.MatchString(l) {
			continue
		}
		f := Finding{Kind: KindPageFill, Line: i + 1, Evidence: l}
		f.Meaning = "the kernel of the guest could not get memory pages for the program: \"page fill failed with (result:out of memory)\". The guest has less memory than the program asks for."
		f.Advice = "Not repairable by copying a file. Raise the memory of the machine in the ops configuration of the package and run ops again. " +
			"Whether more memory is enough was not measured: it is a try, not a measured fix (observed in the cassandra-5 row of the corpus, where the line repeats and port 9042 stays closed)."
		return []Finding{f}
	}
	return nil
}

var coreCLRRe = regexp.MustCompile(`Failed to create CoreCLR, HRESULT: (0x[0-9A-Fa-f]+)`)

// findCoreCLR reads the failure of the .NET runtime to start, except when dotnetmemory fired for
// the same console (two meanings of one failure would contradict each other).
func findCoreCLR(lines []string) []Finding {
	if len(findDotnetMemory(lines)) > 0 {
		return nil
	}
	for i, l := range lines {
		m := coreCLRRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		f := Finding{Kind: KindCoreCLR, Line: i + 1, Evidence: l, Path: m[1]}
		switch {
		case strings.EqualFold(m[1], "0x8007000E"):
			f.Meaning = "the .NET runtime could not start (Failed to create CoreCLR, HRESULT " + m[1] + "): the HRESULT 0x8007000E is E_OUTOFMEMORY: an allocation or reservation failed; the cause was not measured."
		case near(lines, i-4, i+4, "Out Of Memory"):
			f.Meaning = "the .NET runtime could not start (Failed to create CoreCLR, HRESULT " + m[1] + "); the console says Out Of Memory near this line."
		default:
			f.Meaning = "the .NET runtime could not start (Failed to create CoreCLR, HRESULT " + m[1] + "); the console does not say why. The cause is not known."
		}
		if strings.EqualFold(m[1], "0x8007000E") || near(lines, i-4, i+4, "Out Of Memory") {
			f.Advice = "Not repairable by copying a file. Raise the memory of the machine in the ops configuration of the package and run ops again; it is a try, not a measured fix: whether more memory is enough was not measured."
			return []Finding{f}
		}
		f.Advice = "Not repairable by copying a file. HRESULT 0x80004005 is the generic failure code. Seen in the devfile-dotnet60 row of the corpus (no cause found there). " +
			"See docs/limits.md, sections on .NET; the differences between the .NET rows that start and those that do not were not isolated."
		return []Finding{f}
	}
	return nil
}

var jvmExceptionRe = regexp.MustCompile(`^Exception in thread "([^"]*)" (\S+?)(?:: (.*))?$`)

var guestIPv4Re = regexp.MustCompile(`\bassigned (\d{1,3}\.){3}\d{1,3}\s*$`)

// guestAddressBefore tells whether one of the lines is the "assigned" line of the guest with an IPv4
// address (the address of the guest on its network, not the IPv6 one of the link).
func guestAddressBefore(lines []string) bool {
	for _, l := range lines {
		if guestIPv4Re.MatchString(l) {
			return true
		}
	}
	return false
}

// causedByPlatform tells whether the exception whose trace starts at lines was caused by the
// "Platform not recognized" of a JDK 8 or older, before another thread's exception begins.
func causedByPlatform(lines []string) bool {
	for _, l := range lines {
		if jvmExceptionRe.MatchString(strings.TrimRight(l, " \t")) {
			return false
		}
		if strings.HasPrefix(l, "Caused by: java.lang.AssertionError:") && strings.Contains(l, "Platform not recognized") {
			return true
		}
	}
	return false
}

// findJVMError reads the first exception that stopped a thread of the JVM, with the class and the message.
func findJVMError(lines []string) []Finding {
	for i, l := range lines {
		m := jvmExceptionRe.FindStringSubmatch(strings.TrimRight(l, " \t"))
		if m == nil {
			continue
		}
		what := m[2]
		if m[3] != "" {
			what += ": " + m[3]
		}
		f := Finding{Kind: KindJVMError, Line: i + 1, Evidence: l, Path: what}
		f.Meaning = "the JVM stopped the thread " + m[1] + " with " + what + ". It is not a message of nanos; the cause is in the lines that follow."
		switch {
		case strings.HasPrefix(m[2], "java.lang.NoClassDefFoundError"), strings.HasPrefix(m[2], "java.lang.ClassNotFoundException"):
			f.Advice = "A class is not in the package: a jar that the observation did not load (docs/limits.md, section \"Code never run during the observation\"). Run the conversion again with --exercise, or copy the jar that has the class from the image. " +
				"The ofbiz row of the corpus (org.apache.xerces.parsers.DOMParser) was not a jar left unloaded: the class path was cut at 4096 bytes when the command line was read. Converting again with this version, which reads it in full, is the fix for that cut."
		case m[2] == "java.lang.AssertionError" && strings.Contains(m[3], "Platform not recognized"),
			m[2] == "java.lang.ExceptionInInitializerError" && causedByPlatform(lines[i+1:]):
			f.Advice = "Not repairable by copying a file. A JDK 8 or older chooses its file system provider from os.name and stops with \"Platform not recognized\" on \"Nanos\", which nanos answers to uname. " +
				"Set \"ManifestPassthrough\": {\"uname\": {\"sysname\": \"Linux\"}} in the package manifest; convert sets it for a package that has the lib/rt.jar of a JDK 8 with its native libraries beside it. " +
				"Seen in the tomcat-9-jre8 row of the corpus (sun.nio.fs.DefaultFileSystemProvider)."
		case m[2] == "java.lang.IllegalStateException" && strings.Contains(m[3], "startup timeout"):
			f.Advice = "Not repairable by copying a file. The program gave up waiting for one of its servers to start, and its message names the setting for the wait (a startup timeout). "
			if guestAddressBefore(lines[:i]) {
				f.Advice += "The console shows the address of the guest before the exception, so the program stopped after the network was up. "
			}
			f.Advice += "Whether a longer wait makes the server start was not tried here. " +
				"Seen in the wildfly-quickstart-mail row of the corpus (GreenMail 2.0.1, smtps on port 3465, run 48895760806)."
		default:
			f.Advice = "Not repairable by copying a file. Read the lines that follow the exception: the cause is in them."
		}
		return []Finding{f}
	}
	return nil
}

var erlChildRe = regexp.MustCompile(`Failed to write to erl_child_setup: (\d+)`)

func findErlChild(lines []string) []Finding {
	for i, l := range lines {
		m := erlChildRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		f := Finding{Kind: KindErlChild, Line: i + 1, Evidence: l, Path: m[1]}
		f.Meaning = "the Erlang runtime could not talk to its helper erl_child_setup (error " + m[1] + "); the runtime starts that helper as a child process and nanos runs one process with no fork (docs/limits.md, section \"No fork\"). " +
			"That the missing fork is the cause is a reading of the message, not something the console says."
		f.Advice = "Not repairable by copying a file. Erlang programs (RabbitMQ, CouchDB) need the runtime to run without the helper process; no such setting was tried here. Seen in the rabbitmq-management row of the corpus, which ends with a crash dump."
		return []Finding{f}
	}
	return nil
}

var (
	badUserRe  = regexp.MustCompile(`AH00543: httpd: bad user name (\S+)`)
	getpwnamRe = regexp.MustCompile(`getpwnam\("([^"]+)"\) failed`)
)

func findUserMissing(lines []string) []Finding {
	var out []Finding
	for i, l := range lines {
		m := badUserRe.FindStringSubmatch(l)
		if m == nil {
			m = getpwnamRe.FindStringSubmatch(l)
		}
		if m == nil {
			continue
		}
		f := Finding{Kind: KindUserMissing, Line: i + 1, Evidence: l, Path: m[1]}
		f.Meaning = "the program looked up the user " + m[1] + " and failed. That the package has no /etc/passwd entry for it is a reading of the message, not something the line shows."
		f.Advice = "Not repaired by this tool. The configuration of the program names the user (User of httpd, user of nginx.conf); the package needs an /etc/passwd with that entry, or the configuration has to name a user that exists. " +
			"Seen in the sclorg-httpd-c9s row (bad user name default) and in spring-petclinic-angular (getpwnam(\"nginx\")) of the corpus; whether a passwd entry is enough was not tried."
		out = append(out, f)
	}
	return firstPerKey(out)
}

var openFailedRe = regexp.MustCompile(`open\(\) "(/[^"]+)" failed \(2: No such file or directory\)`)

// openFailedAtStart says that the line is a failure of the start of nginx: level [emerg] or the
// alert about the error log. A running nginx logs a request for a missing file with the same
// open() wording at level [error], with the client and the request: that is not a failure of the start.
func openFailedAtStart(l string) bool {
	if strings.Contains(l, "client:") || strings.Contains(l, "request:") {
		return false
	}
	return strings.Contains(l, "[emerg]") || strings.Contains(l, "nginx: [alert] could not open error log file")
}

func findOpenFailed(lines []string) []Finding {
	var out []Finding
	for i, l := range lines {
		m := openFailedRe.FindStringSubmatch(l)
		if m == nil || !openFailedAtStart(l) {
			continue
		}
		f := Finding{Kind: KindOpenFailed, Line: i + 1, Evidence: l, Path: m[1]}
		f.Meaning = "the program (nginx) could not open " + m[1] + ": the path does not exist in the guest."
		f.Advice = "Not repaired by copying a file: a log path of the official images is a link to the console stream (/dev/stderr) or its directory is made at the start of the container, and the guest has neither. " +
			"Seen in the nginx-unprivileged and nginx-hello-nonroot rows of the corpus (/var/log/nginx/error.log). Point the log at a path that exists in the package (error_log in nginx.conf), or make the directory; whether the program then starts was not tried here."
		out = append(out, f)
	}
	return firstPerKey(out)
}

var noFeaturesRe = regexp.MustCompile(`installed the following features: \[\]`)

func findNoFeatures(lines []string) []Finding {
	for i, l := range lines {
		if !noFeaturesRe.MatchString(l) {
			continue
		}
		f := Finding{Kind: KindNoFeatures, Line: i + 1, Evidence: l}
		f.Meaning = "the Liberty server started and installed no features (the list is empty): it opens no port, because the endpoints it would serve are features."
		f.Advice = "Not repairable by copying a file. The kernel images of Liberty (kernel in the tag) contain no features; the Dockerfile that builds on them installs them (installUtility or featureUtility) or the server.xml lists features the image does not have (the console may show CWWKF0001E for one). " +
			"Use a Liberty image with the features, or an image whose Dockerfile installs them. Seen in the openliberty-kernel-ubi17 and wlp-ga-kernel-ubi21 rows of the corpus."
		return []Finding{f}
	}
	return nil
}

var kernelAssertRe = regexp.MustCompile(`^assertion (.+) failed at (\S+:\d+)`)

func findKernelAssert(lines []string) []Finding {
	for i, l := range lines {
		m := kernelAssertRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		f := Finding{Kind: KindKernelAssert, Line: i + 1, Evidence: l, Path: m[2]}
		f.Meaning = "the kernel of the guest stopped on a failed assertion (" + m[1] + ") at " + m[2] + ". It is a crash of the kernel, not of the program; its cause is not known."
		f.Advice = "Not repairable. Run ops again, with the newer nanos kernel if there is one, and report the line to nanos with the package. " +
			"Seen in the influxdb3-core row of the corpus (exec.c, elf_check_extend, while the kernel read the ELF of the program)."
		return []Finding{f}
	}
	return nil
}

// Kinds of console that Classify tells apart.
const (
	ConsoleEmpty   = "empty"
	ConsoleNetwork = "network"
	ConsoleOutput  = "output"
)

var networkLineRe = regexp.MustCompile(`^\[\s*\d+\.\d+\]\s+\S+: assigned \S+$`)

// Classify says what the console holds, for the message when no failure is known: ConsoleEmpty
// (only white space), ConsoleNetwork (only the "assigned" lines of the guest network, so the
// program printed nothing) or ConsoleOutput (anything else).
func Classify(console string) string {
	seen := false
	for _, l := range strings.Split(strings.ReplaceAll(console, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		seen = true
		if !networkLineRe.MatchString(t) {
			return ConsoleOutput
		}
	}
	if !seen {
		return ConsoleEmpty
	}
	return ConsoleNetwork
}
