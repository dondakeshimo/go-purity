package analyzer

import (
	"bytes"
	"encoding/gob"
	"path/filepath"
	"testing"

	"github.com/dondakeshimo/go-purity/purity"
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

func TestPurityFactGob(t *testing.T) {
	want := &PurityFact{Verdict: purity.Impure, Policy: purity.ReadStrict, Version: purityFactVersion}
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
