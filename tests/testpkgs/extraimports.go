package testpkgs

import (
	"go/token"

	"github.com/gx-org/gx/build/builder/testbuild"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/src/gx/ast"
)

// TestExtraImportHelper declares a helper package imported via synthetic macro extra imports.
var TestExtraImportHelper = testbuild.DeclarePackage{
	Src: `
package testextraimporthelper

func Val() float32 { return 7 }
`,
}

// TestExtraImports declares a macro package that attaches caller-specified extra imports to synthetic functions.
var TestExtraImports = testbuild.DeclarePackage{
	Src: `
package testextraimports

//gx:irmacro
func Make(alias, pathLit string) any
`,
	Post: func(pkg *ir.Package) {
		mac := pkg.FindFunc("Make").(*ir.Macro)
		mac.BuildSynthetic = ir.MacroImpl(newExtraImportMacro)
	},
}

type extraImportMacro struct {
	elements.MacroCall
	extra []*ast.ImportSpec
}

var _ ir.FuncASTBuilder = (*extraImportMacro)(nil)

func newExtraImportMacro(file *ir.File, call *ir.FuncCallExpr, mac *ir.Macro, args []ir.Element) (ir.MacroElement, error) {
	alias, err := elements.StringFromElement(args[0])
	if err != nil {
		return nil, err
	}
	pathLit, err := elements.StringFromElement(args[1])
	if err != nil {
		return nil, err
	}
	var name *ast.Ident
	if alias != "" {
		name = &ast.Ident{Name: alias}
	}
	return &extraImportMacro{
		MacroCall: elements.NewMacroCall(mac, file, call),
		extra: []*ast.ImportSpec{{
			Name: name,
			Path: &ast.BasicLit{Kind: token.STRING, Value: pathLit},
		}},
	}, nil
}

func (m *extraImportMacro) BuildDecl(ir.PkgFunc) (*ir.File, ir.Expr, *ast.FuncDecl, bool) {
	return m.CallFile(), nil, &ast.FuncDecl{
		Type: &ast.FuncType{
			Results: &ast.FieldList{
				List: []*ast.Field{{Type: &ast.Ident{Name: "float32"}}},
			},
		},
	}, true
}

func (m *extraImportMacro) ExtraImports() []*ast.ImportSpec {
	return m.extra
}

func (m *extraImportMacro) BuildBody(ir.Fetcher, ir.Func) (*ast.BlockStmt, bool) {
	pkgIdent := "testextraimporthelper"
	if len(m.extra) > 0 && m.extra[0].Name != nil {
		pkgIdent = m.extra[0].Name.Name
	}
	return &ast.BlockStmt{
		List: []ast.Stmt{
			&ast.ReturnStmt{
				Results: []ast.Expr{
					&ast.CallExpr{
						Fun: &ast.SelectorExpr{
							X:   &ast.Ident{Name: pkgIdent},
							Sel: &ast.Ident{Name: "Val"},
						},
					},
				},
			},
		},
	}, true
}
