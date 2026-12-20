package purity

import (
	"strings"

	"go/types"

	"golang.org/x/tools/go/ssa"
)

// fullName returns the canonical qualified name for an SSA function. For a
// function this is "pkg.Func"; for a method it is "(pkg.T).Method" or
// "(*pkg.T).Method", matching (*types.Func).FullName. Generic instances are
// normalized to their origin declaration.
func fullName(fn *ssa.Function) string {
	if obj := fn.Object(); obj != nil {
		if f, ok := obj.(*types.Func); ok {
			return f.Origin().FullName()
		}
		if p := obj.Pkg(); p != nil {
			return p.Path() + "." + obj.Name()
		}
		return obj.Name()
	}
	pkg := ""
	if fn.Pkg != nil && fn.Pkg.Pkg != nil {
		pkg = fn.Pkg.Pkg.Path()
	}
	return pkg + "." + fn.Name()
}

// normalizeSymbol removes the pointer marker from a method receiver so that
// "(pkg.T).M" and "(*pkg.T).M" identify the same declared method. Go forbids
// declaring both a value and a pointer method with the same name, so this does
// not merge distinct methods.
func normalizeSymbol(name string) string {
	if strings.HasPrefix(name, "(*") {
		return "(" + name[2:]
	}
	return name
}

// addUserEntries splits user-supplied names into exact-symbol and package
// matches. A name beginning with "(" is a method; a final path element with a
// dot is treated as an exact symbol but is also kept as a package path because
// import paths such as gopkg.in/yaml.v3 have a dotted final element.
func addUserEntries(exact, pkg map[string]struct{}, entries []string) {
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.HasPrefix(entry, "(") {
			exact[normalizeSymbol(entry)] = struct{}{}
			continue
		}
		last := entry
		if i := strings.LastIndexByte(last, '/'); i >= 0 {
			last = last[i+1:]
		}
		if strings.Contains(last, ".") {
			exact[normalizeSymbol(entry)] = struct{}{}
		}
		pkg[entry] = struct{}{}
	}
}

// classifyExternal classifies a function with no SSA body (external package
// function, builtin-free declaration, etc.).
func (a *Analyzer) classifyExternal(fn *ssa.Function) (Verdict, []Reason) {
	pkgPath := ""
	if fn.Pkg != nil && fn.Pkg.Pkg != nil {
		pkgPath = fn.Pkg.Pkg.Path()
	}

	switch pkgPath {
	case "unsafe":
		return Impure, []Reason{{Code: RUnsafe, Detail: fullName(fn), Callee: fn}}
	case "reflect":
		return Impure, []Reason{{Code: RReflect, Detail: fullName(fn), Callee: fn}}
	case "C":
		return Impure, []Reason{{Code: RCgo, Detail: fullName(fn), Callee: fn}}
	}

	// A caller-supplied resolver (for example, go/analysis object facts) is
	// more precise than the allowlist/denylist, which model packages the
	// analyzer knows nothing else about. It therefore takes precedence.
	if a.cfg.External != nil {
		if v, ok := a.cfg.External(fn); ok {
			return externalVerdict(fn, v)
		}
	}

	name := fullName(fn)
	symbol := normalizeSymbol(name)
	// User entries take precedence over the built-in tables, but still come
	// after External (facts) above. The internal order mirrors the built-in
	// allowlist/denylist order: exact allow, exact deny, package allow,
	// package deny.
	if _, ok := a.userAllowExact[symbol]; ok {
		return Pure, nil
	}
	if _, ok := a.userDenyExact[symbol]; ok {
		return Impure, []Reason{{Code: RCallsImpure, Detail: name, Callee: fn, UserConfig: true}}
	}
	if _, ok := a.userAllowPkg[pkgPath]; ok {
		return Pure, nil
	}
	if _, ok := a.userDenyPkg[pkgPath]; ok {
		return Impure, []Reason{{Code: RCallsImpure, Detail: name, Callee: fn, UserConfig: true}}
	}
	if _, ok := a.allowExact[symbol]; ok {
		return Pure, nil
	}
	if _, ok := a.denyExact[symbol]; ok {
		return Impure, []Reason{{Code: RCallsImpure, Detail: name, Callee: fn}}
	}
	if _, ok := a.allowPkg[pkgPath]; ok {
		return Pure, nil
	}
	if _, ok := a.denyPkg[pkgPath]; ok {
		return Impure, []Reason{{Code: RCallsImpure, Detail: name, Callee: fn}}
	}
	return Unknown, []Reason{{Code: RExternalUnmodeled, Detail: name, Callee: fn}}
}

