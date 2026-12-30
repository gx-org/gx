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
	"strings"
	"testing"

	"github.com/gx-org/gx/build/builder/testbuild"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/stdlib/math/grad/testgrad"
	"github.com/gx-org/gx/tests"
)

func TestVJPExpressions(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return 2.0
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	selfVJPFunc := func(res float32) float32 {
		return 0
	}
	return 2.0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return x
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	selfVJPFunc := func(res float32) float32 {
		return res
	}
	return x, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return x+2
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := x + 2
	selfVJPFunc := func(res float32) float32 {
		return res
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return x+x
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := x + x
	selfVJPFunc := func(res float32) float32 {
		return res + res
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return x-2
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := x - 2
	selfVJPFunc := func(res float32) float32 {
		return res
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return x-x
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := x - x
	selfVJPFunc := func(res float32) float32 {
		bck0y := -res
		return res + bck0y
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return 2*x
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := 2 * x
	selfVJPFunc := func(res float32) float32 {
		bck0y := 2 * res
		return bck0y
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return -2
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	selfVJPFunc := func(res float32) float32 {
		return 0
	}
	return -2, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return -x
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := -x
	selfVJPFunc := func(res float32) float32 {
		bck0 := -res
		return bck0
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return x*x
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := x * x
	selfVJPFunc := func(res float32) float32 {
		bck0y := x * res
		bck0x := res * x
		return bck0x + bck0y
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x, y float32) float32 {
	return x*y
}
`,
			Want: `
func vjpF(x, y float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := x * y
	bwdAll := func(res float32) (float32, float32) {
		bck0y := x * res
		bck0x := res * y
		return bck0x, bck0y
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTy := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd0, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return x*(2+x)
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := 2 + x
	fwd1 := x * fwd0
	selfVJPFunc := func(res float32) float32 {
		bck1y := x * res
		bck1x := res * fwd0
		return bck1x + bck1y
	}
	return fwd1, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return 1/x
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := 1 / x
	selfVJPFunc := func(res float32) float32 {
		bck0y := -res / (x * x)
		return bck0y
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return 1.0/x
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := 1.0 / x
	selfVJPFunc := func(res float32) float32 {
		bck0y := -res / (x * x)
		return bck0y
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x, y float32) float32 {
	return x/y
}
`,
			Want: `
func vjpF(x, y float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := x / y
	bwdAll := func(res float32) (float32, float32) {
		bck0y := -(x * res) / (y * y)
		bck0x := res / y
		return bck0x, bck0y
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTy := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd0, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	return -(x*x)
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := x * x
	fwd1 := -fwd0
	selfVJPFunc := func(res float32) float32 {
		bck1 := -res
		bck0y := x * bck1
		bck0x := bck1 * x
		return bck0x + bck0y
	}
	return fwd1, selfVJPFunc
}`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) [2]float32 {
	return [2]float32{x*x, 2}
}
`,
			Want: `
func vjpF(x float32) ([2]float32, func(res [2]float32) float32) {
	fwd0 := x * x
	selfVJPFunc := func(res [2]float32) float32 {
		bck0y := x * res[0]
		bck0x := res[0] * x
		return bck0x + bck0y
	}
	return [2]float32{fwd0, 2}, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) [3][2]float32 {
	return [3][2]float32{
		{1*x,2*x},
		{3*x,4*x},
		{5*x,6*x},
	}
}
`,
			Want: `
func vjpF(x float32) ([3][2]float32, func(res [3][2]float32) float32) {
	fwd0 := 1 * x
	fwd1 := 2 * x
	fwd2 := 3 * x
	fwd3 := 4 * x
	fwd4 := 5 * x
	fwd5 := 6 * x
	selfVJPFunc := func(res [3][2]float32) float32 {
		bck1y := 2 * res[0][1]
		bck2y := 3 * res[1][0]
		bck3y := 4 * res[1][1]
		bck4y := 5 * res[2][0]
		bck5y := 6 * res[2][1]
		return res[0][0] + (bck1y + (bck2y + (bck3y + (bck4y + bck5y))))
	}
	return [3][2]float32{[2]float32{fwd0, fwd1}, [2]float32{fwd2, fwd3}, [2]float32{fwd4, fwd5}}, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float64 {
	return float64(x)
}
`,
			Want: `
func vjpF(x float32) (float64, func(res float64) float32) {
	fwd0 := float64(x)
	selfVJPFunc := func(res float64) float32 {
		bck0 := float32(res)
		return bck0
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x, y float32) float64 {
	return float64(x) * float64(y)
}
`,
			Want: `
func vjpF(x, y float32) (float64, func(res float64) float32, func(res float64) float32) {
	fwd0 := float64(x)
	fwd1 := float64(y)
	fwd2 := fwd0 * fwd1
	bwdAll := func(res float64) (float32, float32) {
		bck2y := fwd0 * res
		bck1 := float32(bck2y)
		bck2x := res * fwd1
		bck0 := float32(bck2x)
		return bck0, bck1
	}
	selfVJPFuncWRTx := func(res float64) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTy := func(res float64) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd2, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float64 {
	return 0 * float64(x)
}
`,
			Want: `
func vjpF(x float32) (float64, func(res float64) float32) {
	fwd0 := float64(x)
	fwd1 := 0 * fwd0
	selfVJPFunc := func(res float64) float32 {
		return 0
	}
	return fwd1, selfVJPFunc
}
`,
		},
	)
}

func TestVJPFunctions(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
func f(x float32) float32 {
	return x
}

func F(x float32) float32 {
	return f(x)
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, fVJP := grad.Reverse(f)(x)
	selfVJPFunc := func(res float32) float32 {
		bck0 := fVJP(res)
		return bck0
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func f(x float32) float32 {
	return x
}

func F(x float32) float32 {
	return f(x)+f(x)
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, fVJP := grad.Reverse(f)(x)
	fwd1, fVJP1 := grad.Reverse(f)(x)
	fwd2 := fwd0 + fwd1
	selfVJPFunc := func(res float32) float32 {
		bck1 := fVJP1(res)
		bck0 := fVJP(res)
		return bck0 + bck1
	}
	return fwd2, selfVJPFunc
}
`,
			WantExprs: map[string]string{
				"grad.Reverse(f)": `
func(x float32) (float32, func(res float32) float32) {
	selfVJPFunc := func(res float32) float32 {
		return res
	}
	return x, selfVJPFunc
}
`,
			},
		},
		testgrad.Reverse{
			Src: `
func f(x float32) float32 {
	return x
}

func F(x float32) float32 {
	return f(x)-f(x)
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, fVJP := grad.Reverse(f)(x)
	fwd1, fVJP1 := grad.Reverse(f)(x)
	fwd2 := fwd0 - fwd1
	selfVJPFunc := func(res float32) float32 {
		bck2y := -res
		bck1 := fVJP1(bck2y)
		bck0 := fVJP(res)
		return bck0 + bck1
	}
	return fwd2, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func f(x float32) float32 {
	return x
}

func g(x float32) float32 {
	return x
}

func F(x float32) float32 {
	return f(x)+g(x)
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, fVJP := grad.Reverse(f)(x)
	fwd1, gVJP := grad.Reverse(g)(x)
	fwd2 := fwd0 + fwd1
	selfVJPFunc := func(res float32) float32 {
		bck1 := gVJP(res)
		bck0 := fVJP(res)
		return bck0 + bck1
	}
	return fwd2, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func f(x float32) float32 {
	return x
}

func g(x float32) float32 {
	return x
}

func F(x float32) float32 {
	return f(g(x))
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, gVJP := grad.Reverse(g)(x)
	fwd1, fVJP := grad.Reverse(f)(fwd0)
	selfVJPFunc := func(res float32) float32 {
		bck1 := fVJP(res)
		bck0 := gVJP(bck1)
		return bck0
	}
	return fwd1, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func f0(x float32) float32 {
	return x
}

func f1(x float32) float32 {
	return x
}

func f2(x float32) float32 {
	return x
}

func f3(x float32) float32 {
	return x
}

func f4(x float32) float32 {
	return x
}

func F(x float32) float32 {
	return f4(f3(f2(f1(f0(x)))))
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, f0VJP := grad.Reverse(f0)(x)
	fwd1, f1VJP := grad.Reverse(f1)(fwd0)
	fwd2, f2VJP := grad.Reverse(f2)(fwd1)
	fwd3, f3VJP := grad.Reverse(f3)(fwd2)
	fwd4, f4VJP := grad.Reverse(f4)(fwd3)
	selfVJPFunc := func(res float32) float32 {
		bck4 := f4VJP(res)
		bck3 := f3VJP(bck4)
		bck2 := f2VJP(bck3)
		bck1 := f1VJP(bck2)
		bck0 := f0VJP(bck1)
		return bck0
	}
	return fwd4, selfVJPFunc
}
`,
		},
	)
}

func TestVJPFunctionsFanInFanOut(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
func F(x, y float32) float32 {
	return x+y
}
`,
			Want: `
func vjpF(x, y float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := x + y
	bwdAll := func(res float32) (float32, float32) {
		return res, res
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTy := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd0, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x, y float32) float32 {
	return 2*x+3*y
}
`,
			Want: `
func vjpF(x, y float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := 2 * x
	fwd1 := 3 * y
	fwd2 := fwd0 + fwd1
	bwdAll := func(res float32) (float32, float32) {
		bck1y := 3 * res
		bck0y := 2 * res
		return bck0y, bck1y
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTy := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd2, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
		testgrad.Reverse{
			Src: `
func h(a, b float32) float32 {
	return a+b
}

func F(x float32) float32 {
	return h(x, x)
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, hVJPa, hVJPb := grad.Reverse(h)(x, x)
	selfVJPFunc := func(res float32) float32 {
		bck0a := hVJPa(res)
		bck0b := hVJPb(res)
		return bck0a + bck0b
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func f(x float32) float32 {
	return x
}

func g(x float32) float32 {
	return x
}

func h(a, b float32) float32 {
	return a+b
}

func F(x float32) float32 {
	return h(f(x), g(x))
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, fVJP := grad.Reverse(f)(x)
	fwd1, gVJP := grad.Reverse(g)(x)
	fwd2, hVJPa, hVJPb := grad.Reverse(h)(fwd0, fwd1)
	selfVJPFunc := func(res float32) float32 {
		bck2a := hVJPa(res)
		bck2b := hVJPb(res)
		bck1 := gVJP(bck2b)
		bck0 := fVJP(bck2a)
		return bck0 + bck1
	}
	return fwd2, selfVJPFunc
}
`,
		},
	)
}

func TestVJPFunctionsInExpressions(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
func f(x float32) float32 {
	return x
}

func g(x float32) float32 {
	return x
}

func F(x float32) float32 {
	return f(x)*g(x)
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, fVJP := grad.Reverse(f)(x)
	fwd1, gVJP := grad.Reverse(g)(x)
	fwd2 := fwd0 * fwd1
	selfVJPFunc := func(res float32) float32 {
		bck2y := fwd0 * res
		bck1 := gVJP(bck2y)
		bck2x := res * fwd1
		bck0 := fVJP(bck2x)
		return bck0 + bck1
	}
	return fwd2, selfVJPFunc
}
`,
		},
	)
}

func TestVJPPackageBuiltins(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		declareMathPackage,
		testgrad.Reverse{
			Imports: []string{"math"},
			Src: `
func F(x float32) float32 {
	return math.Sin(x)
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, SinVJP := grad.Reverse(math.Sin)(x)
	selfVJPFunc := func(res float32) float32 {
		bck0 := SinVJP(res)
		return bck0
	}
	return fwd0, selfVJPFunc
}
`,
		},
	)
}

func TestVJPGenerics(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		declareMathPackage,
		testgrad.Reverse{
			Imports: []string{"math"},
			Src: `
type floats interface {
	float32 | float64
}

func F[T floats](x T) T {
	return x
}
`,
			Want: `
func vjpF[T floats](x T) (T, func(res T) T) {
	selfVJPFunc := func(res T) T {
		return res
	}
	return x, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Imports: []string{"math"},
			Src: `
type floats interface {
	float32 | float64
}

func g[T floats](x T) T {
	return x
}

func F[T floats](x T) T {
	return g(x)
}
`,
			Want: `
func vjpF[T floats](x T) (T, func(res T) T) {
	fwd0, gVJP := grad.Reverse(g)(x)
	selfVJPFunc := func(res T) T {
		bck0 := gVJP(res)
		return bck0
	}
	return fwd0, selfVJPFunc
}
`,
		},
	)
}

func TestVJPAssignments(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	a := 2*x
	return a
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := 2 * x
	a := fwd0
	selfVJPFunc := func(res float32) float32 {
		bck0y := 2 * res
		return bck0y
	}
	return a, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	a := 2*x
	a = 3*x
	return a
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := 2 * x
	a := fwd0
	fwd1 := 3 * x
	a1 := fwd1
	selfVJPFunc := func(res float32) float32 {
		bck1y := 3 * res
		return bck1y
	}
	return a1, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	a := 2*x
	a = 3*x
	return a*x
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := 2 * x
	a := fwd0
	fwd1 := 3 * x
	a1 := fwd1
	fwd2 := a1 * x
	selfVJPFunc := func(res float32) float32 {
		bck2y := a1 * res
		bck2x := res * x
		bck1y := 3 * bck2x
		return bck1y + bck2y
	}
	return fwd2, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) (float32, float32, float32) {
	a, b, c := x, 2*x, 2+x
	return a, b, c
}
`,
			Want: `
func vjpF(x float32) (float32, float32, float32, func(res float32, res1 float32, res2 float32) float32) {
	fwd0 := 2 * x
	fwd1 := 2 + x
	a, b, c := x, fwd0, fwd1
	selfVJPFunc := func(res float32, res1 float32, res2 float32) float32 {
		bck0y := 2 * res1
		return res + (bck0y + res2)
	}
	return a, b, c, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	a := x
	a = x+a
	return a
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	a := x
	fwd0 := x + a
	a1 := fwd0
	selfVJPFunc := func(res float32) float32 {
		return res + res
	}
	return a1, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	a := x
	a = x*a
	return a
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	a := x
	fwd0 := x * a
	a1 := fwd0
	selfVJPFunc := func(res float32) float32 {
		bck0y := x * res
		bck0x := res * a
		return bck0y + bck0x
	}
	return a1, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	a := x
	x = 2
	return a * x
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	a := x
	x1 := float32(2)
	fwd0 := a * x1
	selfVJPFunc := func(res float32) float32 {
		bck0x := res * x1
		return bck0x
	}
	return fwd0, selfVJPFunc
}
`,
		},
	)
}

func TestVJPArrays(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
func F(x [2]float32) [2]float32 {
	return x
}
`,
			Want: `
func vjpF(x [2]float32) ([2]float32, func(res [2]float32) [2]float32) {
	selfVJPFunc := func(res [2]float32) [2]float32 {
		return res
	}
	return x, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x [2][3]float32) [2][3]float32 {
	return x
}
`,
			Want: `
func vjpF(x [2][3]float32) ([2][3]float32, func(res [2][3]float32) [2][3]float32) {
	selfVJPFunc := func(res [2][3]float32) [2][3]float32 {
		return res
	}
	return x, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F[A int](x [A]float32) [A]float32 {
	return x
}
`,
			Want: `
func vjpF[A int](x [A]float32) ([A]float32, func(res [A]float32) [A]float32) {
	selfVJPFunc := func(res [A]float32) [A]float32 {
		return res
	}
	return x, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F[S []int](x [S...]float32) [S...]float32 {
	return x
}
`,
			Want: `
func vjpF[S []int](x [S...]float32) ([S...]float32, func(res [S...]float32) [S...]float32) {
	selfVJPFunc := func(res [S...]float32) [S...]float32 {
		return res
	}
	return x, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
type floats interface {
	float32 | float64
}

func F[T floats, S []int](x [S...]T) [S...]T {
	return x
}
`,
			Want: `
func vjpF[T floats, S []int](x [S...]T) ([S...]T, func(res [S...]T) [S...]T) {
	selfVJPFunc := func(res [S...]T) [S...]T {
		return res
	}
	return x, selfVJPFunc
}
`,
		},
	)
}

func TestVJPDuplicatedNames(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
func F[S []int](fwd0 [S...]float32) [S...]float32 {
	return 2*fwd0
}
`,
			Want: `
func vjpF[S []int](fwd0 [S...]float32) ([S...]float32, func(res [S...]float32) [S...]float32) {
	fwd01 := 2 * fwd0
	selfVJPFunc := func(res [S...]float32) [S...]float32 {
		bck0y := 2 * res
		return bck0y
	}
	return fwd01, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F[fwd0 []int](x [fwd0...]float32) [fwd0...]float32 {
	return 2*x
}
`,
			Want: `
func vjpF[fwd0 []int](x [fwd0...]float32) ([fwd0...]float32, func(res [fwd0...]float32) [fwd0...]float32) {
	fwd0_1 := 2 * x
	selfVJPFunc := func(res [fwd0...]float32) [fwd0...]float32 {
		bck0y := 2 * res
		return bck0y
	}
	return fwd0_1, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
type floats interface {
	float32 | float64
}

func F[fwd0 floats, S []int](x [S...]fwd0) [S...]fwd0 {
	return 2*x
}
`,
			Want: `
func vjpF[fwd0 floats, S []int](x [S...]fwd0) ([S...]fwd0, func(res [S...]fwd0) [S...]fwd0) {
	fwd0_1 := 2 * x
	selfVJPFunc := func(res [S...]fwd0) [S...]fwd0 {
		bck0y := 2 * res
		return bck0y
	}
	return fwd0_1, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x float32) float32 {
	x = x*x
	x1 := x
	x = x+x
	x2 := x
	return x1+x2
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0 := x * x
	x1 := fwd0
	x1_1 := x1
	fwd1 := x1 + x1
	x2 := fwd1
	x2_1 := x2
	fwd2 := x1_1 + x2_1
	selfVJPFunc := func(res float32) float32 {
		bckx := res + (res + res)
		bck0y := x * bckx
		bck0x := bckx * x
		return bck0x + bck0y
	}
	return fwd2, selfVJPFunc
}
`,
		},
	)
}

func TestVJPDependsOn(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
func f(x float32) float32 {
	return x
}

func F(x, y float32) float32 {
	return f(x)
}
`,
			Want: `
func vjpF(x, y float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0, fVJP := grad.Reverse(f)(x)
	bwdAll := func(res float32) (float32, float32) {
		bck0 := fVJP(res)
		return bck0, 0
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTy := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd0, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
		testgrad.Reverse{
			Src: `
func f(x float32) float32 {
	return x
}

func F(x, y float32) float32 {
	return f(-x)
}
`,
			Want: `
func vjpF(x, y float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := -x
	fwd1, fVJP := grad.Reverse(f)(fwd0)
	bwdAll := func(res float32) (float32, float32) {
		bck1 := fVJP(res)
		bck0 := -bck1
		return bck0, 0
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTy := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd1, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
		testgrad.Reverse{
			Src: `
func f(x float32) float32 {
	return x
}

func F(x, y float32) float32 {
	return f(x+y)
}
`,
			Want: `
func vjpF(x, y float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := x + y
	fwd1, fVJP := grad.Reverse(f)(fwd0)
	bwdAll := func(res float32) (float32, float32) {
		bck1 := fVJP(res)
		return bck1, bck1
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTy := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd1, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x, y float32) float64 {
	return float64(x)
}
`,
			Want: `
func vjpF(x, y float32) (float64, func(res float64) float32, func(res float64) float32) {
	fwd0 := float64(x)
	bwdAll := func(res float64) (float32, float32) {
		bck0 := float32(res)
		return bck0, 0
	}
	selfVJPFuncWRTx := func(res float64) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTy := func(res float64) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd0, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
	)
}

func TestVJPSelectors(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
type S struct {
	a float32
}

func F(s S, x float32) float32 {
	return s.a * x
}
`,
			Want: `
func vjpF(s S, x float32) (float32, func(res float32) S, func(res float32) float32) {
	fwd0 := s.a * x
	bwdAll := func(res float32) (S, float32) {
		bck0y := s.a * res
		bck0x := res * x
		return S{
			a: bck0x,
		}, bck0y
	}
	selfVJPFuncWRTs := func(res float32) S {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd0, selfVJPFuncWRTs, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type S struct {
	w [2]float32
	b float32
}

func F(s S) float32 {
	return s.b
}
`,
			Want: `
func vjpF(s S) (float32, func(res float32) S) {
	selfVJPFunc := func(res float32) S {
		return S{
			w: [2]float32(0),
			b: res,
		}
	}
	return s.b, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
type S struct {
	a float32
}

func f(s S, x float32) float32 {
	return s.a * x
}

func F(s S, x float32) float32 {
	return f(s, x)
}
`,
			Want: `
func vjpF(s S, x float32) (float32, func(res float32) S, func(res float32) float32) {
	fwd0, fVJPs, fVJPx := grad.Reverse(f)(s, x)
	bwdAll := func(res float32) (S, float32) {
		bck0s := fVJPs(res)
		bck0x := fVJPx(res)
		return S{
			a: bck0s.a,
		}, bck0x
	}
	selfVJPFuncWRTs := func(res float32) S {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd0, selfVJPFuncWRTs, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type Layer struct {
	w float32
}

func f(l Layer, x float32) float32 {
	return l.w*x
}

type S struct {
	l1 Layer
	l2 Layer
}

func F(s S, x float32) float32 {
	return f(s.l1, x) + f(s.l2, x)
}
`,
			Want: `
func vjpF(s S, x float32) (float32, func(res float32) S, func(res float32) float32) {
	fwd0, fVJPl, fVJPx := grad.Reverse(f)(s.l1, x)
	fwd1, fVJPl1, fVJPx1 := grad.Reverse(f)(s.l2, x)
	fwd2 := fwd0 + fwd1
	bwdAll := func(res float32) (S, float32) {
		bck1x := fVJPx1(res)
		bck0x := fVJPx(res)
		bck0l := fVJPl(res)
		bck1l := fVJPl1(res)
		return S{
			l1: Layer{
				w: bck0l.w,
			},
			l2: Layer{
				w: bck1l.w,
			},
		}, bck0x + bck1x
	}
	selfVJPFuncWRTs := func(res float32) S {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd2, selfVJPFuncWRTs, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type Layer struct {
	w float32
}

func f(l Layer, x float32) float32 {
	return l.w*x
}

type S struct {
	l Layer
}

func F(s S, x float32) float32 {
	return f(s.l, x) + s.l.w*x
}
`,
			Want: `
func vjpF(s S, x float32) (float32, func(res float32) S, func(res float32) float32) {
	fwd0, fVJPl, fVJPx := grad.Reverse(f)(s.l, x)
	fwd1 := s.l.w * x
	fwd2 := fwd0 + fwd1
	bwdAll := func(res float32) (S, float32) {
		bck1y := s.l.w * res
		bck0x := fVJPx(res)
		bck0l := fVJPl(res)
		bck1x := res * x
		return S{
			l: Layer{
				w: bck0l.w + bck1x,
			},
		}, bck0x + bck1y
	}
	selfVJPFuncWRTs := func(res float32) S {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd2, selfVJPFuncWRTs, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type Layer struct {
	w float32
}

type S struct {
	l1 Layer
	l2 Layer
}

func F(s S, x float32) float32 {
	return s.l1.w * x + s.l2.w * x
}
`,
			Want: `
func vjpF(s S, x float32) (float32, func(res float32) S, func(res float32) float32) {
	fwd0 := s.l1.w * x
	fwd1 := s.l2.w * x
	fwd2 := fwd0 + fwd1
	bwdAll := func(res float32) (S, float32) {
		bck1y := s.l2.w * res
		bck0y := s.l1.w * res
		bck0x := res * x
		bck1x := res * x
		return S{
			l1: Layer{
				w: bck0x,
			},
			l2: Layer{
				w: bck1x,
			},
		}, bck0y + bck1y
	}
	selfVJPFuncWRTs := func(res float32) S {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd2, selfVJPFuncWRTs, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type Layer struct {
	w float32
}

type S struct {
	l1 Layer
	l2 Layer
}

func F(s S, x float32) float32 {
	w1 := s.l1.w
	w2 := s.l2.w
	return w1 * x + w2 * x
}
`,
			Want: `
func vjpF(s S, x float32) (float32, func(res float32) S, func(res float32) float32) {
	w1 := s.l1.w
	w2 := s.l2.w
	fwd0 := w1 * x
	fwd1 := w2 * x
	fwd2 := fwd0 + fwd1
	bwdAll := func(res float32) (S, float32) {
		bck1y := w2 * res
		bck0y := w1 * res
		bck0x := res * x
		bck1x := res * x
		return S{
			l1: Layer{
				w: bck0x,
			},
			l2: Layer{
				w: bck1x,
			},
		}, bck0y + bck1y
	}
	selfVJPFuncWRTs := func(res float32) S {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd2, selfVJPFuncWRTs, selfVJPFuncWRTx
}
`,
		},
	)
}

func TestVJPReceivers(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			GradOf: "S.F",
			Src: `
type S struct {
	a float32
}

func (s S) F(x float32) float32 {
	return s.a * x
}
`,
			Want: `
func (s S) vjpF(x float32) (float32, func(res float32) S, func(res float32) float32) {
	fwd0 := s.a * x
	bwdAll := func(res float32) (S, float32) {
		bck0y := s.a * res
		bck0x := res * x
		return S{
			a: bck0x,
		}, bck0y
	}
	selfVJPFuncWRTs := func(res float32) S {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd0, selfVJPFuncWRTs, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type S struct {
	a float32
}

func (s S) f(x float32) float32 {
	return s.a * x
}

func F(a, x float32) float32 {
	return (S{a: 2 * a}.f)(x)
}
`,
			Want: `
func vjpF(a, x float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := 2 * a
	fwd1, fVJPs, fVJPx := grad.Reverse(S{a: fwd0}.f)(x)
	bwdAll := func(res float32) (float32, float32) {
		bck1s := fVJPs(res)
		bck1x := fVJPx(res)
		bck0y := 2 * bck1s.a
		return bck0y, bck1x
	}
	selfVJPFuncWRTa := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd1, selfVJPFuncWRTa, selfVJPFuncWRTx
}
`,
		},
	)
}

func TestVJPStructAccumulation(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
type S struct {
	w float32
	b float32
}

func (s S) forward(x float32) float32 {
	return s.w*x + s.b
}

func F(s S, x, y float32) float32 {
	err := s.forward(x) - y
	return err * err
}
`,
			Want: `
func vjpF(s S, x, y float32) (float32, func(res float32) S, func(res float32) float32, func(res float32) float32) {
	fwd0, forwardVJPs, forwardVJPx := grad.Reverse(s.forward)(x)
	fwd1 := fwd0 - y
	err := fwd1
	fwd2 := err * err
	bwdAll := func(res float32) (S, float32, float32) {
		bck2y := err * res
		bck2x := res * err
		bckerr := bck2x + bck2y
		bck1y := -bckerr
		bck0s := forwardVJPs(bckerr)
		bck0x := forwardVJPx(bckerr)
		return S{
			w: bck0s.w,
			b: bck0s.b,
		}, bck0x, bck1y
	}
	selfVJPFuncWRTs := func(res float32) S {
		g, _, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTy := func(res float32) float32 {
		_, _, g := bwdAll(res)
		return g
	}
	return fwd2, selfVJPFuncWRTs, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
		testgrad.Reverse{
			Src: `
type S struct {
	w float32
	b float32
}

func (s S) forward(x float32) float32 {
	return s.w*x + s.b
}

func F(s S, x float32) float32 {
	err := s.forward(x)
	z := err * err
	return z
}
`,
			Want: `
func vjpF(s S, x float32) (float32, func(res float32) S, func(res float32) float32) {
	fwd0, forwardVJPs, forwardVJPx := grad.Reverse(s.forward)(x)
	err := fwd0
	fwd1 := err * err
	z := fwd1
	bwdAll := func(res float32) (S, float32) {
		bck1y := err * res
		bck1x := res * err
		bckerr := bck1x + bck1y
		bck0s := forwardVJPs(bckerr)
		bck0x := forwardVJPx(bckerr)
		return S{
			w: bck0s.w,
			b: bck0s.b,
		}, bck0x
	}
	selfVJPFuncWRTs := func(res float32) S {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return z, selfVJPFuncWRTs, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type S struct {
	w float32
	b float32
}

func h(a, b S) float32 {
	return a.w + b.b
}

func F(s S) float32 {
	return h(s, s)
}
`,
			Want: `
func vjpF(s S) (float32, func(res float32) S) {
	fwd0, hVJPa, hVJPb := grad.Reverse(h)(s, s)
	selfVJPFunc := func(res float32) S {
		bck0a := hVJPa(res)
		bck0b := hVJPb(res)
		return S{
			w: bck0a.w + bck0b.w,
			b: bck0a.b + bck0b.b,
		}
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
type S struct {
	a float32
}

type Pair struct {
	x float32
	y float32
}

func (s S) f(x float32) float32 {
	return s.a * x
}

func F(s S, x float32) ([2]float32, Pair) {
	return [2]float32{s.f(x), s.f(x)}, Pair{x: s.f(x), y: s.f(x)}
}
`,
			Want: `
func vjpF(s S, x float32) ([2]float32, Pair, func(res [2]float32, res1 Pair) S, func(res [2]float32, res1 Pair) float32) {
	fwd0, fVJPs, fVJPx := grad.Reverse(s.f)(x)
	fwd1, fVJPs1, fVJPx1 := grad.Reverse(s.f)(x)
	fwd2, fVJPs2, fVJPx2 := grad.Reverse(s.f)(x)
	fwd3, fVJPs3, fVJPx3 := grad.Reverse(s.f)(x)
	bwdAll := func(res [2]float32, res1 Pair) (S, float32) {
		bck0s := fVJPs(res[0])
		bck0x := fVJPx(res[0])
		bck1s := fVJPs1(res[1])
		bck1x := fVJPx1(res[1])
		bck2s := fVJPs2(res1.x)
		bck2x := fVJPx2(res1.x)
		bck3s := fVJPs3(res1.y)
		bck3x := fVJPx3(res1.y)
		return S{
			a: bck0s.a + (bck1s.a + (bck2s.a + bck3s.a)),
		}, bck0x + (bck1x + (bck2x + bck3x))
	}
	selfVJPFuncWRTs := func(res [2]float32, res1 Pair) S {
		g, _ := bwdAll(res, res1)
		return g
	}
	selfVJPFuncWRTx := func(res [2]float32, res1 Pair) float32 {
		_, g := bwdAll(res, res1)
		return g
	}
	return [2]float32{fwd0, fwd1}, Pair{
		x: fwd2,
		y: fwd3,
	}, selfVJPFuncWRTs, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type Inner struct {
	w float32
	b float32
}

type Outer struct {
	in Inner
	c  float32
}

func fOuter(o Outer, x float32) float32 {
	return o.in.w*x + o.in.b + o.c
}

func fInner(in Inner, x float32) float32 {
	return in.w*x + in.b
}

func F(o Outer, x float32) float32 {
	return fOuter(o, x) + fInner(o.in, x) + o.in.w*x
}
`,
			Want: `
func vjpF(o Outer, x float32) (float32, func(res float32) Outer, func(res float32) float32) {
	fwd0, fOuterVJPo, fOuterVJPx := grad.Reverse(fOuter)(o, x)
	fwd1, fInnerVJPin, fInnerVJPx := grad.Reverse(fInner)(o.in, x)
	fwd2 := fwd0 + fwd1
	fwd3 := o.in.w * x
	fwd4 := fwd2 + fwd3
	bwdAll := func(res float32) (Outer, float32) {
		bck3y := o.in.w * res
		bck1x := fInnerVJPx(res)
		bck0o := fOuterVJPo(res)
		bck0x := fOuterVJPx(res)
		bck1in := fInnerVJPin(res)
		bck3x := res * x
		return Outer{
			in: Inner{
				w: bck0o.in.w + bck1in.w + bck3x,
				b: bck0o.in.b + bck1in.b,
			},
			c: bck0o.c,
		}, bck0x + (bck1x + bck3y)
	}
	selfVJPFuncWRTo := func(res float32) Outer {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd4, selfVJPFuncWRTo, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type Inner struct {
	w float32
	b float32
}

type Outer struct {
	in Inner
	c  float32
}

func fOuter(o Outer, x float32) float32 {
	return o.in.w*x + o.in.b + o.c
}

func fInner(in Inner, x float32) float32 {
	return in.w*x + in.b
}

func F(o Outer, x float32) float32 {
	err := fOuter(o, x) + fInner(o.in, x)
	z := err * err
	return z
}
`,
			Want: `
func vjpF(o Outer, x float32) (float32, func(res float32) Outer, func(res float32) float32) {
	fwd0, fOuterVJPo, fOuterVJPx := grad.Reverse(fOuter)(o, x)
	fwd1, fInnerVJPin, fInnerVJPx := grad.Reverse(fInner)(o.in, x)
	fwd2 := fwd0 + fwd1
	err := fwd2
	fwd3 := err * err
	z := fwd3
	bwdAll := func(res float32) (Outer, float32) {
		bck3y := err * res
		bck3x := res * err
		bckerr := bck3x + bck3y
		bck1x := fInnerVJPx(bckerr)
		bck0o := fOuterVJPo(bckerr)
		bck0x := fOuterVJPx(bckerr)
		bck3y1 := err * res
		bck3x1 := res * err
		bckerr1 := bck3x1 + bck3y1
		bck1in := fInnerVJPin(bckerr1)
		return Outer{
			in: Inner{
				w: bck0o.in.w + bck1in.w,
				b: bck0o.in.b + bck1in.b,
			},
			c: bck0o.c,
		}, bck0x + bck1x
	}
	selfVJPFuncWRTo := func(res float32) Outer {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return z, selfVJPFuncWRTo, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			GradOf: "S.F",
			Src: `
type S struct {
	w float32
	b float32
}

func (s S) g(x float32) float32 {
	return s.w*x + s.b
}

func (s S) F(x float32) float32 {
	err := s.g(x)
	return err * err
}
`,
			Want: `
func (s S) vjpF(x float32) (float32, func(res float32) S, func(res float32) float32) {
	fwd0, gVJPs, gVJPx := grad.Reverse(s.g)(x)
	err := fwd0
	fwd1 := err * err
	bwdAll := func(res float32) (S, float32) {
		bck1y := err * res
		bck1x := res * err
		bckerr := bck1x + bck1y
		bck0s := gVJPs(bckerr)
		bck0x := gVJPx(bckerr)
		return S{
			w: bck0s.w,
			b: bck0s.b,
		}, bck0x
	}
	selfVJPFuncWRTs := func(res float32) S {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd1, selfVJPFuncWRTs, selfVJPFuncWRTx
}
`,
		},
	)
}

func TestVJPGenericStructs(t *testing.T) {
	declareLayersPackage := testbuild.DeclarePackage{
		Src: `
package layers

type Linear[Size int] struct {
	W [Size]float32
	B [Size]float32
}

func (l Linear[Size]) Forward(x [Size]float32) [Size]float32 {
	return l.W*x + l.B
}
`,
	}
	testbuild.Run(t,
		declareGradPackage,
		declareLayersPackage,
		testgrad.Reverse{
			Src: `
type Linear[Size int] struct {
	w [Size]float32
	b [Size]float32
}

func F(l Linear[3], x [3]float32) [3]float32 {
	return l.w*x + l.b
}
`,
			Want: `
func vjpF(l Linear[3], x [3]float32) ([3]float32, func(res [3]float32) Linear[3], func(res [3]float32) [3]float32) {
	fwd0 := l.w * x
	fwd1 := fwd0 + l.b
	bwdAll := func(res [3]float32) (Linear[3], [3]float32) {
		bck0y := l.w * res
		bck0x := res * x
		return Linear[3]{
			w: bck0x,
			b: res,
		}, bck0y
	}
	selfVJPFuncWRTl := func(res [3]float32) Linear[3] {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res [3]float32) [3]float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd1, selfVJPFuncWRTl, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type Linear[Size int] struct {
	w [Size]float32
	b [Size]float32
}

func (l Linear[Size]) forward(x [Size]float32) [Size]float32 {
	return l.w*x + l.b
}

func F[Size int](l Linear[Size], x [Size]float32) [Size]float32 {
	err := l.forward(x)
	z := err * err
	return z
}
`,
			Want: `
func vjpF[Size int](l Linear[Size], x [Size]float32) ([Size]float32, func(res [Size]float32) Linear[Size], func(res [Size]float32) [Size]float32) {
	fwd0, forwardVJPl, forwardVJPx := grad.Reverse(l.forward)(x)
	err := fwd0
	fwd1 := err * err
	z := fwd1
	bwdAll := func(res [Size]float32) (Linear[Size], [Size]float32) {
		bck1y := err * res
		bck1x := res * err
		bckerr := bck1x + bck1y
		bck0l := forwardVJPl(bckerr)
		bck0x := forwardVJPx(bckerr)
		return Linear[Size]{
			w: bck0l.w,
			b: bck0l.b,
		}, bck0x
	}
	selfVJPFuncWRTl := func(res [Size]float32) Linear[Size] {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res [Size]float32) [Size]float32 {
		_, g := bwdAll(res)
		return g
	}
	return z, selfVJPFuncWRTl, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type floats interface {
	float32 | float64
}

type Layer[T floats, Size int] struct {
	w [Size]T
	b [Size]T
}

func F[T floats, Size int](l Layer[T, Size], x [Size]T) [Size]T {
	return l.w*x + l.b
}
`,
			Want: `
func vjpF[T floats, Size int](l Layer[T, Size], x [Size]T) ([Size]T, func(res [Size]T) Layer[T, Size], func(res [Size]T) [Size]T) {
	fwd0 := l.w * x
	fwd1 := fwd0 + l.b
	bwdAll := func(res [Size]T) (Layer[T, Size], [Size]T) {
		bck0y := l.w * res
		bck0x := res * x
		return Layer[T, Size]{
			w: bck0x,
			b: res,
		}, bck0y
	}
	selfVJPFuncWRTl := func(res [Size]T) Layer[T, Size] {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res [Size]T) [Size]T {
		_, g := bwdAll(res)
		return g
	}
	return fwd1, selfVJPFuncWRTl, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Imports: []string{"layers"},
			Src: `
func F[Size int](l layers.Linear[Size], x [Size]float32) [Size]float32 {
	err := l.Forward(x)
	z := err * err
	return z
}
`,
			Want: `
func vjpF[Size int](l layers.Linear[Size], x [Size]float32) ([Size]float32, func(res [Size]float32) layers.Linear[Size], func(res [Size]float32) [Size]float32) {
	fwd0, ForwardVJPl, ForwardVJPx := grad.Reverse(l.Forward)(x)
	err := fwd0
	fwd1 := err * err
	z := fwd1
	bwdAll := func(res [Size]float32) (layers.Linear[Size], [Size]float32) {
		bck1y := err * res
		bck1x := res * err
		bckerr := bck1x + bck1y
		bck0l := ForwardVJPl(bckerr)
		bck0x := ForwardVJPx(bckerr)
		return layers.Linear[Size]{
			W: bck0l.W,
			B: bck0l.B,
		}, bck0x
	}
	selfVJPFuncWRTl := func(res [Size]float32) layers.Linear[Size] {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res [Size]float32) [Size]float32 {
		_, g := bwdAll(res)
		return g
	}
	return z, selfVJPFuncWRTl, selfVJPFuncWRTx
}
`,
		},
	)
}

func TestVJPNoBackwardDuplication(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
func f(x float32) float32 { return x * x }
func g(x float32) float32 { return 2 * x }
func h(x float32) float32 { return 3 * x }

func F(x float32) float32 {
	a := f(x)
	b := g(a)
	c := h(a)
	return b * c
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, fVJP := grad.Reverse(f)(x)
	a := fwd0
	fwd1, gVJP := grad.Reverse(g)(a)
	b := fwd1
	fwd2, hVJP := grad.Reverse(h)(a)
	c := fwd2
	fwd3 := b * c
	selfVJPFunc := func(res float32) float32 {
		bck3y := b * res
		bck3x := res * c
		bck2 := hVJP(bck3y)
		bck1 := gVJP(bck3x)
		bcka := bck1 + bck2
		bck0 := fVJP(bcka)
		return bck0
	}
	return fwd3, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func f(x float32) float32 { return x + 1 }

func F(x float32) float32 {
	a := f(x)
	b := a * a
	c := b * b
	return c * c
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, fVJP := grad.Reverse(f)(x)
	a := fwd0
	fwd1 := a * a
	b := fwd1
	fwd2 := b * b
	c := fwd2
	fwd3 := c * c
	selfVJPFunc := func(res float32) float32 {
		bck3y := c * res
		bck3x := res * c
		bckc := bck3x + bck3y
		bck2y := b * bckc
		bck2x := bckc * b
		bckb := bck2x + bck2y
		bck1y := a * bckb
		bck1x := bckb * a
		bcka := bck1x + bck1y
		bck0 := fVJP(bcka)
		return bck0
	}
	return fwd3, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
type Pair struct {
	a float32
	b float32
}

func makePair(x float32) Pair { return Pair{a: 2 * x, b: 3 * x} }
func use1(p Pair) float32 { return p.a + 4*p.b }
func use2(p Pair) float32 { return 5*p.a + p.b }

func F(x float32) float32 {
	p := makePair(x)
	return use1(p) + use2(p)
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, makePairVJP := grad.Reverse(makePair)(x)
	p := fwd0
	fwd1, use1VJP := grad.Reverse(use1)(p)
	fwd2, use2VJP := grad.Reverse(use2)(p)
	fwd3 := fwd1 + fwd2
	selfVJPFunc := func(res float32) float32 {
		bck2 := use2VJP(res)
		bck1 := use1VJP(res)
		bckp := Pair{
			a: bck1.a + bck2.a,
			b: bck1.b + bck2.b,
		}
		bck0 := makePairVJP(bckp)
		return bck0
	}
	return fwd3, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func f(x float32) float32 { return x + 1 }

func F(x float32) (float32, float32) {
	a := f(x)
	return a, 2 * a
}
`,
			Want: `
func vjpF(x float32) (float32, float32, func(res float32, res1 float32) float32) {
	fwd0, fVJP := grad.Reverse(f)(x)
	a := fwd0
	fwd1 := 2 * a
	selfVJPFunc := func(res float32, res1 float32) float32 {
		bck1y := 2 * res1
		bcka := bck1y + res
		bck0 := fVJP(bcka)
		return bck0
	}
	return a, fwd1, selfVJPFunc
}
`,
		},
	)
}

func TestVJPMultiParamSharedBackward(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
func F(x, y float32) float32 {
	err := x*y - 1
	return err * err
}
`,
			Want: `
func vjpF(x, y float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := x * y
	fwd1 := fwd0 - 1
	err := fwd1
	fwd2 := err * err
	bwdAll := func(res float32) (float32, float32) {
		bck2y := err * res
		bck2x := res * err
		bckerr := bck2x + bck2y
		bck0y := x * bckerr
		bck0x := bckerr * y
		return bck0x, bck0y
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTy := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd2, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
		// TODO(b/594341933): Documents remaining intra-struct duplicated backward code across struct fields.
		testgrad.Reverse{
			Src: `
type S struct {
	a float32
	b float32
}

func F(s S, x float32) float32 {
	err := s.a*x + s.b
	return err * err
}
`,
			Want: `
func vjpF(s S, x float32) (float32, func(res float32) S, func(res float32) float32) {
	fwd0 := s.a * x
	fwd1 := fwd0 + s.b
	err := fwd1
	fwd2 := err * err
	bwdAll := func(res float32) (S, float32) {
		bck2y := err * res
		bck2x := res * err
		bckerr := bck2x + bck2y
		bck0y := s.a * bckerr
		bck2y1 := err * res
		bck2x1 := res * err
		bckerr1 := bck2x1 + bck2y1
		bck0x := bckerr1 * x
		bck2y2 := err * res
		bck2x2 := res * err
		bckerr2 := bck2x2 + bck2y2
		return S{
			a: bck0x,
			b: bckerr2,
		}, bck0y
	}
	selfVJPFuncWRTs := func(res float32) S {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd2, selfVJPFuncWRTs, selfVJPFuncWRTx
}
`,
		},
		// TODO(b/594341134): Documents callee backward reuse across nested multi-arg calls.
		testgrad.Reverse{
			Src: `
func g1(a, b float32) float32 {
	return a*b + a
}

func g2(a, b float32) float32 {
	return g1(a*b, a+b)
}

func g3(a, b float32) float32 {
	return g2(a*b, a+b)
}

func F(a, b float32) float32 {
	return g3(a, b)
}
`,
			Want: `
func vjpF(a, b float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0, g3VJPa, g3VJPb := grad.Reverse(g3)(a, b)
	bwdAll := func(res float32) (float32, float32) {
		bck0a := g3VJPa(res)
		bck0b := g3VJPb(res)
		return bck0a, bck0b
	}
	selfVJPFuncWRTa := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTb := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd0, selfVJPFuncWRTa, selfVJPFuncWRTb
}
`,
			WantExprs: map[string]string{
				"grad.Reverse(g3)": `
func(a, b float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := a * b
	fwd1 := a + b
	fwd2, g2VJPa, g2VJPb := grad.Reverse(g2)(fwd0, fwd1)
	bwdAll := func(res float32) (float32, float32) {
		bck2a := g2VJPa(res)
		bck2b := g2VJPb(res)
		bck0y := a * bck2a
		bck0x := bck2a * b
		return bck0x + bck2b, bck0y + bck2b
	}
	selfVJPFuncWRTa := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTb := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd2, selfVJPFuncWRTa, selfVJPFuncWRTb
}
`,
				"grad.Reverse(g2)": `
func(a, b float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := a * b
	fwd1 := a + b
	fwd2, g1VJPa, g1VJPb := grad.Reverse(g1)(fwd0, fwd1)
	bwdAll := func(res float32) (float32, float32) {
		bck2a := g1VJPa(res)
		bck2b := g1VJPb(res)
		bck0y := a * bck2a
		bck0x := bck2a * b
		return bck0x + bck2b, bck0y + bck2b
	}
	selfVJPFuncWRTa := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTb := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd2, selfVJPFuncWRTa, selfVJPFuncWRTb
}
`,
				"grad.Reverse(g1)": `
func(a, b float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := a * b
	fwd1 := fwd0 + a
	bwdAll := func(res float32) (float32, float32) {
		bck0y := a * res
		bck0x := res * b
		return bck0x + res, bck0y
	}
	selfVJPFuncWRTa := func(res float32) float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTb := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd1, selfVJPFuncWRTa, selfVJPFuncWRTb
}
`,
			},
		},
	)
}

func TestVJPErrors(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
type S struct {}

func F(s S, x float32) float32 {
	return s * x // ERROR invalid operation: operator * not defined on type S
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x, y int32) int32 {
	return x % y // ERROR gradient of binary operator % not supported
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x, y int32) int32 {
	return x ^ y // ERROR gradient of binary operator ^ not supported
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x int32) int32 {
	return ^x // ERROR gradient of unary operator ^ not supported
}
`,
		},
	)
}

func countBuiltVJPMacros(t *testing.T, node any) int {
	t.Helper()
	switch n := node.(type) {
	case *ir.BlockStmt:
		if n == nil {
			return 0
		}
		calls := 0
		for _, stmt := range n.List {
			calls += countBuiltVJPMacros(t, stmt)
		}
		return calls
	case *ir.AssignCallStmt:
		return countBuiltVJPMacros(t, n.Call)
	case *ir.FuncCallExpr:
		return countBuiltVJPMacros(t, n.Callee)
	case *ir.FuncValExpr:
		return countBuiltVJPMacros(t, n.X())
	case *ir.SpecTypeExpr:
		return countBuiltVJPMacros(t, n.X)
	case *ir.MacroCallExpr:
		synDecl := n.F.(*ir.FuncDecl)
		if synDecl.Body == nil {
			t.Fatalf("macro call %s has nil Body", n.SourceString(nil))
		}
		return 1 + countBuiltVJPMacros(t, synDecl.Body)
	}
	return 0
}

func TestCrossPackageVJP(t *testing.T) {
	bld := testbuild.NewLocalBuilder(tests.Importers...)
	bld.Continue(t,
		testbuild.DeclarePackage{Src: "package mid\nimport (\"gradtarget\"; \"math/grad\")\nfunc Wrap(x float32) float32 { return gradtarget.Apply(x) * 2 }"},
		testbuild.DeclarePackage{Src: "package badtarget\nimport \"math/grad\"\nfunc noGrad(float32) float32\nfunc CallNoGrad(x float32) float32 { return noGrad(x) }"},
	)
	pkg, err := bld.Build("", `
package caller
import ("gradtarget"; "math/grad"; "mid")
func Eval(x float32) (float32, float32) { y, bck := grad.Reverse(gradtarget.Apply)(x); return y, bck(1) }
//gx:=grad.Reverse(gradtarget.Apply)
func vjpApply()
func Method(l gradtarget.Layer[float32, 2], x [2]float32) [2]float32 { y, _, _ := grad.Reverse(l.Apply)(x); return y }
func useLayer[T gradtarget.Floats, N int](l gradtarget.Layer[T, N], x [N]T) [N]T { return l.Apply(x) }
func Wrapper(l gradtarget.Layer[float32, 2], x [2]float32) [2]float32 { y, _, _ := grad.Reverse(useLayer)(l, x); return y }
func Chain(x float32) float32 { y, _ := grad.Reverse(mid.Wrap)(x); return y }
`)
	if err != nil {
		t.Fatalf("Build failed: %+v", err)
	}
	for name, minCalls := range map[string]int{"Eval": 2, "vjpApply": 1, "Method": 2, "Wrapper": 3, "Chain": 3} {
		fn := pkg.IR().FindFunc(name).(*ir.FuncDecl)
		if fn.Body == nil {
			t.Fatalf("%s has nil Body", name)
		}
		if got := countBuiltVJPMacros(t, fn.Body); got < minCalls {
			t.Errorf("%s: checked %d macro call(s), want >= %d", name, got, minCalls)
		}
	}
	for name, src := range map[string]string{
		"expr":      "package caller\nimport (\"badtarget\"; \"math/grad\")\nfunc F(x float32) float32 { y, _ := grad.Reverse(badtarget.CallNoGrad)(x); return y }",
		"directive": "package caller\nimport (\"badtarget\"; \"math/grad\")\n//gx:=grad.Reverse(badtarget.CallNoGrad)\nfunc vjpBad()",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := bld.Build("", src); err == nil || !strings.Contains(err.Error(), "requires a gradient specification") {
				t.Fatalf("got err=%v, want requires a gradient specification", err)
			}
		})
	}
}

func TestCrossPackageVJPWithoutGradImport(t *testing.T) {
	bld := testbuild.NewLocalBuilder(tests.Importers...)
	bld.Continue(t, testbuild.DeclarePackage{
		Src: `
package nograd

import (
	"dtype"
	"shape"
)

func scale(x float32) float32 {
	return 2 * x
}

func ApplyHelper(x float32) float32 {
	return scale(x) + 1
}

func BroadcastAdd(x [2][3]float32, b [1][3]float32) [2][3]float32 {
	return x + shape.Broadcast[[]int{2, 3}](b)
}

type Bias[T dtype.Floats, N int] struct {
	Val [1][N]T
}

func (b Bias[T, N]) Apply(x [2][N]T) [2][N]T {
	return x + shape.Broadcast[[]int{2, N}](b.Val)
}

func ShadowParam(grad float32) float32 {
	return scale(grad)
}

type Box struct {
	V float32
}

func (grad Box) ShadowRecv(x float32) float32 {
	return scale(grad.V + x)
}

func id[T dtype.Floats](x T) T {
	return x
}

func ShadowGenParam[grad dtype.Floats](x grad) grad {
	return id(x)
}
`,
	})
	pkg, err := bld.Build("", `
package caller

import (
	"math/grad"
	"nograd"
)

func EvalHelper(x float32) (float32, float32) {
	y, bck := grad.Reverse(nograd.ApplyHelper)(x)
	return y, bck(1)
}

//gx:=grad.Reverse(nograd.ApplyHelper)
func vjpApplyHelper()

func EvalBroadcast(x [2][3]float32, b [1][3]float32) ([2][3]float32, [1][3]float32) {
	y, _, bckB := grad.Reverse(nograd.BroadcastAdd)(x, b)
	return y, bckB([2][3]float32(1))
}

//gx:=grad.Reverse(nograd.BroadcastAdd)
func vjpBroadcastAdd()

func EvalBiasMethod(b nograd.Bias[float32, 3], x [2][3]float32) ([2][3]float32, nograd.Bias[float32, 3]) {
	y, bckB, _ := grad.Reverse(b.Apply)(x)
	return y, bckB([2][3]float32(1))
}

func EvalShadowParam(x float32) (float32, float32) {
	y, bck := grad.Reverse(nograd.ShadowParam)(x)
	return y, bck(1)
}

//gx:=grad.Reverse(nograd.ShadowParam)
func vjpShadowParam()

func EvalShadowRecv(b nograd.Box, x float32) (float32, nograd.Box) {
	y, bckB, _ := grad.Reverse(b.ShadowRecv)(x)
	return y, bckB(1)
}

func EvalShadowGenParam(x float32) (float32, float32) {
	y, bck := grad.Reverse(nograd.ShadowGenParam)(x)
	return y, bck(1)
}

//gx:=grad.Reverse(nograd.ShadowGenParam)
func vjpShadowGenParam()
`)
	if err != nil {
		t.Fatalf("Build failed: %+v", err)
	}
	wantMinCalls := map[string]int{
		"EvalHelper":         2,
		"vjpApplyHelper":     1,
		"EvalBroadcast":      2,
		"vjpBroadcastAdd":    1,
		"EvalBiasMethod":     2,
		"EvalShadowParam":    2,
		"vjpShadowParam":     1,
		"EvalShadowRecv":     2,
		"EvalShadowGenParam": 2,
		"vjpShadowGenParam":  1,
	}
	for name, minCalls := range wantMinCalls {
		fn := pkg.IR().FindFunc(name).(*ir.FuncDecl)
		if fn.Body == nil {
			t.Fatalf("%s has nil Body", name)
		}
		if got := countBuiltVJPMacros(t, fn.Body); got < minCalls {
			t.Errorf("%s: checked %d macro call(s), want >= %d", name, got, minCalls)
		}
	}
}

func TestVJPGradImportAliasingAndShadowing(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			GradImportName: "mygrad",
			Src: `
func helper(x float32) float32 {
	return x
}

func F(x float32) float32 {
	return helper(x)
}
`,
			Want: `
func vjpF(x float32) (float32, func(res float32) float32) {
	fwd0, helperVJP := mygrad.Reverse(helper)(x)
	selfVJPFunc := func(res float32) float32 {
		bck0 := helperVJP(res)
		return bck0
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			GradImportName: "mygrad",
			Src: `
func helper(x float32) float32 {
	return x
}

func F(mygrad float32) float32 {
	return helper(mygrad)
}
`,
			Want: `
func vjpF(mygrad float32) (float32, func(res float32) float32) {
	fwd0, helperVJP := mygrad.Reverse(helper)(mygrad)
	selfVJPFunc := func(res float32) float32 {
		bck0 := helperVJP(res)
		return bck0
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func helper(x float32) float32 {
	return x
}

func F(grad float32) float32 {
	return helper(grad)
}
`,
			Want: `
func vjpF(grad float32) (float32, func(res float32) float32) {
	fwd0, helperVJP := grad.Reverse(helper)(grad)
	selfVJPFunc := func(res float32) float32 {
		bck0 := helperVJP(res)
		return bck0
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			GradOf: "S.F",
			Src: `
type S struct {
	a float32
}

func helper(x float32) float32 {
	return x
}

func (grad S) F(x float32) float32 {
	return helper(grad.a + x)
}
`,
			Want: `
func (grad S) vjpF(x float32) (float32, func(res float32) S, func(res float32) float32) {
	fwd0 := grad.a + x
	fwd1, helperVJP := grad.Reverse(helper)(fwd0)
	bwdAll := func(res float32) (S, float32) {
		bck1 := helperVJP(res)
		bck11 := helperVJP(res)
		return S{
			a: bck11,
		}, bck1
	}
	selfVJPFuncWRTgrad := func(res float32) S {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd1, selfVJPFuncWRTgrad, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type floats interface {
	float32 | float64
}

func helper[T floats](x T) T {
	return x
}

func F[grad floats](x grad) grad {
	return helper(x)
}
`,
			Want: `
func vjpF[grad floats](x grad) (grad, func(res grad) grad) {
	fwd0, helperVJP := grad.Reverse(helper)(x)
	selfVJPFunc := func(res grad) grad {
		bck0 := helperVJP(res)
		return bck0
	}
	return fwd0, selfVJPFunc
}
`,
		},
	)
}

func TestVJPSharedSweepEdgeCases(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
func F() float32 {
	return 2
}
`,
			Want: `
func vjpF() float32 {
	return 2
}
`,
		},
		testgrad.Reverse{
			Src: `
type S struct {
	Active bool
	W      float32
}

func F(s S, x, unused float32, flag bool) float32 {
	return s.W * x
}
`,
			Want: `
func vjpF(s S, x, unused float32, flag bool) (float32, func(res float32) S, func(res float32) float32, func(res float32) float32, func(res float32) bool) {
	fwd0 := s.W * x
	bwdAll := func(res float32) (S, float32, float32, bool) {
		bck0y := s.W * res
		bck0x := res * x
		return S{
			Active: false,
			W: bck0x,
		}, bck0y, 0, false
	}
	selfVJPFuncWRTs := func(res float32) S {
		g, _, _, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g, _, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTunused := func(res float32) float32 {
		_, _, g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTflag := func(res float32) bool {
		_, _, _, g := bwdAll(res)
		return g
	}
	return fwd0, selfVJPFuncWRTs, selfVJPFuncWRTx, selfVJPFuncWRTunused, selfVJPFuncWRTflag
}
`,
		},
		testgrad.Reverse{
			Src: `
func g(a float32) float32 {
	return 2 * a
}

func F(x, y float32) float32 {
	return g(x) + y
}
`,
			Want: `
func vjpF(x, y float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0, gVJP := grad.Reverse(g)(x)
	fwd1 := fwd0 + y
	bwdAll := func(res float32) (float32, float32) {
		bck0 := gVJP(res)
		return bck0, res
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		g_1, _ := bwdAll(res)
		return g_1
	}
	selfVJPFuncWRTy := func(res float32) float32 {
		_, g_1 := bwdAll(res)
		return g_1
	}
	return fwd1, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(bwdAll, x float32) float32 {
	g := bwdAll * x
	return g * g
}
`,
			Want: `
func vjpF(bwdAll, x float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := bwdAll * x
	g := fwd0
	fwd1 := g * g
	bwdAll1 := func(res float32) (float32, float32) {
		bck1y := g * res
		bck1x := res * g
		bckg := bck1x + bck1y
		bck0y := bwdAll * bckg
		bck0x := bckg * x
		return bck0x, bck0y
	}
	selfVJPFuncWRTbwdAll := func(res float32) float32 {
		g_1, _ := bwdAll1(res)
		return g_1
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g_1 := bwdAll1(res)
		return g_1
	}
	return fwd1, selfVJPFuncWRTbwdAll, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(g, x float32) float32 {
	return g * x
}
`,
			Want: `
func vjpF(g, x float32) (float32, func(res float32) float32, func(res float32) float32) {
	fwd0 := g * x
	bwdAll := func(res float32) (float32, float32) {
		bck0y := g * res
		bck0x := res * x
		return bck0x, bck0y
	}
	selfVJPFuncWRTg := func(res float32) float32 {
		g_1, _ := bwdAll(res)
		return g_1
	}
	selfVJPFuncWRTx := func(res float32) float32 {
		_, g_1 := bwdAll(res)
		return g_1
	}
	return fwd0, selfVJPFuncWRTg, selfVJPFuncWRTx
}
`,
		},
		testgrad.Reverse{
			Src: `
type g struct {
	v float32
}

const g_1 = 2

func F(s g, y float32) float32 {
	return s.v * g_1 + y
}
`,
			Want: `
func vjpF(s g, y float32) (float32, func(res float32) g, func(res float32) float32) {
	fwd0 := s.v * g_1
	fwd1 := fwd0 + y
	bwdAll := func(res float32) (g, float32) {
		bck0x := res * g_1
		return g{
			v: bck0x,
		}, res
	}
	selfVJPFuncWRTs := func(res float32) g {
		g_2, _ := bwdAll(res)
		return g_2
	}
	selfVJPFuncWRTy := func(res float32) float32 {
		_, g_2 := bwdAll(res)
		return g_2
	}
	return fwd1, selfVJPFuncWRTs, selfVJPFuncWRTy
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x, y float32) (float32, float32) {
	z := x * y
	return z + x, z - y
}
`,
			Want: `
func vjpF(x, y float32) (float32, float32, func(res float32, res1 float32) float32, func(res float32, res1 float32) float32) {
	fwd0 := x * y
	z := fwd0
	fwd1 := z + x
	fwd2 := z - y
	bwdAll := func(res float32, res1 float32) (float32, float32) {
		bck2y := -res1
		bckz := res1 + res
		bck0y := x * bckz
		bck0x := bckz * y
		return bck0x + res, bck0y + bck2y
	}
	selfVJPFuncWRTx := func(res float32, res1 float32) float32 {
		g, _ := bwdAll(res, res1)
		return g
	}
	selfVJPFuncWRTy := func(res float32, res1 float32) float32 {
		_, g := bwdAll(res, res1)
		return g
	}
	return fwd1, fwd2, selfVJPFuncWRTx, selfVJPFuncWRTy
}
`,
		},
	)
}

func TestVJPScalarArray(t *testing.T) {
	testbuild.Run(t,
		declareGradPackage,
		testgrad.Reverse{
			Src: `
func F(x [2]float32) [2]float32 {
	return float32(2)*x + float32(1)
}
`,
			Want: `
func vjpF(x [2]float32) ([2]float32, func(res [2]float32) [2]float32) {
	fwd0 := float32(2)
	fwd1 := fwd0 * x
	fwd2 := float32(1)
	fwd3 := fwd1 + fwd2
	selfVJPFunc := func(res [2]float32) [2]float32 {
		bck1y := fwd0 * res
		return bck1y
	}
	return fwd3, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x [2]float32, s float32) [2]float32 {
	a := x + s
	a = x
	return a
}
`,
			Want: `
func vjpF(x [2]float32, s float32) ([2]float32, func(res [2]float32) [2]float32, func(res [2]float32) float32) {
	fwd0 := x + s
	a := fwd0
	a1 := x
	bwdAll := func(res [2]float32) ([2]float32, float32) {
		return res, 0
	}
	selfVJPFuncWRTx := func(res [2]float32) [2]float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTs := func(res [2]float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return a1, selfVJPFuncWRTx, selfVJPFuncWRTs
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x [2]float32, s float32) [2]float32 {
	a := [2]float32(s)
	a = x + [2]float32(1)
	return a
}
`,
			Want: `
func vjpF(x [2]float32, s float32) ([2]float32, func(res [2]float32) [2]float32, func(res [2]float32) float32) {
	fwd0 := [2]float32(s)
	a := fwd0
	fwd1 := [2]float32(1)
	fwd2 := x + fwd1
	a1 := fwd2
	bwdAll := func(res [2]float32) ([2]float32, float32) {
		return res, 0
	}
	selfVJPFuncWRTx := func(res [2]float32) [2]float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTs := func(res [2]float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return a1, selfVJPFuncWRTx, selfVJPFuncWRTs
}
`,
		},
	)
	testbuild.RunWith(t,
		tests.Importers,
		testgrad.Reverse{
			Src: `
type vec2 [2]float32

func F(s float32) vec2 {
	return vec2(s)
}
`,
			Want: `
func vjpF(s float32) (vec2, func(res vec2) float32) {
	fwd0 := vec2(s)
	selfVJPFunc := func(res vec2) float32 {
		bck0 := float32(num.SumAll([2]float32(res)))
		return bck0
	}
	return fwd0, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
func F(x [2]float32, s float32) [2]float32 {
	num := s * 2
	return x + num
}
`,
			Want: `
func vjpF(x [2]float32, s float32) ([2]float32, func(res [2]float32) [2]float32, func(res [2]float32) float32) {
	fwd0 := s * 2
	num := fwd0
	fwd1 := x + num
	bwdAll := func(res [2]float32) ([2]float32, float32) {
		bck1y := num1.SumAll(res)
		bck0x := bck1y * 2
		return res, bck0x
	}
	selfVJPFuncWRTx := func(res [2]float32) [2]float32 {
		g, _ := bwdAll(res)
		return g
	}
	selfVJPFuncWRTs := func(res [2]float32) float32 {
		_, g := bwdAll(res)
		return g
	}
	return fwd1, selfVJPFuncWRTx, selfVJPFuncWRTs
}
`,
		},
	)
}

func TestVJPStaticVars(t *testing.T) {
	testbuild.RunWith(t,
		tests.Importers,
		testgrad.Reverse{
			Imports: []string{"num"},
			Src: `
var N int

func F(x [N]float32) float32 {
	return num.SumAll(x*x) / float32(N)
}
`,
			Want: `
func vjpF(x [N]float32) (float32, func(res float32) [N]float32) {
	fwd0 := x * x
	fwd1, SumAllVJP := grad.Reverse(num.SumAll)(fwd0)
	fwd2 := float32(N)
	fwd3 := fwd1 / fwd2
	selfVJPFunc := func(res float32) [N]float32 {
		bck3x := res / fwd2
		bck1 := SumAllVJP(bck3x)
		bck0y := x * bck1
		bck0x := bck1 * x
		return bck0x + bck0y
	}
	return fwd3, selfVJPFunc
}
`,
		},
		testgrad.Reverse{
			Src: `
var S, B float32

func F(x [2]float32) [2]float32 {
	return x*S + B
}
`,
			Want: `
func vjpF(x [2]float32) ([2]float32, func(res [2]float32) [2]float32) {
	fwd0 := x * S
	fwd1 := fwd0 + B
	selfVJPFunc := func(res [2]float32) [2]float32 {
		bck0x := res * S
		return bck0x
	}
	return fwd1, selfVJPFunc
}
`,
		},
	)

	bld := testbuild.NewLocalBuilder(tests.Importers...)
	bld.Continue(t, testbuild.DeclarePackage{
		Src: `
package cfg

var (
	Scale  float32
	localN int
)

func Loss(x float32) float32 {
	return x * Scale / float32(localN)
}
`,
	})
	pkg, err := bld.Build("", `
package repro

import (
	"cfg"
	"math/grad"
	"num"
)

func loss(x [N]float32) float32 {
	return num.SumAll(x*x) / float32(N)
}

func Step(x [N]float32) float32 {
	val, bwd := grad.Reverse(loss)(x)
	_ = bwd(float32(1))
	return val
}

// Declared after loss to confirm declaration order does not matter.
var N int

func CrossPkg(x float32) (float32, float32) {
	val, bwd := grad.Reverse(cfg.Loss)(x)
	return val, bwd(float32(1))
}

//gx:=grad.Reverse(cfg.Loss)
func vjpCfgLoss()
`)
	if err != nil {
		t.Fatalf("Build failed: %+v", err)
	}
	for _, name := range []string{"Step", "CrossPkg", "vjpCfgLoss"} {
		fn := pkg.IR().FindFunc(name).(*ir.FuncDecl)
		if fn.Body == nil {
			t.Fatalf("%s has nil Body", name)
		}
	}
	for _, name := range []string{"Step", "CrossPkg"} {
		fn := pkg.IR().FindFunc(name).(*ir.FuncDecl)
		if got := countBuiltVJPMacros(t, fn.Body); got < 1 {
			t.Errorf("%s: checked %d macro call(s), want >= 1", name, got)
		}
	}
}
