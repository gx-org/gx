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
	"testing/fstest"

	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/builder/testbuild"
	"github.com/gx-org/gx/build/ir"
	irh "github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

func TestCompEval(t *testing.T) {
	testbuild.Run(t,
		testbuild.Decl{
			Src: `
//gx:compeval
func returnTwo() float32 {
	return 2
}
`,
			Want: []ir.IR{
				&ir.FuncDecl{
					FType: irh.CompEvalFuncType(
						irh.Fields(),
						irh.Fields(ir.Float32Type()),
					),
					Body: irh.Block(
						&ir.ReturnStmt{
							Results: []ir.Expr{
								irh.IntNumberAs(2, ir.Float32Type()),
							},
						},
					)},
			},
		},
	)
}

func TestBuiltin(t *testing.T) {
	testbuild.Run(t,
		testbuild.Decl{
			Src: `func returnTwo() float32`,
			Want: []ir.IR{
				&ir.FuncBuiltin{
					FType: irh.FuncType(
						nil, nil,
						irh.Fields(),
						irh.Fields(ir.Float32Type()),
					),
				},
			},
		},
		testbuild.Decl{
			Src: `func returnTwo(x int32) x // ERROR x not a type`,
		},
	)
}

func TestBuiltinMethods(t *testing.T) {
	typeA := &ir.NamedType{
		FFile:      wantFile,
		Src:        &ast.TypeSpec{Name: irh.IdentAST("A")},
		Underlying: ir.TypeExpr(nil, ir.Uint32Type()),
	}
	funF := &ir.FuncBuiltin{
		FType: irh.FuncType(
			nil,
			irh.Fields(typeA),
			irh.Fields(ir.Uint32Type()),
			irh.Fields(ir.Uint32Type()),
		),
	}
	typeA.Meths = []ir.PkgFunc{funF}
	testbuild.Run(t,
		testbuild.Decl{
			Src: `
type A uint32
func (A) F(uint32) uint32
`,
			Want: []ir.IR{
				typeA,
			},
		},
	)
}

func TestFuncDecl1(t *testing.T) {
	aField := irh.Field("a", ir.Int32Type(), nil)
	returnTwoFunc := &ir.FuncDecl{
		Src: &ast.FuncDecl{Name: &ast.Ident{Name: "returnTwo"}},
		FType: irh.FuncType(
			nil, nil,
			irh.Fields(),
			irh.Fields(ir.Float32Type()),
		),
		Body: irh.Block(
			&ir.ReturnStmt{
				Results: []ir.Expr{
					irh.IntNumberAs(2, ir.Float32Type()),
				},
			},
		)}
	testbuild.Run(t,
		testbuild.Decl{
			Src: `
func returnTwo() float32 {
	return 2
}
`,
			Want: []ir.IR{returnTwoFunc},
		},
		testbuild.Decl{
			Src: `
func returnTwo() float32 {
	return 2
}

func call() float32 {
	return returnTwo()
}
`,
			Want: []ir.IR{
				returnTwoFunc,
				&ir.FuncDecl{
					FType: irh.FuncType(nil, nil, irh.Fields(), irh.Fields(ir.Float32Type())),
					Body: irh.Block(
						&ir.ReturnStmt{
							Results: []ir.Expr{&ir.FuncCallExpr{
								Callee: irh.FuncExpr(returnTwoFunc),
							}},
						},
					),
				},
			},
		},
		testbuild.Decl{
			Src: `
func withArgs(a int32) int32 {
	return a
}
`,
			Want: []ir.IR{
				&ir.FuncDecl{
					FType: irh.FuncType(
						nil, nil,
						irh.Fields(aField),
						irh.Fields(ir.Int32Type()),
					),
					Body: irh.Block(
						&ir.ReturnStmt{
							Results: []ir.Expr{
								irh.Ident(aField.Storage()),
							},
						},
					)},
			},
		},
		testbuild.Decl{
			Src: `
func namedReturn() (a int32) {
	a = 2
	return
}
`,
			Want: []ir.IR{
				&ir.FuncDecl{
					FType: irh.FuncType(
						nil, nil, irh.Fields(),
						irh.Fields("a", ir.Int32Type()),
					),
					Body: irh.Block(
						&ir.AssignExprStmt{List: []*ir.AssignExpr{
							{
								Storage: irh.CloneFields(irh.Fields("a", ir.Int32Type())).Fields()[0].Storage(),
								X:       irh.IntNumberAs(2, ir.Int32Type()),
							},
						}},
						&ir.ReturnStmt{Src: &ast.ReturnStmt{}},
					)},
			},
		},
	)
}

