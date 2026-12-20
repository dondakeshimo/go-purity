// Package pkgfactlib is checked as a whole through its package doc directive.
//
//purity:pure
package pkgfactlib

import "fmt"

// Double is pure and its verdict is exported as a fact.
func Double(x int) int { // want Double:"pure 0 2"
	return x * 2
}

// Impure is impure and its verdict is exported as a fact.
func Impure() { // want `function Impure is impure: RCallsImpure \(fmt\.Println\)` Impure:"impure 0 2"
	fmt.Println("x")
}

// OptedOut has no fact because it explicitly opts out of the package directive.
//
//purity:impure
func OptedOut() {
	fmt.Println("x")
}
