package analyzer

import (
	"bytes"
	"encoding/gob"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dondakeshimo/go-purity/internal/testutil"
	"github.com/dondakeshimo/go-purity/purity"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestAnalyzer(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), Analyzer, "a")
}

func TestAnalyzerIndirect(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), New(), "indirect")
}

func TestAnalyzerWeak(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), New(), "weak")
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
	analysistest.Run(t, dir, New(), "./factlib", "./factapp")
}

func TestParsePureDirective(t *testing.T) {
	parseDoc := func(t *testing.T, src string) *ast.CommentGroup {
		t.Helper()
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "test.go", "package test\n\n"+src+"\nfunc f() {}\n", parser.ParseComments)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		return file.Decls[0].(*ast.FuncDecl).Doc
	}
	cases := []struct {
		name       string
		src        string
		wantMarked bool
		wantCond   []string
		wantErr    string
	}{
		{name: "plain", src: "//purity:pure", wantMarked: true},
		{name: "single condition", src: "//purity:pure if=f", wantMarked: true, wantCond: []string{"f"}},
		{name: "multiple conditions", src: "//purity:pure if=f,g", wantMarked: true, wantCond: []string{"f", "g"}},
		{name: "not a purity directive", src: "//purity:sealed", wantMarked: false},
		{name: "unsupported argument", src: "//purity:pure allow=panic", wantErr: "unsupported"},
		{name: "malformed argument", src: "//purity:pure because", wantErr: "unsupported"},
		{name: "empty parameter", src: "//purity:pure if=f,", wantErr: "empty parameter"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cond, marked, err := parsePureDirective(parseDoc(t, tc.src))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("parsePureDirective() error = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parsePureDirective() error = %v", err)
			}
			if marked != tc.wantMarked {
				t.Errorf("marked = %v, want %v", marked, tc.wantMarked)
			}
			if len(cond) != len(tc.wantCond) {
				t.Fatalf("cond = %v, want %v", cond, tc.wantCond)
			}
			for i := range cond {
				if cond[i] != tc.wantCond[i] {
					t.Errorf("cond[%d] = %q, want %q", i, cond[i], tc.wantCond[i])
				}
			}
		})
	}
}

func TestPurityFactGob(t *testing.T) {
	want := &PurityFact{Verdict: purity.Impure, Policy: purity.ReadStrict, Version: purityFactVersion, Provisional: true, ConditionalParams: []int{1, 2}}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(want); err != nil {
		t.Fatalf("encode fact: %v", err)
	}
	var got PurityFact
	if err := gob.NewDecoder(&buf).Decode(&got); err != nil {
		t.Fatalf("decode fact: %v", err)
	}
	if !reflect.DeepEqual(got, *want) {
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
