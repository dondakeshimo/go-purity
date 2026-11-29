package analyzer

import (
	"testing"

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
