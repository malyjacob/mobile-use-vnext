package eventlog

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const eventlogImportPath = "github.com/malyjacob/mobile-use-vnext/internal/eventlog"

// enforceRepoWhitelistGuard is enabled now that all cmd/ and internal/ callers
// use the reconciled v0.87.0 whitelist.
const enforceRepoWhitelistGuard = true

var whitelistExemptKeys = map[string]struct{}{
	// Emitted via eventlog.FramesPerSecond.
	"fps": {},
	// Emitted automatically from TraceContext in EventCtx.
	"request_id":   {},
	"operation_id": {},
	"origin":       {},
	// Emitted internally by eventlog.dropped self-reports.
	"dropped": {},
	"count":   {},
}

var eventlogFieldConstructors = map[string]struct{}{
	"Str":      {},
	"Int":      {},
	"Int64":    {},
	"Uint64":   {},
	"Bool":     {},
	"Duration": {},
}

type whitelistReport struct {
	Violations []string
	Zombies    []string
	Used       map[string]struct{}
}

func checkWhitelistInTree(roots []string, allowed, exempt map[string]struct{}, skipDirs map[string]bool) (*whitelistReport, error) {
	fset := token.NewFileSet()
	used := make(map[string]struct{})
	var violations []string

	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				name := d.Name()
				if strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata" {
					return filepath.SkipDir
				}
				if skipDirs[filepath.Clean(path)] {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, parseErr := parser.ParseFile(fset, path, nil, 0)
			if parseErr != nil {
				return fmt.Errorf("parse %s: %w", path, parseErr)
			}
			aliases, fileViolations := findEventlogAliases(fset, file)
			violations = append(violations, fileViolations...)
			if len(aliases) == 0 {
				return nil
			}
			ast.Inspect(file, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.CallExpr:
					sel, ok := node.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					ident, ok := sel.X.(*ast.Ident)
					if !ok || !aliases[ident.Name] {
						return true
					}
					if _, isCtor := eventlogFieldConstructors[sel.Sel.Name]; !isCtor {
						return true
					}
					pos := fset.Position(node.Pos())
					if len(node.Args) == 0 {
						violations = append(violations, fmt.Sprintf("%s: %s.%s missing key argument", pos, ident.Name, sel.Sel.Name))
						return true
					}
					key, ok := stringLiteralValue(node.Args[0])
					if !ok {
						violations = append(violations, fmt.Sprintf("%s: dynamic key in %s.%s", pos, ident.Name, sel.Sel.Name))
						return true
					}
					if _, registered := allowed[key]; !registered {
						violations = append(violations, fmt.Sprintf("%s: unregistered key %q in %s.%s", pos, key, ident.Name, sel.Sel.Name))
						return true
					}
					used[key] = struct{}{}

				case *ast.CompositeLit:
					if sel, ok := node.Type.(*ast.SelectorExpr); ok {
						ident, ok := sel.X.(*ast.Ident)
						if !ok || !aliases[ident.Name] || sel.Sel.Name != "Field" {
							return true
						}
						violations = append(violations, validateFieldLiteral(fset, node, ident.Name, allowed, used)...)
						return true
					}
					if arr, ok := node.Type.(*ast.ArrayType); ok {
						sel, ok := arr.Elt.(*ast.SelectorExpr)
						if !ok {
							return true
						}
						ident, ok := sel.X.(*ast.Ident)
						if !ok || !aliases[ident.Name] || sel.Sel.Name != "Field" {
							return true
						}
						for _, elt := range node.Elts {
							if lit, ok := elt.(*ast.CompositeLit); ok && lit.Type == nil {
								violations = append(violations, validateFieldLiteral(fset, lit, ident.Name, allowed, used)...)
							}
						}
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	var zombies []string
	for key := range allowed {
		if _, isUsed := used[key]; isUsed {
			continue
		}
		if _, isExempt := exempt[key]; isExempt {
			continue
		}
		zombies = append(zombies, key)
	}
	sort.Strings(violations)
	sort.Strings(zombies)
	return &whitelistReport{
		Violations: violations,
		Zombies:    zombies,
		Used:       used,
	}, nil
}

func findEventlogAliases(fset *token.FileSet, file *ast.File) (map[string]bool, []string) {
	aliases := make(map[string]bool)
	var violations []string
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil || importPath != eventlogImportPath {
			continue
		}
		if imp.Name == nil {
			aliases["eventlog"] = true
			continue
		}
		switch imp.Name.Name {
		case ".":
			violations = append(violations, fmt.Sprintf("%s: dot import of eventlog is forbidden", fset.Position(imp.Pos())))
		case "_":
			// Blank import cannot invoke field constructors.
		default:
			aliases[imp.Name.Name] = true
		}
	}
	return aliases, violations
}

func validateFieldLiteral(fset *token.FileSet, node *ast.CompositeLit, alias string, allowed, used map[string]struct{}) []string {
	pos := fset.Position(node.Pos())
	keyExpr, found := extractFieldLiteralKey(node)
	if !found {
		return []string{fmt.Sprintf("%s: empty or missing Key in %s.Field literal", pos, alias)}
	}
	key, ok := stringLiteralValue(keyExpr)
	if !ok {
		return []string{fmt.Sprintf("%s: dynamic Key in %s.Field literal", pos, alias)}
	}
	if _, registered := allowed[key]; !registered {
		return []string{fmt.Sprintf("%s: unregistered key %q in %s.Field literal", pos, key, alias)}
	}
	used[key] = struct{}{}
	return nil
}

func extractFieldLiteralKey(lit *ast.CompositeLit) (ast.Expr, bool) {
	if len(lit.Elts) == 0 {
		return nil, false
	}
	hasKeyValue := false
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			hasKeyValue = true
			if keyIdent, ok := kv.Key.(*ast.Ident); ok && keyIdent.Name == "Key" {
				return kv.Value, true
			}
		}
	}
	if hasKeyValue {
		return nil, false
	}
	// Positional initialization: Field{key, value}.
	return lit.Elts[0], true
}

