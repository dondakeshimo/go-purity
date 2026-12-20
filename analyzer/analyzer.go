// Package analyzer provides the go/analysis frontend for go-purity.
//
// The analyzer only checks functions annotated with the
// "//purity:pure" directive. A function that the purity core cannot
// prove pure is reported as a diagnostic; functions without the directive
// are ignored.
package analyzer

import (
	"flag"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"github.com/dondakeshimo/go-purity/purity"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/buildssa"
	"golang.org/x/tools/go/ssa"
)

// Directive requests a purity check for the immediately following function
// declaration.
const Directive = "//purity:pure"

// Parse the public directive once so a malformed constant fails fast instead
// of silently matching nothing.
var directiveTool, directiveName = func() (string, string) {
	d, ok := ast.ParseDirective(token.NoPos, Directive)
	if !ok || d.Args != "" {
		panic(fmt.Sprintf("analyzer: invalid purity directive %q", Directive))
	}
	return d.Tool, d.Name
}()

// New returns a new purity analyzer. Each call returns an independent
// Analyzer with its own flag set.
func New() *analysis.Analyzer {
	a := &analysis.Analyzer{
		Name:             "purity",
		Doc:              "check that functions marked with " + Directive + " are pure",
		URL:              "https://github.com/dondakeshimo/go-purity",
		Flags:            flag.FlagSet{Usage: nil},
		Run:              run,
		RunDespiteErrors: false,
		Requires:         []*analysis.Analyzer{buildssa.Analyzer},
		ResultType:       nil,
		FactTypes:        []analysis.Fact{new(PurityFact)},
	}
	a.Flags.Bool("strict", false, "use the strict read policy (reads through pointer, slice, or map arguments are impure)")
	return a
}

// Analyzer is the default purity analyzer.
var Analyzer = New()

type target struct {
	decl              *ast.FuncDecl
	obj               *types.Func
	fn                *ssa.Function
	conditionalParams []int //exhaustruct:optional
}

func run(pass *analysis.Pass) (any, error) {
	targets, err := collectTargets(pass)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, nil
	}
	sealed, err := collectSealedInterfaces(pass)
	if err != nil {
		return nil, err
	}

	funcs := make([]*ssa.Function, 0, len(targets))
	condParams := make(map[*ssa.Function][]int, len(targets))
	for _, t := range targets {
		funcs = append(funcs, t.fn)
		if len(t.conditionalParams) > 0 {
			condParams[t.fn] = t.conditionalParams
		}
	}

	cfg := purity.Config{ReadPolicy: purity.ReadWeak, OpenWorld: true}
	if strictEnabled(pass.Analyzer) {
		cfg.ReadPolicy = purity.ReadStrict
	}
	cfg.External = externalFactResolver(pass, cfg.ReadPolicy)
	if len(condParams) > 0 {
		cfg.ConditionalParams = func(fn *ssa.Function) []int {
			return condParams[fn]
		}
	}
	if len(sealed) > 0 {
		cfg.SealedInterfaces = func(tn *types.TypeName) bool {
			return sealed[tn]
		}
	}
	report, err := purity.New(cfg).Analyze(ssaPkg(pass).Pkg.Prog, funcs)
	if err != nil {
		return nil, err
	}

	for _, t := range targets {
		res := report.Results[t.fn]
		if res == nil {
			return nil, fmt.Errorf("purity: no result for %s", t.decl.Name.Name)
		}
		// Export the core verdict for every annotated function, including
		// impure and unknown results. Consumers use the fact as a propagated
		// analysis result, not as proof that the declaration is correct.
		pass.ExportObjectFact(t.obj, &PurityFact{
			Verdict:           res.Verdict,
			Policy:            cfg.ReadPolicy,
			Version:           purityFactVersion,
			Provisional:       res.Provisional,
			ConditionalParams: t.conditionalParams,
		})
		if res.Verdict == purity.Pure {
			continue
		}
		pass.Report(analysis.Diagnostic{
			Pos:            t.decl.Name.Pos(),
			End:            t.decl.Name.End(),
			Category:       res.Verdict.String(),
			Message:        diagnosticMessage(t.decl.Name.Name, res),
			URL:            "",
			SuggestedFixes: nil,
			Related:        nil,
		})
	}
	return nil, nil
}

// collectTargets returns the marked functions in the package, in source order.
func collectTargets(pass *analysis.Pass) ([]target, error) {
	var targets []target
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			condNames, marked, err := parsePureDirective(fd.Doc)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", pass.Fset.Position(fd.Name.Pos()), err)
			}
			if !marked {
				continue
			}
			obj, ok := pass.TypesInfo.Defs[fd.Name].(*types.Func)
			if !ok {
				continue
			}
			fn := ssaPkg(pass).Pkg.Prog.FuncValue(obj)
			if fn == nil {
				return nil, fmt.Errorf("purity: no SSA function for %s", fd.Name.Name)
			}
			indices, err := conditionalParamIndices(pass, fd, fn, condNames)
			if err != nil {
				return nil, err
			}
			targets = append(targets, target{
				decl:              fd,
				obj:               obj,
				fn:                fn,
				conditionalParams: indices,
			})
		}
	}
	return targets, nil
}

func ssaPkg(pass *analysis.Pass) *buildssa.SSA {
	return pass.ResultOf[buildssa.Analyzer].(*buildssa.SSA)
}

