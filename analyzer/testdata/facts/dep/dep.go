// Package dep is deliberately left without //purity:pure directives to model
// an unannotated dependency (for example a third-party module).
package dep

// Add is unannotated.
func Add(a, b int) int { return a + b }

// Mul is unannotated.
func Mul(a, b int) int { return a * b }

// Calc exercises method-level user entries.
type Calc struct{}

// Add is unannotated.
func (Calc) Add(a, b int) int { return a + b }

// Mul is unannotated.
func (*Calc) Mul(a, b int) int { return a * b }
