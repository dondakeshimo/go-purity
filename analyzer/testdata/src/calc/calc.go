// Package calc is a domain calculation package whose functions are all
// expected to be pure by default.
//
//purity:pure
package calc

import (
	"fmt"
	"hash/adler32"
)

// Add is pure and is checked automatically through the package directive.
func Add(x int) int { // want Add:"pure 0 2"
	return x + 1
}

// Log is impure and is reported automatically through the package directive.
func Log(x int) { // want `function Log is impure: RCallsImpure \(fmt\.Println\)` Log:"impure 0 2"
	fmt.Println(x)
}

// Unknown depends on an unmodeled external function.
func Unknown(b []byte) uint32 { // want `function Unknown is unknown \(not provably pure\): RExternalUnmodeled` Unknown:"unknown 0 2"
	return adler32.Checksum(b)
}

// Report is an explicit exception: writing to stdout is intentional.
//
//purity:impure
func Report(x int) {
	fmt.Println(x)
}

// ReportInline documents its opt-out reason on the directive line.
//
//purity:impure writes diagnostics by design
func ReportInline() {
	fmt.Println("x")
}

// Explicit keeps working under a package directive and is checked once.
//
//purity:pure
func Explicit(x int) int { // want Explicit:"pure 0 2"
	return x * 2
}

// init is excluded from package-wide purity checking.
func init() {
	fmt.Println("init")
}

// Counter exercises methods under a package directive.
type Counter struct{}

// Clone is an automatically checked pure method.
func (Counter) Clone(x int) int { // want Clone:"pure 0 2"
	return x
}

// Reset is an automatically checked impure method.
func (*Counter) Reset(v *int) { // want `function Reset is impure: RStoreParam` Reset:"impure 0 2"
	*v = 0
}
