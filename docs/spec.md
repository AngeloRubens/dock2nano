# Package internal/spec

Purpose: the types of a specialization card (Card, Matcher, Subject, StartPlan, Gap, Host and the
interfaces of the phases) and a registry that orders the cards and checks them. The plan is in
interfaccia-specializzazioni.md, step 1.

The registry refuses to be built when a card has no ID or a repeated ID, when Requires names a card
that is not there, when Section or a Row of a card is not in the catalog, and when After and
Requires make a cycle. A card whose Requires is off is off too (Registry.Active).

Rule of every step: no behaviour changes. The package has no concrete card; each card is a package
under internal/spec: apache (step 6), django, uvicorn and gunicorn (step 7), nginx and postgres
(step 8), dotnet, nodelaunchers, supervisors and inits (step 9). The golden files of step 0 are unchanged and must stay so. cmd/convert.go calls the
package for ApplyStart (see below) and the cards for the start plan, cmd/hub.go the cards of the
hub step, and internal/gen uses StartPlan for the suggestion of the report.

Import rule: spec imports compose, docker, observe and plan, never cmd or gen. What each card
package imports of the module (non-test files):

- apache: hub, spec, trace.
- django, uvicorn: spec, pyserver.
- gunicorn: spec, pyserver, trace. pyserver, which the three share: hub, spec, trace.
- nginx, postgres: hub, spec.
- dotnet: observe, plan, spec.
- nodelaunchers: observe, plan, spec, trace.
- supervisors, inits: plan, spec, trace.

gen imports spec and all the card packages; cmd imports spec and the cards of django, uvicorn,
gunicorn, nginx and postgres. A type that gen and the cards need lives in spec, so
gen -> spec -> gen cannot happen.

Catalog: internal/catalog is the catalog (step 2, see docs/catalog.md). The registry asks only for the interface
Catalog (Has(key) bool), with full dotted keys such as "single_process.nginx".

## Rules of the registry

- IDs are case sensitive: "A" and "a" are two cards, and Requires "A" does not find "a".
- A name in After that is not in the registry is ignored (the order is weak), and
  Registry.UnknownAfter lists such names as "card after name", so a test can see a misspelled one.
  Requires with an absent name is an error.
- The catalog must be given: NewRegistry refuses a nil catalog. NoCatalog is the explicit value
  for tests; with it Section and Rows are not checked.
- A Match must name its card and a row that is in Card.Rows: Card.CheckMatch(Match) tests it (an
  empty Row is allowed).
- The registry is read-only. It copies the cards it is given and gives out copies, with their slices
  copied (After, Requires, Off, Rows, the lists of the Matcher). Impl and Matcher.Func are shared.
- Host and Swap are provisional: for the cards libc and jvm Host still lacks HasImage,
  ManifestExists, Build, the removal of an image and the tag, and steps 3 and 4 may change them.

## ApplyStart (step 5)

ApplyStart(sv, img, p, children, deps) is the policy of the entrypoint and of the command of a start
mode, moved from startModeStep of cmd/convert.go. It takes the StartPlan that the rows of the table
or the card of the server gave (cmd builds it in tablePlan, from addedStartMode and
rewrittenStartMode with startPlanOf, else in serverPlan from the cards), decides what becomes of the entrypoint of the image, sets
the command or the entrypoint of the service and returns true when the service is to be observed
again. cmd turns the judged plan into the gen.StartMode of the report (startModeOf).

What it decides, in order:

1. The policy of the entrypoint runs only for a plan not skipped, with no command and no entrypoint
   of the user, an entrypoint in the image, and a plan of the kind Rewrite or Replace with words. A
   plan of the kind Added has no measurement with an entrypoint.
2. The words start with the words of the entrypoint (the base name of the first one compared): the
   entrypoint stays and the command is what follows it.
3. The base name of the entrypoint is in Entry.Stay: it stays and receives all the words.
4. It is in Entry.Replace: it is replaced by the words if deps.Replaceable says "", else the plan is
   skipped with that reason; EntrypointWas is the old entrypoint.
5. Any other entrypoint: the plan is skipped.
6. Then, in this order, a plan that is skipped stays so; a command of the user; an entrypoint that
   was not measured; a command that cannot be quoted.

ByOption is true on return only when no child process was seen. Words is not changed (the report
tells the whole command); the service gets the words after the entrypoint.