// parsePureDirective looks for //purity:pure, optionally with
// if=<param>[,<param>...] conditions. Unknown or malformed arguments are
// reported as an error so a typo cannot silently skip checking a function.
func parsePureDirective(doc *ast.CommentGroup) (condNames []string, marked bool, err error) {
	if doc == nil {
		return nil, false, nil
	}
	for _, comment := range doc.List {
		d, ok := ast.ParseDirective(comment.Slash, comment.Text)
		if !ok || d.Tool != directiveTool || d.Name != directiveName {
			continue
		}
		args := strings.TrimSpace(d.Args)
		if args == "" {
			return nil, true, nil
		}
		var names []string
		for _, field := range strings.Fields(args) {
			rest, ok := strings.CutPrefix(field, "if=")
			if !ok {
				return nil, false, fmt.Errorf("purity: unsupported %s argument %q (supported: if=<param>[,<param>...])", Directive, field)
			}
			for _, name := range strings.Split(rest, ",") {
				name = strings.TrimSpace(name)
				if name == "" {
					return nil, false, fmt.Errorf("purity: empty parameter name in %s argument %q", Directive, field)
				}
				names = append(names, name)
			}
		}
		return names, true, nil
	}
	return nil, false, nil
}

// conditionalParamIndices maps directive parameter names to SSA parameter
// indices (including a method receiver when present) and checks that each
// named parameter is function-typed.
func conditionalParamIndices(pass *analysis.Pass, fd *ast.FuncDecl, fn *ssa.Function, names []string) ([]int, error) {
	if len(names) == 0 {
		return nil, nil
	}
	type paramInfo struct {
		ordinal int
		typ     types.Type
	}
	params := make(map[string]paramInfo, len(names))
	ordinal := 0
	for _, field := range fd.Type.Params.List {
		if len(field.Names) == 0 {
			ordinal++
			continue
		}
		for _, ident := range field.Names {
			var typ types.Type
			if obj, ok := pass.TypesInfo.Defs[ident].(*types.Var); ok {
				typ = obj.Type()
			}
			params[ident.Name] = paramInfo{ordinal: ordinal, typ: typ}
			ordinal++
		}
	}
	recvOffset := 0
	if fd.Recv != nil {
		recvOffset = 1
	}
	seen := make(map[int]bool, len(names))
	indices := make([]int, 0, len(names))
	for _, name := range names {
		info, ok := params[name]
		if !ok {
			return nil, fmt.Errorf("purity: %s: conditional parameter %q not found", fd.Name.Name, name)
		}
		if _, ok := info.typ.Underlying().(*types.Signature); !ok {
			return nil, fmt.Errorf("purity: %s: conditional parameter %q is not function-typed", fd.Name.Name, name)
		}
		idx := recvOffset + info.ordinal
		if idx >= len(fn.Params) {
			return nil, fmt.Errorf("purity: %s: no SSA parameter for %q", fd.Name.Name, name)
		}
		if !seen[idx] {
			seen[idx] = true
			indices = append(indices, idx)
		}
	}
	return indices, nil
}

// collectSealedInterfaces returns named interface types opted in with
// //purity:sealed. Interfaces with an unexported method are detected by the
// core without a directive.
func collectSealedInterfaces(pass *analysis.Pass) (map[*types.TypeName]bool, error) {
	sealed := map[*types.TypeName]bool{}
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				if !hasSealedDirective(gd.Doc) && !hasSealedDirective(ts.Doc) {
					continue
				}
				obj, ok := pass.TypesInfo.Defs[ts.Name].(*types.TypeName)
				if !ok {
					continue
				}
				if _, ok := obj.Type().Underlying().(*types.Interface); !ok {
					return nil, fmt.Errorf("purity: //purity:sealed on non-interface type %s", ts.Name.Name)
				}
				sealed[obj] = true
			}
		}
	}
	return sealed, nil
}

func hasSealedDirective(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	for _, comment := range doc.List {
		d, ok := ast.ParseDirective(comment.Slash, comment.Text)
		if !ok {
			continue
		}
		if d.Tool == directiveTool && d.Name == "sealed" && strings.TrimSpace(d.Args) == "" {
			return true
		}
	}
	return false
}

func strictEnabled(a *analysis.Analyzer) bool {
	f := a.Flags.Lookup("strict")
	return f != nil && f.Value.String() == "true"
}

func diagnosticMessage(name string, res *purity.Result) string {
	verdict := res.Verdict.String()
	if res.Verdict == purity.Unknown {
		verdict = "unknown (not provably pure)"
	}
	if res.Provisional {
		verdict += " (provisional)"
	}

	reasons := make([]string, 0, len(res.Reasons))
	for _, r := range res.Reasons {
		reasons = append(reasons, formatReason(r))
	}
	if len(reasons) == 0 {
		return fmt.Sprintf("function %s is %s", name, verdict)
	}
	return fmt.Sprintf("function %s is %s: %s", name, verdict, strings.Join(reasons, "; "))
}

func formatReason(r purity.Reason) string {
	var b strings.Builder
	b.WriteString(r.Code.String())
	// The core stores raw SSA value names (t0, t7, ...) in Detail for memory
	// and channel operations. Only call-related details are source names that
	// are meaningful to users.
	if detail := reasonDetail(r); detail != "" {
		b.WriteString(" (")
		b.WriteString(detail)
		b.WriteByte(')')
	}
	if r.Pos.IsValid() {
		fmt.Fprintf(&b, " at %d:%d", r.Pos.Line, r.Pos.Column)
	}
	if r.Provisional {
		b.WriteString(" [provisional]")
	}
	return b.String()
}

func reasonDetail(r purity.Reason) string {
	//nolint:exhaustive // only call-related reasons carry a user-facing name.
	switch r.Code {
	case purity.RCallsImpure, purity.RCallsUnknown, purity.RDefer, purity.RIndirectCall, purity.RExternalUnmodeled:
		return r.Detail
	default:
		return ""
	}
}
