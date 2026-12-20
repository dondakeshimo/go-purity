package analyzer

import (
	"bytes"
	"encoding/gob"
	"go/ast"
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

func TestAnalyzerStrict(t *testing.T) {
	a := New()
	if err := a.Flags.Set("strict", "true"); err != nil {
		t.Fatalf("set strict flag: %v", err)
	}
	analysistest.Run(t, analysistest.TestData(), a, "strict")
}

func TestAnalyzerAllowPanicDirective(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), New(), "paniccheck")
}

func TestAnalyzerAllowPanicFlag(t *testing.T) {
	a := New()
	if err := a.Flags.Set("allow-panic", "true"); err != nil {
		t.Fatalf("set allow-panic flag: %v", err)
	}
	analysistest.Run(t, analysistest.TestData(), a, "panicflag")
}

func TestParsePurityDirective(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		wantFound bool
		wantAllow bool
		wantErr   bool
	}{
		{name: "plain", text: "//purity:pure", wantFound: true},
		{name: "allow panic", text: "//purity:pure allow=panic", wantFound: true, wantAllow: true},
		{name: "quoted arg", text: "//purity:pure \"allow=panic\"", wantFound: true, wantAllow: true},
		{name: "other directive", text: "//purity:purex", wantFound: false},
		{name: "unknown arg", text: "//purity:pure allow=recover", wantErr: true},
		{name: "bad quote", text: "//purity:pure \"allow=panic", wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := &ast.CommentGroup{List: []*ast.Comment{{Slash: token.Pos(1), Text: c.text}}}
			found, allow, err := parsePurityDirective(doc)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if found != c.wantFound || allow != c.wantAllow {
				t.Fatalf("found=%v allow=%v, want found=%v allow=%v", found, allow, c.wantFound, c.wantAllow)
			}
		})
	}
}

func TestAnalyzerFacts(t *testing.T) {
	// factlib runs first so its annotated verdicts are exported; factapp then
	// imports them for direct cross-package static calls. The testdata lives in
	// a nested module so the cross-package import also resolves for tools such
	// as gosec that load each directory directly.
	dir := filepath.Join(analysistest.TestData(), "facts")
	analysistest.Run(t, dir, New(), "./factlib", "./factapp")
}

func TestPurityFactGob(t *testing.T) {
	want := &PurityFact{Verdict: purity.Impure, Policy: purity.ReadStrict, AllowPanic: true, Version: purityFactVersion, Provisional: true}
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
	if !fact.usable(purity.ReadWeak, false) {
		t.Error("matching policy and version should be usable")
	}
	if fact.usable(purity.ReadStrict, false) {
		t.Error("a ReadWeak fact must not be reused under ReadStrict")
	}
	if fact.usable(purity.ReadWeak, true) {
		t.Error("a fact computed without panics allowed must not be reused with AllowPanic")
	}
	fact.AllowPanic = true
	if fact.usable(purity.ReadWeak, false) {
		t.Error("a fact computed with panics allowed must not be reused without AllowPanic")
	}
	if !fact.usable(purity.ReadWeak, true) {
		t.Error("matching AllowPanic policy should be usable")
	}
	fact.Version++
	if fact.usable(purity.ReadWeak, true) {
		t.Error("a stale fact version must not be usable")
	}
	var nilFact *PurityFact
	if nilFact.usable(purity.ReadWeak, false) {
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
		got, ok := externalFactResolver(pass, purity.ReadWeak, false)(fn)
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
		got, ok := externalFactResolver(pass, purity.ReadWeak, false)(fn)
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
		if got, ok := externalFactResolver(pass, purity.ReadWeak, false)(fn); ok {
			t.Fatalf("resolver accepted an absent fact: %+v", got)
		}
	})

	t.Run("allow-panic mismatch stays unknown", func(t *testing.T) {
		pass := &analysis.Pass{
			ImportObjectFact: func(_ types.Object, fact analysis.Fact) bool {
				pf, ok := fact.(*PurityFact)
				if !ok {
					t.Fatalf("fact type = %T, want *PurityFact", fact)
				}
				*pf = PurityFact{
					Verdict:     purity.Pure,
					Policy:      purity.ReadWeak,
					AllowPanic:  true,
					Version:     purityFactVersion,
					Provisional: false,
				}
				return true
			},
		}
		got, ok := externalFactResolver(pass, purity.ReadWeak, false)(fn)
		if !ok {
			t.Fatal("resolver declined a present fact")
		}
		if got.Verdict != purity.Unknown {
			t.Fatalf("resolved verdict = %+v, want Unknown", got)
		}
	})
}
