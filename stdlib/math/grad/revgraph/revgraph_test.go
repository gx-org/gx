package revgraph

import (
	"go/token"
	"strings"
	"testing"

	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/builder/testbuild"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/src/gx/ast"
)

func TestNewRegistersPackageDecls(t *testing.T) {
	const src = `
package testpkg

const pkgConst = float32(1.0)

type PkgType struct {
	v float32
}

var pkgVar, pkgVar2 int32

func helper(x float32) float32 {
	return x
}

func Target(x float32) float32 {
	return helper(x) + pkgConst
}
`
	pkg := builder.New().NewIncrementalPackage("testpkg")
	if err := pkg.Build(src); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}
	fn := pkg.IR().FindFunc("Target")
	if fn == nil {
		t.Fatalf("function Target not found")
	}
	macro := &ir.Macro{
		MetaCore: ir.MetaCore{
			Src:   &ast.FuncDecl{Name: &ast.Ident{Name: "Reverse"}},
			FFile: fn.File(),
		},
	}
	macroCall := elements.NewMacroCall(macro, fn.File(), nil)
	g, err := New(&macroCall, fn)
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}

	for _, name := range []string{"pkgConst", "PkgType", "pkgVar", "pkgVar2", "helper", "Target"} {
		if !g.unames.Has(name) {
			t.Errorf("g.unames.Has(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"unregistered", "_", ""} {
		if g.unames.Has(name) {
			t.Errorf("g.unames.Has(%q) = true, want false", name)
		}
	}
}

type wantImportSpec struct {
	name string
	path string
}

func newGraphForImportTest(t *testing.T, pkgDir, src, funcName string, deps ...testbuild.Test) *Graph {
	t.Helper()
	bld := testbuild.NewLocalBuilder()
	bld.Continue(t, deps...)
	pkg, err := bld.Build(pkgDir, src)
	if err != nil {
		t.Fatalf("Build() failed: %v", err)
	}
	var fn ir.Func
	if parts := strings.Split(funcName, "."); len(parts) == 2 {
		fn = ir.MethodByName(pkg.IR().Decls.TypeByName(parts[0]), parts[1])
	} else {
		fn = pkg.IR().FindFunc(funcName)
	}
	if fn == nil {
		t.Fatalf("function %s not found", funcName)
	}
	macro := &ir.Macro{
		MetaCore: ir.MetaCore{
			Src:   &ast.FuncDecl{Name: &ast.Ident{Name: "Reverse"}},
			FFile: fn.File(),
		},
	}
	macroCall := elements.NewMacroCall(macro, fn.File(), nil)
	g, err := New(&macroCall, fn)
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	return g
}

func checkExtraImports(t *testing.T, got []*ast.ImportSpec, want []wantImportSpec) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("len(ExtraImports()) = %d, want %d (got=%v)", len(got), len(want), got)
	}
	for i, w := range want {
		spec := got[i]
		if w.name == "" {
			if spec.Name != nil {
				t.Errorf("ExtraImports()[%d].Name = %q, want nil", i, spec.Name.Name)
			}
		} else {
			if spec.Name == nil || spec.Name.Name != w.name {
				var gotName string
				if spec.Name != nil {
					gotName = spec.Name.Name
				}
				t.Errorf("ExtraImports()[%d].Name = %q, want %q", i, gotName, w.name)
			}
		}
		if spec.Path == nil || spec.Path.Kind != token.STRING || spec.Path.Value != w.path {
			t.Errorf("ExtraImports()[%d].Path = %+v, want STRING %s", i, spec.Path, w.path)
		}
	}
}

