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
func Pure(x int) int { // want Pure:"pure 0 false 3"
	return x + 1
}

// Impure is exported as an impure fact.
//
//purity:pure
func Impure() { // want `function Impure is impure: RCallsImpure \(fmt\.Println\)` Impure:"impure 0 false 3"
	fmt.Println("x")
}

// Unknown is exported as an unknown fact.
//
//purity:pure
func Unknown(b []byte) uint32 { // want `function Unknown is unknown \(not provably pure\): RExternalUnmodeled` Unknown:"unknown 0 false 3"
	return adler32.Checksum(b)
}

// T exercises method facts.
type T struct{}

// PureMethod is exported as a pure method fact.
//
//purity:pure
func (T) PureMethod(x int) int { // want PureMethod:"pure 0 false 3"
	return x * 2
}

// Identity exercises a generic annotated function. The fact is keyed on the
// origin declaration.
//
//purity:pure
func Identity[T any](x T) T { // want Identity:"pure 0 false 3"
	return x
}

// MustPositive exports a pure fact through a per-declaration allow=panic
// directive.
//
//purity:pure allow=panic
func MustPositive(n int) int { // want MustPositive:"pure 0 false 3"
	if n <= 0 {
		panic("n must be positive")
	}
	return n
}

func getPtr() *int {
	return new(int)
}

// Provisional is exported as an impure, provisional fact.
//
//purity:pure
func Provisional() int { // want `function Provisional is impure \(provisional\): RStoreOther` Provisional:"impure 0 false 3 true"
	p := getPtr()
	*p = 1
	return *p
}
