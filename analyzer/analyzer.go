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
	a.Flags.String("config", "", "path to a YAML allow/deny config file")
	var allow, deny stringListFlag
	a.Flags.Var(&allow, "allow", "add a package, function, or method to the allowlist (repeatable)")
	a.Flags.Var(&deny, "deny", "add a package, function, or method to the denylist (repeatable)")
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
	allow, deny, err := userAllowDeny(pass.Analyzer)
	if err != nil {
		return nil, err
	}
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

	cfg := purity.Config{
		ReadPolicy: purity.ReadWeak,
		OpenWorld:  true,
		Allow:      allow,
		Deny:       deny,
	}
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
		// Export the core verdict for every annotated function, including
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

// collectTargets returns the marked functions in the package, in source order.
func collectTargets(pass *analysis.Pass) ([]target, error) {
	var targets []target
	for _, file := range pass.Files {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || !hasDirective(fd.Doc) {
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

func ssaPkg(pass *analysis.Pass) *buildssa.SSA {
	return pass.ResultOf[buildssa.Analyzer].(*buildssa.SSA)
}

func hasDirective(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	for _, comment := range doc.List {
		d, ok := ast.ParseDirective(comment.Slash, comment.Text)
		if !ok {
			continue
		}
		if d.Tool == directiveTool && d.Name == directiveName && d.Args == "" {
			return true
		}
	}
	return false
}

func strictEnabled(a *analysis.Analyzer) bool {
	f := a.Flags.Lookup("strict")
	return f != nil && f.Value.String() == "true"
}

// userAllowDeny merges the -config file with repeatable -allow/-deny flags.
func userAllowDeny(a *analysis.Analyzer) ([]string, []string, error) {
	configPath := ""
	if f := a.Flags.Lookup("config"); f != nil {
		configPath = f.Value.String()
	}
	cfg, err := loadUserConfig(configPath)
	if err != nil {
		return nil, nil, err
	}
	allow := append([]string(nil), cfg.Allow...)
	deny := append([]string(nil), cfg.Deny...)
	if f := a.Flags.Lookup("allow"); f != nil {
		if list, ok := f.Value.(*stringListFlag); ok {
			allow = append(allow, (*list)...)
		}
	}
	if f := a.Flags.Lookup("deny"); f != nil {
		if list, ok := f.Value.(*stringListFlag); ok {
			deny = append(deny, (*list)...)
		}
	}
	return allow, deny, nil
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
	if r.UserConfig {
		b.WriteString(" [user]")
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