Two functions are given by the caller because spec cannot import trace and hub: Quote
(trace.QuoteWords) and Replaceable (replaceableEntrypoint of cmd, which reads the files observed in
the container and uses hub.OnlyRunsItsArguments). Both stay in cmd for now.

Kept where it was: the exit with --no-hub, with no observation, with a start mode already recorded
and with no command line; the early exit when the program started no child process and no option
shows several (D9: the hub reads the same children after a skipped plan); and the two functions that
build the plan of the rows that are data only (addedStartMode, rewrittenStartMode).

Changed with no change of behaviour: StartPlan has the fields Args, When and EntrypointWas, because
the report of an Added plan tells them and the report of a replaced entrypoint tells the old one.

Both Quote and Replaceable of StartDeps are required. ApplyStart checks them first: with one nil it
applies nothing, sets Skipped to a text that names StartDeps (the report shows it) and returns false;
it does not panic.

Where this differs from the plan document (interfaccia-specializzazioni.md, 1.4): the signature of
ApplyStart (it takes the number of children and StartDeps and returns only whether the service is to
be observed again; the sketch has more arguments and "RenderApplied"), and the fields Args, When and
EntrypointWas, added to StartPlan because the report of an Added plan and of a replaced entrypoint tell
them. Row is the key of the catalog row ("single_process.apache2"), both in the plans of cmd and in
those of the cards. The card apache fills Caveat and Requires; the plans that are applied do not.

## The card apache (step 6)

One card for httpd and apache2, in internal/spec/apache. It owns the suggestion of the report
("to run it in one process, try: ...") that was apacheAdvice of internal/trace. Suggest(program, argv) builds a
StartPlan, and the card's StartPlanner is the same function on the observation. internal/gen tells the
plan (singleProcessPlan asks the cards in turn: apache, django, uvicorn, gunicorn).

From the rows single_process.httpd and single_process.apache2 of hints/hub-tables.yaml come: the
command (httpd: start_args and start_when; apache2: the words that the rule start_rewrite gives for the
observed command line, hub.Rewrite.Words, with the environment of prefix), the only arguments httpd may
have been started with (start_when), and the entrypoint that stays (start_entrypoints_stay of apache2, used for
both programs, as the code of gen did with the name written in it). A change of these rows changes
the suggestion too. In Go stay the reason texts, the two caveats, the scripts the service has to
start the program through (httpd-foreground, apache2-foreground), and -X and -DONE_PROCESS as the
options of a command line that already keeps one process.

The suggestion is stricter than the row of apache2, which is applied by convert: it takes only the
argument -DFOREGROUND, written in Go (keep and keep_values of the row list the options that convert may
carry, -f among them), and does not read /etc/apache2/envvars. A row that no longer lets -DFOREGROUND
through gives no command. Making the two equal would change the report and is not done. A command line with other arguments gives a plan
with no words and Skipped set, and the arguments are never repeated.

Differences from the plan document: there is no field for the mode in StartPlan, because the card
only suggests and the application of the rows stays in cmd (the data-only rows); the card is not in
a list of built-in cards, which does not exist yet; and the key of the registry for a row
(single_process.apache2) is checked by the test of the card against the table, because
internal/catalog holds only the names of hints/programs.yaml.

## The cards django, uvicorn and gunicorn (step 7)

One package for each server, and internal/spec/pyserver for what they share: how the command line
is read (the executable, python -m, the script, manage.py), the Advice a card builds, and the start
plans made of it. The advice and the reading of gunicorn.conf.py came from
internal/trace/singleproc.go, and the checks of the environment and of the working directory from
replacedStartMode of cmd/convert.go; no byte of the report or of the plan changed. internal/trace
keeps the texts of a command that is withheld, QuoteWords and the type FileReader.
Later, one sentence of the start_evidence of the uvicorn row, which the report prints, was corrected
from "built by internal/trace" to "built by the tool from the observed command line".

A card has two plans. PlanStart gives the one that is applied: it needs the row of the table, and
for gunicorn it reads the configuration file of the copy of the image and withholds the command for
GUNICORN_CMD_ARGS, a UVICORN_ variable, a chdir that is not the working directory or a PORT that is
not a port number. Suggest gives the one that the report tells, from the command line only.

The link to the catalog is Match.Row (D3): the Matcher of the card gives the key of its row when
the command line starts its server, and the card looks up that key. A server whose row is not in the
table, or does not have start_command: single_process, has a suggestion and no plan to apply.

