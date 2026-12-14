package paths_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const modPrefix = "aam/internal/"

var packageLayers = map[string]int{
	// L0 pure
	"buildinfo":     0,
	"core/status":   0,
	"core/faults":   0,
	"core/fy":       0,
	"core/schedule": 0,
	"core/guard":    0,
	"core/verify":   0,
	"core/target":   0,
	"password":      0,
	// L1 platform
	"paths":      1,
	"winsys":     1,
	"applog":     1,
	"runlog":     1,
	"config":     1,
	"secrets":    1,
	"store":      1,
	"mail":       1,
	"clockcheck": 1,
	"source":     1,
	"flowtrace":  1,
	"lab":        1, // lab settings file (testseams builds only); stdlib only, imported by app, cli, setup and config
	// L2 tools and legs
	"rclone": 2,
	"cloud":  2,
	"nas":    2,
	// L3 services
	"notify":          3,
	"core/clockwatch": 3,
	"report":          3,
	"core/audit":      3,
	"core/maint":      3,
	"core/runner":     3,
	"core/sched":      3,
	"core/snap":       3,
	// L4 entry points
	"doctor":   4,
	"setup":    4,
	"restore":  4,
	"support":  4,
	"web":      4,
	"watchdog": 4,
	"app":      4,
	"cli":      4,
}

var l3Order = map[string]int{
	"core/snap":       0, // source snapshot manager: imports only L1 (winsys, store, applog); runner and audit use it
	"notify":          1,
	"core/clockwatch": 2, // clock verdict applied (P166, P171): imports notify; maint, runner and sched share one
	"report":          3,
	"core/audit":      4,
	"core/maint":      5,
	"core/runner":     6,
	"core/sched":      7,
}

var l4Order = map[string]int{
	"doctor":   1,
	"setup":    2,
	"restore":  3,
	"support":  3,
	"web":      4,
	"watchdog": 4,
	"app":      5,
	"cli":      6,
}

var l1AllowedPeers = map[string]map[string]bool{
	"secrets": {"winsys": true},
	"source":  {"winsys": true}, // the probe's byte-range lock test (#53, winsys.RangeLocked)
	"runlog":  {"winsys": true}, // crash-file purge skips only the sharing violation (winsys.IsFileInUse)
	"store":   {"config": true},
	"config":  {"lab": true}, // the lab's NAS-address exception in config.DefaultEnv (testseams builds only)
}

func checkLayerImport(fromPkg, toPkg string) error {
	if fromPkg == toPkg || strings.HasPrefix(toPkg, "testsupport") {
		return nil
	}
	fromLayer, okFrom := packageLayers[fromPkg]
	if !okFrom {
		return fmt.Errorf("unknown source package %q", fromPkg)
	}
	toLayer, okTo := packageLayers[toPkg]
	if !okTo {
		return fmt.Errorf("unknown target package %q imported by %q", toPkg, fromPkg)
	}
	if toLayer < fromLayer {
		return nil
	}
	if toLayer > fromLayer {
		return fmt.Errorf("layer violation: %s (L%d) must not import %s (L%d)", fromPkg, fromLayer, toPkg, toLayer)
	}
	// Same layer
	switch fromLayer {
	case 0:
		if toPkg == "buildinfo" {
			return nil
		}
		return fmt.Errorf("same-layer violation: %s (L0) must not import %s (L0)", fromPkg, toPkg)
	case 1:
		if l1AllowedPeers[fromPkg][toPkg] {
			return nil
		}
		return fmt.Errorf("L1 peer violation: %s must not import %s", fromPkg, toPkg)
	case 3:
		if l3Order[toPkg] < l3Order[fromPkg] {
			return nil
		}
		return fmt.Errorf("L3 order violation: %s (%d) must not import %s (%d)", fromPkg, l3Order[fromPkg], toPkg, l3Order[toPkg])
	case 4:
		if l4Order[toPkg] < l4Order[fromPkg] {
			return nil
		}
		return fmt.Errorf("L4 order violation: %s (%d) must not import %s (%d)", fromPkg, l4Order[fromPkg], toPkg, l4Order[toPkg])
	default:
		return fmt.Errorf("same-layer violation: %s (L%d) must not import %s (L%d)", fromPkg, fromLayer, toPkg, toLayer)
	}
}

func v2Root(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve v2 root: %v", err)
	}
	return abs
}

