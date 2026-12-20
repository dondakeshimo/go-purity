package analyzer

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"sort"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/ssa"
)

// ConstDirective marks a package-level var declaration as immutable after
// package initialization. The analyzer verifies that the variable is never
// written and its address never escapes in the declaring package, and exports
// an ImmutableGlobalFact so other packages cannot write to it or take its
// address either.
const ConstDirective = "//purity:const"

// Parse the const directive once so a malformed constant fails fast instead
// of silently matching nothing.
var constDirectiveTool, constDirectiveName = func() (string, string) {
	d, ok := ast.ParseDirective(token.NoPos, ConstDirective)
	if !ok || d.Args != "" {
		panic(fmt.Sprintf("analyzer: invalid const directive %q", ConstDirective))
	}
	return d.Tool, d.Name
}()

type constVarTarget struct {
	obj  *types.Var
	name *ast.Ident
}

// collectConstVars returns the package-level variables annotated with
// //purity:const, in source order. The directive may be attached to the var
// GenDecl (applying to all specs) or to an individual ValueSpec in a var block.
func collectConstVars(pass *analysis.Pass) []constVarTarget {
	var targets []constVarTarget
	seen := map[*types.Var]bool{}
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			genAnnotated := hasConstDirective(gd.Doc)
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				if !genAnnotated && !hasConstDirective(vs.Doc) {
					continue
				}
				for _, name := range vs.Names {
					if name.Name == "_" {
						continue // blank identifier is not a readable variable
					}
					obj, ok := pass.TypesInfo.Defs[name].(*types.Var)
					if !ok || seen[obj] {
						continue
					}
					seen[obj] = true
					targets = append(targets, constVarTarget{obj: obj, name: name})
				}
			}
		}
	}
	return targets
}

func hasConstDirective(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	for _, comment := range doc.List {
		d, ok := ast.ParseDirective(comment.Slash, comment.Text)
		if !ok {
			continue
		}
		if d.Tool == constDirectiveTool && d.Name == constDirectiveName && d.Args == "" {
			return true
		}
	}
	return false
}

type globalUseKind uint8

const (
	globalUseWrite globalUseKind = iota
	globalUseAddress
)

type globalUse struct {
	obj  *types.Var
	pos  token.Pos
	kind globalUseKind
	fn   *ssa.Function
}

// packageFunctions returns every source function in the current package,
// including methods, init functions, package initializers, and nested
// closures, so that verification does not miss writes in unreachable
// functions.
func packageFunctions(pass *analysis.Pass) []*ssa.Function {
	spkg := ssaPkg(pass).Pkg
	seen := map[*ssa.Function]bool{}
	var fns []*ssa.Function
	var add func(*ssa.Function)
	add = func(fn *ssa.Function) {
		if fn == nil || seen[fn] {
			return
		}
		seen[fn] = true
		fns = append(fns, fn)
		for _, anon := range fn.AnonFuncs {
			add(anon)
		}
	}
	for _, m := range spkg.Members {
		if fn, ok := m.(*ssa.Function); ok {
			add(fn)
		}
	}
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			obj, ok := pass.TypesInfo.Defs[fd.Name].(*types.Func)
			if !ok {
				continue
			}
			add(spkg.Prog.FuncValue(obj))
		}
	}
	return fns
}

// isInitFunc reports whether fn is part of package initialization: the
// synthetic package initializer, a user init function, or a closure nested in
// one of them.
func isInitFunc(fn *ssa.Function) bool {
	for f := fn; f != nil; f = f.Parent() {
		if obj := f.Object(); obj != nil && obj.Name() == "init" {
			return true
		}
		name := f.Name()
		if name == "init" || strings.HasPrefix(name, "init#") {
			return true
		}
	}
	return false
}

// findGlobalUses scans every instruction in fns for writes to and address
// escapes of package-level variables accepted by match.
func findGlobalUses(fns []*ssa.Function, match func(*types.Var) bool) []globalUse {
	var uses []globalUse
	seen := map[struct {
		obj  *types.Var
		pos  token.Pos
		kind globalUseKind
	}]bool{}

	record := func(fn *ssa.Function, obj *types.Var, pos token.Pos, kind globalUseKind) {
		if obj == nil || !match(obj) {
			return
		}
		key := struct {
			obj  *types.Var
			pos  token.Pos
			kind globalUseKind
		}{obj: obj, pos: pos, kind: kind}
		if seen[key] {
			return
		}
		seen[key] = true
		uses = append(uses, globalUse{obj: obj, pos: pos, kind: kind, fn: fn})
	}

	for _, fn := range fns {
		for _, blk := range fn.Blocks {
			for _, instr := range blk.Instrs {
				recordWrites := func(v ssa.Value, pos token.Pos) {
					for g := range rootGlobals(v) {
						obj, ok := g.Object().(*types.Var)
						if !ok {
							continue
						}
						record(fn, obj, pos, globalUseWrite)
					}
				}

				switch ins := instr.(type) {
				case *ssa.Store:
					recordWrites(ins.Addr, ins.Pos())
				case *ssa.MapUpdate:
					recordWrites(ins.Map, ins.Pos())
				case *ssa.Call:
					if isMutatingBuiltin(ins.Call) {
						recordWrites(ins.Call.Args[0], ins.Pos())
					}
				case *ssa.Defer:
					if isMutatingBuiltin(ins.Call) {
						recordWrites(ins.Call.Args[0], ins.Pos())
					}
				case *ssa.Go:
					if isMutatingBuiltin(ins.Call) {
						recordWrites(ins.Call.Args[0], ins.Pos())
					}
				}

				for idx, op := range instr.Operands(nil) {
					if op == nil {
						continue
					}
					g, ok := addressGlobal(*op)
					if !ok {
						continue
					}
					if isSafeAddressUse(instr, idx) {
						continue
					}
					obj, ok := g.Object().(*types.Var)
					if !ok {
						continue
					}
					record(fn, obj, instr.Pos(), globalUseAddress)
				}
			}
		}
	}

	sort.Slice(uses, func(i, j int) bool {
		if uses[i].pos != uses[j].pos {
			return uses[i].pos < uses[j].pos
		}
		return uses[i].kind < uses[j].kind
	})
	return uses
}

