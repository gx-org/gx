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

package grad_test

import (
	"testing"

	"github.com/gx-org/gx/build/builder/testbuild"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/stdlib/math/grad"
	"github.com/gx-org/gx/stdlib/math/grad/testdata"
	"github.com/gx-org/gx/stdlib/math/grad/testgrad"
	"github.com/gx-org/gx/tests"

	_ "embed"
)

//go:embed grad.gx
var gradSrc []byte

var (
	declareGradPackage = testbuild.DeclarePackage{
		Path: "math",
		Src:  string(gradSrc),
		Post: func(pkg *ir.Package) {
			irVJP := pkg.FindFunc("Reverse").(*ir.Macro)
			irVJP.BuildSynthetic = ir.MacroImpl(grad.Reverse)
			irFunc := pkg.FindFunc("Func").(*ir.Macro)
			irFunc.BuildSynthetic = ir.MacroImpl(grad.FuncGrad)
			irSet := pkg.FindFunc("Set").(*ir.AnnotatorFunc)
			irSet.Annotate = ir.AnnotatorFuncImpl(grad.SetGrad)
			irSetFor := pkg.FindFunc("SetFor").(*ir.AnnotatorFunc)
			irSetFor.Annotate = ir.AnnotatorFuncImpl(grad.SetGradFor)
			irLabel := pkg.FindFunc("Label").(*ir.AnnotatorField)
			irLabel.Annotate = ir.AnnotatorFieldImpl(grad.Label)
			irSetVJP := pkg.FindFunc("SetVJP").(*ir.AnnotatorFunc)
			irSetVJP.Annotate = ir.AnnotatorFuncImpl(grad.SetVJP)
		},
	}

	declareMathPackage = testbuild.DeclarePackage{
		Src: `
package math

import "math/grad"

func Cos[M []int]([M...]float32) [M...]float32

//gx:@grad.Set(Cos)
func Sin[M []int]([M...]float32) [M...]float32
`,
	}
)

