package a

import "fmt"

//purity:pure
func Pure(x int) int {
	return x + 1
}

//purity:pure
func Impure() { // want `function Impure is impure: RCallsImpure \(fmt\.Println\)`
	fmt.Println("x")
}

//purity:pure
func Unknown(f func() int) int { // want `function Unknown is unknown \(not provably pure\): RIndirectCall`
	return f()
}

//purity:pure
func PureFunction(x int) int {
	return x * 2
}

//purity:purex
func NearMissDirective() {
	fmt.Println("not checked")
}

var global int

//purity:pure
func ReadsGlobal(x int) int { // want `function ReadsGlobal is impure: RReadGlobal at`
	return global + x
}

func Unmarked() {
	fmt.Println("not checked")
}

type T struct{}

//purity:pure
func (T) PureReceiver(x int) int {
	return x * 2
}

//purity:pure
func (T) ImpureMethod() { // want `function ImpureMethod is impure: RCallsImpure`
	fmt.Println("x")
}
