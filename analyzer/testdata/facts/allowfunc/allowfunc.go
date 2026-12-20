// Package allowfunc exercises function-granularity user allow entries.
package allowfunc

import "purityfacts/dep"

//purity:pure
func CallsAdd(a, b int) int { // want CallsAdd:"pure 0 2"
	return dep.Add(a, b)
}

//purity:pure
func CallsMul(a, b int) int { // want `function CallsMul is unknown \(not provably pure\): RExternalUnmodeled \(purityfacts/dep\.Mul\)` CallsMul:"unknown 0 2"
	return dep.Mul(a, b)
}