func TestGradMacro(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Func{
			Src: `
func F(x float32) float32 {
	return 2.0
}
`,
			Want: `
func gradF(x float32) (float32, float32) {
	y, xVJP := grad.Reverse(F)(x)
	res := float32(1)
	return y, xVJP(res)
}
`,
		},
		testgrad.Func{
			Src: `
func F(x float32) [2]float32 {
	return [2]float32{x, 2*x}
}
`,
			Want: `
func gradF(x float32) ([2]float32, float32) {
	y, xVJP := grad.Reverse(F)(x)
	res := [2]float32(1)
	return y, xVJP(res)
}
`,
		},
		testgrad.Func{
			WRT: []string{`"y"`},
			Src: `
func F(x, y float32) float32 {
	return x*y + y*y
}
`,
			Want: `
func gradF(x, y float32) (float32, float32) {
	y_1, _, yVJP := grad.Reverse(F)(x, y)
	res := float32(1)
	return y_1, yVJP(res)
}
`,
		},
		testgrad.Method{
			WRT: "s",
			Src: `
type S struct {
	a float32
}

func (s S) F(x float32) float32 {
	return s.a * x
}
`,
			Want: `
func (s S) gradF(x float32) (float32, S) {
	y, sVJP, _ := grad.Reverse(s.F)(x)
	res := float32(1)
	return y, sVJP(res)
}
`,
		},
		testgrad.Method{
			WRT: "x",
			Src: `
type S struct {
	a float32
}

func (s S) F(x float32) float32 {
	return s.a * x
}
`,
			Want: `
func (s S) gradF(x float32) (float32, float32) {
	y, _, xVJP := grad.Reverse(s.F)(x)
	res := float32(1)
	return y, xVJP(res)
}
`,
		},
		testgrad.Method{
			WRT: "s",
			Src: `
type S struct {
	a float32
}

func (s S) F() float32 {
	return s.a * s.a
}
`,
			Want: `
func (s S) gradF() (float32, S) {
	y, sVJP := grad.Reverse(s.F)()
	res := float32(1)
	return y, sVJP(res)
}
`,
		},
		testgrad.Method{
			WRT: "x",
			Src: `
type S struct {
	a float32
}

func (S) F(x float32) float32 {
	return 2 * x
}
`,
			Want: `
func (recv S) gradF(x float32) (float32, float32) {
	y, _, xVJP := grad.Reverse(recv.F)(x)
	res := float32(1)
	return y, xVJP(res)
}
`,
		},
		testgrad.Method{
			WRT: "x",
			Src: `
type S struct {
	a float32
}

func (_ S) F(x float32) float32 {
	return 2 * x
}
`,
			Want: `
func (recv S) gradF(x float32) (float32, float32) {
	y, _, xVJP := grad.Reverse(recv.F)(x)
	res := float32(1)
	return y, xVJP(res)
}
`,
		},
		testgrad.Func{
			WRT: []string{`"y"`},
			Src: `
func F(_ float32, y float32) float32 {
	return y * y
}
`,
			Want: `
func gradF(par float32, y float32) (float32, float32) {
	y_1, _, yVJP := grad.Reverse(F)(par, y)
	res := float32(1)
	return y_1, yVJP(res)
}
`,
		},
		testgrad.Func{
			WRT: []string{`"y"`},
			Src: `
func F(par, _ float32, y float32) float32 {
	return par * y
}
`,
			Want: `
func gradF(par, par_1 float32, y float32) (float32, float32) {
	y_1, _, _, yVJP := grad.Reverse(F)(par, par_1, y)
	res := float32(1)
	return y_1, yVJP(res)
}
`,
		},
		testgrad.Method{
			WRT: "s",
			Src: `
type S struct {
	a float32
}

func (s S) F(float32) float32 {
	return s.a * s.a
}
`,
			Want: `
func (s S) gradF(par float32) (float32, S) {
	y, sVJP, _ := grad.Reverse(s.F)(par)
	res := float32(1)
	return y, sVJP(res)
}
`,
		},
		testbuild.Decl{
			Src: `
import "math/grad"

type S struct {
	a float32
}

func (s S) F(x float32) float32 {
	return s.a * x
}

func G(s S, x float32) (float32, S) {
	return grad.Func(s.F, "s")(x)
}
`,
			WantExprs: map[string]string{
				`grad.Func(S{a: 1}.F, "s")`: `
func (s S)(x float32) (float32, S) {
	y, sVJP, _ := grad.Reverse(s.F)(x)
	res := float32(1)
	return y, sVJP(res)
}
`,
			},
		},
		testgrad.Func{
			GradOf: "par",
			WRT:    []string{`"y"`},
			Src: `
func par(_ float32, y float32) float32 {
	return y * y
}
`,
			Wants: map[string]string{
				"gradpar": `
func gradpar(par_1 float32, y float32) (float32, float32) {
	y_1, _, yVJP := grad.Reverse(par)(par_1, y)
	res := float32(1)
	return y_1, yVJP(res)
}
`,
			},
		},
		testgrad.Method{
			WRT: "x",
			Src: `
type recv float32

type S struct {
	a float32
}

func (S) F(x recv) recv {
	return 2 * x
}
`,
			Want: `
func (recv_1 S) gradF(x recv) (recv, recv) {
	y, _, xVJP := grad.Reverse(recv_1.F)(x)
	res := recv(1)
	return y, xVJP(res)
}
`,
		},
		testgrad.Method{
			WRT: "x",
			Src: `
const recv = 2

type S struct {
	a float32
}

func (S) F(x [recv]float32) [recv]float32 {
	return 2 * x
}
`,
			Want: `
func (recv_1 S) gradF(x [recv]float32) ([recv]float32, [recv]float32) {
	y, _, xVJP := grad.Reverse(recv_1.F)(x)
	res := [2]float32(1)
	return y, xVJP(res)
}
`,
		},
		testgrad.Method{
			WRT: "x",
			Src: `
var recv int

type S struct {
	a float32
}

func (S) F(x [recv]float32) [recv]float32 {
	return 2 * x
}
`,
			Want: `
func (recv_1 S) gradF(x [recv]float32) ([recv]float32, [recv]float32) {
	y, _, xVJP := grad.Reverse(recv_1.F)(x)
	res := [recv]float32(1)
	return y, xVJP(res)
}
`,
		},
		testbuild.DeclarePackage{
			Src: `
package recv

const Size = 2
`,
		},
		testbuild.Decl{
			Src: `
import (
	"math/grad"
	"recv"
)

type S struct {
	a float32
}

func (S) F(x [recv.Size]float32) [recv.Size]float32 {
	return 2 * x
}

func G(s S, x [recv.Size]float32) ([recv.Size]float32, [recv.Size]float32) {
	return grad.Func(s.F, "x")(x)
}
`,
			WantExprs: map[string]string{
				`grad.Func(S{a: 1}.F, "x")`: `
func (recv_1 S)(x [recv.Size]float32) ([recv.Size]float32, [recv.Size]float32) {
	y, _, xVJP := grad.Reverse(recv_1.F)(x)
	res := [2]float32(1)
	return y, xVJP(res)
}
`,
			},
		},
		testgrad.Func{
			WRT: []string{`"x"`},
			Src: `
type par float32

func F(_ float32, x float32) float32 {
	return x * x
}
`,
			Want: `
func gradF(par_1 float32, x float32) (float32, float32) {
	y, _, xVJP := grad.Reverse(F)(par_1, x)
	res := float32(1)
	return y, xVJP(res)
}
`,
		},
		testbuild.Decl{
			Src: `
import (
	"math/grad"
	par "recv"
)

func F(_ float32, x float32) float32 {
	return x * x
}

func H() int {
	return par.Size
}

func G(a, x float32) (float32, float32) {
	return grad.Func(F, "x")(a, x)
}
`,
			WantExprs: map[string]string{
				`grad.Func(F, "x")`: `
func(par_1 float32, x float32) (float32, float32) {
	y, _, xVJP := grad.Reverse(F)(par_1, x)
	res := float32(1)
	return y, xVJP(res)
}
`,
			},
		},
		testgrad.Func{
			WRT: []string{`"x"`},
			Src: `
const y = float32(2)

func F(x float32) float32 {
	return x * y
}
`,
			Want: `
func gradF(x float32) (float32, float32) {
	y_1, xVJP := grad.Reverse(F)(x)
	res := float32(1)
	return y_1, xVJP(res)
}
`,
		},
	)
}

func TestGradMacroErrors(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testbuild.Decl{
			Src: `
import "math/grad"

func F(_ float32, y float32) float32 {
	return y
}

//gx:=grad.Func(F, "_")
func gradF()
`,
			Err: `no parameter named "_"`,
		},
		testbuild.Decl{
			Src: `
import "math/grad"

type S struct {
	a float32
}

func (_ S) F(x float32) float32 {
	return x
}

//gx:=grad.Func(S.F, "_")
func (S) gradF()
`,
			Err: `no parameter named "_"`,
		},
		testbuild.Decl{
			Src: `
import "math/grad"

func F(x float32) float32 {
	return x
}

//gx:=grad.Func(F, "")
func gradF()
`,
			Err: `no parameter named ""`,
		},
	)
}

func TestGrad(t *testing.T) {
	testbuild.RunFactory(t,
		tests.Importers,
		testbuild.CompEval(
			testdata.Sources,
		))
}
