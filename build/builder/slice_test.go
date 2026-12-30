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
	"github.com/gx-org/gx/build/ir/irhelper"
)

func TestSlice(t *testing.T) {
	sliceLit123 := func() *ir.SliceLitExpr {
		return &ir.SliceLitExpr{
			Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1),
			Elts: []ir.Expr{
				irhelper.IntNumberAs(1, ir.Int32Type()),
				irhelper.IntNumberAs(2, ir.Int32Type()),
				irhelper.IntNumberAs(3, ir.Int32Type()),
			},
		}
	}
	wantSlice123 := func(axis ir.SliceAxis) *ir.SliceExpr {
		return &ir.SliceExpr{
			X:    sliceLit123(),
			Axes: []ir.SliceAxis{axis},
			Typ:  irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1),
		}
	}
	int64Lit := func(v int64) ir.Expr { return irhelper.IntNumberAs(v, ir.Int64Type()) }
	sliceLit2D := func(rows ...[]int64) *ir.SliceLitExpr {
		elts := make([]ir.Expr, len(rows))
		for i, row := range rows {
			vals := make([]ir.Expr, len(row))
			for j, v := range row {
				vals[j] = irhelper.IntNumberAs(v, ir.Int32Type())
			}
			elts[i] = &ir.SliceLitExpr{Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1), Elts: vals}
		}
		return &ir.SliceLitExpr{Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 2), Elts: elts}
	}
	slice2DType := irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 2)
	testbuild.Run(t,
		testbuild.Expr{
			Src: `[]int32{1, 2, 3}`,
			Want: &ir.SliceLitExpr{
				Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1),
				Elts: []ir.Expr{
					irhelper.IntNumberAs(1, ir.Int32Type()),
					irhelper.IntNumberAs(2, ir.Int32Type()),
					irhelper.IntNumberAs(3, ir.Int32Type()),
				},
			},
		},
		testbuild.Expr{
			Src: `[]int32{1, 2, 3}[1:]`,
			Want: &ir.SliceExpr{
				X: &ir.SliceLitExpr{
					Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1),
					Elts: []ir.Expr{
						irhelper.IntNumberAs(1, ir.Int32Type()),
						irhelper.IntNumberAs(2, ir.Int32Type()),
						irhelper.IntNumberAs(3, ir.Int32Type()),
					},
				},
				Axes: []ir.SliceAxis{{
					Low: irhelper.IntNumberAs(1, ir.Int64Type()),
				}},
				Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1),
			},
			WantType: "[]int32",
		},
		testbuild.Expr{
			Src: `[]int32{1, 2, 3}[:2]`,
			Want: &ir.SliceExpr{
				X: &ir.SliceLitExpr{
					Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1),
					Elts: []ir.Expr{
						irhelper.IntNumberAs(1, ir.Int32Type()),
						irhelper.IntNumberAs(2, ir.Int32Type()),
						irhelper.IntNumberAs(3, ir.Int32Type()),
					},
				},
				Axes: []ir.SliceAxis{{
					High: irhelper.IntNumberAs(2, ir.Int64Type()),
				}},
				Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1),
			},
			WantType: "[]int32",
		},
		testbuild.Expr{
			Src: `[]int32{1, 2, 3}[1:2]`,
			Want: &ir.SliceExpr{
				X: &ir.SliceLitExpr{
					Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1),
					Elts: []ir.Expr{
						irhelper.IntNumberAs(1, ir.Int32Type()),
						irhelper.IntNumberAs(2, ir.Int32Type()),
						irhelper.IntNumberAs(3, ir.Int32Type()),
					},
				},
				Axes: []ir.SliceAxis{{
					Low:  irhelper.IntNumberAs(1, ir.Int64Type()),
					High: irhelper.IntNumberAs(2, ir.Int64Type()),
				}},
				Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1),
			},
			WantType: "[]int32",
		},
		testbuild.Expr{
			Src: `[]int32{1, 2, 3}[1:3:2]`,
			Want: wantSlice123(ir.SliceAxis{
				Low:    irhelper.IntNumberAs(1, ir.Int64Type()),
				High:   irhelper.IntNumberAs(3, ir.Int64Type()),
				Stride: irhelper.IntNumberAs(2, ir.Int64Type()),
			}),
			WantType: "[]int32",
		},
		testbuild.Expr{
			Src: `[]int32{1, 2, 3}[::2]`,
			Want: wantSlice123(ir.SliceAxis{
				Stride: irhelper.IntNumberAs(2, ir.Int64Type()),
			}),
			WantType: "[]int32",
		},
		testbuild.Expr{
			Src: `[]int32{1, 2, 3}[1:3:]`,
			Want: wantSlice123(ir.SliceAxis{
				Low:  irhelper.IntNumberAs(1, ir.Int64Type()),
				High: irhelper.IntNumberAs(3, ir.Int64Type()),
			}),
			WantType: "[]int32",
		},
		testbuild.Expr{
			Src:      `[]int32{1, 2, 3}[::]`,
			Want:     wantSlice123(ir.SliceAxis{}),
			WantType: "[]int32",
		},
		testbuild.Expr{
			Src:      `[][]int32{{1, 2, 3}, {4, 5, 6}}[0:2][1:3:2]`,
			WantType: "[][]int32",
			Want: &ir.SliceExpr{
				X:    sliceLit2D([]int64{1, 2, 3}, []int64{4, 5, 6}),
				Axes: []ir.SliceAxis{{Low: int64Lit(0), High: int64Lit(2)}, {Low: int64Lit(1), High: int64Lit(3), Stride: int64Lit(2)}},
				Typ:  slice2DType,
			},
		},
		testbuild.Expr{
			Src:      `([][]int32{{1, 2}, {3, 4}}[0:2])[0:1]`,
			WantType: "[][]int32",
			Want: &ir.SliceExpr{
				X: &ir.ParenExpr{X: &ir.SliceExpr{
					X:    sliceLit2D([]int64{1, 2}, []int64{3, 4}),
					Axes: []ir.SliceAxis{{Low: int64Lit(0), High: int64Lit(2)}},
					Typ:  slice2DType,
				}},
				Axes: []ir.SliceAxis{{Low: int64Lit(0), High: int64Lit(1)}},
				Typ:  slice2DType,
			},
		},
		testbuild.Decl{
			Src: `
func g(a int32) int32

func f(s []int32) int32 {
	return g(s[0])
}
`,
		},
		testbuild.Decl{
			Src: `
func f() [][2]int32 {
	a := [][2]int32{}
	for il := range 3 {
		i := int32(il)
		a = append(a, [2]int32{i, i * 2})
	}
	return a
}
`,
		},
		testbuild.Decl{
			Src: `
func f() [5][4][3][2]int32 {
	a := [5][4][3][2]int32{}
	for il := range 5 {
		i := int32(il)
		for jl := range 4 {
			j := int32(jl)
			a = set(a, [3][2]int32{}+(i+1)*(j+1), i, j)
		}
	}
	return a
}
`,
		},
		testbuild.Decl{
			Src: `
func f(s []string) []string {
	s = append(s, "Hello")
	return s
}
`,
		},
		testbuild.Decl{
			Src: `
func f(s []string) []string {
	s = append(s[2:], "Hello")
	return s
}
`,
		},
		testbuild.Decl{
			Src: `
func f() []int32 {
	s := []int32{0, 1, 2, 3, 4}
	s = append(s[2:], s[:3]...)
	return s
}
`,
		},
		testbuild.Decl{
			Src: `
func testAppendNotEnough() []float32 {
	return append() // ERROR not enough arguments for append() (expected 1, found 0)
}
`,
		},
		testbuild.Decl{
			Src: `
func sliceVarArgs(xs ...int) []int {
	s := xs[1:]
	return s
}

func useVarArgs() []int {
	return sliceVarArgs(1, 2, 3)
}
`,
		},
		testbuild.Decl{
			Src: `
type MySlice []int
type NestedSlice MySlice

func sliceNamed(s MySlice) MySlice {
	return s[1:2]
}

func sliceNested(s NestedSlice) NestedSlice {
	return s[:1]
}

func sliceCastToBase(s MySlice, n NestedSlice) ([]int, []int, MySlice) {
	return []int(s), ([]int)(n), MySlice(s)
}
`,
		},
	)
}