func isMutatingBuiltin(cc ssa.CallCommon) bool {
	b, ok := cc.Value.(*ssa.Builtin)
	if !ok || len(cc.Args) == 0 {
		return false
	}
	switch b.Name() {
	case "append", "copy", "clear", "delete":
		return true
	default:
		return false
	}
}

// addressGlobal returns the global whose storage contains the address value v,
// following only address derivations within the variable (field/index
// addresses). A reference loaded from a global is not an address of that
// variable.
func addressGlobal(v ssa.Value) (*ssa.Global, bool) {
	switch x := v.(type) {
	case *ssa.Global:
		return x, true
	case *ssa.FieldAddr:
		return addressGlobal(x.X)
	case *ssa.IndexAddr:
		return addressGlobal(x.X)
	default:
		return nil, false
	}
}

// isSafeAddressUse reports whether using an address within a package variable
// at operand idx of instr stays a direct read, write, or sub-address
// derivation rather than letting the address escape.
func isSafeAddressUse(instr ssa.Instruction, idx int) bool {
	switch ins := instr.(type) {
	case *ssa.Store, *ssa.MapUpdate, *ssa.FieldAddr, *ssa.IndexAddr:
		return idx == 0
	case *ssa.UnOp:
		return ins.Op == token.MUL && idx == 0
	case *ssa.Call:
		return isSafeBuiltinOperand(ins.Call, idx)
	case *ssa.Defer:
		return isSafeBuiltinOperand(ins.Call, idx)
	case *ssa.Go:
		return isSafeBuiltinOperand(ins.Call, idx)
	default:
		return false
	}
}

// isSafeBuiltinOperand reports whether operand idx of a builtin call use (an
// address of) a package variable without letting it escape. Call operands
// start at index 1 (index 0 is the callee value), so the destination of
// append/copy/clear/delete is operand 1; addresses passed as source or
// appended values do escape and must be rejected.
func isSafeBuiltinOperand(cc ssa.CallCommon, idx int) bool {
	b, ok := cc.Value.(*ssa.Builtin)
	if !ok {
		return false
	}
	switch b.Name() {
	case "len", "cap", "min", "max", "complex", "real", "imag":
		return true
	case "append", "copy", "clear", "delete":
		return idx == 1
	default:
		return false
	}
}

// rootGlobals collects every package-level global that v may be rooted at,
// following the same derivations as the purity core's root classification.
func rootGlobals(v ssa.Value) map[*ssa.Global]bool {
	out := map[*ssa.Global]bool{}
	collectRootGlobals(v, out, map[ssa.Value]bool{})
	return out
}

func collectRootGlobals(v ssa.Value, out map[*ssa.Global]bool, seen map[ssa.Value]bool) {
	if v == nil || seen[v] {
		return
	}
	seen[v] = true
	switch x := v.(type) {
	case *ssa.Global:
		out[x] = true
	case *ssa.FieldAddr:
		collectRootGlobals(x.X, out, seen)
	case *ssa.IndexAddr:
		collectRootGlobals(x.X, out, seen)
	case *ssa.Field:
		collectRootGlobals(x.X, out, seen)
	case *ssa.Index:
		collectRootGlobals(x.X, out, seen)
	case *ssa.Lookup:
		collectRootGlobals(x.X, out, seen)
	case *ssa.Slice:
		collectRootGlobals(x.X, out, seen)
	case *ssa.UnOp:
		if x.Op == token.MUL {
			collectRootGlobals(x.X, out, seen)
		}
	case *ssa.Convert:
		collectRootGlobals(x.X, out, seen)
	case *ssa.ChangeType:
		collectRootGlobals(x.X, out, seen)
	case *ssa.MultiConvert:
		collectRootGlobals(x.X, out, seen)
	case *ssa.Extract:
		collectRootGlobals(x.Tuple, out, seen)
	case *ssa.Range:
		collectRootGlobals(x.X, out, seen)
	case *ssa.Next:
		collectRootGlobals(x.Iter, out, seen)
	case *ssa.Phi:
		for _, e := range x.Edges {
			collectRootGlobals(e, out, seen)
		}
	case *ssa.Call:
		if b, ok := x.Call.Value.(*ssa.Builtin); ok && b.Name() == "append" && len(x.Call.Args) > 0 {
			collectRootGlobals(x.Call.Args[0], out, seen)
		}
	}
}

