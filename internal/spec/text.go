package spec

import (
	"fmt"
	"strings"
)

// MaxListed is how many names a report line lists before "and N more".
const MaxListed = 20

// Listed joins names with commas and stops after MaxListed of them.
func Listed(names []string) string {
	if len(names) <= MaxListed {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:MaxListed], ", "), len(names)-MaxListed)
}

// DistinctCounted removes the repeats of a label, keeping the order of the first one, and says how
// many there were: "sleep (x30)". A wait loop in an entrypoint makes hundreds of them.
func DistinctCounted(labels []string) []string {
	var order []string
	count := map[string]int{}
	for _, l := range labels {
		if count[l] == 0 {
			order = append(order, l)
		}
		count[l]++
	}
	for i, l := range order {
		if count[l] > 99999 {
			order[i] = fmt.Sprintf("%s (x%d)", l, count[l])
		}
	}
	return order
}
