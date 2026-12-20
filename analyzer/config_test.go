package analyzer

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseUserConfigYAML(t *testing.T) {
	src := `---
# user extensions
allow:
  - example.com/repro/dep
  - example.com/other/pkg.Func   # inline comment
  - (example.com/other/pkg.T).Method
  - "quoted.example/mod#not-a-comment"
  - 'single-quoted'
deny:
  - example.com/other/pkg.Unsafe
  - "(*example.com/other/pkg.T).Danger"
...
`
	got, err := parseUserConfig([]byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := userConfig{
		Allow: []string{
			"example.com/repro/dep",
			"example.com/other/pkg.Func",
			"(example.com/other/pkg.T).Method",
			"quoted.example/mod#not-a-comment",
			"single-quoted",
		},
		Deny: []string{
			"example.com/other/pkg.Unsafe",
			"(*example.com/other/pkg.T).Danger",
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed = %+v, want %+v", got, want)
	}
}

func TestParseUserConfigFlow(t *testing.T) {
	src := `allow: [example.com/a, "example.com/b.Func", 'example.com/c']
deny: []
`
	got, err := parseUserConfig([]byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := userConfig{Allow: []string{"example.com/a", "example.com/b.Func", "example.com/c"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed = %+v, want %+v", got, want)
	}
}

func TestParseUserConfigJSON(t *testing.T) {
	src := `{"allow":["example.com/a","(example.com/b.T).M"],"deny":["example.com/c.F"]}`
	got, err := parseUserConfig([]byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := userConfig{
		Allow: []string{"example.com/a", "(example.com/b.T).M"},
		Deny:  []string{"example.com/c.F"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed = %+v, want %+v", got, want)
	}
}

func TestParseUserConfigErrors(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"unknown key", "allowed:\n  - example.com/a\n"},
		{"item outside section", "- example.com/a\n"},
		{"scalar instead of list", "allow: example.com/a\n"},
		{"unterminated double quote", "allow:\n  - \"example.com/a\n"},
		{"unterminated single quote", "allow:\n  - 'example.com/a\n"},
		{"empty quoted entry", "allow:\n  - \"\"\n"},
		{"empty inline entry", "allow: [example.com/a, , example.com/b]\n"},
		{"tab indentation", "allow:\n\t- example.com/a\n"},
		{"json unknown key", `{"allowed":["example.com/a"]}`},
		{"json trailing value", `{"allow":[]} {}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := parseUserConfig([]byte(c.src)); err == nil {
				t.Fatalf("parse(%q) succeeded, want error", c.src)
			}
		})
	}
}

func TestLoadUserConfig(t *testing.T) {
	cfg, err := loadUserConfig("")
	if err != nil {
		t.Fatalf("empty path: %v", err)
	}
	if len(cfg.Allow) != 0 || len(cfg.Deny) != 0 {
		t.Fatalf("empty path returned %+v", cfg)
	}

	if _, err := loadUserConfig(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("missing config file succeeded, want error")
	}

	path := filepath.Join(t.TempDir(), "purity.yaml")
	if err := os.WriteFile(path, []byte("allow:\n  - example.com/a\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err = loadUserConfig(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if !reflect.DeepEqual(cfg.Allow, []string{"example.com/a"}) {
		t.Fatalf("Allow = %v, want [example.com/a]", cfg.Allow)
	}
}

func TestStringListFlag(t *testing.T) {
	var f stringListFlag
	if err := f.Set(" example.com/a "); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := f.Set("example.com/b"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := f.Set("  "); err == nil {
		t.Fatal("empty entry succeeded, want error")
	}
	if got := f.String(); got != "example.com/a,example.com/b" {
		t.Fatalf("String = %q", got)
	}
}
