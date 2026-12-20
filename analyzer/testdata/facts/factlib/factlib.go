// Package factlib provides annotated functions whose verdicts are consumed by
// factapp through go/analysis facts.
package factlib

import (
	"fmt"
	"hash/adler32"
)

// Pure is exported as a pure fact.
//
//purity:pure
func Pure(x int) int { // want Pure:"pure 0 2"
	return x + 1
}

// Impure is exported as an impure fact.
//
//purity:pure
func Impure() { // want `function Impure is impure: RCallsImpure \(fmt\.Println\)` Impure:"impure 0 2"
	fmt.Println("x")
}

// Unknown is exported as an unknown fact.
//
//purity:pure
func Unknown(b []byte) uint32 { // want `function Unknown is unknown \(not provably pure\): RExternalUnmodeled` Unknown:"unknown 0 2"
	return adler32.Checksum(b)
}

// T exercises method facts.
type T struct{}

// PureMethod is exported as a pure method fact.
//
//purity:pure
func (T) PureMethod(x int) int { // want PureMethod:"pure 0 2"
	return x * 2
}

// Identity exercises a generic annotated function. The fact is keyed on the
// origin declaration.
//
//purity:pure
func Identity[T any](x T) T { // want Identity:"pure 0 2"
	return x
}

func getPtr() *int {
	return new(int)
}

// Provisional is exported as an impure, provisional fact.
//
//purity:pure
func Provisional() int { // want `function Provisional is impure \(provisional\): RStoreOther` Provisional:"impure 0 2 true"
	p := getPtr()
	*p = 1
	return *p
}

// Point is a simple value type for the immutable global fact test.
type Point struct{ X int }

// Origin is an exported immutable package-level variable. Its fact is reused
// by factapp for pure reads and by factbad to reject writes and address-taking.
//
//purity:const
var Origin = Point{X: 2} // want Origin:"1"
