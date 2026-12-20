package purity

import (
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ssa"
)

// isImmutableGlobal reports whether g is listed in Config.ImmutableGlobals.
func (a *Analyzer) isImmutableGlobal(g *ssa.Global) bool {
	if len(a.cfg.ImmutableGlobals) == 0 || g == nil {
		return false
	}
	obj, ok := g.Object().(*types.Var)
	if !ok {
		return false
	}
	_, ok = a.cfg.ImmutableGlobals[obj]
	return ok
}

// globalReadInfo describes how an SSA value is derived from package-level
// variables. It is used to decide whether an operand is a read of an immutable
// global's own value (which is pure) or a read through a mutable reference
// obtained from that global (which remains RReadGlobal).
type globalReadInfo struct {
	rooted    bool // every contributing path starts at a package-level variable
	immutable bool // every contributing variable is in Config.ImmutableGlobals
	addr      bool // value is an address within the variable's storage
	loadedRef bool // value is a reference value read from the variable
	crossed   bool // path has read through a reference boundary
	name      string
}

type globalReadClassifier struct {
	isImmutable func(*ssa.Global) bool
	memo        map[ssa.Value]globalReadInfo
	visiting    map[ssa.Value]bool
}

func newGlobalReadClassifier(isImmutable func(*ssa.Global) bool) *globalReadClassifier {
	return &globalReadClassifier{
		isImmutable: isImmutable,
		memo:        map[ssa.Value]globalReadInfo{},
		visiting:    map[ssa.Value]bool{},
	}
}

func (c *globalReadClassifier) classify(v ssa.Value) globalReadInfo {
	if info, ok := c.memo[v]; ok {
		return info
	}
	if c.visiting[v] {
		return globalReadInfo{
			rooted:    false,
			immutable: false,
			addr:      false,
			loadedRef: false,
			crossed:   false,
			name:      "",
		}
	}
	c.visiting[v] = true
	info := c.compute(v)
	delete(c.visiting, v)
	c.memo[v] = info
	return info
}

func (c *globalReadClassifier) compute(v ssa.Value) globalReadInfo {
	switch x := v.(type) {
	case *ssa.Global:
		return globalReadInfo{
			rooted:    true,
			immutable: c.isImmutable(x),
			addr:      true,
			loadedRef: false,
			crossed:   false,
			name:      x.Name(),
		}
	case *ssa.UnOp:
		child := c.classify(x.X)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		if x.Op == token.MUL {
			if child.addr {
				return globalReadInfo{
					rooted:    true,
					immutable: child.immutable,
					addr:      false,
					loadedRef: isReferenceType(x.Type()),
					crossed:   child.crossed,
					name:      child.name,
				}
			}
			// Dereferencing a reference loaded from the variable reads
			// through that reference, not the variable itself.
			return globalReadInfo{
				rooted:    true,
				immutable: child.immutable,
				addr:      false,
				loadedRef: isReferenceType(x.Type()),
				crossed:   true,
				name:      child.name,
			}
		}
		if x.Op == token.ARROW {
			return globalReadInfo{
				rooted:    true,
				immutable: child.immutable,
				addr:      false,
				loadedRef: false,
				crossed:   true,
				name:      child.name,
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: isReferenceType(x.Type()),
			crossed:   child.crossed,
			name:      child.name,
		}
	case *ssa.FieldAddr:
		child := c.classify(x.X)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		if child.addr {
			return globalReadInfo{
				rooted:    true,
				immutable: child.immutable,
				addr:      true,
				loadedRef: false,
				crossed:   child.crossed,
				name:      child.name,
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: false,
			crossed:   true,
			name:      child.name,
		}
	case *ssa.IndexAddr:
		child := c.classify(x.X)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		if child.addr {
			return globalReadInfo{
				rooted:    true,
				immutable: child.immutable,
				addr:      true,
				loadedRef: false,
				crossed:   child.crossed,
				name:      child.name,
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: false,
			crossed:   true,
			name:      child.name,
		}
	case *ssa.Field:
		child := c.classify(x.X)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: isReferenceType(x.Type()),
			crossed:   child.crossed,
			name:      child.name,
		}
	case *ssa.Index:
		child := c.classify(x.X)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: isReferenceType(x.Type()),
			crossed:   child.crossed || child.loadedRef,
			name:      child.name,
		}
	case *ssa.Lookup:
		child := c.classify(x.X)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: isReferenceType(x.Type()),
			crossed:   child.crossed || child.loadedRef,
			name:      child.name,
		}
	case *ssa.Slice:
		child := c.classify(x.X)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		if isStringType(x.X.Type()) {
			return globalReadInfo{
				rooted:    true,
				immutable: child.immutable,
				addr:      false,
				loadedRef: false,
				crossed:   child.crossed,
				name:      child.name,
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: true,
			crossed:   true,
			name:      child.name,
		}
	case *ssa.Convert:
		return convertGlobalRead(c.classify(x.X), x.Type())
	case *ssa.ChangeType:
		return convertGlobalRead(c.classify(x.X), x.Type())
	case *ssa.MultiConvert:
		return convertGlobalRead(c.classify(x.X), x.Type())
	case *ssa.MakeInterface:
		child := c.classify(x.X)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: true,
			crossed:   child.crossed || child.addr,
			name:      child.name,
		}
	case *ssa.ChangeInterface:
		child := c.classify(x.X)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: true,
			crossed:   child.crossed,
			name:      child.name,
		}
	case *ssa.TypeAssert:
		child := c.classify(x.X)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: isReferenceType(x.Type()),
			crossed:   child.crossed || child.loadedRef,
			name:      child.name,
		}
	case *ssa.Extract:
		child := c.classify(x.Tuple)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: isReferenceType(x.Type()),
			crossed:   child.crossed || child.loadedRef,
			name:      child.name,
		}
	case *ssa.Range:
		child := c.classify(x.X)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: child.loadedRef,
			crossed:   child.crossed || child.loadedRef,
			name:      child.name,
		}
	case *ssa.Next:
		child := c.classify(x.Iter)
		if !child.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		return globalReadInfo{
			rooted:    true,
			immutable: child.immutable,
			addr:      false,
			loadedRef: isReferenceType(x.Type()),
			crossed:   child.crossed || child.loadedRef,
			name:      child.name,
		}
	case *ssa.Phi:
		return c.computePhi(x)
	default:
		return globalReadInfo{
			rooted:    false,
			immutable: false,
			addr:      false,
			loadedRef: false,
			crossed:   false,
			name:      "",
		}
	}
}

