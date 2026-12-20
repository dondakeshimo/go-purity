package analyzer

import (
	"bytes"
	"encoding/gob"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"testing"

	"github.com/dondakeshimo/go-purity/internal/testutil"
	"github.com/dondakeshimo/go-purity/purity"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestAnalyzer(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), Analyzer, "a")
}

func TestAnalyzerWeak(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), New(), "weak")
}

func TestAnalyzerPackageDirective(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), New(), "calc", "calcwithtest")
}

func TestAnalyzerStrict(t *testing.T) {
	a := New()
	if err := a.Flags.Set("strict", "true"); err != nil {
		t.Fatalf("set strict flag: %v", err)
	}
	analysistest.Run(t, analysistest.TestData(), a, "strict")
}

func TestAnalyzerFacts(t *testing.T) {
	// factlib runs first so its annotated verdicts are exported; factapp then
	// imports them for direct cross-package static calls. The testdata lives in
	// a nested module so the cross-package import also resolves for tools such
	// as gosec that load each directory directly.
	dir := filepath.Join(analysistest.TestData(), "facts")
	analysistest.Run(t, dir, New(), "./factlib", "./factapp", "./pkgfactlib", "./pkgfactapp")
}

func TestParseDirectives(t *testing.T) {
	cases := []struct {
		name       string
		src        string
		wantPure   bool
		wantImpure bool
	}{
		{"pure", "//purity:pure\nfunc f() {}\n", true, false},
		{"impure", "//purity:impure\nfunc f() {}\n", false, true},
		{"impure reason", "//purity:impure writes by design\nfunc f() {}\n", false, true},
		{"near miss", "//purity:purex\nfunc f() {}\n", false, false},
		{"pure with args", "//purity:pure because\nfunc f() {}\n", false, false},
		{"both", "//purity:pure\n//purity:impure\nfunc f() {}\n", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "test.go", "package test\n\n"+tc.src, parser.ParseComments)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			var doc *ast.CommentGroup
			for _, decl := range file.Decls {
				if fd, ok := decl.(*ast.FuncDecl); ok {
					doc = fd.Doc
					break
				}
			}
			pure, impure := parseDirectives(doc)
			if pure != tc.wantPure || impure != tc.wantImpure {
				t.Errorf("parseDirectives() = (%v, %v), want (%v, %v)", pure, impure, tc.wantPure, tc.wantImpure)
			}
		})
	}
}

func TestPackageDirective(t *testing.T) {
	parse := func(t *testing.T, fset *token.FileSet, name, src string) *ast.File {
		t.Helper()
		file, err := parser.ParseFile(fset, name, src, parser.ParseComments)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		return file
	}
	t.Run("package doc enables", func(t *testing.T) {
		fset := token.NewFileSet()
		file := parse(t, fset, "doc.go", "// Package p.\n//\n//purity:pure\npackage p\n")
		pass := &analysis.Pass{Fset: fset, Files: []*ast.File{file}}
		got, err := packageDirective(pass)
		if err != nil {
			t.Fatalf("packageDirective: %v", err)
		}
		if !got {
			t.Error("packageDirective = false, want true")
		}
	})
	t.Run("detached comment ignored", func(t *testing.T) {
		fset := token.NewFileSet()
		file := parse(t, fset, "doc.go", "//purity:pure\n\npackage p\n")
		pass := &analysis.Pass{Fset: fset, Files: []*ast.File{file}}
		got, err := packageDirective(pass)
		if err != nil {
			t.Fatalf("packageDirective: %v", err)
		}
		if got {
			t.Error("packageDirective = true for detached comment, want false")
		}
	})
	t.Run("test file ignored", func(t *testing.T) {
		fset := token.NewFileSet()
		file := parse(t, fset, "doc_test.go", "// Package p.\n//\n//purity:pure\npackage p\n")
		pass := &analysis.Pass{Fset: fset, Files: []*ast.File{file}}
		got, err := packageDirective(pass)
		if err != nil {
			t.Fatalf("packageDirective: %v", err)
		}
		if got {
			t.Error("packageDirective = true for a test file, want false")
		}
	})
	t.Run("package impure rejected", func(t *testing.T) {
		fset := token.NewFileSet()
		file := parse(t, fset, "doc.go", "//purity:impure\npackage p\n")
		pass := &analysis.Pass{Fset: fset, Files: []*ast.File{file}}
		if _, err := packageDirective(pass); err == nil {
			t.Error("packageDirective accepted package-level impure directive")
		}
	})
	t.Run("conflicting package directives rejected", func(t *testing.T) {
		fset := token.NewFileSet()
		a := parse(t, fset, "a.go", "//purity:pure\npackage p\n")
		b := parse(t, fset, "b.go", "//purity:impure\npackage p\n")
		pass := &analysis.Pass{Fset: fset, Files: []*ast.File{a, b}}
		if _, err := packageDirective(pass); err == nil {
			t.Error("packageDirective accepted conflicting package directives")
		}
	})
}