func stringLiteralValue(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	val, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return val, true
}

func assertRepoWhitelistClean(t *testing.T) {
	t.Helper()
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	roots := []string{
		filepath.Join(repoRoot, "cmd"),
		filepath.Join(repoRoot, "internal"),
	}
	skipDirs := map[string]bool{
		filepath.Clean(filepath.Join(repoRoot, "internal", "eventlog")): true,
	}
	report, err := checkWhitelistInTree(roots, allowedKeys, whitelistExemptKeys, skipDirs)
	if err != nil {
		t.Fatalf("checkWhitelistInTree failed: %v", err)
	}
	if len(report.Violations) > 0 {
		t.Fatalf("eventlog whitelist violations:\n%s", strings.Join(report.Violations, "\n"))
	}
	if len(report.Zombies) > 0 {
		t.Fatalf("eventlog zombie keys (declared in allowedKeys but never emitted in production code):\n%s", strings.Join(report.Zombies, "\n"))
	}
}

func TestRepoWhitelistClean(t *testing.T) {
	if !enforceRepoWhitelistGuard {
		t.Skip("repo-wide whitelist guard activates in Stage 2 (set enforceRepoWhitelistGuard = true)")
	}
	assertRepoWhitelistClean(t)
}

func writeFixtureFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWhitelistGuardFixtures(t *testing.T) {
	t.Run("valid_with_alias_and_field_literals", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, dir, "ok.go", `package sample
import el "github.com/malyjacob/mobile-use-vnext/internal/eventlog"
func f(l *el.Logger) {
	l.Event(el.Info, "ok",
		el.Str("outcome", "ok"),
		el.Int("count", 1),
		el.Uint64("stop_seq", 2),
		el.Bool("claimed", true),
		el.Field{Key: "route", Value: "/health"},
		el.Field{"phase", "done"},
	)
}
`)
		allowed := map[string]struct{}{
			"outcome": {}, "count": {}, "stop_seq": {}, "claimed": {}, "route": {}, "phase": {}, "fps": {},
		}
		report, err := checkWhitelistInTree([]string{dir}, allowed, whitelistExemptKeys, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Violations) != 0 || len(report.Zombies) != 0 {
			t.Fatalf("expected clean report, got violations=%v zombies=%v", report.Violations, report.Zombies)
		}
	})

	t.Run("unregistered_key_fails", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, dir, "bad.go", `package sample
import "github.com/malyjacob/mobile-use-vnext/internal/eventlog"
func f(l *eventlog.Logger) { l.Event(eventlog.Info, "bad", eventlog.Str("secret_text", "x")) }
`)
		report, err := checkWhitelistInTree([]string{dir}, map[string]struct{}{"outcome": {}}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Violations) != 1 || !strings.Contains(report.Violations[0], "unregistered key \"secret_text\"") {
			t.Fatalf("expected unregistered key violation, got %v", report.Violations)
		}
	})

	t.Run("dynamic_key_fails", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, dir, "dyn.go", `package sample
import "github.com/malyjacob/mobile-use-vnext/internal/eventlog"
func f(l *eventlog.Logger, k string) { l.Event(eventlog.Info, "dyn", eventlog.Str(k, "x")) }
`)
		report, err := checkWhitelistInTree([]string{dir}, map[string]struct{}{}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Violations) != 1 || !strings.Contains(report.Violations[0], "dynamic key") {
			t.Fatalf("expected dynamic key violation, got %v", report.Violations)
		}
	})

	t.Run("dot_import_fails", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, dir, "dot.go", `package sample
import . "github.com/malyjacob/mobile-use-vnext/internal/eventlog"
func f(l *Logger) { l.Event(Info, "dot") }
`)
		report, err := checkWhitelistInTree([]string{dir}, map[string]struct{}{}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Violations) != 1 || !strings.Contains(report.Violations[0], "dot import") {
			t.Fatalf("expected dot import violation, got %v", report.Violations)
		}
	})

	t.Run("field_literal_violations_fail", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, dir, "lit.go", `package sample
import el "github.com/malyjacob/mobile-use-vnext/internal/eventlog"
func f(k string) []el.Field {
	return []el.Field{
		{},
		{Key: "bad_key", Value: 1},
		{k, 2},
	}
}
`)
		// Explicit type `el.Field{...}` literals for AST matching.
		writeFixtureFile(t, dir, "lit2.go", `package sample
import el "github.com/malyjacob/mobile-use-vnext/internal/eventlog"
func g(k string) {
	_ = el.Field{}
	_ = el.Field{Key: "bad_key", Value: 1}
	_ = el.Field{k, 2}
}
`)
		report, err := checkWhitelistInTree([]string{dir}, map[string]struct{}{}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Violations) != 6 {
			t.Fatalf("expected 6 Field literal violations (3 elided + 3 explicit), got %v", report.Violations)
		}
	})

	t.Run("zombie_key_fails", func(t *testing.T) {
		dir := t.TempDir()
		writeFixtureFile(t, dir, "z.go", `package sample
import "github.com/malyjacob/mobile-use-vnext/internal/eventlog"
func f(l *eventlog.Logger) { l.Event(eventlog.Info, "z", eventlog.Str("outcome", "ok")) }
`)
		report, err := checkWhitelistInTree([]string{dir}, map[string]struct{}{"outcome": {}, "unused_zombie": {}}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Violations) != 0 || len(report.Zombies) != 1 || report.Zombies[0] != "unused_zombie" {
			t.Fatalf("expected single zombie key, got violations=%v zombies=%v", report.Violations, report.Zombies)
		}
	})
}
