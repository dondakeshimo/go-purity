package purity

import (
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// requirement records that fn must be provably pure for the enclosing function
// to be pure. It is used when a conditional callee receives a function value
// argument whose purity is only known after the fixed point.
type requirement struct {
	fn     *ssa.Function
	pos    token.Position
	detail string
}

// checkConditionalCall discharges the conditional purity assumptions of callee
// at one call site by checking every function-typed argument named by cond.
func (a *Analyzer) checkConditionalCall(callee *ssa.Function, cond []int, cc *ssa.CallCommon, pos token.Position, si *sharedInfo, info *funcInfo, enqueue func(*ssa.Function)) {
	for _, idx := range cond {
		arg, ok := callArgument(callee, idx, cc)
		if !ok {
			info.addReason(Reason{Code: RIndirectCall, Pos: pos, Detail: conditionDetail(callee, idx)})
			continue
		}
		a.checkConditionalArg(arg, pos, conditionDetail(callee, idx), si, info, enqueue)
	}
}

// callArgument returns the argument bound to SSA parameter idx of callee.
// Invoke-mode calls carry the receiver in cc.Value rather than cc.Args, while
// ordinary method calls include it as the first argument.
func callArgument(callee *ssa.Function, paramIdx int, cc *ssa.CallCommon) (ssa.Value, bool) {
	if paramIdx < 0 {
		return nil, false
	}
	if cc.IsInvoke() {
		// SSA parameter 0 is the receiver, which is not in cc.Args.
		if paramIdx == 0 {
			return nil, false
		}
		idx := paramIdx - 1
		if idx < len(cc.Args) {
			return cc.Args[idx], true
		}
		return nil, false
	}
	if paramIdx < len(cc.Args) {
		return cc.Args[paramIdx], true
	}
	return nil, false
}

func conditionDetail(callee *ssa.Function, idx int) string {
	if idx >= 0 && idx < len(callee.Params) {
		if name := callee.Params[idx].Name(); name != "" {
			return name
		}
	}
	return "callback"
}

// checkConditionalArg verifies that one callback argument satisfies a
// conditional purity requirement.
func (a *Analyzer) checkConditionalArg(arg ssa.Value, pos token.Position, detail string, si *sharedInfo, info *funcInfo, enqueue func(*ssa.Function)) {
	// Unwrap value-preserving conversions of function types.
	for {
		switch x := arg.(type) {
		case *ssa.ChangeType:
			arg = x.X
			continue
		case *ssa.Convert:
			arg = x.X
			continue
		}
		break
	}

	switch x := arg.(type) {
	case *ssa.Function:
		a.requirePureFunction(x, pos, detail, info, enqueue)
	case *ssa.MakeClosure:
		if !closureCapturesSafe(si, x) {
			info.addReason(Reason{Code: RIndirectCall, Pos: pos, Detail: detail})
			return
		}
		fn, ok := x.Fn.(*ssa.Function)
		if !ok || fn == nil {
			info.addReason(Reason{Code: RIndirectCall, Pos: pos, Detail: detail})
			return
		}
		a.requirePureFunction(fn, pos, detail, info, enqueue)
	case *ssa.Parameter:
		// Passing along a condition that the enclosing function itself assumes
		// is sound: the outer call site discharges it.
		if info.condParams[x] {
			return
		}
		info.addReason(Reason{Code: RIndirectCall, Pos: pos, Detail: detail})
	default:
		info.addReason(Reason{Code: RIndirectCall, Pos: pos, Detail: detail})
	}
}

// closureCapturesSafe reports whether a closure captures only immutable
// values. A closure that captures reference-typed or shared state is rejected
// as a condition argument even if its body happens to be pure.
func closureCapturesSafe(si *sharedInfo, c *ssa.MakeClosure) bool {
	for _, b := range c.Bindings {
		if !captureBindingSafe(si, c, b) {
			return false
		}
	}
	return true
}

func captureBindingSafe(si *sharedInfo, c *ssa.MakeClosure, b ssa.Value) bool {
	if b == nil {
		return false
	}
	if alloc, ok := b.(*ssa.Alloc); ok {
		return captureAllocSafe(si, c, alloc)
	}
	return !containsMutableReference(b.Type()) && !si.mayBeShared(b)
}

// captureAllocSafe accepts a captured local cell only when its element type is
// immutable, it is written at most once before the closure is formed, and the
// cell neither escapes nor is read from a mutable alias.
func captureAllocSafe(si *sharedInfo, c *ssa.MakeClosure, alloc *ssa.Alloc) bool {
	ptr, ok := types.Unalias(alloc.Type()).Underlying().(*types.Pointer)
	if !ok || containsMutableReference(ptr.Elem()) {
		return false
	}
	refs := alloc.Referrers()
	if refs == nil {
		return true
	}
	stores := 0
	for _, ref := range *refs {
		switch r := ref.(type) {
		case *ssa.Store:
			if r.Addr != alloc {
				return false
			}
			stores++
			if stores > 1 {
				return false
			}
			if r.Pos().IsValid() && c.Pos().IsValid() && r.Pos() > c.Pos() {
				return false
			}
			if containsMutableReference(r.Val.Type()) || si.mayBeShared(r.Val) {
				return false
			}
		case *ssa.UnOp:
			if r.Op != token.MUL || r.X != alloc {
				return false
			}
		case *ssa.MakeClosure, *ssa.DebugRef:
			// Capturing or debugging the cell does not mutate it.
		default:
			return false
		}
	}
	return true
}

// containsMutableReference reports whether values of t may alias mutable
// state. Strings and values composed solely of immutable fields are safe.
func containsMutableReference(t types.Type) bool {
	return containsMutableReferenceSeen(t, map[types.Type]bool{})
}

func containsMutableReferenceSeen(t types.Type, seen map[types.Type]bool) bool {
	if t == nil {
		return true
	}
	t = types.Unalias(t)
	if seen[t] {
		return false
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Kind() == types.UnsafePointer
	case *types.Pointer, *types.Slice, *types.Map, *types.Chan, *types.Interface, *types.Signature:
		return true
	case *types.Array:
		return containsMutableReferenceSeen(u.Elem(), seen)
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if containsMutableReferenceSeen(u.Field(i).Type(), seen) {
				return true
			}
		}
		return false
	default:
		return true
	}
}