cmd holds the three cards in a list (serverCards) and takes the first StartPlanner that gives a plan,
after the rows that are data only. The list of built-in cards of the plan document does not exist
yet.

Differences from the plan document: the names, the prefixes, the defaults and the texts of the
checks of gunicorn stay in Go (the plan proposes to move them to the catalog, which would be a new
schema of the rows); the Matcher uses Func and not the data of Invoke, which nothing reads.

## The cards nginx and postgres (step 8)

Both have a part in the hub step through Hubber: HubStep(Subject, HubCase) returns a HubOutcome, or
false when the case is not the card's. The step itself stays common in cmd/hub.go (when the hub is
read, which package, the report); cmd asks the cards of the list hubCards. This replaces the
signature of the sketch, which had a context and a Host: a card gives data and reads no hub.

nginx gives, for the recipe of a program named nginx (in any mix of upper and lower case), the
configuration paths and the least volume of the row single_process.nginx. internal/gen still writes
the settings of the row into the configuration of the user by the name of the program, with no
program name in the code; a test of cmd fails when a row with settings has no card that reads its
files.

postgres gives, for a build used whole whose row names a variable of the file of the password, the
file on this machine of the secret mounted there, and it holds what was seen of the passwords of the
tried packages (francescolavra/postgres, eyberg/postgresql), which internal/gen prints.

The row of postgres in hints/hub-required.yaml has three more keys (docs: D6, D7 of the plan):
password_env, password_file_env and version_env. internal/gen receives the two names in HubUse, so a
row without them has no password detection. version_env left hints/hub-tables.yaml, so the two
image names of postgres are written once, in the images of the row; hub.ImageVersion reads it from
the table that ships in the binary.

Kept where they were: POSTGRES_USER, POSTGRES_DB and the other names inside the texts and the script
of the row, which are data of the row already; POSTGRES_PASSWORD inside the credentials text of
francescolavra/postgres, which tells what was run; and the credentials text of eyberg/mysql in
internal/gen, which has no row and no card.

The plan document (D8, D9) has the flag and the order of the hub step as data of the cards: Off with
"no-hub" on the cards of the start modes and of the hub, and After ["startmode"] on nginx. No card
sets either. cmd handles both by its own code: startModeStep, hubRecipe and hubWhole each test
--no-hub, and cmd calls startModeStep after an observation and before hubStep (when the service is
observed again, the hub step sees the second observation).

hubCards of cmd is built when the package is initialised, and postgres.Card() panics when the table
of required builds cannot be read or has no row for postgres, so a bad table stops the tool at
start, whatever the command.

## The report-only cards dotnet, node-launchers, supervisors and init (step 9)

Four cards that only add notes to the report: internal/spec/dotnet, nodelaunchers, supervisors and
inits. Their code was in internal/gen/gen.go; no byte of the report changed. internal/gen lists them
in cards.go and calls each one at the place its items have in the report, because a card can have
more than one place, so there are three interfaces:

- Reporter: the note about the observed program (.NET, launcher, supervisor, init kept).
- PassedOverReporter: what the observation passed over (launcher passed over, init passed over).
- ChildReporter: the launcher that the program started as a child; internal/gen tells it whether
  the program is an init or a supervisor, which two other cards have told.

The generator is the Sink of the cards, and tells that a card spoke from the number of items.
spec.Listed, spec.DistinctCounted and spec.MaxListed are shared by the cards and internal/gen.

Not moved: which program is a launcher, a supervisor or an init stays in internal/trace, because the
choice of the program needs it and trace cannot import a card (spec imports observe, which imports
trace). The lists of their names stay there too and are not in hints/programs.yaml. The notes "jvm
passed over", "also ran beside the program", "program is a waiter", "commands not run" and "jdk
native libraries" stay in internal/gen: they belong to none of these four.

## The old accessors (step 10)

hub.SingleProcessFor and hub.StartModeFor are gone. hub.RowFor gives the row of a program, and the
row gives its two views: Config (the settings of a configuration file) and Start (the start mode),
with the same conditions as before. The local map of the interpreters of internal/trace/launcher.go
is gone too: node, nodejs and the group interpreters.shells of the catalog.

Still in place: cmd builds the plans of the rows that are data only (addedStartMode,
rewrittenStartMode), since there is no card of the rewrite rows, and the cards libc and jvm (steps 3
and 4) do not exist, so their code stays in cmd. trace.SingleProcess was already removed in step 7.
