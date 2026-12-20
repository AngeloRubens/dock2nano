# Package internal/spec

Purpose: the types of a specialization card (Card, Matcher, Subject, StartPlan, Gap, Host and the
interfaces of the phases) and a registry that orders the cards and checks them. The plan is in
interfaccia-specializzazioni.md, step 1.

The registry refuses to be built when a card has no ID or a repeated ID, when Requires names a card
that is not there, when Section or a Row of a card is not in the catalog, and when After and
Requires make a cycle. A card whose Requires is off is off too (Registry.Active).

Rule of every step: no behaviour changes. The package has no concrete card. The golden files of
step 0 are unchanged and must stay so. Since step 5 only cmd/convert.go calls the package, and only
for ApplyStart (see below).

Import rule: spec imports compose, docker, observe and plan, never cmd. gen does not import spec
yet; when it does, a type that both need lives in spec, so gen -> spec -> gen cannot happen.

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
- Host, Swap and HubCase are provisional: for the cards libc and jvm Host still lacks HasImage,
  ManifestExists, Build, the removal of an image and the tag, and steps 3, 4 and 8 may change them.

## ApplyStart (step 5)

ApplyStart(sv, img, p, children, deps) is the policy of the entrypoint and of the command of a start
mode, moved from startModeStep of cmd/convert.go. It takes the StartPlan that the rows of the table
gave (cmd builds it with startPlanOf from addedStartMode, replacedStartMode and rewrittenStartMode,
the three functions that are still in cmd), decides what becomes of the entrypoint of the image, sets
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
shows several (D9: the hub reads the same children after a skipped plan); and the three functions that
build the plan, with the checks of gunicorn (step 7) and the hint of gen (step 6).

Changed with no change of behaviour: StartPlan has the fields Args, When and EntrypointWas, because
the report of an Added plan tells them and the report of a replaced entrypoint tells the old one.

Both Quote and Replaceable of StartDeps are required. ApplyStart checks them first: with one nil it
applies nothing, sets Skipped to a text that names StartDeps (the report shows it) and returns false;
it does not panic.

Where this differs from the plan document (interfaccia-specializzazioni.md, 1.4), and waits for steps 6
and 7: the signature of ApplyStart (it takes the number of children and StartDeps and returns only
whether the service is to be observed again; the sketch has more arguments and "RenderApplied");
the fields Args, When and EntrypointWas, added to StartPlan because the report of an Added plan and of a
replaced entrypoint tell them; and the fields Row, Caveat and Requires, which StartPlan has from step 1
but which cmd fills only in part today (Row is the key of the row; Caveat and Requires are not filled
until the cards of steps 6 and 7 build the plan).
