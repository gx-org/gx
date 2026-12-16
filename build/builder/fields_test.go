// Copyright 2026 Google LLC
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
	"github.com/gx-org/gx/build/ir"
)

// as casts x to T or fails the test.
func as[T any](t *testing.T, x any) T {
	t.Helper()
	xT, ok := x.(T)
	if !ok {
		t.Fatalf("got %T but want %T", x, xT)
	}
	return xT
}

// findConst returns the exported constant of a package given its name or fails the test.
func findConst(t *testing.T, pkg *ir.Package, name string) *ir.ConstExpr {
	t.Helper()
	for _, cst := range pkg.ExportedConsts() {
		if cst.VName.Name == name {
			return cst
		}
	}
	t.Fatalf("constant %s not found", name)
	return nil
}

// findMethod returns the method of a named type given its name or fails the test.
func findMethod(t *testing.T, nt *ir.NamedType, name string) *ir.FuncDecl {
	t.Helper()
	for _, meth := range nt.Meths {
		if meth.Name() == name {
			return as[*ir.FuncDecl](t, meth)
		}
	}
	t.Fatalf("method %s.%s not found", nt.Name(), name)
	return nil
}

func TestFieldParents(t *testing.T) {
	pkg, err := testbuild.NewLocalBuilder().Build("", `
package test

type S[T any] struct {
	a T
}

func (s S[T]) get(x T) (y T) {
	return x
}

func (s S[T]) pair[U any](x T, y U) (T, U) {
	return x, y
}

type I interface {
	M(m int32)
}

func F(cb func(c int32) int32) func(a int32) int32 {
	var g func(b int32) int32
	return func(a int32) int32 {
		return a
	}
}

func H() S[int32] {
	return S[int32]{a: 1}
}

var V func(v int32) int32

const C = struct {
	c int32
}{c: 1}

const D func(d int32) int32 = func(e int32) int32 {
	return e
}
`)
	if err != nil {
		t.Fatalf("cannot build the package:\n%+v", err)
	}
	irPkg := pkg.IR()
	s := irPkg.Decls.TypeByName("S")
	sStruct := as[*ir.StructType](t, s.Underlying.Val())
	get := findMethod(t, s, "get")
	pair := findMethod(t, s, "pair")
	if got := pair.FType.GenParams.Fields.Len(); got != 2 {
		t.Fatalf("pair has %d type parameters, want 2: T of its receiver and its own U", got)
	}
	iface := as[*ir.Interface](t, irPkg.Decls.TypeByName("I").Underlying.Val())
	m := as[*ir.IMethod](t, iface.Methods()[0])
	f := as[*ir.FuncDecl](t, irPkg.FindFunc("F"))
	cbType := as[*ir.FuncType](t, f.FType.Params.List[0].Type.Val())
	resultType := as[*ir.FuncType](t, f.FType.Results.List[0].Type.Val())
	gType := as[*ir.FuncType](t, as[*ir.DeclStmt](t, f.Body.List[0]).Decls[0].TypeV)
	litVal := as[*ir.FuncValExpr](t, as[*ir.ReturnStmt](t, f.Body.List[1]).Results[0])
	lit := as[*ir.FuncLit](t, litVal.Func())
	h := as[*ir.FuncDecl](t, irPkg.FindFunc("H"))
	sInt32 := as[*ir.NamedType](t, h.FType.Results.List[0].Type.Val())
	sInt32Struct := as[*ir.StructType](t, sInt32.Underlying.Val())
	if sInt32Struct.Fields == sStruct.Fields {
		t.Fatalf("the fields of S[int32] have not been specialised")
	}
	v := irPkg.FindStatic("V")
	vType := as[*ir.FuncType](t, v.Decl.TypeV)
	c := findConst(t, irPkg, "C")
	cStruct := as[*ir.StructType](t, as[*ir.StructLitExpr](t, c.Val).Typ)
	d := findConst(t, irPkg, "D")
	dType := as[*ir.FuncType](t, d.Decl.Type.Val())

	tests := []struct {
		desc   string
		list   *ir.FieldList
		parent ir.SourceFile
	}{
		{desc: "type parameters of a named type", list: s.GenParams.Fields, parent: s},
		{desc: "fields of a struct type", list: sStruct.Fields, parent: s},
		{desc: "fields of a specialised struct type", list: sInt32Struct.Fields, parent: s},
		{desc: "receiver of a method", list: get.FType.Receiver, parent: get},
		{desc: "type parameters of a method receiver", list: get.FType.GenParams.Fields, parent: get},
		{desc: "type parameters of a method receiver and of the method", list: pair.FType.GenParams.Fields, parent: pair},
		{desc: "parameters of a method", list: get.FType.Params, parent: get},
		{desc: "results of a method", list: get.FType.Results, parent: get},
		{desc: "parameters of an interface method", list: m.FType.Params, parent: m},
		{desc: "parameters of a function type in parameters", list: cbType.Params, parent: f},
		{desc: "parameters of a function type in results", list: resultType.Params, parent: f},
		{desc: "parameters of a function type in a function body", list: gType.Params, parent: f},
		{desc: "parameters of a function literal", list: lit.FType.Params, parent: lit},
		{desc: "parameters of the function type of a package variable", list: vType.Params, parent: v.Decl},
		{desc: "parameters of the declared function type of a constant", list: dType.Params, parent: d.Decl},
		{desc: "fields of a struct type in a constant value", list: cStruct.Fields, parent: c},
	}
	for _, test := range tests {
		t.Run(test.desc, func(t *testing.T) {
			if test.list == nil {
				t.Fatalf("no field list")
			}
			if test.list.Parent != test.parent {
				t.Errorf("FieldList.Parent = %T %p, want %T %p", test.list.Parent, test.list.Parent, test.parent, test.parent)
			}
			for i, group := range test.list.List {
				if group.Parent != test.list {
					t.Errorf("FieldList.List[%d].Parent = %p, want the field list %p", i, group.Parent, test.list)
				}
			}
		})
	}
}
