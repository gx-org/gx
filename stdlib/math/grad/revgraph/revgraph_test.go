package revgraph

import (
	"testing"

	"github.com/gx-org/gx/build/builder"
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
