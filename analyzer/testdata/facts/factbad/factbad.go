// Package factbad verifies that writes and address-taking of an imported
// immutable variable are reported even when this package has no //purity:pure
// functions of its own.
package factbad

import "purityfacts/factlib"

func BadWrite() {
	factlib.Origin = factlib.Point{X: 1} // want `write to immutable variable factlib\.Origin declared //purity:const at`
}

func BadAddress() *factlib.Point {
	return &factlib.Origin // want `address of immutable variable factlib\.Origin declared //purity:const is taken at`
}