func TestFuncDecl2(t *testing.T) {
	returnTupleFunc := &ir.FuncDecl{
		Src: &ast.FuncDecl{Name: &ast.Ident{Name: "returnTuple"}},
		FType: irh.FuncType(
			nil, nil,
			irh.Fields(),
			irh.Fields(ir.Float32Type(), ir.Int32Type()),
		),
		Body: irh.Block(
			&ir.ReturnStmt{
				Results: []ir.Expr{
					irh.IntNumberAs(2, ir.Float32Type()),
					irh.IntNumberAs(3, ir.Int32Type()),
				},
			},
		)}
	testbuild.Run(t,
		testbuild.Decl{
			Src: `
func returnTuple() (float32, int32) {
	return 2, 3
}

func call() (float32, int32) {
	return returnTuple()
}
`,
			Want: []ir.IR{
				returnTupleFunc,
				&ir.FuncDecl{
					FType: irh.FuncType(
						nil, nil,
						irh.Fields(),
						irh.Fields(ir.Float32Type(), ir.Int32Type()),
					),
					Body: irh.Block(
						&ir.ReturnStmt{
							Results: []ir.Expr{&ir.FuncCallExpr{
								Callee: irh.FuncExpr(returnTupleFunc),
							}},
						},
					),
				},
			},
		},
	)
}

func TestCallWithLiterals(t *testing.T) {
	oneByOneLiteral := &ir.ArrayLitExpr{
		Typ: irh.ArrayType(ir.Float32Type(), 1, 1),
		Elts: []ir.Expr{
			&ir.ArrayLitExpr{
				Typ:  irh.ArrayType(ir.Float32Type(), 1),
				Elts: []ir.Expr{irh.IntNumberAs(2, ir.Float32Type())},
			},
		},
	}
	fDef := &ir.FuncBuiltin{
		Src: &ast.FuncDecl{Name: &ast.Ident{Name: "f"}},
		FType: irh.FuncType(
			nil, nil,
			irh.Fields(oneByOneLiteral.Typ),
			irh.Fields(ir.Float32Type()),
		),
	}
	testbuild.Run(t,
		testbuild.Decl{
			Src: `
func f([1][1]float32) float32

func call() float32 {
	return f([1][1]float32{{2}})
}
`,
			Want: []ir.IR{
				fDef,
				&ir.FuncDecl{
					FType: irh.FuncType(nil, nil, irh.Fields(), irh.Fields(ir.Float32Type())),
					Body: irh.Block(
						&ir.ReturnStmt{
							Results: []ir.Expr{&ir.FuncCallExpr{
								Callee: irh.FuncExpr(fDef),
								Args:   []ir.Expr{oneByOneLiteral},
							}},
						},
					),
				},
			},
		},
	)
}

func TestUndefinedCallee(t *testing.T) {
	testbuild.Run(t,
		testbuild.Decl{
			Src: `
func f() float32 {
	return g()() // ERROR undefined: g
}
`,
		},
		testbuild.Decl{
			Src: `
func f() float32 {
	a := g()() // ERROR undefined: g
	return a
}
`,
		},
	)

}

type testFuncImpl struct {
	name string
	impl elements.FuncBuiltin
}

func (f *testFuncImpl) Name() string { return f.name }

func (f *testFuncImpl) BuildFuncType(_ ir.TypeEval, call *ir.FuncCallExpr) (*ir.FuncType, error) {
	return call.Callee.Func().FuncType(), nil
}

func (f *testFuncImpl) Implementation() any {
	return f.impl
}

func findBuiltin(t *testing.T, fns []ir.PkgFunc, name string) *ir.FuncBuiltin {
	t.Helper()
	for _, fn := range fns {
		if fn.Name() != name {
			continue
		}
		builtin, ok := fn.(*ir.FuncBuiltin)
		if !ok {
			t.Fatalf("%s has type %T, want *ir.FuncBuiltin", name, fn)
		}
		return builtin
	}
	t.Fatalf("%s not found in declarations", name)
	return nil
}

