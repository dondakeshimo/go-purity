// Package factapp consumes facts exported by factlib.
package factapp

import (
	"fmt"
	"hash/adler32"

	"purityfacts/factlib"
)

// CallsPure must be accepted: factlib.Pure is annotated and pure.
//
//purity:pure
func CallsPure(x int) int { // want CallsPure:"pure 0 3"
	return factlib.Pure(x)
}

// CallsImpure must be reported impure through the fact.
//
//purity:pure
func CallsImpure() { // want `function CallsImpure is impure: RCallsImpure \(purityfacts/factlib\.Impure\)` CallsImpure:"impure 0 3"
	factlib.Impure()
}

// CallsUnknown must be reported unknown through the fact.
//
//purity:pure
func CallsUnknown(b []byte) uint32 { // want `function CallsUnknown is unknown \(not provably pure\): RCallsUnknown \(purityfacts/factlib\.Unknown\)` CallsUnknown:"unknown 0 3"
	return factlib.Unknown(b)
}

// CallsPureMethod must be accepted: static method calls can use facts too.
//
//purity:pure
func CallsPureMethod() int { // want CallsPureMethod:"pure 0 3"
	var t factlib.T
	return t.PureMethod(2)
}

// CallsUnannotated must keep the old behavior for external functions without
// a fact.
//
//purity:pure
func CallsUnannotated(b []byte) uint32 { // want `function CallsUnannotated is unknown \(not provably pure\): RExternalUnmodeled \(hash/adler32\.Checksum\)` CallsUnannotated:"unknown 0 3"
	return adler32.Checksum(b)
}

// CallsCallback must remain unknown: open-world dynamic dispatch is not
// resolved by facts.
//
//purity:pure
func CallsCallback(f func() int) int { // want `function CallsCallback is unknown \(not provably pure\): RIndirectCall` CallsCallback:"unknown 0 3"
	return f()
}

// I is a local interface used for the dynamic-dispatch case.
type I interface {
	M() int
}

// CallsInterface must remain unknown for the same reason as CallsCallback.
//
//purity:pure
func CallsInterface(i I) int { // want `function CallsInterface is unknown \(not provably pure\): RIndirectCall` CallsInterface:"unknown 0 3"
	return i.M()
}

// CallsGeneric exercises a direct static call to an instantiated generic
// function. The instance's object is the origin declaration, so the origin's
// fact is reused.
//
//purity:pure
func CallsGeneric(x int) int { // want CallsGeneric:"pure 0 3"
	return factlib.Identity(x)
}

// CallsProvisional verifies that the provisional marker survives a fact.
//
//purity:pure
func CallsProvisional() int { // want `function CallsProvisional is impure \(provisional\): RCallsImpure \(purityfacts/factlib\.Provisional\).*\[provisional\]` CallsProvisional:"impure 0 3 true"
	return factlib.Provisional()
}

// double is a local pure callback used to discharge a cross-package
// conditional fact.
func double(x int) int {
	return x * 2
}

// CallsConditionalPure discharges factlib.Apply's condition with a local pure
// function.
//
//purity:pure
func CallsConditionalPure(xs []int) []int { // want CallsConditionalPure:"pure 0 3 false \\[\\]"
	return factlib.Apply(xs, double)
}

// CallsConditionalExternal uses another imported pure function as the
// callback; its fact proves it pure without conditions.
//
//purity:pure
func CallsConditionalExternal(xs []int) []int { // want CallsConditionalExternal:"pure 0 3 false \\[\\]"
	return factlib.Apply(xs, factlib.Pure)
}

// CallsConditionalClosure discharges the condition with a pure closure that
// captures only an immutable value.
//
//purity:pure
func CallsConditionalClosure(xs []int) []int { // want CallsConditionalClosure:"pure 0 3 false \\[\\]"
	k := 3
	return factlib.Apply(xs, func(x int) int { return x * k })
}

// CallsConditionalImpure must be rejected when the callback is impure.
//
//purity:pure
func CallsConditionalImpure(xs []int) []int { // want `function CallsConditionalImpure is impure: RCallsImpure` CallsConditionalImpure:"impure 0 3 false \\[\\]"
	return factlib.Apply(xs, func(x int) int {
		fmt.Println(x)
		return x
	})
}

// CallsConditionalUnknown cannot discharge the condition with an unconstrained
// callback parameter.
//
//purity:pure
func CallsConditionalUnknown(xs []int, f func(int) int) []int { // want `function CallsConditionalUnknown is unknown \(not provably pure\): RIndirectCall` CallsConditionalUnknown:"unknown 0 3 false \\[\\]"
	return factlib.Apply(xs, f)
}