// TestPTH005_LayerRule checks package dependencies via `go list` and verifies fixture violations fail.
func TestPTH005_LayerRule(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go toolchain on PATH")
	}
	root := v2Root(t)
	cmd := exec.Command("go", "list", "-f", `{{.ImportPath}}|{{join .Imports ","}}`, "./...")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list failed: %v", err)
	}

	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 2)
		if len(parts) != 2 {
			continue
		}
		pkg := parts[0]
		if !strings.HasPrefix(pkg, modPrefix) {
			continue
		}
		fromPkg := strings.TrimPrefix(pkg, modPrefix)
		if strings.HasPrefix(fromPkg, "testsupport") {
			continue
		}
		for _, imp := range strings.Split(parts[1], ",") {
			if !strings.HasPrefix(imp, modPrefix) {
				continue
			}
			toPkg := strings.TrimPrefix(imp, modPrefix)
			if err := checkLayerImport(fromPkg, toPkg); err != nil {
				t.Errorf("%v", err)
			}
		}
	}

	// Mutation / fixture checks
	if err := checkLayerImport("core/guard", "store"); err == nil {
		t.Error("expected core/guard -> store to fail layer check")
	}
	if err := checkLayerImport("notify", "core/runner"); err == nil {
		t.Error("expected notify -> core/runner to fail L3 order check")
	}
	if err := checkLayerImport("core/runner", "notify"); err != nil {
		t.Errorf("expected core/runner -> notify to pass L3 order check, got: %v", err)
	}
}

// TestPTH005_HarnessTags covers what TestPTH005_LayerRule cannot see: its `go list` has no build tags, so the
// sim-tagged harness (internal/sim, cmd/aamsim) and the livebox-tagged simulator are not listed. They are the
// harness, not product layers, and are exempt from the layer table: they may import product packages (read-only
// through store, for example). The rule that matters is the other direction: no product package, in any of
// these builds, imports the harness.
func TestPTH005_HarnessTags(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go toolchain on PATH")
	}
	harness := func(p string) bool {
		return strings.HasPrefix(p, "sim/") || p == "sim" || p == "livebox" || strings.HasPrefix(p, "livebox/")
	}
	for _, tags := range []string{"sim", "livebox", "testseams"} {
		cmd := exec.Command("go", "list", "-tags", tags, "-f", `{{.ImportPath}}|{{join .Imports ","}}`, "./...")
		cmd.Dir = v2Root(t)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list -tags %s: %v", tags, err)
		}
		listed, checked := 0, 0
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			parts := strings.SplitN(strings.TrimSpace(line), "|", 2)
			if len(parts) != 2 || !strings.HasPrefix(parts[0], modPrefix) {
				continue
			}
			from := strings.TrimPrefix(parts[0], modPrefix)
			if harness(from) || strings.HasPrefix(from, "testsupport") || strings.HasPrefix(parts[0], "aam/cmd/") {
				listed++
				continue
			}
			checked++
			for _, imp := range strings.Split(parts[1], ",") {
				if to := strings.TrimPrefix(imp, modPrefix); imp != to && harness(to) {
					t.Errorf("-tags %s: product package %s imports the harness package %s", tags, from, to)
				}
			}
		}
		if tags == "sim" && listed == 0 {
			t.Error("-tags sim listed no harness package: the check would pass for the wrong reason")
		}
		if checked < 20 {
			t.Errorf("-tags %s: only %d product packages checked: the check would pass for the wrong reason", tags, checked)
		}
	}
}

type wrapperRule struct {
	prefix  string
	allowed map[string][]string // relPkg -> allowed filename globs (or empty = any file in pkg)
}

var wrapperRules = []wrapperRule{
	{
		prefix:  "modernc.org/sqlite",
		allowed: map[string][]string{"store": {"db.go"}},
	},
	{
		prefix:  "github.com/pelletier/go-toml/v2",
		allowed: map[string][]string{"config": {"load.go", "save.go"}, "sim/scenario": {"load.go"}},
	},
	{
		prefix:  "github.com/gofrs/flock",
		allowed: map[string][]string{"core/runner": {"lock.go"}},
	},
	{
		prefix:  "github.com/wneessen/go-mail",
		allowed: map[string][]string{"mail": {"send.go"}},
	},
	{
		prefix:  "github.com/johnfercher/maroto/v2",
		allowed: map[string][]string{"report": {"pdf.go"}},
	},
	{
		prefix:  "golang.org/x/sys/windows",
		allowed: map[string][]string{"winsys": {"*_windows.go"}, "sim/office": {"holders_windows.go"}},
	},
	{
		prefix:  "golang.org/x/crypto/argon2",
		allowed: map[string][]string{"password": {"argon2id.go"}},
	},
	{
		prefix:  "os/exec",
		allowed: map[string][]string{"rclone": {"exec.go"}, "winsys": {"systool_windows.go"}, "sim/office": {"acl_windows.go"}},
	},
	{
		prefix:  "net/http",
		allowed: map[string][]string{"clockcheck": {"check.go"}, "notify": {"healthcheck.go", "notify.go"}, "web": nil},
	},
	{
		prefix:  "html/template",
		allowed: map[string][]string{"web": nil, "notify": nil, "report": nil},
	},
}

func checkWrapperImport(relPkg, fileName, impPath string) error {
	for _, rule := range wrapperRules {
		if impPath == rule.prefix || strings.HasPrefix(impPath, rule.prefix+"/") {
			patterns, ok := rule.allowed[relPkg]
			if !ok {
				return fmt.Errorf("wrapper violation: %s/%s must not import %s", relPkg, fileName, impPath)
			}
			if len(patterns) == 0 {
				return nil
			}
			for _, pat := range patterns {
				if matched, _ := filepath.Match(pat, fileName); matched {
					return nil
				}
			}
			return fmt.Errorf("wrapper violation: %s/%s must not import %s (allowed files: %v)", relPkg, fileName, impPath, patterns)
		}
	}
	return nil
}

