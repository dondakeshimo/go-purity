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
const purityFactVersion = 2

// immutableFactVersion is the version of the ImmutableGlobalFact payload.
const immutableFactVersion = 1

// PurityFact records the core verdict for an annotated function so that it can
// be reused by packages that import it.
//
// The fact stores only the verdict, the policy it was computed under, and
// whether an impure verdict is provisional. It is not a user assertion: every
// field comes from the purity core. Values that cannot be encoded faithfully
// by gob (token.Position, *ssa.Function, ...) are deliberately excluded.
type PurityFact struct {
	Verdict     purity.Verdict
	Policy      purity.ReadPolicy
	Version     int
	Provisional bool //exhaustruct:optional
}

// AFact marks PurityFact as a go/analysis fact.
func (*PurityFact) AFact() {}

// ImmutableGlobalFact records that a package-level variable was declared with
// //purity:const and verified immutable in its declaring package. Other
// packages import it so that writes and address-taking of the variable can be
// reported instead of silently invalidating the declaration.
type ImmutableGlobalFact struct {
	Version int
}

// AFact marks ImmutableGlobalFact as a go/analysis fact.
func (*ImmutableGlobalFact) AFact() {}

// usable reports whether the fact was produced by a compatible analyzer
// version.
func (f *ImmutableGlobalFact) usable() bool {
	return f != nil && f.Version == immutableFactVersion
}

// usable reports whether the fact was produced by a compatible analyzer
// version under the same read policy. An incompatible fact is not reused,
// because a ReadWeak pure verdict may be impure under ReadStrict. The resolver
// reports such a fact as UNKNOWN instead of falling back to the coarse
// allowlist/denylist, so an annotated function is never silently reclassified.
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
func externalFactResolver(pass *analysis.Pass, policy purity.ReadPolicy) func(*ssa.Function) (purity.ExternalVerdict, bool) {
	return func(fn *ssa.Function) (purity.ExternalVerdict, bool) {
		obj, ok := fn.Object().(*types.Func)
		if !ok {
			return purity.ExternalVerdict{Verdict: purity.Unknown}, false
		}
		fact := new(PurityFact)
		if !pass.ImportObjectFact(obj, fact) {
			return purity.ExternalVerdict{Verdict: purity.Unknown}, false
		}
		if !fact.usable(policy) {
			// The function is annotated, but its fact is stale or was computed
			// under another policy. Keep the fact in charge and stay
			// conservative rather than consulting the coarse allowlist/denylist.
			return purity.ExternalVerdict{Verdict: purity.Unknown}, true
		}
		return purity.ExternalVerdict{Verdict: fact.Verdict, Provisional: fact.Provisional}, true
	}
}
