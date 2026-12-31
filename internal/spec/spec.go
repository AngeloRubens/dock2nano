// Package spec holds the types of a specialization card and the registry that orders the cards.
//
// A card says what a specialization applies to, in which phase it acts, what must come before
// it, and what it does not convert (docs/spec.md). This package has no concrete card: each card is a package
// under it (apache; django, uvicorn and gunicorn, the three Python ones, which share pyserver;
// nginx; postgres; and the report-only dotnet, nodelaunchers, supervisors and inits).
//
// Import rule: spec imports compose, docker, observe and plan, and never cmd or gen. A type that
// gen would need is defined here, and gen imports spec, so the cycle gen -> spec -> gen cannot
// form. This is why spec has its own Kind for a start plan, its own Gap and its own Item sink
// instead of the types of gen (gen.StartMode is not used).
package spec

import (
	"context"
	"io"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// Family groups the cards.
type Family string

const (
	// Platform cards act on the image (libc, jvm, dotnet).
	Platform Family = "platform"
	// Server cards give a start mode or a hub recipe to a program (nginx, apache, gunicorn).
	Server Family = "server"
	// Supervisor cards only report on a supervisor or a launcher.
	Supervisor Family = "supervisor"
	// ReportOnly cards have no effect on the plan, only notes.
	ReportOnly Family = "report-only"
)

// Card is the card of one specialization: data plus an implementation.
type Card struct {
	// ID is the name of the card ("libc", "jvm", "nginx"). It is unique in a registry.
	ID     string
	Family Family
	// Section is the key of the part of the catalog the card reads ("single_process.gunicorn").
	// Empty when the card reads none. The registry checks that it exists.
	Section string
	// Rows are the keys of the rows of the catalog that the card can name in a Match (full keys,
	// as Section is). The registry checks that each one exists, so a card cannot name a row that
	// is not there.
	Rows []string

	// Applies says what the card applies to.
	Applies Matcher
	// After is a weak order: if the named cards are active, they run before this one. A name
	// that is not in the registry is ignored (Registry.UnknownAfter lists such names). When a
	// card needs optional names that are meant to be absent, they will go in a field of their
	// own, so that a misspelled name is still seen.
	After []string
	// Requires is a hard dependency: if a named card is missing or off, this card is off too.
	// A name that is not in the registry is an error. It also orders: a required card runs first.
	Requires []string
	// Off are the flags that turn the card off ("no-hub", "no-jvm-swap").
	Off []string

	// Impl implements one or more of the interfaces of a phase. Find them with Implementing.
	Impl any
}

// Invocation is a way a program is launched: "python -m gunicorn", a script, or the executable.
type Invocation struct {
	// Interpreter is the name of a group of interpreters ("python"); empty for an executable.
	Interpreter string
	// Module is the module run with -m.
	Module string
	// Script is the base name of the script.
	Script string
	// Executable is the base name of the program when it is run directly.
	Executable string
}

// Matcher says what a card applies to. All the fields are data except Func.
type Matcher struct {
	// Programs are base names of the observed program, or of the script when the program is an
	// interpreter.
	Programs []string
	// Images are names of images.
	Images []string
	// EnvNames are variables whose presence is a hint (JAVA_HOME).
	EnvNames []string
	// Words are words of the entrypoint or the command.
	Words []string
	// Invoke are ways of launching.
	Invoke []Invocation
	// Func is used only when the data above is not enough.
	Func func(Subject) (Match, bool)
}

// Match says that a card applies, and to which row.
type Match struct {
	Card string
	// Row is the key of the row of the catalog. It must be one of Card.Rows.
	Row string
	// Why goes in the report when it is needed.
	Why string
}

// Catalog is what the registry needs of the catalog of hints: whether a key exists. A key is a
// dotted path ("single_process.nginx"). The real catalog (hints, internal/hub) will implement it.
type Catalog interface {
	Has(key string) bool
}

// LibcOutcome is what the libc card leaves for the cards that follow it.
type LibcOutcome struct {
	Swapped bool
	Why     string
	Notes   []string
}

// ServiceState is the typed state shared by the cards for one service. It replaces the maps of
// the run state that the cards read by name.
type ServiceState struct {
	Libc LibcOutcome
}

// Subject is what is known in a phase. Fields not known yet are nil.
type Subject struct {
	Service *compose.Service
	// Image is set after Inspect.
	Image *docker.ImageConfig
	// Obs is set after the observation.
	Obs   *observe.Result
	Env   []string
	State *ServiceState
	Cat   Catalog
}

// Kind says how a start plan changes the command.
type Kind string

const (
	// Added: arguments are added to the observed command (start_args).
	Added Kind = "added"
	// Rewrite: the command is rewritten by the rows of the catalog (start_command rewrite).
	Rewrite Kind = "rewrite"
	// Replace: the command is replaced (start_command single_process).
	Replace Kind = "replace"
)

// EntryPolicy says what happens to the entrypoint of the image, from the row of the catalog.
type EntryPolicy struct {
	// Stay lists the entrypoints that stay as they are.
	Stay []string
	// Replace lists the entrypoints that the plan replaces.
	Replace []string
}

// StartPlan is the one datum that decides a start mode. A card builds it; the common layer applies
// it and the report tells it.
type StartPlan struct {
	Program string
	// Row is the key of the catalog row.
	Row    string
	Kind   Kind
	Words  []string
	Reason string
	// Assumed says which values were not found and were assumed (the bind of gunicorn).
	Assumed string
	// Caveat says what was measured.
	Caveat string
	// Evidence is the text of the row.
	Evidence string
	// Requires is the program through which the service must start.
	Requires string
	// Skipped says why the plan was not applied and what was not done; a plan with Skipped set
	// produces a Gap.
	Skipped string
	// ByOption is true when the options of the observed command line themselves show several
	// processes (haproxy -W). ApplyStart leaves it true only when no child process was seen.
	ByOption bool
	Entry    EntryPolicy
	// Args are the arguments of a plan of the kind Added that go after the program name, and When
	// are the arguments the program was observed with. Words of such a plan is the whole command.
	Args []string
	When []string
	// EntrypointWas is the entrypoint of the image when the plan REPLACES it (the words become the
	// new entrypoint and the command of the image is cleared); set by ApplyStart, nil otherwise.
	EntrypointWas []string
}

// Gap is something a card does not convert, declared so that it is printed and tested.
type Gap struct {
	// ID is stable ("gunicorn.sync-worker").
	ID string
	// Kind is plan.Approximated, plan.Unsupported or plan.Note.
	Kind plan.Kind
	// Item is the item of the report ("start mode", "processes").
	Item string
	Text string
}

// Sink receives the items of the report.
type Sink interface {
	Add(plan.Item)
}

// ImageReader reads the files of one image. Close must be called.
type ImageReader interface {
	ReadFile(ctx context.Context, p string, max int64) (data []byte, found bool, err error)
	Walk(ctx context.Context, p string, fn func(docker.FileEntry) error) (found bool, err error)
	Close() error
}

// Host is the door to what the functions of the cards take from the application: docker, the
// files of an image, the messages, the environment. A card receives a Host so it never imports cmd.
//
// Provisional. For the cards libc and jvm it still lacks HasImage, ManifestExists, Build, the
// removal of an image and the tag. Steps 3 and 4 of the plan may change the signatures of Host and
// Swap.
type Host interface {
	// OpenImage opens an image to read its files without running it.
	OpenImage(ctx context.Context, image string) (ImageReader, error)
	// Inspect reads the configuration of an image.
	Inspect(ctx context.Context, image string) (*docker.ImageConfig, error)
	// Say prints a line for a service; a warning is shown with the warning prefix. The line is
	// also kept for the report.
	Say(service, line string, warning bool)
	// Stderr is where messages go.
	Stderr() io.Writer
	// LookupEnv reads a variable of the environment of the tool.
	LookupEnv(name string) (string, bool)
	// DockerContext is the directory of the build context of the service being prepared.
	DockerContext(service string) string
}

// Swap is the result of a swap of the image.
type Swap struct {
	// Image is the image to observe instead.
	Image string
	// Why says what was done or why nothing was.
	Why string
}

// Derived is an image derived from the original.
type Derived struct {
	Image string
	Why   string
}

// HubCase is what the hub step asks a card, for a service that was observed.
type HubCase struct {
	// Program is the base name of the observed program.
	Program string
	// PasswordFileEnv is the variable that names the file of the password, from the row of the
	// build of the hub that is used whole; "" for a row with none and for a recipe.
	PasswordFileEnv string
	// ComposeEnv is what the compose file gives the service, as NAME=value.
	ComposeEnv []string
	// Dir is the directory of the compose file.
	Dir string
}

// HubOutcome is what a card gives the hub step. The step itself stays common.
type HubOutcome struct {
	// ConfigFiles are the files of the package that its recipe is read for.
	ConfigFiles []string
	// MinVolume is the least size of the writable volume, "" for none, and MinVolumeEvidence says
	// what was seen that the size is for.
	MinVolume, MinVolumeEvidence string
	// PasswordFile is the path on this machine of the file of the password, or "".
	PasswordFile string
}

// Interfaces of the phases. All are optional; Implementing finds them.

// ImageSwapper acts on an image that is not built (phase F1).
type ImageSwapper interface {
	SwapImage(ctx context.Context, h Host, s Subject, image string) (Swap, error)
}

// DockerfileSwapper acts on an image that is built (phase F1).
type DockerfileSwapper interface {
	SwapDockerfile(ctx context.Context, h Host, s Subject, bo docker.BuildOptions) (Swap, func(), error)
}

// Deriver makes a derived image (phase F2).
type Deriver interface {
	Derive(ctx context.Context, h Host, s Subject, image string, img *docker.ImageConfig) (Derived, error)
}

// FileWanter says which files to read from the container (phase F3).
type FileWanter interface {
	WantFiles(img *docker.ImageConfig) []string
}

// StartPlanner builds the start plan (phase F5).
type StartPlanner interface {
	PlanStart(s Subject) (StartPlan, bool)
}

// Hubber gives its part of the hub step (phase F6); false when the case is not its own.
type Hubber interface {
	HubStep(s Subject, hc HubCase) (HubOutcome, bool)
}

// Reporter adds notes that are not a start mode (phase F7).
type Reporter interface {
	Report(s Subject, out Sink)
}

// PassedOverReporter adds the notes about the commands that the observation passed over for the
// program they started (phase F7).
type PassedOverReporter interface {
	ReportPassedOver(s Subject, out Sink)
}

// ChildReporter adds the notes about what the program started as a child. supervised says that
// the program is an init or a supervisor, which another card has told (phase F7).
type ChildReporter interface {
	ReportChildren(s Subject, supervised bool, out Sink)
}

// PassedOverReporter adds the notes about the commands that the observation passed over for the
// program they started (phase F7).
type PassedOverReporter interface {
	ReportPassedOver(s Subject, out Sink)
}

// ChildReporter adds the notes about what the program started as a child. supervised says that
// the program is an init or a supervisor, which another card has told (phase F7).
type ChildReporter interface {
	ReportChildren(s Subject, supervised bool, out Sink)
}

// Gapper declares what the card does not convert.
type Gapper interface {
	Gaps(s Subject) []Gap
}
