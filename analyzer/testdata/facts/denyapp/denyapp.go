// Package denyapp exercises denying a function that is in the built-in
// allowlist. The diagnostic marks the assumption as user-supplied.
package denyapp

import "strings"

//purity:pure
func UsesUpper(s string) string { // want `function UsesUpper is impure: RCallsImpure \(strings\.ToUpper\).*\[user\]` UsesUpper:"impure 0 2"
	return strings.ToUpper(s)
}
