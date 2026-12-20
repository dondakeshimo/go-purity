// Package allowmethod exercises method-granularity user allow entries.
package allowmethod

import "purityfacts/dep"

//purity:pure
func CallsCalcAdd(a, b int) int { // want CallsCalcAdd:"pure 0 2"
	var c dep.Calc
	return c.Add(a, b)
}

//purity:pure
func CallsCalcMul(a, b int) int { // want CallsCalcMul:"pure 0 2"
	var c dep.Calc
	return c.Mul(a, b)
}