// TestPTH006_WrapperRule parses every non-test .go file to enforce single-wrapper rules.
func TestPTH006_WrapperRule(t *testing.T) {
	root := v2Root(t)
	internalDir := filepath.Join(root, "internal")
	fset := token.NewFileSet()

	err := filepath.WalkDir(internalDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(internalDir, filepath.Dir(path))
		relPkg := filepath.ToSlash(rel)
		if strings.HasPrefix(relPkg, "testsupport") {
			return nil
		}
		f, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			t.Errorf("parse %s: %v", path, parseErr)
			return nil
		}
		for _, imp := range f.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			if wErr := checkWrapperImport(relPkg, filepath.Base(path), impPath); wErr != nil {
				t.Error(wErr)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", internalDir, err)
	}

	// Negative fixture check
	if err := checkWrapperImport("notify", "notify.go", "github.com/wneessen/go-mail"); err == nil {
		t.Error("expected notify -> go-mail to fail wrapper check")
	}
}

var l0ForbiddenImports = map[string]bool{
	"os":       true,
	"os/exec":  true,
	"net":      true,
	"net/http": true,
	"syscall":  true,
}

func checkL0FileAST(f *ast.File, filePath string) error {
	for _, imp := range f.Imports {
		impPath := strings.Trim(imp.Path.Value, `"`)
		if l0ForbiddenImports[impPath] {
			return fmt.Errorf("L0 purity violation: %s imports %s", filePath, impPath)
		}
	}
	var nowErr error
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		ident, ok := sel.X.(*ast.Ident)
		if ok && ident.Name == "time" && sel.Sel.Name == "Now" {
			nowErr = fmt.Errorf("L0 purity violation: %s calls time.Now", filePath)
			return false
		}
		return true
	})
	return nowErr
}

// TestPTH007_L0Purity checks L0 packages have no forbidden I/O imports or time.Now() calls.
func TestPTH007_L0Purity(t *testing.T) {
	root := v2Root(t)
	internalDir := filepath.Join(root, "internal")
	fset := token.NewFileSet()

	for pkg, layer := range packageLayers {
		if layer != 0 {
			continue
		}
		pkgDir := filepath.Join(internalDir, filepath.FromSlash(pkg))
		entries, err := os.ReadDir(pkgDir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("read %s: %v", pkgDir, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			full := filepath.Join(pkgDir, e.Name())
			f, parseErr := parser.ParseFile(fset, full, nil, 0)
			if parseErr != nil {
				t.Errorf("parse %s: %v", full, parseErr)
				continue
			}
			if purErr := checkL0FileAST(f, full); purErr != nil {
				t.Error(purErr)
			}
		}
	}

	// Negative fixture check
	badSrc := `package bad
import "time"
func f() { _ = time.Now() }`
	badFile, err := parser.ParseFile(fset, "bad.go", badSrc, 0)
	if err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	if err := checkL0FileAST(badFile, "bad.go"); err == nil {
		t.Error("expected L0 fixture calling time.Now() to fail")
	}
}

// TestPTH008_TestsupportIsolation verifies no non-test, non-testseams file imports testsupport.
func TestPTH008_TestsupportIsolation(t *testing.T) {
	root := v2Root(t)
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		if strings.Contains(filepath.ToSlash(path), "internal/testsupport") {
			return nil
		}
		f, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			t.Errorf("parse %s: %v", path, parseErr)
			return nil
		}
		// Check if file has //go:build testseams
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				if strings.Contains(c.Text, "go:build") && strings.Contains(c.Text, "testseams") {
					return nil
				}
			}
		}
		for _, imp := range f.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			if strings.HasPrefix(impPath, "aam/internal/testsupport") {
				t.Errorf("testsupport isolation violation: %s imports %s without testseams build tag", path, impPath)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
}

// TestPTH009_CmdAamImportsOnlyCli verifies cmd/aam imports only cli (+ stdlib os).
func TestPTH009_CmdAamImportsOnlyCli(t *testing.T) {
	root := v2Root(t)
	_, cliErr := os.Stat(filepath.Join(root, "internal", "cli"))
	cliExists := cliErr == nil

	fset := token.NewFileSet()
	mainPath := filepath.Join(root, "cmd", "aam", "main.go")
	f, err := parser.ParseFile(fset, mainPath, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse %s: %v", mainPath, err)
	}
	for _, imp := range f.Imports {
		impPath := strings.Trim(imp.Path.Value, `"`)
		if impPath == "os" || impPath == "aam/internal/cli" {
			continue
		}
		// Before M0-C26 creates internal/cli, main.go is a skeleton printing buildinfo.String().
		if !cliExists && (impPath == "aam/internal/buildinfo" || impPath == "fmt") {
			continue
		}
		t.Errorf("cmd/aam/main.go must import only aam/internal/cli (+ os), found %q", impPath)
	}
}