func TestSliceGeneric(t *testing.T) {
	testbuild.Run(t,
		testbuild.Decl{
			Src: `
func g[T any](as []T) []T

func f() []int64 {
	return g([]int64{1, 2, 3})
}
`,
		},
		testbuild.Decl{
			Src: `
//gx:compeval
func sliceAxisLow[S []int, I int](x [S...]float32) [S[I:]...]float32

//gx:compeval
func sliceAxisHigh[S []int, J int](x [S...]float32) [S[:J]...]float32

//gx:compeval
func sliceAxisBoth[S []int, I, J int](x [S...]float32) [S[I:J]...]float32

//gx:compeval
func sliceAxisStride[S []int, I, J, K int](x [S...]float32) [S[I:J:K]...]float32

//gx:compeval
func sliceAxisStrideOnly[S []int, K int](x [S...]float32) [S[::K]...]float32

//gx:compeval
func sliceAxisStrideOmitted[S []int, I, J int](x [S...]float32) [S[I:J:]...]float32

func f(x [2][3][4]float32) ([3][4]float32, [2][3]float32, [2][3]float32, [3][4]float32) {
	return sliceAxisLow[[]int{2, 3, 4}, 1](x),
		sliceAxisHigh[[]int{2, 3, 4}, 2](x),
		sliceAxisBoth[[]int{2, 3, 4}, 0, 2](x),
		sliceAxisBoth[[]int{2, 3, 4}, 1, 3](x)
}

func g(x [2][3][4][5]float32) ([3][5]float32, [2][4]float32, [3][4]float32) {
	return sliceAxisStride[[]int{2, 3, 4, 5}, 1, 4, 2](x),
		sliceAxisStrideOnly[[]int{2, 3, 4, 5}, 2](x),
		sliceAxisStrideOmitted[[]int{2, 3, 4, 5}, 1, 3](x)
}
`,
		},
	)
}

