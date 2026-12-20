// Package analyzer provides the go/analysis frontend for go-purity.
//
// The analyzer only checks functions annotated with the
// "//purity:pure" directive (optionally with "allow=panic"). A function that
// the purity core cannot prove pure is reported as a diagnostic; functions
// without the directive are ignored.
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
	a.Flags.Bool("allow-panic", false, "treat panic as non-observable for purity (recover remains impure)")
	return a
}

// Analyzer is the default purity analyzer.
var Analyzer = New()

type target struct {
	decl       *ast.FuncDecl
	obj        *types.Func
	fn         *ssa.Function
	allowPanic bool
}

func run(pass *analysis.Pass) (any, error) {
	targets, err := collectTargets(pass)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, nil
	}

	funcs := make([]*ssa.Function, 0, len(targets))
	for _, t := range targets {
		funcs = append(funcs, t.fn)
	}

	cfg := purity.Config{ReadPolicy: purity.ReadWeak, OpenWorld: true}
	if strictEnabled(pass.Analyzer) {
		cfg.ReadPolicy = purity.ReadStrict
	}
	allowPanicFlag := allowPanicEnabled(pass.Analyzer)
	cfg.AllowPanic = allowPanicFlag
	allowPanicFuncs := map[*ssa.Function]bool{}
	for _, t := range targets {
		if t.allowPanic {
			allowPanicFuncs[t.fn] = true
		}
	}
	if len(allowPanicFuncs) > 0 {
		cfg.AllowPanicFor = func(fn *ssa.Function) bool {
			// A directive on a declaration also covers closures nested in its
			// body, whose panic still leaves through the annotated function.
			for f := fn; f != nil; f = f.Parent() {
				if allowPanicFuncs[f] {
					return true
				}
			}
			return false
		}
	}
	cfg.External = externalFactResolver(pass, cfg.ReadPolicy, allowPanicFlag)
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
			Verdict:     res.Verdict,
			Policy:      cfg.ReadPolicy,
			AllowPanic:  allowPanicFlag,
			Version:     purityFactVersion,
			Provisional: res.Provisional,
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
			found, allowPanic, err := parsePurityDirective(fd.Doc)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", pass.Fset.Position(fd.Name.Pos()), err)
			}
			if !found {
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
			targets = append(targets, target{decl: fd, obj: obj, fn: fn, allowPanic: allowPanic})
		}
	}
	return targets, nil
}

func ssaPkg(pass *analysis.Pass) *buildssa.SSA {
	return pass.ResultOf[buildssa.Analyzer].(*buildssa.SSA)
}

// parsePurityDirective looks for a purity directive in doc. It reports
// whether one was found, whether panic is allowed for the declaration, and
// rejects unknown arguments so a typo cannot silently opt a function out of
// checking.
func parsePurityDirective(doc *ast.CommentGroup) (found, allowPanic bool, err error) {
	if doc == nil {
		return false, false, nil
	}
	for _, comment := range doc.List {
		d, ok := ast.ParseDirective(comment.Slash, comment.Text)
		if !ok || d.Tool != directiveTool || d.Name != directiveName {
			continue
		}
		found = true
		args, err := d.ParseArgs()
		if err != nil {
			return false, false, err
		}
		for _, arg := range args {
			switch arg.Arg {
			case "allow=panic":
				allowPanic = true
			default:
				return false, false, fmt.Errorf("purity: unsupported %s argument %q (supported: allow=panic)", Directive, arg.Arg)
			}
		}
	}
	return found, allowPanic, nil
}

func strictEnabled(a *analysis.Analyzer) bool {
	return flagEnabled(a, "strict")
}

func allowPanicEnabled(a *analysis.Analyzer) bool {
	return flagEnabled(a, "allow-panic")
}

func flagEnabled(a *analysis.Analyzer, name string) bool {
	f := a.Flags.Lookup(name)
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
