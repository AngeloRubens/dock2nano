# Golden files

Some tests compare what the tool prints and writes with files kept in the repository. They fix the
behaviour that exists, so that a change that is meant to move code and not to change behaviour
can be shown not to change it.

## What is compared

Six packages have golden files, each in testdata/golden of its directory, with the list of their names
in testdata/golden.names:

- cmd: for each scenario of the tests named TestSnapshot*, the exit status, stdout, stderr, each plan
  given to the writer (JSON, keys of maps sorted), the files of the sysroot of each service at the moment
  of the write, the options given to the writer, the options of each observation (the fields of
  observe.Options, and for a function or an interface only whether it is set), the calls to docker, the
  paths that were removed, the Dockerfile of each build and, for the hub scenarios, what the hub was asked.
  The scenarios are those of the start mode (among them the policy of the entrypoint and of the command: a
  command or an entrypoint of the file, the words of the entrypoint, the PATH and working_dir of the service, quoting,
  a program with no child process), the glibc twin, the JVM swap, the hub and postgres, the case
  of a start mode that is not applied followed by the hub, the flags of the observation, two services with
  their own sysroots, two services with environment, and the project of three services.
- internal/gen: the plan of gen.Generate for fixed inputs (the item processes, apache, launchers,
  supervisors, the notes of the observation, among them the .NET note, the note about the name of the
  machine and the launcher that was started as a child, a supervisor that python runs with an option that
  has a value, the project of three services, two services with environment), the branches of the notes
  of the report-only cards (the launcher and the script it was asked to run, ignore-scripts in .npmrc,
  what the observation passed over, the init that was kept, the supervisors, the launchers started as
  children, the .NET host and runtime library), which programs have directives for the configuration
  of the user (the items of hubConfig by program name) and the items about the credentials of the
  packages of the hub.
- internal/output: every file that the writer makes for fixed plans (two services and a post-up script,
  three services, a package of the hub that is not local).
- internal/trace: what FinalExec picks as the program for each name of the lists of commands that are never
  the program, after a pipe and before the server, and the lines "superseded by execve" in the choice of
  the program, the paths and the directory at the exec (among them a leader that runs another program before
  the line that says it was superseded).
- internal/diagnose: the findings of Analyze (with their meaning and advice) and the class of Classify for
  each console file of testdata, and the class of four short consoles.
- internal/twin: the decisions of Plan, what the file parser did not model, and the Dockerfile that Rewrite
  writes, for a builder that feeds a final stage FROM scratch, FROM gcr.io/distroless/static or FROM
  debian, for a Dockerfile with comment lines (also inside a continued instruction), and for a FROM that continues on
  the next line with a comment line between (the handling of that comment in Rewrite).

The observation options that are not kept are the functions and interfaces themselves (Log, Probe,
RunCommand); a change of what they do is not seen.

Values that change at each run are replaced by a fixed placeholder before the comparison, and only
these:

- in cmd: the working directory of the test (<DIR>), the TMPDIR of the test (<TMPDIR>), the directory of
  t.TempDir that is the sysroot of a service of the plan (<TEMP>/NAME, with the name of the service, so
  that two services that swap their sysroots give two different files), the other directories of
  t.TempDir (<TEMP>/1, <TEMP>/2, numbered in order of appearance, by goldentest.TempNumberer), the exact names of the networks that the
  fake docker was asked to create (dock2nano-<NET>), and the random number that os.MkdirTemp adds to
  dock2nano-hub-, -binds-, -jvm- and -twin- under TMPDIR (<RAND>).
- in internal/gen: the t.TempDir directory of the sysroot of a service, only when the name of its parent
  holds "Test", as <TEMP>/NAME.
- internal/output, internal/trace, internal/diagnose and internal/twin: nothing; the paths are relative to the directory of the test, and
  the writer test sets the umask to 022 because the modes of the directories are in the file.

A text that looks like one of these but is not the one the harness knows is not changed.

The helpers (comparison, rewriting, the checks at the end of a package, JSON, slug, and the two compose
files that two packages share, the numbering of the temporary directories) are in internal/goldentest, a
package that only tests import and that holds no logic of the tool. The tests of each package call it
through a few lines in golden_test.go (checkGolden, goldenJSON, slug: one line each, kept as wrappers).

## When the files may be rewritten

Only when a change of the output is meant: a text of the report, a decision of the tool, a new
scenario. A change that only moves code must leave every golden file as it is: if one differs, the
change is not a move. Read the difference the test prints, and rewrite the file only when you can say
why each changed line is right. The rewritten files go in the same commit as the change that caused
them, and the message of the commit says which scenarios changed.

## How to rewrite them

