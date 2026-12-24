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
)

func TestInterface(t *testing.T) {
	testbuild.Run(t,
		testbuild.Decl{
			Src: `
type I interface {
	A() string
}

type S struct {}

func (S) A() string {
	return "Hi!"
}

func f() I {
	return S{}
}
`,
		},
		testbuild.Decl{
			Src: `
type I interface {
	A() string
}

type S struct {}

func (S) A() string {
	return "Hi!"
}

func f() I {
	return S{}
}

func g() string {
	return f().A()
}
`,
		},
		testbuild.Decl{
			Src: `
type Ints interface {
	int32 | int64
}

func F(x any) int32

func g[T Ints](x T) int32 {
	return F(x)
}
`,
		},
	)
}

func TestInterfaceError(t *testing.T) {
	testbuild.Run(t,
		testbuild.Decl{
			Src: `
type I interface {
	A() string
}

type S struct {}

func (S) B() string {
	return "Hi!"
}

func f() I {
	return S{} // ERROR cannot use S as I value in return statement: S does not implement I (missing method A)
}
`,
		},
		testbuild.Decl{
			Src: `
type I interface {
	A() string
}

type S struct {}

func (S) A() int32 {
	return 0
}

func f() I {
	return S{} // ERROR cannot use S as I value in return statement: S does not implement I (wrong type for method A)
}
`,
		},
		testbuild.Decl{
			Src: `
func g(a interface{ Get() float32 }) int32 {
	return a // ERROR cannot use interface { Get() float32 } as int32 value in return statement
}
`,
		},
		testbuild.Decl{
			Src: `
type S struct {}

func (S) B() string {
	return "Hi!"
}

func f() interface{ A() string } {
	return S{} // ERROR cannot use S as interface { A() string } value in return statement: S does not implement interface { A() string } (missing method A)
}
`,
		},
		testbuild.Decl{
			Src: `
type I interface { int32 | int32 } // ERROR overlapping terms
`,
		},
		testbuild.Decl{
			Src: `
type I interface {
	int32 | Unknown // ERROR undefined: Unknown
}
`,
		},
		testbuild.Decl{
			Src: `
type I interface {
	*int32 // ERROR type expression *ast.StarExpr not supported
}
`,
		},
	)
}
