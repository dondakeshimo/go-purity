// Package analyzer provides the go/analysis frontend for go-purity.
//
// The analyzer checks functions annotated with the "//purity:pure"
// directive. Placing the directive in a package doc comment instead applies
// it to every function and method declared in the package (excluding
// _test.go files and init). Individual functions can opt out of a
// package-level directive with "//purity:impure". A function that the purity
// core cannot prove pure is reported as a diagnostic; functions outside the
// directive scope are ignored.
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
// declaration. In a package doc comment it requests a purity check for every
// function and method declared in the package.
const Directive = "//purity:pure"

// ImpureDirective opts a function out of a package-level purity check. It is
// meant to make intentional exceptions explicit and greppable; an explanation
// can follow as directive arguments or in an adjacent comment.
const ImpureDirective = "//purity:impure"

// Parse the public directives once so a malformed constant fails fast instead
// of silently matching nothing.
var (
	directiveTool, directiveName = parseDirectiveConstant(Directive)
	impureTool, impureName       = parseDirectiveConstant(ImpureDirective)
)

func parseDirectiveConstant(s string) (string, string) {
	d, ok := ast.ParseDirective(token.NoPos, s)
	if !ok || d.Args != "" {
		panic(fmt.Sprintf("analyzer: invalid purity directive %q", s))
	}
	return d.Tool, d.Name
}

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
	decl *ast.FuncDecl
	obj  *types.Func
	fn   *ssa.Function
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
	cfg.External = externalFactResolver(pass, cfg.ReadPolicy)
	report, err := purity.New(cfg).Analyze(ssaPkg(pass).Pkg.Prog, funcs)
	if err != nil {
		return nil, err
	}

	for _, t := range targets {
		res := report.Results[t.fn]
		if res == nil {
			return nil, fmt.Errorf("purity: no result for %s", t.decl.Name.Name)
		}
		// Export the core verdict for every target function, including
		// impure and unknown results. Consumers use the fact as a propagated
		// analysis result, not as proof that the declaration is correct.
		pass.ExportObjectFact(t.obj, &PurityFact{
			Verdict:     res.Verdict,
			Policy:      cfg.ReadPolicy,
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

// collectTargets returns the target functions in the package, in source order.
// A function is a target when it has its own //purity:pure directive or is
// covered by a package-level directive and not opted out with //purity:impure.
func collectTargets(pass *analysis.Pass) ([]target, error) {
	pkgPure, err := packageDirective(pass)
	if err != nil {
		return nil, err
	}
	var targets []target
	for _, file := range pass.Files {
		testFile := isTestFile(pass, file)
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			pure, impure := parseDirectives(fd.Doc)
			if pure && impure {
				return nil, fmt.Errorf("purity: conflicting %s and %s directives on %s", Directive, ImpureDirective, fd.Name.Name)
			}
			if impure {
				continue
			}
			// A package-level directive covers non-test declarations, except
			// init and blank functions which cannot be checked meaningfully
			// as regular pure functions.
			covered := pkgPure && !testFile && fd.Name.Name != "init" && fd.Name.Name != "_"
			if !pure && !covered {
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
			targets = append(targets, target{decl: fd, obj: obj, fn: fn})
		}
	}
	return targets, nil
}

// packageDirective reports whether any non-test file's package doc comment
// contains //purity:pure.
func packageDirective(pass *analysis.Pass) (bool, error) {
	enabled := false
	for _, file := range pass.Files {
		if isTestFile(pass, file) {
			continue
		}
		pure, impure := parseDirectives(file.Doc)
		if pure && impure {
			return false, fmt.Errorf("purity: conflicting %s and %s directives in package doc comment", Directive, ImpureDirective)
		}
		if impure {
			return false, fmt.Errorf("purity: %s is not valid in a package doc comment", ImpureDirective)
		}
		if pure {
			enabled = true
		}
	}
	return enabled, nil
}

// isTestFile reports whether file is a Go test file, which is excluded from
// package-wide directives.
func isTestFile(pass *analysis.Pass, file *ast.File) bool {
	return strings.HasSuffix(pass.Fset.Position(file.Pos()).Filename, "_test.go")
}

func ssaPkg(pass *analysis.Pass) *buildssa.SSA {
	return pass.ResultOf[buildssa.Analyzer].(*buildssa.SSA)
}

// parseDirectives reports whether doc contains the purity directives. The
// pure directive takes no arguments; the impure directive accepts optional
// arguments as a human-readable reason.
func parseDirectives(doc *ast.CommentGroup) (pure, impure bool) {
	if doc == nil {
		return false, false
	}
	for _, comment := range doc.List {
		d, ok := ast.ParseDirective(comment.Slash, comment.Text)
		if !ok {
			continue
		}
		if d.Tool == directiveTool && d.Name == directiveName && d.Args == "" {
			pure = true
		}
		if d.Tool == impureTool && d.Name == impureName {
			impure = true
		}
	}
	return pure, impure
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
