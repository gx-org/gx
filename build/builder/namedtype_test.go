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
	"github.com/gx-org/gx/build/ir"
	irh "github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/src/gx/ast"
)

func TestNamedTypes(t *testing.T) {
	aField := irh.Field("a", ir.Int32Type(), nil)
	bField := irh.Field("b", ir.Float32Type(), nil)
	cField := irh.Field("c", ir.Float64Type(), nil)
	testbuild.Run(t,
		testbuild.Decl{
			Src: `type A int`,
			Want: []ir.IR{&ir.NamedType{
				Src:        &ast.TypeSpec{Name: irh.IdentAST("A")},
				Underlying: ir.TypeExpr(nil, ir.IntType()),
			}},
		},
		testbuild.Decl{
			Src: `type B interface {
				float32 | float64
			}`,
			Want: []ir.IR{&ir.NamedType{
				Src: &ast.TypeSpec{Name: irh.IdentAST("B")},
				Underlying: ir.TypeExpr(nil, irh.TypeSet(
					ir.Float32Type(),
					ir.Float64Type(),
				))}},
		},
		testbuild.Decl{
			Src: `type A struct {
				a int32
				b float32
				c float64
			}`,
			Want: []ir.IR{&ir.NamedType{
				Src: &ast.TypeSpec{Name: irh.IdentAST("A")},
				Underlying: ir.TypeExpr(nil, irh.StructType(
					aField, bField, cField,
				))}},
		},
		testbuild.Decl{
			Src: `type A [2][3]float32`,
			Want: []ir.IR{&ir.NamedType{
				Src: &ast.TypeSpec{Name: irh.IdentAST("A")},
				Underlying: ir.TypeExpr(nil, irh.ArrayType(
					ir.Float32Type(),
					irh.IntNumberAs(2, ir.IntType()),
					irh.IntNumberAs(3, ir.IntType()),
				)),
			}},
		},
		testbuild.Decl{
			Src: `
type matrix [2][3]float32

func (x matrix) top() [3]float32 {
   return x[0]
}
`,
		},
		testbuild.Decl{
			Src: `
type node struct { children []node }
type recur func(recur)
type recurNamed func(x recurNamed)
type recurRes func() (r recurRes)
type mutualStruct struct { f func(x mutualFunc) }
type mutualFunc func(x mutualStruct)
type fwd func(x Later)
type fwdAxis func(n LaterInt, x [n]int32)
type Later int32
type LaterInt int
type Node interface {
	Parent() Node
	With(n Node) (p Node)
	Children() []Node
}
type S struct { xs [][2]Target }
type F func([2]Target)
type Target int32
`,
		},
	)
	typeA := &ir.NamedType{
		FFile:      wantFile,
		Src:        &ast.TypeSpec{Name: irh.IdentAST("A")},
		Underlying: ir.TypeExpr(nil, ir.Float32Type()),
	}
	testbuild.Run(t,
		testbuild.Decl{
			Src: `
type A float32

func f() [2][3]A
`,
			Want: []ir.IR{
				typeA,
				&ir.FuncBuiltin{
					FType: irh.FuncType(
						nil, nil,
						irh.Fields(),
						irh.Fields(irh.ArrayType(typeA,
							irh.IntNumberAs(2, ir.IntType()),
							irh.IntNumberAs(3, ir.IntType()),
						))),
				},
			},
		},
	)
}

func TestNamedTypeErrors(t *testing.T) {
	testbuild.Run(t,
		testbuild.Decl{
			Src: `
type A float32

func f(x float32, y A) float32 {
	return x+y // ERROR mismatched types A and float32
}
`,
		},
		testbuild.Decl{
			Src: `
type A struct {
	a [2]ageOfTheCaptain // ERROR undefined: ageOfTheCaptain
}

func f() A {
	return A{
		a: [2]float32{2, 3},
	}
}
`,
		},
		testbuild.DeclarePackage{
			Src: `
package pkg
`,
		},
		testbuild.Decl{
			Src: `
import "pkg"

type A struct {
	a [2]pkg // ERROR pkg is not a type
}

func f() A {
	return A{
		a: [2]float32{2, 3},
	}
}
`,
		},
		testbuild.Decl{
			Src: `
type A struct {
	a [2]ageOfTheCaptain // ERROR undefined: ageOfTheCaptain
}

func g([2]float32) [2]float32

func f(a A) A {
	a.a = g(a.a)
	return a
}
`,
		},
		testbuild.Decl{
			Src: `
type R R // ERROR invalid recursive type R
const a R = 2
`,
		},
		testbuild.Decl{
			Src: `
type Bad[U missing] int32 // ERROR undefined: missing
const a Bad[int32] = 2
`,
		},
		testbuild.Decl{
			Src: `
type Bad[U missing] int32 // ERROR undefined: missing
func f() Bad {
	return 2
}
`,
		},
		testbuild.Decl{
			Src: `
type R [][2]R // ERROR array of R not supported
`,
		},
		testbuild.Decl{
			Src: `
type F func([2]F) // ERROR array of F not supported
`,
		},
		testbuild.Decl{
			Src: `
type S struct { xs [][2]S } // ERROR array of S not supported
`,
		},
		testbuild.Decl{
			Src: `
type R [2]R // ERROR invalid recursive type R
`,
		},
		testbuild.Decl{
			Src: `
type Node interface {
	Node // ERROR invalid recursive type Node
}
`,
		},
	)
}
