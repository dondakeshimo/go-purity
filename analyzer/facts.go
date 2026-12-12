package analyzer

import (
	"go/types"

	"github.com/dondakeshimo/go-purity/purity"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/ssa"
)

// purityFactVersion is the version of the PurityFact payload. Bump it whenever
// the meaning of a fact changes so that stale facts from a previous analyzer
// version are not reused.
const purityFactVersion = 1

// PurityFact records the core verdict for an annotated function so that it can
// be reused by packages that import it.
//
// The fact stores only the verdict and the policy it was computed under. It is
// not a user assertion: every field comes from the purity core. Values that
// cannot be encoded faithfully by gob (token.Position, *ssa.Function, ...) are
// deliberately excluded.
type PurityFact struct {
	Verdict purity.Verdict
	Policy  purity.ReadPolicy
	Version int
}

// AFact marks PurityFact as a go/analysis fact.
func (*PurityFact) AFact() {}

// usable reports whether the fact was produced by a compatible analyzer
// version under the same read policy. A mismatched fact is ignored rather than
// reinterpreted, because a ReadWeak pure verdict may be impure under
// ReadStrict.
func (f *PurityFact) usable(policy purity.ReadPolicy) bool {
	return f != nil && f.Version == purityFactVersion && f.Policy == policy
}

// externalFactResolver returns a purity.Config.External callback that imports
// the fact exported for an annotated function in a dependency.
//
// ssa.Function.Object returns the declared *types.Func. Generic instances keep
// the origin declaration's object, so facts are keyed on the origin and need
// no per-instantiation variant. Functions without an object (closures,
// synthetic wrappers) are left to the normal external classification.
func externalFactResolver(pass *analysis.Pass, policy purity.ReadPolicy) func(*ssa.Function) (purity.Verdict, bool) {
	return func(fn *ssa.Function) (purity.Verdict, bool) {
		obj, ok := fn.Object().(*types.Func)
		if !ok {
			return purity.Unknown, false
		}
		fact := new(PurityFact)
		if !pass.ImportObjectFact(obj, fact) {
			return purity.Unknown, false
		}
		if !fact.usable(policy) {
			return purity.Unknown, false
		}
		return fact.Verdict, true
	}
}
