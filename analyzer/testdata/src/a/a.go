package a

import "fmt"

//purity:pure
func Pure(x int) int { // want Pure:"pure 0 false 3"
	return x + 1
}

//purity:pure
func Impure() { // want `function Impure is impure: RCallsImpure \(fmt\.Println\)` Impure:"impure 0 false 3"
	fmt.Println("x")
}

// A local pure function with the same signature must not make a callback
// argument look exhaustively resolved.
func localCallback() int {
	return 1
}

//purity:pure
func Unknown(f func() int) int { // want `function Unknown is unknown \(not provably pure\): RIndirectCall` Unknown:"unknown 0 false 3"
	return f()
}

//purity:pure
func PureFunction(x int) int { // want PureFunction:"pure 0 false 3"
	return x * 2
}

//purity:purex
func NearMissDirective() {
	fmt.Println("not checked")
}

var global int

//purity:pure
func ReadsGlobal(x int) int { // want `function ReadsGlobal is impure: RReadGlobal at` ReadsGlobal:"impure 0 false 3"
	return global + x
}

func Unmarked() {
	fmt.Println("not checked")
}

type T struct{}

//purity:pure
func (T) PureReceiver(x int) int { // want PureReceiver:"pure 0 false 3"
	return x * 2
}

//purity:pure
func (T) ImpureMethod() { // want `function ImpureMethod is impure: RCallsImpure` ImpureMethod:"impure 0 false 3"
	fmt.Println("x")
}

type I interface {
	M() int
}

func (T) M() int {
	return 1
}

// A local implementation must not make interface dispatch look exhaustively
// resolved when an external caller can pass another implementation.
//
//purity:pure
func InterfaceParam(i I) int { // want `function InterfaceParam is unknown \(not provably pure\): RIndirectCall` InterfaceParam:"unknown 0 false 3"
	return i.M()
}