func TestEnsureImport(t *testing.T) {
	numPkg := testbuild.DeclarePackage{
		Src: `
package num

func Helper(x float32) float32 {
	return x
}
`,
	}
	otherNumPkg := testbuild.DeclarePackage{
		Path: "other",
		Src: `
package num

func Helper(x float32) float32 {
	return x
}
`,
	}

	tests := []struct {
		name       string
		pkgDir     string
		src        string
		funcName   string
		pkgPath    string
		wantIdent  string
		wantExtras []wantImportSpec
	}{
		{
			name: "same_package",
			src: `
package num

func Target(x float32) float32 {
	return x
}
`,
			pkgPath:   "num",
			wantIdent: "",
		},
		{
			name:   "same_nested_package",
			pkgDir: "a",
			src: `
package num

func Target(x float32) float32 {
	return x
}
`,
			pkgPath:   "a/num",
			wantIdent: "",
		},
		{
			name: "existing_unshadowed_import",
			src: `
package testpkg

import "num"

func Target(x float32) float32 {
	return num.Helper(x)
}
`,
			pkgPath:   "num",
			wantIdent: "num",
		},
		{
			name: "existing_aliased_import",
			src: `
package testpkg

import mynum "num"

func Target(x float32) float32 {
	return mynum.Helper(x)
}
`,
			pkgPath:   "num",
			wantIdent: "mynum",
		},
		{
			name: "blank_import",
			src: `
package testpkg

import _ "num"

func Target(x float32) float32 {
	return x
}
`,
			pkgPath:    "num",
			wantIdent:  "num",
			wantExtras: []wantImportSpec{{path: `"num"`}},
		},
		{
			name: "dot_import",
			src: `
package testpkg

import . "num"

func Target(x float32) float32 {
	return x
}
`,
			pkgPath:    "num",
			wantIdent:  "num",
			wantExtras: []wantImportSpec{{path: `"num"`}},
		},
		{
			name: "shadowed_by_receiver",
			src: `
package testpkg

import "num"

type S struct {
	v float32
}

func (num S) Target(x float32) float32 {
	return num.v + x
}
`,
			funcName:   "S.Target",
			pkgPath:    "num",
			wantIdent:  "num1",
			wantExtras: []wantImportSpec{{name: "num1", path: `"num"`}},
		},
		{
			name: "shadowed_by_param",
			src: `
package testpkg

import "num"

func Target(num float32) float32 {
	return num
}
`,
			pkgPath:    "num",
			wantIdent:  "num1",
			wantExtras: []wantImportSpec{{name: "num1", path: `"num"`}},
		},
		{
			name: "shadowed_by_gen_param",
			src: `
package testpkg

import "num"

type floats interface {
	float32 | float64
}

func Target[num floats](x num) num {
	return x
}
`,
			pkgPath:    "num",
			wantIdent:  "num_1",
			wantExtras: []wantImportSpec{{name: "num_1", path: `"num"`}},
		},
		{
			name: "shadowed_by_result",
			src: `
package testpkg

import "num"

func Target(x float32) (num float32) {
	return x
}
`,
			pkgPath:    "num",
			wantIdent:  "num1",
			wantExtras: []wantImportSpec{{name: "num1", path: `"num"`}},
		},
		{
			name: "aliased_import_shadowed_by_param",
			src: `
package testpkg

import mynum "num"

func Target(mynum float32) float32 {
	return mynum
}
`,
			pkgPath:    "num",
			wantIdent:  "num",
			wantExtras: []wantImportSpec{{path: `"num"`}},
		},
		{
			name: "missing_import_no_collision",
			src: `
package testpkg

func Target(x float32) float32 {
	return x
}
`,
			pkgPath:    "num",
			wantIdent:  "num",
			wantExtras: []wantImportSpec{{path: `"num"`}},
		},
		{
			name: "missing_import_package_decl_collision",
			src: `
package testpkg

func num(x float32) float32 {
	return x
}

func Target(x float32) float32 {
	return num(x)
}
`,
			pkgPath:    "num",
			wantIdent:  "num_1",
			wantExtras: []wantImportSpec{{name: "num_1", path: `"num"`}},
		},
		{
			name: "missing_import_other_import_collision",
			src: `
package testpkg

import "other/num"

func Target(x float32) float32 {
	return num.Helper(x)
}
`,
			pkgPath:    "num",
			wantIdent:  "num_1",
			wantExtras: []wantImportSpec{{name: "num_1", path: `"num"`}},
		},
		{
			name: "missing_import_param_collision",
			src: `
package testpkg

func Target(num float32) float32 {
	return num
}
`,
			pkgPath:    "num",
			wantIdent:  "num1",
			wantExtras: []wantImportSpec{{name: "num1", path: `"num"`}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			funcName := tc.funcName
			if funcName == "" {
				funcName = "Target"
			}
			g := newGraphForImportTest(t, tc.pkgDir, tc.src, funcName, numPkg, otherNumPkg)
			if got := g.ExtraImports(); got != nil {
				t.Fatalf("initial ExtraImports() = %v, want nil", got)
			}

			got := g.EnsureImport(tc.pkgPath)
			if got != tc.wantIdent {
				t.Errorf("EnsureImport(%q) = %q, want %q", tc.pkgPath, got, tc.wantIdent)
			}
			checkExtraImports(t, g.ExtraImports(), tc.wantExtras)

			if got2 := g.EnsureImport(tc.pkgPath); got2 != tc.wantIdent {
				t.Errorf("second EnsureImport(%q) = %q, want %q", tc.pkgPath, got2, tc.wantIdent)
			}
			checkExtraImports(t, g.ExtraImports(), tc.wantExtras)
		})
	}
}

func TestEnsureImportMultiplePathsSameBaseName(t *testing.T) {
	g := newGraphForImportTest(t, "", `
package testpkg

func Target(x float32) float32 {
	return x
}
`, "Target")

	gotA := g.EnsureImport("a/foo")
	gotB := g.EnsureImport("b/foo")
	if gotA != "foo" {
		t.Errorf("EnsureImport(%q) = %q, want %q", "a/foo", gotA, "foo")
	}
	if gotB == "" || gotB == gotA {
		t.Errorf("EnsureImport(%q) = %q, want distinct non-empty alias from %q", "b/foo", gotB, gotA)
	}
	wantExtras := []wantImportSpec{
		{path: `"a/foo"`},
		{name: gotB, path: `"b/foo"`},
	}
	checkExtraImports(t, g.ExtraImports(), wantExtras)

	if gotA2 := g.EnsureImport("a/foo"); gotA2 != gotA {
		t.Errorf("cached EnsureImport(%q) = %q, want %q", "a/foo", gotA2, gotA)
	}
	if gotB2 := g.EnsureImport("b/foo"); gotB2 != gotB {
		t.Errorf("cached EnsureImport(%q) = %q, want %q", "b/foo", gotB2, gotB)
	}
	checkExtraImports(t, g.ExtraImports(), wantExtras)
}
