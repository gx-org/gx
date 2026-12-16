// Copyright 2024 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package grad implement GX functions to compute the gradient of GX functions.
package grad

import (
	"go/token"

	"github.com/pkg/errors"
	"github.com/gx-org/gx/base/uname"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/stdlib/builtin"
	"github.com/gx-org/gx/stdlib/math/grad/revgraph"
	"github.com/gx-org/gx/stdlib/math/grad/special"
	"github.com/gx-org/gx/stdlib/math/grad/wrt"
)

// Package description of the GX meta/grad package.
var Package = builtin.PackageBuilder{
	FullPath: "math/grad",
	Builders: []builtin.Builder{
		builtin.ParseSource(),
		builtin.RegisterMacro("Func", FuncGrad),
		builtin.RegisterMacro("Reverse", Reverse),
		builtin.RegisterFuncAnnotator("Set", SetGrad),
		builtin.RegisterFuncAnnotator("SetFor", SetGradFor),
		builtin.RegisterFuncAnnotator("SetVJP", SetVJP),
		builtin.RegisterFieldAnnotator("Label", Label),
	},
}

type gradMacro struct {
	elements.MacroCall
	unames *uname.Unique

	target   ir.PkgFunc
	recv     ir.Expr
	wrtField *ir.Field
	revgraph *revgraph.Graph
}

var _ ir.FuncASTBuilder = (*gradMacro)(nil)

func findParamField(file *ir.File, src ir.Node, fn ir.Func, name string) (*ir.Field, error) {
	if ir.ValidName(name) {
		ftype := fn.FuncType()
		if recv := ftype.ReceiverField(); recv != nil && recv.Name != nil && recv.Name.Name == name {
			return recv, nil
		}
		if ftype.Params != nil {
			if field := ftype.Params.FindField(name); field != nil {
				return field, nil
			}
		}
	}
	return nil, fmterr.Errorf(file.FileSet(), src.Node(), "no parameter named %q in %s", name, fn.ReferString(file))
}

func registerPackageDecls(unames *uname.Unique, decls *ir.Declarations) {
	for _, spec := range decls.Consts {
		for _, expr := range spec.Exprs {
			if ir.ValidIdent(expr.VName) {
				unames.Register(expr.VName.Name)
			}
		}
	}
	for _, tp := range decls.Types {
		if ir.ValidName(tp.Name()) {
			unames.Register(tp.Name())
		}
	}
	for _, fn := range decls.Funcs {
		if ir.ValidName(fn.Name()) {
			unames.Register(fn.Name())
		}
	}
	for _, spec := range decls.Vars {
		for _, expr := range spec.Exprs {
			if ir.ValidIdent(expr.VName) {
				unames.Register(expr.VName.Name)
			}
		}
	}
}

// FuncGrad computes the gradient of a function.
func FuncGrad(file *ir.File, call *ir.FuncCallExpr, mac *ir.Macro, args []ir.Element) (ir.MacroElement, error) {
	fn, err := interp.PkgFuncFromElement(args[0])
	if err != nil {
		return nil, err
	}
	recv, err := extractReceiverIR(fn, call.Args[0])
	if err != nil {
		return nil, err
	}
	fType := fn.FuncType()
	if fType.Results.Len() != 1 {
		return nil, errors.Errorf("%s expects 1 result but %s returns %d results", mac.ReferString(file), fn.ReferString(file), fn.FuncType().Results.Len())
	}
	wrtS, err := elements.StringFromElement(args[1])
	if err != nil {
		return nil, err
	}
	wrtField, err := findParamField(file, call, fn, wrtS)
	if err != nil {
		return nil, err
	}
	m := &gradMacro{
		MacroCall: elements.NewMacroCall(mac, file, call),
		unames:    uname.New(),
		target:    fn,
		recv:      recv,
		wrtField:  wrtField,
	}
	if m.revgraph, err = revgraph.New(&m.MacroCall, fn); err != nil {
		return nil, err
	}
	m.unames.RegisterFieldNames(fType.GenParams.Fields)
	m.unames.RegisterFieldNames(fType.Receiver)
	m.unames.RegisterFieldNames(fType.Params)
	m.unames.RegisterFieldNames(fType.Results)
	if ir.ValidName(fn.Name()) {
		m.unames.Register(fn.Name())
	}
	targetFile := fn.File()
	for _, imp := range targetFile.Imports {
		if ir.ValidName(imp.Name()) {
			m.unames.Register(imp.Name())
		}
	}
	registerPackageDecls(m.unames, targetFile.Package.Decls)
	m.unames.Register(file.FindImport(mac.File().Package.Path()).Name())
	return m, nil
}

