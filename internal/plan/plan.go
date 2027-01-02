// Package plan holds the types that carry the result of the conversion from
// the generator (internal/gen) to the writer (internal/output): the package
// manifest of each service, the compose.yaml that ops reads, and the report of
// what did not convert. It has no logic of its own.
package plan

import "encoding/json"

// Plan is everything the converter decided.
type Plan struct {
	// Arch is the architecture of the packages, such as "amd64".
	Arch string
	// Compose is the content of compose.yaml, in start order.
	Compose ComposeFile
	// Services are the services that become packages, in start order.
	Services []Service
	// Report lists what was observed, approximated or not converted.
	Report []Item
	// KeepVolumes says that the user asked to keep the data of named volumes (--volumes). The
	// writer then removes the volume script of an earlier run when this plan has none.
	KeepVolumes bool `json:",omitempty"`
}

// Volume is an ops volume that the package of a service mounts.
type Volume struct {
	// Name is the name of the volume in ops: a-z0-9, "_" and "-", at most 31 characters.
	Name string
	// Target is the directory of the package where it is mounted, absolute and clean. The
	// volume is created from the same directory of the sysroot of the package.
	Target string
	// Size is the size given to "ops volume create -s", such as "1296m".
	Size string
}

// VolumeScriptName is the file name of the script, next to compose.yaml, that creates the
// volumes before "ops compose up".
const VolumeScriptName = "create-volumes.sh"

// VolumeScriptMarker is the phrase of the second line of the volume script of the tool, which
// is exactly VolumeScriptHeader (see PostUpMarker).
const VolumeScriptMarker = "volume script written by the converter of your compose file"

// VolumeScriptHeader is the second line of the volume script.
const VolumeScriptHeader = "# " + VolumeScriptMarker

// ComposeFile is what "ops compose" reads (ComposeFile in the ops source).
type ComposeFile struct {
	Packages []ComposePackage `yaml:"packages"`
	// DNSSearch is the search domains of the unikernels (dns_search): with "service" a program
	// that asks for db is also answered for db.service, the name ops registers, but only with an
	// ops that includes nanovms/ops#1815. A released ops (up to 0.1.47, read from its source, not
	// run) ignores the key silently (plain yaml.Unmarshal), so it reads the file either way.
	// Empty leaves the key out.
	DNSSearch []string `yaml:"dns_search,omitempty"`
}

// ComposePackage is one entry of compose.yaml. For a package kept in the local
// packages of ops, Local is true and Name is the folder name.
type ComposePackage struct {
	Pkg          string `yaml:"pkg"`
	Name         string `yaml:"name"`
	Local        bool   `yaml:"local,omitempty"`
	Arch         string `yaml:"arch,omitempty"`
	BaseVolumeSz string `yaml:"base_volume_sz,omitempty"`
}

// Service is one package to write.
type Service struct {
	// Name is the compose name of the service.
	Name string
	// PackageName is the folder name under .ops/local_packages/<arch>/.
	PackageName string
	// Sysroot is a host directory holding the files of the package. The writer
	// moves or copies it to <package>/sysroot.
	Sysroot string
	// Manifest is written as package.manifest.
	Manifest Manifest
	// PostUp is the text of a shell script that the user runs after "ops compose
	// up", or empty. The writer puts it next to compose.yaml, named PostUpFile,
	// with mode 0755. Nothing runs it but the user.
	PostUp string
	// PostUpFile is the file name of the script of this service, as PostUpName
	// gives it for the pkg name of compose.yaml. It is set for every service,
	// also when there is no script, so that the writer can remove the script of
	// an earlier run (see PostUpMarker).
	PostUpFile string

	// PostUpPreserve are the variables that the line of the report keeps
	// through sudo for the script (sudo --preserve-env=...); only the names.
	PostUpPreserve []string

	// Volumes are the ops volumes of the service, those of Manifest.Mounts; empty unless the
	// user asked for them.
	Volumes []Volume `json:",omitempty"`
}

// PostUpMarker is the phrase of the header line of every script of the tool:
// the second line of the file is exactly PostUpHeader. When the new plan has no
// script for a service and the run is forced, the writer removes the old
// script of the same name only if its second line is that header; with a
// script in the new plan, a forced run replaces the file only if it has that
// header, and any run refuses a file that does not.
const PostUpMarker = "post-up script written by the converter of your compose file"

// PostUpHeader is the second line of a script of the tool.
const PostUpHeader = "# " + PostUpMarker

// PostUpName is the file name of the script that the user runs after "ops
// compose up" for the package of compose.yaml named pkg.
func PostUpName(pkg string) string {
	return "post-up-" + pkg + ".sh"
}

// Manifest is the part of the ops configuration (types.Config) that a package
// carries. ops reads it with unknown fields refused, so only fields that
// exist there are listed, with the same JSON names.
type Manifest struct {
	Program string            `json:",omitempty"`
	Args    []string          `json:",omitempty"`
	Env     map[string]string `json:",omitempty"`
	Version string            `json:",omitempty"`
	MapDirs map[string]string `json:",omitempty"`

	// RebootOnExit is always written: ops compose reads every manifest into
	// one shared configuration, so a key left out would keep the value of the
	// service before it.
	RebootOnExit bool `json:"RebootOnExit"`

	// BaseVolumeSz is the size of the writable volume, as in compose.yaml:
	// "ops pkg load" reads it from the manifest, and "ops compose" takes the
	// value of compose.yaml over it.
	BaseVolumeSz string `json:",omitempty"`

	// DisableArgsCopy stops ops from copying a host file named like Args[1]
	// into the image.
	DisableArgsCopy bool `json:",omitempty"`

	RunConfig RunConfig `json:",omitempty"`

	// Mounts maps the name of an ops volume to the directory it is mounted on.
	Mounts map[string]string `json:",omitempty"`

	// ManifestPassthrough is copied by ops into the manifest of the package, at
	// its root. nanos reads "cwd" from there and changes to that directory
	// before it starts the program. The generator writes it for every service,
	// because ops compose merges maps when it reads all the manifests into one
	// configuration.
	ManifestPassthrough map[string]any `json:",omitempty"`
}

// RunConfig is the part of types.RunConfig the converter sets.
type RunConfig struct {
	Ports    []string
	UDPPorts []string
}

// MarshalJSON writes both lists always, as [] when empty, so that the ports of
// one service do not stay set for the next one when ops compose reads all the
// manifests into one configuration.
func (r RunConfig) MarshalJSON() ([]byte, error) {
	out := struct {
		Ports    []string
		UDPPorts []string
	}{Ports: r.Ports, UDPPorts: r.UDPPorts}
	if out.Ports == nil {
		out.Ports = []string{}
	}
	if out.UDPPorts == nil {
		out.UDPPorts = []string{}
	}
	return json.Marshal(out)
}

// Kind says how a piece of the input was treated.
type Kind string

const (
	// Observed: taken from what the program did while it ran.
	Observed Kind = "observed"
	// Converted: carried over with the same meaning.
	Converted Kind = "converted"
	// Approximated: carried over with a different meaning; the item says how.
	Approximated Kind = "approximated"
	// Unsupported: not carried over.
	Unsupported Kind = "unsupported"
	// Note: something to know that is neither of the above.
	Note Kind = "note"
)

// Item is one line of the report. Service is empty for the whole project.
type Item struct {
	Service string
	Kind    Kind
	// Key is the input it is about, such as "volumes[0]" or "healthcheck".
	Key string
	// Message is plain text.
	Message string
}
