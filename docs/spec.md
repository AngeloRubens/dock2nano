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

Catalog: there is no catalog package yet (step 2). The registry asks only for the interface
Catalog (Has(key) bool), with full dotted keys such as "single_process.nginx".
