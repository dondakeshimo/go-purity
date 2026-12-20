// Package configapp exercises allow/deny entries loaded from a config file
// combined with repeatable CLI flags.
package configapp

import (
	"strings"

	"purityfacts/dep"
)

//purity:pure
func FromConfig(a, b int) int { // want FromConfig:"pure 0 2"
	return dep.Add(a, b)
}

//purity:pure
func FromFlag(a, b int) int { // want FromFlag:"pure 0 2"
	return dep.Mul(a, b)
}

//purity:pure
func Denied() string { // want `function Denied is impure: RCallsImpure \(strings\.ToUpper\).*\[user\]` Denied:"impure 0 2"
	return strings.ToUpper("x")
}
