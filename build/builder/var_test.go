// Copyright 2025 Google LLC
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

package builder_test

import (
	"testing"

	"github.com/gx-org/gx/build/builder/testbuild"
	"github.com/gx-org/gx/build/importers"
	"github.com/gx-org/gx/build/ir"
	irh "github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/stdlib"
)

func TestVars(t *testing.T) {
	vrA := &ir.VarExpr{
		Decl:  &ir.VarSpec{TypeV: ir.IntType()},
		VName: irh.IdentAST("a"),
	}
	vrA.Decl.Exprs = append(vrA.Decl.Exprs, vrA)
	testbuild.RunWith(t,
		[]importers.Importer{stdlib.Importer()},
		testbuild.Decl{
			Src: `var a int`,
			Want: []ir.IR{
				vrA.Decl,
			},
		},
		testbuild.Decl{
			Src: `
import "dtype"

var a int

func f[T dtype.Floats]([a]float32) [a]float32
`,
		},
	)
}

func TestLocalVar(t *testing.T) {
	aStorage1 := &ir.VarExpr{VName: irh.IdentAST("a")}
	aDeclSpec := &ir.VarSpec{
		TypeV: ir.Int32Type(),
		Exprs: []*ir.VarExpr{aStorage1},
	}
	aStorage1.Decl = aDeclSpec

	aStorage2 := &ir.VarExpr{VName: irh.IdentAST("a")}
	bStorage := &ir.VarExpr{VName: irh.IdentAST("b")}
	abDeclSpec := &ir.VarSpec{
		TypeV: ir.Int32Type(),
		Exprs: []*ir.VarExpr{aStorage2, bStorage},
	}
	aStorage2.Decl = abDeclSpec
	bStorage.Decl = abDeclSpec

	testbuild.Run(t,
		testbuild.Decl{
			Src: `
func F() int32 {
    var a int32
    return a
}
`,
			Want: []ir.IR{
				&ir.FuncDecl{
					FType: irh.FuncType(
						nil, nil,
						irh.Fields(),
						irh.Fields(ir.Int32Type()),
					),
					Body: irh.Block(
						&ir.DeclStmt{
							Decls: []*ir.VarSpec{aDeclSpec},
						},
						&ir.ReturnStmt{
							Results: []ir.Expr{irh.Ident(aStorage1)},
						},
					),
				},
			},
		},
		testbuild.Decl{
			Src: `
func F() (int32, int32) {
    var a, b int32
    return a, b
}
`,
			Want: []ir.IR{
				&ir.FuncDecl{
					FType: irh.FuncType(
						nil, nil,
						irh.Fields(),
						irh.Fields(ir.Int32Type(), ir.Int32Type()),
					),
					Body: irh.Block(
						&ir.DeclStmt{
							Decls: []*ir.VarSpec{abDeclSpec},
						},
						&ir.ReturnStmt{
							Results: []ir.Expr{irh.Ident(aStorage2), irh.Ident(bStorage)},
						},
					),
				},
			},
		},
		testbuild.Decl{
			Src: `
func F() int32 {
    var a, a int32
    return a
}
`,
			Err: "redeclared in this block",
		},
		func() testbuild.Decl {
			spec := &ir.VarSpec{TypeV: ir.Float32Type()}
			aVar := &ir.VarExpr{
				Decl:  spec,
				VName: irh.IdentAST("a"),
				Val:   irh.IntNumberAs(2, ir.Float32Type()),
			}
			spec.Exprs = []*ir.VarExpr{aVar}
			return testbuild.Decl{
				Src: `
func F() float32 {
	var a float32 = 2
	return a
}
`,
				Want: []ir.IR{
					&ir.FuncDecl{
						FType: irh.FuncType(
							nil, nil,
							irh.Fields(),
							irh.Fields(ir.Float32Type()),
						),
						Body: irh.Block(
							&ir.DeclStmt{Decls: []*ir.VarSpec{spec}},
							&ir.ReturnStmt{Results: []ir.Expr{irh.Ident(aVar)}},
						),
					},
				},
			}
		}(),
		func() testbuild.Decl {
			spec := &ir.VarSpec{}
			aVar := &ir.VarExpr{
				Decl:  spec,
				VName: irh.IdentAST("a"),
				Typ:   ir.IntType(),
				Val:   irh.IntNumberAs(2, ir.IntType()),
			}
			spec.Exprs = []*ir.VarExpr{aVar}
			return testbuild.Decl{
				Src: `
func F() int {
	var a = 2
	return a
}
`,
				Want: []ir.IR{
					&ir.FuncDecl{
						FType: irh.FuncType(
							nil, nil,
							irh.Fields(),
							irh.Fields(ir.IntType()),
						),
						Body: irh.Block(
							&ir.DeclStmt{Decls: []*ir.VarSpec{spec}},
							&ir.ReturnStmt{Results: []ir.Expr{irh.Ident(aVar)}},
						),
					},
				},
			}
		}(),
		func() testbuild.Decl {
			spec := &ir.VarSpec{}
			aVar := &ir.VarExpr{
				Decl:  spec,
				VName: irh.IdentAST("a"),
				Typ:   ir.IntType(),
				Val:   irh.IntNumberAs(1, ir.IntType()),
			}
			bVar := &ir.VarExpr{
				Decl:  spec,
				VName: irh.IdentAST("b"),
				Typ:   ir.Float32Type(),
				Val: &ir.CastExpr{
					X:   irh.IntNumberAs(2, ir.Float32Type()),
					Typ: ir.Float32Type(),
				},
			}
			spec.Exprs = []*ir.VarExpr{aVar, bVar}
			return testbuild.Decl{
				Src: `
func F() (int, float32) {
	var a, b = 1, float32(2)
	return a, b
}
`,
				Want: []ir.IR{
					&ir.FuncDecl{
						FType: irh.FuncType(
							nil, nil,
							irh.Fields(),
							irh.Fields(ir.IntType(), ir.Float32Type()),
						),
						Body: irh.Block(
							&ir.DeclStmt{Decls: []*ir.VarSpec{spec}},
							&ir.ReturnStmt{Results: []ir.Expr{irh.Ident(aVar), irh.Ident(bVar)}},
						),
					},
				},
			}
		}(),
		localVarPairCase(`
func pair() (int32, float32) { return 1, 2 }
func F() (int32, float32) {
	var a, b = pair()
	return a, b
}
`, nil, ir.Int32Type(), ir.Float32Type()),
		localVarPairCase(`
func pair() (float32, float32) { return 1, 2 }
func F() (float32, float32) {
	var a, b float32 = pair()
	return a, b
}
`, ir.Float32Type(), ir.Float32Type(), ir.Float32Type()),
		testbuild.Decl{
			Src: `
func pair() (float32, uint32) { return 1, 2 }
func F() float32 {
	var a, b Undef = pair() // ERROR undefined: Undef
	return 0
}
`,
		},
		testbuild.Decl{
			Src: `
//gx:compeval
func fCompevalPairRequire(n int) (int, int) {
	require(n > 0)
	return n, n + 1
}

func F() int {
	var a, b = fCompevalPairRequire(0) // ERROR condition n > 0 not satisfied
	return a + b
}
`,
		},
	)
}

