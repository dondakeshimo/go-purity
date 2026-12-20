// Package factapp consumes facts exported by factlib.
package factapp

import (
	"hash/adler32"

	"purityfacts/factlib"
)

// CallsPure must be accepted: factlib.Pure is annotated and pure.
//
//purity:pure
func CallsPure(x int) int { // want CallsPure:"pure 0 false 3"
	return factlib.Pure(x)
}

// CallsMustPositive must be accepted: the callee's allow=panic directive makes
// its pure fact reusable without opting this caller in.
//
//purity:pure
func CallsMustPositive(n int) int { // want CallsMustPositive:"pure 0 false 3"
	return factlib.MustPositive(n)
}

// CallsImpure must be reported impure through the fact.
//
//purity:pure
func CallsImpure() { // want `function CallsImpure is impure: RCallsImpure \(purityfacts/factlib\.Impure\)` CallsImpure:"impure 0 false 3"
	factlib.Impure()
}

// CallsUnknown must be reported unknown through the fact.
//
//purity:pure
func CallsUnknown(b []byte) uint32 { // want `function CallsUnknown is unknown \(not provably pure\): RCallsUnknown \(purityfacts/factlib\.Unknown\)` CallsUnknown:"unknown 0 false 3"
	return factlib.Unknown(b)
}

// CallsPureMethod must be accepted: static method calls can use facts too.
//
//purity:pure
func CallsPureMethod() int { // want CallsPureMethod:"pure 0 false 3"
	var t factlib.T
	return t.PureMethod(2)
}

// CallsUnannotated must keep the old behavior for external functions without
// a fact.
//
//purity:pure
func CallsUnannotated(b []byte) uint32 { // want `function CallsUnannotated is unknown \(not provably pure\): RExternalUnmodeled \(hash/adler32\.Checksum\)` CallsUnannotated:"unknown 0 false 3"
	return adler32.Checksum(b)
}

// CallsCallback must remain unknown: open-world dynamic dispatch is not
// resolved by facts.
//
//purity:pure
func CallsCallback(f func() int) int { // want `function CallsCallback is unknown \(not provably pure\): RIndirectCall` CallsCallback:"unknown 0 false 3"
	return f()
}

// I is a local interface used for the dynamic-dispatch case.
type I interface {
	M() int
}

// CallsInterface must remain unknown for the same reason as CallsCallback.
//
//purity:pure
func CallsInterface(i I) int { // want `function CallsInterface is unknown \(not provably pure\): RIndirectCall` CallsInterface:"unknown 0 false 3"
	return i.M()
}

// CallsGeneric exercises a direct static call to an instantiated generic
// function. The instance's object is the origin declaration, so the origin's
// fact is reused.
//
//purity:pure
func CallsGeneric(x int) int { // want CallsGeneric:"pure 0 false 3"
	return factlib.Identity(x)
}

// CallsProvisional verifies that the provisional marker survives a fact.
//
//purity:pure
func CallsProvisional() int { // want `function CallsProvisional is impure \(provisional\): RCallsImpure \(purityfacts/factlib\.Provisional\).*\[provisional\]` CallsProvisional:"impure 0 false 3 true"
	return factlib.Provisional()
}
