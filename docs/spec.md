# Package internal/spec

Purpose: the types of a specialization card (Card, Matcher, Subject, StartPlan, Gap, Host and the
interfaces of the phases) and a registry that orders the cards and checks them. The plan is in
interfaccia-specializzazioni.md, step 1.

The registry refuses to be built when a card has no ID or a repeated ID, when Requires names a card
that is not there, when Section or a Row of a card is not in the catalog, and when After and
Requires make a cycle. A card whose Requires is off is off too (Registry.Active).

Rule of this step: no behaviour changes. The package has no concrete card, nothing in cmd or in
another package calls it, and no existing file of the tool changed. The golden files of step 0 are
unchanged and must stay so.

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
