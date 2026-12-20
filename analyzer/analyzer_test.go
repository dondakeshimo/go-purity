package analyzer

import (
	"bytes"
	"encoding/gob"
	"go/types"
	"os"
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

func TestAnalyzerFacts(t *testing.T) {
	// factlib runs first so its annotated verdicts are exported; factapp then
	// imports them for direct cross-package static calls. The testdata lives in
	// a nested module so the cross-package import also resolves for tools such
	// as gosec that load each directory directly.
	dir := filepath.Join(analysistest.TestData(), "facts")
	analysistest.Run(t, dir, New(), "./factlib", "./factapp")
}

func TestAnalyzerUserAllowPackage(t *testing.T) {
	a := New()
	if err := a.Flags.Set("allow", "purityfacts/dep"); err != nil {
		t.Fatalf("set allow flag: %v", err)
	}
	dir := filepath.Join(analysistest.TestData(), "facts")
	analysistest.Run(t, dir, a, "./repro")
}

func TestAnalyzerUserAllowFunction(t *testing.T) {
	a := New()
	if err := a.Flags.Set("allow", "purityfacts/dep.Add"); err != nil {
		t.Fatalf("set allow flag: %v", err)
	}
	dir := filepath.Join(analysistest.TestData(), "facts")
	analysistest.Run(t, dir, a, "./allowfunc")
}

func TestAnalyzerUserAllowMethod(t *testing.T) {
	a := New()
	if err := a.Flags.Set("allow", "(purityfacts/dep.Calc).Add"); err != nil {
		t.Fatalf("set allow flag: %v", err)
	}
	if err := a.Flags.Set("allow", "(*purityfacts/dep.Calc).Mul"); err != nil {
		t.Fatalf("set allow flag: %v", err)
	}
	dir := filepath.Join(analysistest.TestData(), "facts")
	analysistest.Run(t, dir, a, "./allowmethod")
}

func TestAnalyzerUserDeny(t *testing.T) {
	a := New()
	if err := a.Flags.Set("deny", "strings.ToUpper"); err != nil {
		t.Fatalf("set deny flag: %v", err)
	}
	dir := filepath.Join(analysistest.TestData(), "facts")
	analysistest.Run(t, dir, a, "./denyapp")
}

func TestAnalyzerUserConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "purity.yaml")
	cfg := `# user allow/deny extensions
allow:
  - purityfacts/dep.Add
deny:
  - strings.ToUpper
`
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	a := New()
	if err := a.Flags.Set("config", path); err != nil {
		t.Fatalf("set config flag: %v", err)
	}
	if err := a.Flags.Set("allow", "purityfacts/dep.Mul"); err != nil {
		t.Fatalf("set allow flag: %v", err)
	}
	dir := filepath.Join(analysistest.TestData(), "facts")
	analysistest.Run(t, dir, a, "./configapp")
}

func TestAnalyzerUserConfigBehindFacts(t *testing.T) {
	a := New()
	for _, entry := range []string{"purityfacts/factlib.Impure", "purityfacts/factlib.Unknown"} {
		if err := a.Flags.Set("allow", entry); err != nil {
			t.Fatalf("set allow flag: %v", err)
		}
	}
	dir := filepath.Join(analysistest.TestData(), "facts")
	analysistest.Run(t, dir, a, "./factlib", "./factapp")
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