func convertGlobalRead(child globalReadInfo, resultType types.Type) globalReadInfo {
	if !child.rooted {
		return globalReadInfo{
			rooted:    false,
			immutable: false,
			addr:      false,
			loadedRef: false,
			crossed:   false,
			name:      "",
		}
	}
	out := globalReadInfo{
		rooted:    true,
		immutable: child.immutable,
		addr:      child.addr,
		loadedRef: child.loadedRef,
		crossed:   child.crossed,
		name:      child.name,
	}
	if !out.addr {
		out.loadedRef = isReferenceType(resultType)
	}
	return out
}

func (c *globalReadClassifier) computePhi(p *ssa.Phi) globalReadInfo {
	if len(p.Edges) == 0 {
		return globalReadInfo{
			rooted:    false,
			immutable: false,
			addr:      false,
			loadedRef: false,
			crossed:   false,
			name:      "",
		}
	}
	out := c.classify(p.Edges[0])
	if !out.rooted {
		return globalReadInfo{
			rooted:    false,
			immutable: false,
			addr:      false,
			loadedRef: false,
			crossed:   false,
			name:      "",
		}
	}
	for _, e := range p.Edges[1:] {
		info := c.classify(e)
		if !info.rooted {
			return globalReadInfo{
				rooted:    false,
				immutable: false,
				addr:      false,
				loadedRef: false,
				crossed:   false,
				name:      "",
			}
		}
		out.immutable = out.immutable && info.immutable
		out.addr = out.addr && info.addr
		out.loadedRef = out.loadedRef || info.loadedRef
		out.crossed = out.crossed || info.crossed
		if out.name != info.name {
			out.name = ""
		}
	}
	return out
}

// builtinReadsThroughReference reports whether instr is a builtin call that
// inspects state reachable through a reference value rather than the value
// itself. len of a map or channel reads the pointed-to header, which other
// code can mutate through another alias, so it is not a pure read of an
// immutable variable. len/cap of a slice only read the slice header, which is
// stored in the variable itself.
func builtinReadsThroughReference(instr ssa.Instruction, v ssa.Value) bool {
	call, ok := instr.(*ssa.Call)
	if !ok {
		return false
	}
	b, ok := call.Call.Value.(*ssa.Builtin)
	if !ok || (b.Name() != "len" && b.Name() != "cap") {
		return false
	}
	switch types.Unalias(v.Type()).Underlying().(type) {
	case *types.Map, *types.Chan:
		return true
	default:
		return false
	}
}

func isStringType(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Kind() == types.String
}

// isPureRead reports whether using operand idx of instr is a read of an
// immutable package-level variable's own value, as opposed to a write, an
// address escape, or a read through a reference obtained from the variable.
func (c *globalReadClassifier) isPureRead(instr ssa.Instruction, idx int, v ssa.Value) bool {
	info := c.classify(v)
	if !info.rooted || !info.immutable || info.crossed {
		return false
	}
	if !info.addr && !info.loadedRef {
		return true
	}
	if info.addr {
		switch ins := instr.(type) {
		case *ssa.UnOp:
			return ins.Op == token.MUL && idx == 0
		case *ssa.FieldAddr, *ssa.IndexAddr:
			return idx == 0
		default:
			return false
		}
	}
	// The operand is a reference value read from the immutable variable.
	// Using the reference value itself is safe; reading through it is not.
	if builtinReadsThroughReference(instr, v) {
		return false
	}
	switch ins := instr.(type) {
	case *ssa.UnOp:
		switch ins.Op {
		case token.MUL, token.ARROW:
			return idx != 0
		default:
			return true
		}
	case *ssa.FieldAddr, *ssa.IndexAddr, *ssa.Index, *ssa.Lookup, *ssa.Slice, *ssa.Range, *ssa.TypeAssert:
		return idx != 0
	default:
		return true
	}
}
