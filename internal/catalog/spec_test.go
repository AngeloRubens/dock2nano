package catalog_test

import (
	"github.com/AngeloRubens/dock2nano/internal/catalog"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

// the catalog is a spec.Catalog. It lives in an external test package: spec imports observe, which
// imports trace, which imports catalog, so an internal test file importing spec would be a cycle.
var _ spec.Catalog = (*catalog.Catalog)(nil)
