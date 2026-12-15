package testpkgs

import (
	"embed"

	"github.com/gx-org/gx/build/importers"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

//go:embed testsamepkgbuiltin/*.gx
var samePkgBuiltinFS embed.FS

type samePkgBuiltinImporter struct{}

// TestSamePkgBuiltin declares a package calling an imported //gx:compeval builtin
// across generic functions in multiple files of the same package.
var TestSamePkgBuiltin importers.Importer = samePkgBuiltinImporter{}

func (samePkgBuiltinImporter) Support(path string) bool { return path == "testsamepkgbuiltin" }

func (samePkgBuiltinImporter) Import(bld importers.Builder, _ string) (importers.Package, error) {
	pkg, err := bld.NewPackage("", "testsamepkgbuiltin")
	if err != nil {
		return nil, err
	}
	fn := &ir.FuncBuiltin{
		Src:   &ast.FuncDecl{Name: irhelper.IdentAST("sameShape")},
		FFile: &ir.File{Package: pkg.IR()},
		FType: irhelper.CompEvalFuncType(irhelper.Fields("s", ir.IntSliceType()), irhelper.Fields(ir.IntSliceType())),
		Impl:  sameShapeImpl{},
	}
	if err := pkg.ImportIR(&ir.Declarations{Funcs: []ir.PkgFunc{fn}}); err != nil {
		return nil, err
	}
	return pkg, pkg.BuildFiles(samePkgBuiltinFS, []string{"testsamepkgbuiltin/a.gx", "testsamepkgbuiltin/b.gx"})
}

type sameShapeImpl struct{}

func (sameShapeImpl) Name() string { return "sameShape" }
func (sameShapeImpl) BuildFuncType(_ ir.TypeEval, call *ir.FuncCallExpr) (*ir.FuncType, error) {
	return call.Callee.Func().FuncType(), nil
}
func (sameShapeImpl) Implementation() any {
	return elements.FuncBuiltin(func(env *engine.Env, _ *ir.FuncCallExpr, _ *ir.FuncType, _ ir.Element, _, args []ir.Element) ([]ir.Element, error) {
		_, err := args[0].(elements.ISlice).Length(env.ExprEval())
		return []ir.Element{args[0]}, err
	})
}