// verifyConstVars verifies //purity:const declarations in the declaring
// package, reports diagnostics for invalid declarations, exports facts for
// valid ones, and returns the set of verified variables for the purity core.
func verifyConstVars(pass *analysis.Pass, funcs []*ssa.Function) map[*types.Var]struct{} {
	valid := map[*types.Var]struct{}{}
	targets := collectConstVars(pass)
	if len(targets) == 0 {
		return valid
	}
	candidates := make(map[*types.Var]bool, len(targets))
	for _, t := range targets {
		candidates[t.obj] = true
	}
	uses := findGlobalUses(funcs, func(obj *types.Var) bool {
		return candidates[obj]
	})
	firstViolation := map[*types.Var]globalUse{}
	for _, u := range uses {
		if u.kind == globalUseWrite && isInitFunc(u.fn) {
			continue
		}
		if _, ok := firstViolation[u.obj]; !ok {
			firstViolation[u.obj] = u
		}
	}
	for _, t := range targets {
		if u, ok := firstViolation[t.obj]; ok {
			pass.Report(analysis.Diagnostic{
				Pos:            t.name.Pos(),
				End:            t.name.End(),
				Category:       "const",
				Message:        constViolationMessage(t.name.Name, u, pass.Fset),
				URL:            "",
				SuggestedFixes: nil,
				Related:        nil,
			})
			continue
		}
		pass.ExportObjectFact(t.obj, &ImmutableGlobalFact{Version: immutableFactVersion})
		valid[t.obj] = struct{}{}
	}
	return valid
}

func constViolationMessage(name string, u globalUse, fset *token.FileSet) string {
	at := fset.Position(u.pos)
	if u.kind == globalUseWrite {
		return fmt.Sprintf("variable %s is declared %s but is written at %s", name, ConstDirective, at)
	}
	return fmt.Sprintf("variable %s is declared %s but its address is taken at %s", name, ConstDirective, at)
}

// collectImportedImmutableGlobals returns the imported package-level variables
// referenced by funcs that carry a usable ImmutableGlobalFact.
func collectImportedImmutableGlobals(pass *analysis.Pass, funcs []*ssa.Function) map[*types.Var]struct{} {
	out := map[*types.Var]struct{}{}
	cache := map[*types.Var]bool{}
	check := func(g *ssa.Global) {
		obj, ok := g.Object().(*types.Var)
		if !ok || obj.Pkg() == nil || obj.Pkg() == pass.Pkg {
			return
		}
		immutable, cached := cache[obj]
		if !cached {
			fact := new(ImmutableGlobalFact)
			immutable = pass.ImportObjectFact(obj, fact) && fact.usable()
			cache[obj] = immutable
		}
		if immutable {
			out[obj] = struct{}{}
		}
	}
	for _, fn := range funcs {
		for _, blk := range fn.Blocks {
			for _, instr := range blk.Instrs {
				for _, op := range instr.Operands(nil) {
					if op == nil {
						continue
					}
					if g, ok := (*op).(*ssa.Global); ok {
						check(g)
					}
				}
			}
		}
	}
	return out
}

// reportImportedImmutableGlobalUses reports writes to and address-taking of
// immutable variables imported from other packages through ImmutableGlobalFact.
func reportImportedImmutableGlobalUses(pass *analysis.Pass, funcs []*ssa.Function, imported map[*types.Var]struct{}) {
	uses := findGlobalUses(funcs, func(obj *types.Var) bool {
		_, ok := imported[obj]
		return ok
	})
	for _, u := range uses {
		at := pass.Fset.Position(u.pos)
		if u.kind == globalUseWrite {
			pass.Report(analysis.Diagnostic{
				Pos:            u.pos,
				End:            token.NoPos,
				Category:       "const",
				Message:        fmt.Sprintf("write to immutable variable %s.%s declared %s at %s", u.obj.Pkg().Name(), u.obj.Name(), ConstDirective, at),
				URL:            "",
				SuggestedFixes: nil,
				Related:        nil,
			})
			continue
		}
		pass.Report(analysis.Diagnostic{
			Pos:            u.pos,
			End:            token.NoPos,
			Category:       "const",
			Message:        fmt.Sprintf("address of immutable variable %s.%s declared %s is taken at %s", u.obj.Pkg().Name(), u.obj.Name(), ConstDirective, at),
			URL:            "",
			SuggestedFixes: nil,
			Related:        nil,
		})
	}
}
