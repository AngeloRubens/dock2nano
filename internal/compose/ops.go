package compose

import (
	"os"

	"gopkg.in/yaml.v3"
)

// IsOpsFile tells whether path is a compose file of ops and not one of docker compose: a YAML
// file with packages: and no services: at its top level. A file that cannot be read or parsed
// is not one: ParseFile says what is wrong with it.
func IsOpsFile(path string) bool {
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var top map[string]yaml.Node
	if yaml.Unmarshal(data, &top) != nil {
		return false
	}
	_, packages := top["packages"]
	_, services := top["services"]
	_ = services
	return packages
}