func localVarPairCase(src string, explicitType ir.Type, t0, t1 ir.Type) testbuild.Decl {
	pairDecl := &ir.FuncDecl{
		Src:   &ast.FuncDecl{Name: irh.IdentAST("pair")},
		FType: irh.FuncType(nil, nil, irh.Fields(), irh.Fields(t0, t1)),
		Body:  irh.SingleReturn(irh.IntNumberAs(1, t0), irh.IntNumberAs(2, t1)),
	}
	spec := &ir.VarSpec{TypeV: explicitType, Call: &ir.FuncCallExpr{Callee: irh.FuncExpr(pairDecl)}}
	aVar, bVar := &ir.VarExpr{Decl: spec, VName: irh.IdentAST("a")}, &ir.VarExpr{Decl: spec, VName: irh.IdentAST("b")}
	if explicitType == nil {
		aVar.Typ, bVar.Typ = t0, t1
	}
	spec.Exprs = []*ir.VarExpr{aVar, bVar}
	return testbuild.Decl{
		Src: src,
		Want: []ir.IR{
			pairDecl,
			&ir.FuncDecl{
				FType: irh.FuncType(nil, nil, irh.Fields(), irh.Fields(t0, t1)),
				Body: irh.Block(
					&ir.DeclStmt{Decls: []*ir.VarSpec{spec}},
					&ir.ReturnStmt{Results: []ir.Expr{irh.Ident(aVar), irh.Ident(bVar)}},
				),
			},
		},
	}
}