// requirePureFunction records a dependency that fn must be pure, or rejects it
// immediately when no SSA body is available and the built-in classifiers do
// not prove it pure.
func (a *Analyzer) requirePureFunction(fn *ssa.Function, pos token.Position, detail string, info *funcInfo, enqueue func(*ssa.Function)) {
	if fn == nil {
		info.addReason(Reason{Code: RIndirectCall, Pos: pos, Detail: detail})
		return
	}
	if len(fn.Blocks) == 0 {
		v, _, cond := a.classifyExternal(fn)
		if v == Pure && len(cond) == 0 {
			return
		}
		if v == Impure {
			info.addReason(Reason{Code: RCallsImpure, Pos: pos, Detail: detail, Callee: fn})
			return
		}
		info.addReason(Reason{Code: RIndirectCall, Pos: pos, Detail: detail, Callee: fn})
		return
	}
	// A conditional function is only pure under assumptions that we cannot
	// discharge when it is invoked indirectly as a callback.
	if len(a.conditionalParams(fn)) > 0 {
		info.addReason(Reason{Code: RIndirectCall, Pos: pos, Detail: detail, Callee: fn})
		return
	}
	enqueue(fn)
	info.requirements = append(info.requirements, requirement{fn: fn, pos: pos, detail: detail})
}

// isSealedInterface reports whether dynamic dispatch through t is closed:
// either the interface has an unexported method (which prevents implementations
// outside its package) or it opted in via Config.SealedInterfaces.
func (a *Analyzer) isSealedInterface(t types.Type) bool {
	t = types.Unalias(t)
	if _, ok := t.(*types.TypeParam); ok {
		return false
	}
	if named, ok := t.(*types.Named); ok {
		if a.cfg.SealedInterfaces != nil && named.Obj() != nil && a.cfg.SealedInterfaces(named.Obj()) {
			return true
		}
	}
	iface, ok := t.Underlying().(*types.Interface)
	if !ok {
		return false
	}
	iface.Complete()
	if !iface.IsMethodSet() {
		return false
	}
	for i := 0; i < iface.NumMethods(); i++ {
		if !iface.Method(i).Exported() {
			return true
		}
	}
	return false
}
