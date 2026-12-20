package analyzer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// userConfig is the user-supplied extension to the allowlist/denylist.
type userConfig struct {
	Allow []string
	Deny  []string
}

// stringListFlag is a repeatable string flag. Each occurrence appends one
// entry to the list.
type stringListFlag []string

func (f *stringListFlag) String() string {
	return strings.Join(*f, ",")
}

func (f *stringListFlag) Set(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("entry must not be empty")
	}
	*f = append(*f, value)
	return nil
}

// loadUserConfig reads a user allowlist/denylist config file. An empty path
// yields an empty configuration. Both a strict YAML subset and JSON are
// accepted; see parseUserConfig.
func loadUserConfig(path string) (userConfig, error) {
	if path == "" {
		return userConfig{Allow: nil, Deny: nil}, nil
	}
	data, err := os.ReadFile(path) // #nosec G304 -- the config path is an explicit user flag
	if err != nil {
		return userConfig{}, fmt.Errorf("purity: read config %s: %w", path, err)
	}
	cfg, err := parseUserConfig(data)
	if err != nil {
		return userConfig{}, fmt.Errorf("purity: parse config %s: %w", path, err)
	}
	return cfg, nil
}

// parseUserConfig parses either JSON or a small YAML subset covering the
// documented schema:
//
//	allow:
//	  - example.com/repro/dep
//	  - example.com/other/pkg.Func
//	  - (example.com/other/pkg.T).Method
//	deny:
//	  - example.com/other/pkg.Unsafe
//
// Flow sequences (allow: [a, b]), quoted scalars, and comments are supported.
// Unknown keys and malformed entries are rejected so a typo cannot silently
// weaken the analysis.
func parseUserConfig(data []byte) (userConfig, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		return parseUserConfigJSON(data)
	}
	return parseUserConfigYAML(data)
}