func typeParamsOf(fields *ir.FieldList) *ast.FieldList {
	if fields == nil {
		return nil
	}
	return fields.Src
}

func fieldGroupType(grp *ir.FieldGroup) ast.Expr {
	if grp.Src != nil && grp.Src.Type != nil {
		return grp.Src.Type
	}
	return grp.Type.Expr()
}

func nameFields(unames *uname.Unique, root string, list *ir.FieldList) *ast.FieldList {
	if list == nil {
		return nil
	}
	namedList := &ast.FieldList{
		List: make([]*ast.Field, len(list.List)),
	}
	for iGroup, grp := range list.List {
		var names []*ast.Ident
		if len(grp.Fields) == 0 {
			names = []*ast.Ident{{Name: unames.Name(root)}}
		} else {
			names = make([]*ast.Ident, len(grp.Fields))
			for iField, field := range grp.Fields {
				if ir.ValidIdent(field.Name) {
					names[iField] = field.Name
				} else {
					names[iField] = &ast.Ident{Name: unames.Name(root)}
				}
			}
		}
		namedList.List[iGroup] = &ast.Field{
			Names: names,
			Type:  fieldGroupType(grp),
		}
	}
	return namedList
}

func (m *gradMacro) BuildDecl(fn ir.PkgFunc) (*ir.File, ir.Expr, *ast.FuncDecl, bool) {
	fType := m.target.FuncType()
	results := &ast.FieldList{List: []*ast.Field{
		{Type: fieldGroupType(fType.Results.Fields()[0].Group)},
		{Type: fieldGroupType(m.wrtField.Group)},
	}}
	params := nameFields(m.unames, "par", fType.Params)
	if params == nil {
		params = &ast.FieldList{}
	}
	fDecl := &ast.FuncDecl{
		Recv: nameFields(m.unames, "recv", fType.Receiver),
		Type: &ast.FuncType{
			TypeParams: typeParamsOf(fType.GenParams.Fields),
			Params:     params,
			Results:    results,
		},
	}
	return m.target.File(), m.recv, fDecl, true
}

func (m *gradMacro) BuildBody(fetcher ir.Fetcher, fn ir.Func) (*ast.BlockStmt, bool) {
	gradPkgFullName := m.MacroCall.From().File().Package.Path()
	imp := m.CallFile().FindImport(gradPkgFullName)
	y := &ast.Ident{Name: m.unames.Name("y")}
	resIdent := &ast.Ident{Name: m.unames.Name("res")}
	outType := m.target.FuncType().Results.Fields()[0].Type()
	vjps := m.revgraph.VJPs()
	vjpVars := make([]ast.Expr, len(vjps))
	var wrtVJP ast.Expr
	for i, vjp := range vjps {
		if vjp.Same([]*ir.Field{m.wrtField}) {
			wrtVJP = &ast.Ident{Name: m.unames.Name(wrt.ToName(vjp.Name()) + "VJP")}
			vjpVars[i] = wrtVJP
		} else {
			vjpVars[i] = &ast.Ident{Name: ir.Blank}
		}
	}
	reverseArg := m.Call().Args[0].Expr()
	if recvField := fn.FuncType().ReceiverField(); recvField != nil {
		reverseArg = &ast.SelectorExpr{
			X:   recvField.Name,
			Sel: &ast.Ident{Name: m.target.Name()},
		}
	}
	params := fn.FuncType().Params.Fields()
	callArgs := make([]ast.Expr, len(params))
	for i, param := range params {
		callArgs[i] = param.Name
	}
	return &ast.BlockStmt{List: []ast.Stmt{
		&ast.AssignStmt{
			Tok: token.DEFINE,
			Lhs: append([]ast.Expr{y}, vjpVars...),
			Rhs: []ast.Expr{
				&ast.CallExpr{
					Fun: &ast.CallExpr{
						Fun: &ast.SelectorExpr{
							X:   imp.NameDef(),
							Sel: &ast.Ident{Name: "Reverse"},
						},
						Args: []ast.Expr{reverseArg},
					},
					Args: callArgs,
				},
			},
		},
		&ast.AssignStmt{
			Tok: token.DEFINE,
			Lhs: []ast.Expr{resIdent},
			Rhs: []ast.Expr{special.OneExpr().CastIfRequired(outType).AST()},
		},
		&ast.ReturnStmt{
			Results: []ast.Expr{
				y,
				&ast.CallExpr{
					Fun:  wrtVJP,
					Args: []ast.Expr{resIdent},
				},
			},
		},
	}}, true
}
