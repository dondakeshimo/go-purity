// Package pkgfactapp consumes facts exported by pkgfactlib's package-wide
// purity directive.
package pkgfactapp

import "purityfacts/pkgfactlib"

// CallsDouble must be accepted through the package-level fact.
//
//purity:pure
func CallsDouble(x int) int { // want CallsDouble:"pure 0 2"
	return pkgfactlib.Double(x)
}

// CallsImpure must be reported impure through the package-level fact.
//
//purity:pure
func CallsImpure() { // want `function CallsImpure is impure: RCallsImpure \(purityfacts/pkgfactlib\.Impure\)` CallsImpure:"impure 0 2"
	pkgfactlib.Impure()
}

// CallsOptedOut verifies that an opted-out function publishes no fact and
// stays unmodeled when called from another package.
//
//purity:pure
func CallsOptedOut() { // want `function CallsOptedOut is unknown \(not provably pure\): RExternalUnmodeled \(purityfacts/pkgfactlib\.OptedOut\)` CallsOptedOut:"unknown 0 2"
	pkgfactlib.OptedOut()
}
