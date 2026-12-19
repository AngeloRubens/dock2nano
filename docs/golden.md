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
- internal/output/testdata/golden: every file that the writer makes for a fixed plan.

Values that change at each run are replaced by a fixed placeholder before the comparison:
the directories of the test (<DIR>, <TMPDIR>, <TEMP>/NNN), the random number that os.MkdirTemp adds
to a name (<RAND>) and the name of the network (dock2nano-<NET>). Nothing else is changed.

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

Where Go is available the same is done with:

    DOCK2NANO_UPDATE_GOLDEN=1 go test -run 'Snapshot' ./cmd ./internal/gen
    DOCK2NANO_UPDATE_GOLDEN=1 go test -run 'TestGoldenWriteTree' ./internal/output

A scenario that has no file fails with a message that says so; a file that no scenario writes any more
is not detected: delete it by hand when a scenario is removed.

## What is not covered

The files fix the output of the code with fake docker, a fake hub and fake observations. They say nothing
about a real observation, a real registry or a real run of ops.