func TestPurityFactGob(t *testing.T) {
	want := &PurityFact{Verdict: purity.Impure, Policy: purity.ReadStrict, Version: purityFactVersion, Provisional: true}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(want); err != nil {
		t.Fatalf("encode fact: %v", err)
	}
	var got PurityFact
	if err := gob.NewDecoder(&buf).Decode(&got); err != nil {
		t.Fatalf("decode fact: %v", err)
	}
	if got != *want {
		t.Fatalf("decoded fact = %+v, want %+v", got, *want)
	}
}

func TestPurityFactUsable(t *testing.T) {
	fact := &PurityFact{Verdict: purity.Pure, Policy: purity.ReadWeak, Version: purityFactVersion}
	if !fact.usable(purity.ReadWeak) {
		t.Error("matching policy and version should be usable")
	}
	if fact.usable(purity.ReadStrict) {
		t.Error("a ReadWeak fact must not be reused under ReadStrict")
	}
	fact.Version++
	if fact.usable(purity.ReadWeak) {
		t.Error("a stale fact version must not be usable")
	}
	var nilFact *PurityFact
	if nilFact.usable(purity.ReadWeak) {
		t.Error("a nil fact must not be usable")
	}
}

func TestExternalFactResolver(t *testing.T) {
	_, fns := testutil.Build(t, "package test\nfunc f() {}", "f")
	fn := fns[0]
	obj, ok := fn.Object().(*types.Func)
	if !ok {
		t.Fatalf("SSA function object = %T, want *types.Func", fn.Object())
	}

	t.Run("compatible fact", func(t *testing.T) {
		pass := &analysis.Pass{
			ImportObjectFact: func(got types.Object, fact analysis.Fact) bool {
				if got != obj {
					t.Errorf("ImportObjectFact object = %v, want %v", got, obj)
				}
				pf, ok := fact.(*PurityFact)
				if !ok {
					t.Fatalf("fact type = %T, want *PurityFact", fact)
				}
				*pf = PurityFact{
					Verdict:     purity.Impure,
					Policy:      purity.ReadWeak,
					Version:     purityFactVersion,
					Provisional: true,
				}
				return true
			},
		}
		got, ok := externalFactResolver(pass, purity.ReadWeak)(fn)
		if !ok {
			t.Fatal("resolver declined a compatible fact")
		}
		if got.Verdict != purity.Impure || !got.Provisional {
			t.Fatalf("resolved verdict = %+v, want Impure/provisional", got)
		}
	})

	t.Run("incompatible fact stays unknown", func(t *testing.T) {
		pass := &analysis.Pass{
			ImportObjectFact: func(types.Object, analysis.Fact) bool {
				return true // leave the zero-value fact (Pure/ReadWeak/0)
			},
		}
		got, ok := externalFactResolver(pass, purity.ReadWeak)(fn)
		if !ok {
			t.Fatal("resolver declined a present fact")
		}
		if got.Verdict != purity.Unknown {
			t.Fatalf("resolved verdict = %+v, want Unknown", got)
		}
	})

	t.Run("absent fact declines", func(t *testing.T) {
		pass := &analysis.Pass{
			ImportObjectFact: func(types.Object, analysis.Fact) bool { return false },
		}
		if got, ok := externalFactResolver(pass, purity.ReadWeak)(fn); ok {
			t.Fatalf("resolver accepted an absent fact: %+v", got)
		}
	})
}
