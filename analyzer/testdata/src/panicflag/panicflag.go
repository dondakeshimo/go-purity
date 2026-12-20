package panicflag

// The -allow-panic flag allows panic for every analyzed function.
//
//purity:pure
func MustPositive(n int) int { // want MustPositive:"pure 0 true 3"
	if n <= 0 {
		panic("n must be positive")
	}
	return n
}

// Recover remains impure even with -allow-panic.
//
//purity:pure
func Recover() any { // want `function Recover is impure: RRecover` Recover:"impure 0 true 3"
	return recover()
}