// externalVerdict converts a resolved external verdict into a Verdict and
// reasons. Unknown facts are reported as RCallsUnknown so callers can tell a
// propagated "not provable" result from an unmodeled external function.
func externalVerdict(fn *ssa.Function, v ExternalVerdict) (Verdict, []Reason) {
	switch v.Verdict {
	case Pure:
		return Pure, nil
	case Impure:
		return Impure, []Reason{{
			Code:        RCallsImpure,
			Detail:      fullName(fn),
			Callee:      fn,
			Provisional: v.Provisional,
		}}
	case Unknown:
		return Unknown, []Reason{{Code: RCallsUnknown, Detail: fullName(fn), Callee: fn}}
	default:
		// An out-of-range verdict cannot prove purity: stay conservative.
		return Unknown, []Reason{{Code: RCallsUnknown, Detail: fullName(fn), Callee: fn}}
	}
}

// classifyBuiltin classifies a call to a built-in function. The arguments are
// the call's arguments, used to decide whether a write target is local.
func (a *Analyzer) classifyBuiltin(b *ssa.Builtin, args []ssa.Value) []Reason {
	switch b.Name() {
	case "len", "cap", "min", "max", "complex", "real", "imag":
		return nil
	case "append", "copy", "clear", "delete":
		var code ReasonCode
		switch b.Name() {
		case "append":
			code = RAppend
		case "copy":
			code = RCopy
		case "clear":
			code = RClear
		case "delete":
			code = RDelete
		}
		// The write target is the first argument. A local target is a pure
		// local mutation; a reference-typed parameter or global is shared.
		kind := rootOther
		if len(args) > 0 {
			kind = rootOf(args[0])
		}
		if kind == rootLocal {
			return nil
		}
		return []Reason{{Code: code, Detail: b.Name(), Provisional: kind == rootOther}}
	case "close":
		return []Reason{{Code: RClose, Detail: b.Name()}}
	case "recover":
		return []Reason{{Code: RRecover, Detail: b.Name()}}
	case "print", "println":
		return []Reason{{Code: RPrint, Detail: b.Name()}}
	default:
		if strings.HasPrefix(b.Name(), "ssa:") {
			// Compiler-synthetic intrinsic (ssa:wrapnilchk, ssa:deferstack):
			// its observable effect is represented by other SSA constructs
			// (nil checks, defer instructions).
			return nil
		}
		return []Reason{{Code: RIndirectCall, Detail: "builtin " + b.Name()}}
	}
}

