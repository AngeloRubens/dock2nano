# Golden files

Some tests compare what the tool prints and writes with files kept in the repository. They fix the
behaviour that exists, so that a change that is meant to move code and not to change behaviour
can be shown not to change it.

## What is compared

- cmd/testdata/golden: for each scenario of the tests named TestSnapshot* in cmd, the exit status,
  stdout, stderr, the plan given to the writer (JSON, keys of maps sorted), the options of each
  observation, the calls to docker, the Dockerfile of each build and, for the hub scenarios, what
  the hub was asked. The scenarios are the ones of the tests of the start mode, the glibc twin, the
  JVM swap and the hub, and the case of a start mode that is not applied followed by the hub.
- internal/gen/testdata/golden: the plan of gen.Generate for fixed inputs (the item processes, apache,
  launchers, supervisors, the notes of the observation) and the items about the credentials of
  the packages of the hub.
- internal/output/testdata/golden: every file that the writer makes for two fixed plans (one with two
  services and a post-up script, one with three services and ports of both protocols).
- internal/trace/testdata/golden: what FinalExec picks as the program for each name of the lists of
  commands that are never the program (waiters, copiers, shells), after a pipe and before the server.

The project of three services (ports of both protocols, volumes, depends_on out of order, healthcheck,
env_file, networks, replicas) is run through convert (cmd) and through Generate (internal/gen).

Values that change at each run are replaced by a fixed placeholder before the comparison, and only
these:

- in cmd: the working directory of the test (<DIR>), the TMPDIR of the test (<TMPDIR>), the other
  directories of t.TempDir (<TEMP>/1, <TEMP>/2, numbered in order of appearance in the snapshot, so two
  directories stay two), the exact names of the networks that the fake docker was asked to create
  (dock2nano-<NET>), and the random number that os.MkdirTemp adds to dock2nano-hub-, -binds-, -jvm- and
  -twin- under TMPDIR (<RAND>).
- in internal/gen: the t.TempDir directory of the sysroot of an observation, only when the name of its
  parent holds "Test", as <TEMP>/1, <TEMP>/2.
- internal/output and internal/trace: nothing; the paths are relative to the directory of the test.

A text that looks like one of these but is not the one the harness knows is not changed.

## When the files may be rewritten

Only when a change of the output is meant: a text of the report, a decision of the tool, a new
scenario. A change that only moves code must leave every golden file as it is: if one differs, the
change is not a move. Read the difference the test prints, and rewrite the file only when you can say
why each changed line is right. The rewritten files go in the same commit as the change that caused
them, and the message of the commit says which scenarios changed.

## How to rewrite them

Nothing is built or tested on the development machine of this project: it runs in GitHub Actions.
Run the workflow golden-gen (workflow_dispatch, or a push to the branch check/spec0-gen). It writes the
files twice, fails if the two runs differ, and gives the files as the artifact "golden". Download it
(gh run download RUN_ID -n golden), copy the three directories over the ones of the repository, and
commit them.

The files must have LF line ends (.gitattributes). Rewriting is refused in a CI run (the variable CI or
GITHUB_ACTIONS is set) unless DOCK2NANO_GOLDEN_CI_OK=1, which only golden-gen.yml sets: a job of ci that
had DOCK2NANO_UPDATE_GOLDEN=1 would rewrite the files, compare nothing and be green. At the end of a run
of a whole package a test fails for every file of testdata/golden that no scenario read (a scenario that
was removed or renamed); this check is skipped when -run selects tests and when the files are rewritten.
golden-gen.yml also compares what it wrote with the files in git (git diff --exit-code), so an old file in
the repository is seen. The ci workflow runs the golden tests again three times, shuffled.

Where Go is available the same is done with:

    DOCK2NANO_UPDATE_GOLDEN=1 go test -run 'Snapshot' ./cmd ./internal/gen
    DOCK2NANO_UPDATE_GOLDEN=1 go test -run 'TestGoldenWriteTree' ./internal/output

A scenario that has no file fails with a message that says so; a file that no scenario writes any more
is not detected: delete it by hand when a scenario is removed.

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
