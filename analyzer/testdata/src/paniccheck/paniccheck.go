package paniccheck

// MustPositive is the issue #11 reproduction opted in per declaration.
//
//purity:pure allow=panic
func MustPositive(n int) int { // want MustPositive:"pure 0 false 3"
	if n <= 0 {
		panic("n must be positive")
	}
	return n
}

// PlainPanic is not opted in, so panic stays impure.
//
//purity:pure
func PlainPanic() { // want `function PlainPanic is impure: RPanic` PlainPanic:"impure 0 false 3"
	panic("x")
}

// RecoverStaysImpure verifies that allow=panic never exempts recover.
//
//purity:pure allow=panic
func RecoverStaysImpure() any { // want `function RecoverStaysImpure is impure: RRecover` RecoverStaysImpure:"impure 0 false 3"
	return recover()
}

// ClosurePanic verifies that the directive covers a closure nested in the
// annotated declaration.
//
//purity:pure allow=panic
func ClosurePanic(n int) int { // want ClosurePanic:"pure 0 false 3"
	assertPositive := func() {
		if n <= 0 {
			panic("n must be positive")
		}
	}
	assertPositive()
	return n
}