// initAllowlist seeds the built-in allowlist of known-pure functions.
func initAllowlist(a *Analyzer) {
	addPkg := func(pkg string) {
		a.allowPkg[pkg] = struct{}{}
	}
	add := func(pkg string, funcs ...string) {
		for _, f := range funcs {
			a.allowExact[pkg+"."+f] = struct{}{}
		}
	}

	// Packages whose exported functions are all pure.
	addPkg("math")
	addPkg("math/bits")
	addPkg("math/cmplx")
	addPkg("strconv")
	addPkg("unicode")
	addPkg("unicode/utf8")
	addPkg("unicode/utf16")
	addPkg("encoding/hex")
	addPkg("encoding/base32")
	addPkg("encoding/base64")
	addPkg("encoding/ascii85")
	addPkg("encoding/json")
	addPkg("crypto/md5")
	addPkg("crypto/sha1")
	addPkg("crypto/sha256")
	addPkg("crypto/sha512")

	// strings: pure functions (not the Builder type's methods).
	add("strings",
		"Clone", "Compare", "Contains", "ContainsAny", "ContainsRune",
		"Count", "Cut", "CutPrefix", "CutSuffix", "EqualFold", "Fields",
		"FieldsFunc", "HasPrefix", "HasSuffix", "Index", "IndexAny",
		"IndexByte", "IndexFunc", "IndexRune", "Join", "LastIndex",
		"LastIndexAny", "LastIndexByte", "LastIndexFunc", "Map", "Repeat",
		"Replace", "ReplaceAll", "Split", "SplitAfter", "SplitAfterN",
		"SplitN", "ToLower", "ToLowerSpecial", "ToTitle", "ToTitleSpecial",
		"ToUpper", "ToUpperSpecial", "Trim", "TrimFunc", "TrimLeft",
		"TrimLeftFunc", "TrimPrefix", "TrimRight", "TrimRightFunc",
		"TrimSpace", "TrimSuffix",
	)

	// bytes: pure functions (mirrors strings; not the Buffer type's methods).
	add("bytes",
		"Clone", "Compare", "Contains", "ContainsAny", "ContainsRune",
		"Count", "Cut", "CutPrefix", "CutSuffix", "Equal", "EqualFold",
		"Fields", "FieldsFunc", "HasPrefix", "HasSuffix", "Index",
		"IndexAny", "IndexByte", "IndexFunc", "IndexRune", "Join",
		"LastIndex", "LastIndexAny", "LastIndexByte", "LastIndexFunc",
		"Map", "Repeat", "Replace", "ReplaceAll", "Runes", "Split",
		"SplitAfter", "SplitAfterN", "SplitN", "ToLower", "ToLowerSpecial",
		"ToTitle", "ToTitleSpecial", "ToUpper", "ToUpperSpecial", "Trim",
		"TrimFunc", "TrimLeft", "TrimLeftFunc", "TrimPrefix", "TrimRight",
		"TrimRightFunc", "TrimSpace", "TrimSuffix",
	)

	// sort: read-only helpers (not the in-place sort functions).
	add("sort",
		"Search", "SearchFloat64s", "SearchInts", "SearchStrings",
		"IsSorted", "IntsAreSorted", "Float64sAreSorted", "StringsAreSorted",
	)

	// time: pure value constructors and parsers.
	add("time",
		"Date", "Unix", "UnixMicro", "UnixMilli", "Parse", "ParseDuration",
		"ParseInLocation", "Duration",
	)

	// regexp: compilation and pure matching.
	add("regexp",
		"Compile", "CompilePOSIX", "MustCompile", "MustCompilePOSIX",
		"Match", "MatchReader", "MatchString", "QuoteMeta",
	)

	// path: pure string manipulation.
	add("path", "Base", "Clean", "Dir", "Ext", "IsAbs", "Join", "Match", "Split")

	// path/filepath: pure string manipulation.
	add("path/filepath",
		"Base", "Clean", "Dir", "Ext", "FromSlash", "HasPrefix", "IsAbs",
		"Join", "Match", "Rel", "Split", "SplitList", "ToSlash", "VolumeName",
	)

	// net/url: pure parsing and escaping.
	add("net/url",
		"Parse", "ParseRequestURI", "PathEscape", "PathUnescape",
		"QueryEscape", "QueryUnescape", "User", "UserPassword",
	)
}

// initDenylist seeds the built-in denylist of impure/nondeterministic functions.
func initDenylist(a *Analyzer) {
	addPkg := func(pkg string) {
		a.denyPkg[pkg] = struct{}{}
	}
	add := func(pkg string, funcs ...string) {
		for _, f := range funcs {
			a.denyExact[pkg+"."+f] = struct{}{}
		}
	}

	// Packages whose functions are (broadly) impure. Package-level deny is
	// deliberately coarse: this is conservative and never reports a pure
	// function as impure-absent.
	addPkg("fmt")
	addPkg("log")
	addPkg("log/slog")
	addPkg("os")
	addPkg("io")
	addPkg("bufio")
	addPkg("net")
	addPkg("net/http")
	addPkg("net/http/httptest")
	addPkg("os/exec")
	addPkg("os/signal")
	addPkg("database/sql")
	addPkg("sync")
	addPkg("sync/atomic")
	addPkg("syscall")
	addPkg("runtime")
	addPkg("runtime/debug")
	addPkg("runtime/trace")
	addPkg("math/rand")
	addPkg("math/rand/v2")
	addPkg("crypto/rand")
	addPkg("context")
	addPkg("flag")
	addPkg("plugin")
	addPkg("testing")
	addPkg("testing/quick")

	// time: nondeterministic and blocking functions (the rest is pure).
	add("time",
		"Now", "Since", "Until", "Sleep", "After", "AfterFunc", "Tick",
		"NewTimer", "NewTicker",
	)
}
