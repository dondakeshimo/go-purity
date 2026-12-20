// Package repro exercises the reproduction from issue #8: a call to an
// unannotated dependency is allowed by user configuration.
package repro

import "purityfacts/dep"

//purity:pure
func AddViaDep(a, b int) int { // want AddViaDep:"pure 0 2"
	return dep.Add(a, b)
}