func parseUserConfigJSON(data []byte) (userConfig, error) {
	var raw struct {
		Allow []string `json:"allow"`
		Deny  []string `json:"deny"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return userConfig{}, err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return userConfig{}, errors.New("unexpected trailing JSON value")
		}
		return userConfig{}, err
	}
	for _, entry := range raw.Allow {
		if strings.TrimSpace(entry) == "" {
			return userConfig{}, errors.New("empty allow entry")
		}
	}
	for _, entry := range raw.Deny {
		if strings.TrimSpace(entry) == "" {
			return userConfig{}, errors.New("empty deny entry")
		}
	}
	return userConfig{Allow: raw.Allow, Deny: raw.Deny}, nil
}

func parseUserConfigYAML(data []byte) (userConfig, error) {
	var cfg userConfig
	const (
		sectionNone  = ""
		sectionAllow = "allow"
		sectionDeny  = "deny"
	)
	section := sectionNone

	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	for i, raw := range lines {
		lineNo := i + 1
		if i == 0 {
			raw = strings.TrimPrefix(raw, "\ufeff")
		}
		line := stripYAMLComment(raw)
		if strings.TrimSpace(line) == "" {
			continue
		}
		trimmedLine := strings.TrimSpace(line)
		if trimmedLine == "---" || trimmedLine == "..." {
			continue
		}
		if leading := line[:len(line)-len(strings.TrimLeft(line, " \t"))]; strings.Contains(leading, "\t") {
			return userConfig{}, fmt.Errorf("line %d: tabs are not allowed for indentation", lineNo)
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "-" || strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "-\t") {
			if section == sectionNone {
				return userConfig{}, fmt.Errorf("line %d: list item outside allow/deny section", lineNo)
			}
			entry, err := parseYAMLScalar(strings.TrimSpace(strings.TrimPrefix(trimmed, "-")))
			if err != nil {
				return userConfig{}, fmt.Errorf("line %d: %w", lineNo, err)
			}
			if section == sectionAllow {
				cfg.Allow = append(cfg.Allow, entry)
			} else {
				cfg.Deny = append(cfg.Deny, entry)
			}
			continue
		}

		colon := strings.IndexByte(trimmed, ':')
		if colon < 0 {
			return userConfig{}, fmt.Errorf("line %d: expected key: value", lineNo)
		}
		key := strings.TrimSpace(trimmed[:colon])
		value := strings.TrimSpace(trimmed[colon+1:])
		switch key {
		case "allow", "deny":
			section = key
		default:
			return userConfig{}, fmt.Errorf("line %d: unknown key %q (want allow or deny)", lineNo, key)
		}
		if value == "" {
			continue
		}
		if !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") {
			return userConfig{}, fmt.Errorf("line %d: %s must be a list", lineNo, key)
		}
		entries, err := parseYAMLFlowList(value[1 : len(value)-1])
		if err != nil {
			return userConfig{}, fmt.Errorf("line %d: %w", lineNo, err)
		}
		if section == sectionAllow {
			cfg.Allow = append(cfg.Allow, entries...)
		} else {
			cfg.Deny = append(cfg.Deny, entries...)
		}
	}
	return cfg, nil
}

// stripYAMLComment removes a # comment that starts outside quotes. A # that is
// not preceded by whitespace is part of a plain scalar, matching YAML.
func stripYAMLComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch quote {
		case 0:
			switch c {
			case '"', '\'':
				quote = c
			case '#':
				if i == 0 || line[i-1] == ' ' || line[i-1] == '\t' {
					return line[:i]
				}
			}
		case '"':
			if c == '\\' && i+1 < len(line) {
				i++
				continue
			}
			if c == '"' {
				quote = 0
			}
		case '\'':
			if c == '\'' {
				if i+1 < len(line) && line[i+1] == '\'' {
					i++
					continue
				}
				quote = 0
			}
		}
	}
	return line
}

func parseYAMLScalar(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("empty entry")
	}
	switch s[0] {
	case '"':
		if len(s) < 2 || s[len(s)-1] != '"' {
			return "", fmt.Errorf("unterminated double-quoted string %q", s)
		}
		v, err := strconv.Unquote(s)
		if err != nil {
			return "", fmt.Errorf("invalid double-quoted string %q: %w", s, err)
		}
		if v == "" {
			return "", errors.New("empty entry")
		}
		return v, nil
	case '\'':
		if len(s) < 2 || s[len(s)-1] != '\'' {
			return "", fmt.Errorf("unterminated single-quoted string %q", s)
		}
		v := strings.ReplaceAll(s[1:len(s)-1], "''", "'")
		if v == "" {
			return "", errors.New("empty entry")
		}
		return v, nil
	case '[', ']':
		return "", fmt.Errorf("unexpected bracket in scalar %q", s)
	default:
		for i := 0; i < len(s); i++ {
			if s[i] == '"' || s[i] == '\'' {
				return "", fmt.Errorf("unexpected quote in unquoted scalar %q", s)
			}
		}
		return s, nil
	}
}

func parseYAMLFlowList(s string) ([]string, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var out []string
	var quote byte
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch quote {
		case 0:
			switch c {
			case '"', '\'':
				quote = c
			case ',':
				entry, err := parseYAMLScalar(s[start:i])
				if err != nil {
					return nil, err
				}
				out = append(out, entry)
				start = i + 1
			}
		case '"':
			if c == '\\' && i+1 < len(s) {
				i++
			} else if c == '"' {
				quote = 0
			}
		case '\'':
			if c == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
				} else {
					quote = 0
				}
			}
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote in inline list")
	}
	if strings.TrimSpace(s[start:]) == "" {
		if len(out) > 0 {
			// Allow a trailing comma after at least one entry.
			return out, nil
		}
		return nil, errors.New("empty entry in inline list")
	}
	entry, err := parseYAMLScalar(s[start:])
	if err != nil {
		return nil, err
	}
	return append(out, entry), nil
}