Nothing is built or tested on the development machine of this project: it runs in GitHub Actions.
Run the workflow golden-gen (workflow_dispatch, or a push to the branch check/spec0-gen). It deletes the
files, writes them twice, fails if the two runs differ or if the result differs from the files in git, and
gives the files and the lists of names as the artifact "golden". Download it (gh run download RUN_ID -n
golden), copy the directories testdata/golden and the files testdata/golden.names over the ones of the
repository, and commit them. A rewrite always runs all the tests of the packages, with no -run and no
-skip: the run fails (the test binary exits with 2, before any test; go test itself exits with 1) when the update variable is set together with
one of them, because the list of names is written from the scenarios that ran and a part of them would
cut it. The list is not written when a test failed.

Where Go is available the same is done with:

    DOCK2NANO_UPDATE_GOLDEN=1 go test ./cmd ./internal/gen ./internal/output ./internal/trace ./internal/diagnose ./internal/twin

## What protects the files

- The files have LF line ends (.gitattributes).
- Rewriting is refused when CI or GITHUB_ACTIONS is set, unless DOCK2NANO_GOLDEN_CI_OK=1. That is a
  convention, not a lock: a job can unset CI or set the second variable, and a change of a workflow can
  do it.
- What really stops a job of ci from rewriting the files is its last step: it fails if git sees any
  golden file or list of names changed, added or removed after the tests ran. A rewrite in a job of ci
  leaves the files different from the ones in git, and the step is red. A change of that step in a pull
  request is a change of a workflow, which the review has to read.
- At the end of the tests of a package (TestMain, in internal/goldentest) the run fails when: a file of
  testdata/golden is not in testdata/golden.names (an orphan, or a new scenario that was not listed); a
  name of the list has no file; a scenario ran that is not in the list; or a test of the list is
  selected by -run and -skip (read as the go tool reads them, for the first level of the name) and did
  not run all its scenarios, so that a scenario removed together with its file is seen. The first
  three checks do not depend on the filters, and all run also when another test fails. When -run or
  -skip names subtests (a slash), the last check is not made for that run, and go test -list, which runs no test, is not checked at all. A scenario removed together
  with its file AND its line in the list is not seen: that is a visible change of three files in git.
- golden-gen also compares what it wrote with the files in git, so an old file in the repository is seen.
- The ci workflow runs the golden tests again three times, shuffled.

## What is made up in the scenarios

- The observation, docker, the registry and the hub are fakes. The packages of the hub (names, versions,
  files, arguments) are written in the tests.
- The scenario with eyberg/mysql 5.7.29 uses a row of the table of builds that is written in the test;
  the shipped table has no mysql row. The scenario D9 (start mode not applied, then the hub with the same
  children) exists twice: with uwsgi and an image named app:1 (the package is the one named app), and with
  httpd, whose start-mode row is the real one of hints/hub-tables.yaml; the package eyberg/httpd is made up.
- The data of hints/hub-tables.yaml and hints/hub-required.yaml are covered only where a scenario uses
  them: the rows of start modes in the scenarios of the start mode, the postgres row in the scenarios of
  postgres. A row that no scenario uses can change with every golden file green.

## What is not covered

The files fix the output of the code with fake docker, a fake hub and fake observations. They say nothing
about a real observation, a real registry or a real run of ops. They were produced and compared on
ubuntu-24.04 with the Go version of go.mod only: Windows (where the tests are only vetted) and other
versions of Go are not covered.

What is left out on purpose or not seen, as far as is known:

- The functions and interfaces of the observation options (Log, Probe, RunCommand): a change of what they
  do is not seen.
- Two services whose sysroots hold the same files: a swap of their sysroots in the plan gives the same
  text. The scenario with two sysroots uses files that say whose they are; with identical contents the
  swap is not a difference.
- The rows of hints/hub-tables.yaml and hints/hub-required.yaml that no scenario uses, and the options of a
  row that no scenario gives (a row can change in an option the scenarios do not pass). The uwsgi row is
  covered for its start mode, with --harakiri among the options.
- The texts of the diagnosis and the decisions of the twin are fixed for the console files of
  internal/diagnose/testdata and for the Dockerfiles written in internal/twin/golden_test.go only; a
  signature or a Dockerfile shape that none of them has is not seen.
- One change that no test can see: the comparison "current.Line <= moved.Line" in supersededLine of
  internal/trace/trace.go against "<". The two lines belong to two different processes, so they are never
  equal and the two comparisons give the same result in every trace; the change is an equivalent mutant.
  (The "|| true" in the same guard is seen by the scenario superseded-final-exec-leader-execs-before-superseded-line.)
- Anything that is not in a scenario: the proof that a change of behaviour is seen is for the changes that
  were tried (the branches check/spec0-*), not for every possible change.