func TestSliceGenericAxisLengths(t *testing.T) {
	testbuild.Run(t,
		testbuild.Decl{Src: `
func f[K int, S []int](x [S[0]]float32, y [S[K+1]]float32) ([S[0]]float32, [S[1+K]]float32) {
	i := 0
	return [S[i]]float32(x), [S[1+K]]float32(y)
}
`},
		testbuild.Decl{Src: `
//gx:compeval
func firstAxis(s []int) int { return s[0] }

func f[S []int](x [firstAxis(S)]float32) [S[0]]float32 { return [S[0]]float32(x) }
`},
		testbuild.Decl{Src: `
//gx:compeval
func first[T any](s []T) T { return s[0] }

//gx:compeval
func tail[T any](s []T) []T { return s[1:] }

func inner[S []int](x [first(S)]float32, y [tail(S)[0]]float32, z [tail(S)...]float32) ([S[0]]float32, [S[1:][0]]float32, [S[1:]...]float32) {
	return [S[0]]float32(x), [S[1:][0]]float32(y), [S[1:]...]float32(z)
}

func outer[S []int](x [first(S)]float32, y [tail(S)[0]]float32, z [tail(S)...]float32) ([S[0]]float32, [S[1:][0]]float32, [S[1:]...]float32) {
	return inner[S](x, y, z)
}

func test() ([2]float32, [3]float32, [3][4]float32) {
	return outer[[]int{2, 3, 4}]([2]float32{1, 2}, [3]float32{1, 2, 3}, [3][4]float32{})
}
`},
		testbuild.Decl{Src: `
func f[S [][]int](x [S[0][1]]float32) [S[0][1]]float32 { return [S[0][1]]float32(x) }
`},
		testbuild.Decl{Src: `
func f[K int, S []int](x [S[1:][0]]float32, y [S[:K][1]]float32, z [S[:][0]]float32) ([S[1:][0]]float32, [S[:K][1]]float32, [S[:][0]]float32) {
	return [S[1:][0]]float32(x), [S[:K][1]]float32(y), [S[:][0]]float32(z)
}
`},
		testbuild.Decl{Src: `
func f[K, M int, S []int](
	a [S[K+1:M][0]]float32,
	b [S[K+1:M]...]float32,
	c [S[1:3]...]float32,
	d [(S[1:])[1:][0]]float32,
	e [(S[1:])[1:]...]float32,
) ([S[1+K:M][0]]float32, [S[1+K:M]...]float32, [S[1:3]...]float32, [(S[1:])[1:][0]]float32, [(S[1:])[1:]...]float32) {
	return [S[1+K:M][0]]float32(a),
		[S[1+K:M]...]float32(b),
		[S[1:3]...]float32(c),
		[(S[1:])[1:][0]]float32(d),
		[(S[1:])[1:]...]float32(e)
}

func test() ([3]float32, [3][4]float32, [3][4]float32, [4]float32, [4][5]float32) {
	return f[0, 3, []int{2, 3, 4, 5}]([3]float32{}, [3][4]float32{}, [3][4]float32{}, [4]float32{}, [4][5]float32{})
}
`},
		testbuild.Decl{Src: `
//gx:unroll
func sliceIndexAxes(s []int) []int {
	tail := s[1:]
	mid := s[1:3]
	return []int{s[0], tail[0], mid[1]}
}

func f[S []int](x [S[0]]float32, y [S[1:][0]]float32) (int32, [S[0]]float32, [S[1:][0]]float32) {
	sum := int32(0)
	for _, ax := range sliceIndexAxes(S) {
		sum += int32(ax)
	}
	return sum, [S[0]]float32(x), [S[1:][0]]float32(y)
}

func test() (int32, [2]float32, [3]float32) {
	return f[[]int{2, 3, 4}]([2]float32{1, 2}, [3]float32{1, 2, 3})
}
`},
		testbuild.Decl{Src: `
//gx:unroll
func sliceStrideAxes(s []int) []int {
	strided := s[1:4:2]
	even := s[::2]
	omittedStride := s[1:3:]
	all := s[::]
	return []int{strided[0], strided[1], even[1], omittedStride[1], all[0]}
}

//gx:unroll
func unrollIndices() []int {
	return []int{0, 1}
}

func f[S []int](x [S[::2][0]]float32, y [S[1:3:][1]]float32, z [S[::][1]]float32) (int32, [S[::2][0]]float32, [S[1:3:][1]]float32, [S[::][1]]float32) {
	sum := int32(0)
	for _, ax := range sliceStrideAxes(S) {
		sum += int32(ax)
	}
	for _, idx := range unrollIndices() {
		for _, v := range S[idx:4:2] {
			sum += int32(v)
		}
	}
	return sum, [S[::2][0]]float32(x), [S[1:3:][1]]float32(y), [S[::][1]]float32(z)
}

func test() (int32, [2]float32, [4]float32, [3]float32) {
	return f[[]int{2, 3, 4, 5}]([2]float32{1, 2}, [4]float32{1, 2, 3, 4}, [3]float32{1, 2, 3})
}
`},
		testbuild.Decl{Src: `
func f[S []int](x [S[::2][0]]float32) [S[::3][0]]float32 {
	return [S[::3][0]]float32(x) // ERROR cannot convert [S[::2][0]]float32 to [S[::3][0]]float32
}
`},
		testbuild.Decl{Src: `
func f[K int, S []int](x [S[int(K)]]float32) [S[int(K)]]float32 {
	return [S[int(K)]]float32(x) // ERROR cannot convert [S[int(K)]]float32 to [S[int(K)]]float32
}
`},
		testbuild.Decl{Src: `
func f[K int, S []int](x [S[int(K):][0]]float32) [S[int(K):][0]]float32 {
	return [S[int(K):][0]]float32(x) // ERROR cannot convert [S[int(K):][0]]float32 to [S[int(K):][0]]float32
}
`},
		testbuild.Decl{Src: `
func f[S []int](x [S[1:][0]]float32) [S[2:][0]]float32 {
	return [S[2:][0]]float32(x) // ERROR cannot convert [S[1:][0]]float32 to [S[2:][0]]float32
}
`},
		testbuild.Decl{Src: `
func f[S []int](x [S[:2][0]]float32) [S[0:2][0]]float32 {
	return [S[0:2][0]]float32(x) // ERROR cannot convert [S[:2][0]]float32 to [S[0:2][0]]float32
}
`},
		testbuild.Decl{Src: `
func f[S []int](x [S[0]]float32) [S[1]]float32 {
	return [S[1]]float32(x) // ERROR cannot convert [S[0]]float32 to [S[1]]float32
}
`},
		testbuild.Decl{Src: `
func f[S1, S2 []int](x [S1[0]]float32) [S2[0]]float32 {
	return [S2[0]]float32(x) // ERROR cannot convert [S1[0]]float32 to [S2[0]]float32
}
`},
		testbuild.Decl{Src: `
func f[A, B int, S []int](x [S[A]]float32) [S[B]]float32 {
	return [S[B]]float32(x) // ERROR cannot convert [S[A]]float32 to [S[B]]float32
}
`},
		testbuild.Decl{Src: `
func f[S [][]int](x [S[0:2][1:3][0][0]]float32) [S[0:2][1:3][0][0]]float32 {
	return [S[0:2][1:3][0][0]]float32(x)
}
`},
		testbuild.Decl{Src: `
func f[S [][]int](x [S[0:2][1:3][0][0]]float32) [S[0:2][0:2][0][0]]float32 {
	return [S[0:2][0:2][0][0]]float32(x) // ERROR cannot convert [S[0:2][1:3][0][0]]float32 to [S[0:2][0:2][0][0]]float32
}
`},
		testbuild.Decl{Src: `
func f[S [][]int](x [S[0:2][1:3][0][0]]float32) [(S[0:2])[1:3][0][0]]float32 {
	return [(S[0:2])[1:3][0][0]]float32(x) // ERROR cannot convert [S[0:2][1:3][0][0]]float32 to [(S[0:2])[1:3][0][0]]float32
}
`},
	)
}

func TestSliceErrors(t *testing.T) {
	testbuild.Run(t,
		testbuild.Decl{
			Src: `
func f() int64 {
	return int64(2)[2:3] // ERROR cannot slice int64(2) (int64)
}
`},
		testbuild.Decl{
			Src: `
func f(s []int) int {
	_ = [2][]int(s) // ERROR array of slices is not supported
	return 0
}
`},
		testbuild.Decl{
			Src: `
func f(s [][]int) [][]int {
	return s[0:1][0:1][0:1] // ERROR cannot slice 3 axes on s ([][]int)
}
`},
	)
}