func newShapeStubImpl(name string, calls *int) *testFuncImpl {
	return &testFuncImpl{
		name: name,
		impl: func(env *engine.Env, _ *ir.FuncCallExpr, _ *ir.FuncType, _ ir.Element, _, args []ir.Element) ([]ir.Element, error) {
			*calls++
			if _, err := args[0].(elements.ISlice).Length(env.ExprEval()); err != nil {
				return nil, err
			}
			return []ir.Element{args[0]}, nil
		},
	}
}

func TestIncrementalBuildFilesPreservesBuiltinImpl(t *testing.T) {
	fsys := fstest.MapFS{
		"compeval.gx": &fstest.MapFile{
			Data: []byte(`
package p

type T int32

//gx:compeval
func checkShape(s []int) []int

//gx:compeval
func (T) checkMethodShape(s []int) []int
`),
		},
		"use.gx": &fstest.MapFile{
			Data: []byte(`
package p

func wrap[S []int](x [S...]float32) [checkShape(S)...]float32 {
	return x
}

func call(x [2]float32) [2]float32 {
	return wrap(x)
}

func callMethod() [T(0).checkMethodShape([]int{2})...]float32 {
	return [2]float32{1, 2}
}
`),
		},
		"more.gx": &fstest.MapFile{
			Data: []byte(`
package p

func callMore(x [3]float32) [3]float32 {
	return wrap(x)
}
`),
		},
	}

	bld := builder.New()
	pkg, err := bld.NewPackage("", "p")
	if err != nil {
		t.Fatalf("NewPackage failed: %v", err)
	}
	if err := pkg.BuildFiles(fsys, []string{"compeval.gx"}); err != nil {
		t.Fatalf("BuildFiles(compeval.gx) failed: %v", err)
	}

	var fnCalls, methodCalls int
	fnImpl := newShapeStubImpl("checkShape", &fnCalls)
	methodImpl := newShapeStubImpl("checkMethodShape", &methodCalls)

	findBuiltin(t, pkg.IR().Decls.Funcs, "checkShape").Impl = fnImpl
	typT := pkg.IR().Decls.TypeByName("T")
	if typT == nil {
		t.Fatal("type T not found in package declarations")
	}
	findBuiltin(t, typT.Meths, "checkMethodShape").Impl = methodImpl

	if err := pkg.BuildFiles(fsys, []string{"use.gx"}); err != nil {
		t.Fatalf("BuildFiles(use.gx) failed: %v", err)
	}
	if fnCalls == 0 {
		t.Fatal("checkShape implementation was not invoked during BuildFiles(use.gx)")
	}
	if methodCalls == 0 {
		t.Fatal("checkMethodShape implementation was not invoked during BuildFiles(use.gx)")
	}
	if rebuilt := findBuiltin(t, pkg.IR().Decls.Funcs, "checkShape"); rebuilt.Impl != fnImpl {
		t.Fatalf("after BuildFiles(use.gx): checkShape.Impl = %v, want %v", rebuilt.Impl, fnImpl)
	}
	if rebuilt := findBuiltin(t, pkg.IR().Decls.TypeByName("T").Meths, "checkMethodShape"); rebuilt.Impl != methodImpl {
		t.Fatalf("after BuildFiles(use.gx): checkMethodShape.Impl = %v, want %v", rebuilt.Impl, methodImpl)
	}

	fnCallsBeforeMore := fnCalls
	if err := pkg.BuildFiles(fsys, []string{"more.gx"}); err != nil {
		t.Fatalf("BuildFiles(more.gx) failed: %v", err)
	}
	if fnCalls == fnCallsBeforeMore {
		t.Fatal("checkShape implementation was not invoked during BuildFiles(more.gx)")
	}
	if rebuilt := findBuiltin(t, pkg.IR().Decls.Funcs, "checkShape"); rebuilt.Impl != fnImpl {
		t.Fatalf("after BuildFiles(more.gx): checkShape.Impl = %v, want %v", rebuilt.Impl, fnImpl)
	}
}
