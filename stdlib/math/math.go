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

// Package math provides math functions in GX.
// Math functions do not interact with shapes,
package math

import (
	"fmt"
	"go/token"
	"math"
	"math/big"

	"github.com/gomlx/compute"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/stdlib/builtin"
)

// Package description of the GX num package.
var Package = builtin.PackageBuilder{
	FullPath: "math",
	Builders: []builtin.Builder{
		// Insert numeric constants that cannot be expressed as literals:
		buildConstScalar("InfFloat32", float32(math.Inf(1))),
		buildConstScalar("NegInfFloat32", float32(math.Inf(-1))),
		buildConstScalar("InfFloat64", math.Inf(1)),
		buildConstScalar("NegInfFloat64", math.Inf(-1)),
		builtin.ParseSource(),
		buildUnary("Abs", func(g compute.Function) unaryFunc { return g.Abs }),
		buildUnary("BitCount", func(g compute.Function) unaryFunc { return g.BitCount }),
		buildUnary("Ceil", func(g compute.Function) unaryFunc { return g.Ceil }),
		builtin.ImplementBuiltin("Clamp", evalClamp),
		buildUnary("Clz", func(g compute.Function) unaryFunc { return g.Clz }),
		buildUnary("Cos", func(g compute.Function) unaryFunc { return g.Cos }),
		buildUnary("Erf", func(g compute.Function) unaryFunc { return g.Erf }),
		buildUnary("Expm1", func(g compute.Function) unaryFunc { return g.Expm1 }),
		buildUnary("Exp", func(g compute.Function) unaryFunc { return g.Exp }),
		buildUnary("Floor", func(g compute.Function) unaryFunc { return g.Floor }),
		buildUnary("IsFinite", func(g compute.Function) unaryFunc { return g.IsFinite }),
		buildUnary("IsNaN", func(g compute.Function) unaryFunc { return g.IsNaN }),
		buildUnary("Log1p", func(g compute.Function) unaryFunc { return g.Log1p }),
		buildUnary("Logistic", func(g compute.Function) unaryFunc { return g.Logistic }),
		buildUnary("Log", func(g compute.Function) unaryFunc { return g.Log }),
		buildBinary("Min", func(g compute.Function) binaryFunc { return g.Min }),
		buildBinary("Max", func(g compute.Function) binaryFunc { return g.Max }),
		buildBinary("Pow", func(g compute.Function) binaryFunc { return g.Pow }),
		buildBinary("Rem", func(g compute.Function) binaryFunc { return g.Rem }),
		buildUnary("Round", func(g compute.Function) unaryFunc { return g.Round }),
		buildUnary("Rsqrt", func(g compute.Function) unaryFunc { return g.Rsqrt }),
		buildUnary("Sign", func(g compute.Function) unaryFunc { return g.Sign }),
		buildUnary("Sin", func(g compute.Function) unaryFunc { return g.Sin }),
		buildUnary("Sqrt", func(g compute.Function) unaryFunc { return g.Sqrt }),
		buildUnary("Tanh", func(g compute.Function) unaryFunc { return g.Tanh }),
		builtin.ImplementBuiltin("checkSameOrScalar", checkSameOrScalar),
	},
}

func resolveSliceShape(eval ir.Evaluator, arg ir.Element) (elements.ISlice, int, error) {
	axes, err := coreiface.CastIfDef[elements.ISlice](arg)
	if err != nil {
		if undef.Is(err) {
			return nil, -1, nil
		}
		return nil, 0, err
	}
	length, err := axes.Length(eval)
	if err != nil {
		if undef.Is(err) {
			// Preserve the unwrapped slice even when its rank is undef so cmp.Equal
			// can still match identical symbolic shapes such as []int{S...} vs []int{S...}.
			return axes, -1, nil
		}
		return nil, 0, err
	}
	return axes, length, nil
}

func shapeString(eval ir.Evaluator, src ast.Expr, ax elements.ISlice, length int) string {
	if coreiface.HasUnknown(ax) {
		return fmt.Sprintf("rank %d", length)
	}
	return ir.ExprString(eval, src, ax)
}

func preferredShape(ax1, ax2 elements.ISlice, len1, len2 int) elements.ISlice {
	u1, u2 := coreiface.HasUnknown(ax1), coreiface.HasUnknown(ax2)
	if u1 && !u2 {
		return ax2
	}
	if !u1 && u2 {
		return ax1
	}
	if len1 < 0 && len2 >= 0 {
		return ax2
	}
	return ax1
}

func shapeMismatchError(eval ir.Evaluator, call *ir.FuncCallExpr, ax1, ax2 elements.ISlice, len1, len2 int) error {
	ax1S := shapeString(eval, call.Expr(), ax1, len1)
	ax2S := shapeString(eval, call.Expr(), ax2, len2)
	return ir.CompileErrorF("cannot use array of shape %s as scalar or array of shape %s (expect same shape)", ax1S, ax2S)
}

func resolvedOperand(ax elements.ISlice, arg ir.Element) ir.Element {
	if ax != nil {
		return ax
	}
	return arg
}

func checkSameOrScalar(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	eval := env.ExprEval()
	ax1, len1, err := resolveSliceShape(eval, args[0])
	if err != nil {
		return nil, err
	}
	ax2, len2, err := resolveSliceShape(eval, args[1])
	if err != nil {
		return nil, err
	}
	if len1 == 0 && len2 == 0 {
		return []ir.Element{preferredShape(ax1, ax2, len1, len2)}, nil
	}
	if len1 == 0 {
		return []ir.Element{resolvedOperand(ax2, args[1])}, nil
	}
	if len2 == 0 {
		return []ir.Element{resolvedOperand(ax1, args[0])}, nil
	}
	if ax1 == nil || ax2 == nil {
		return nil, undef.Err()
	}
	if len1 >= 0 && len2 >= 0 && len1 != len2 {
		return []ir.Element{args[0]}, shapeMismatchError(eval, call, ax1, ax2, len1, len2)
	}
	same, err := cmp.Equal(eval, ax1, ax2)
	if err != nil {
		return nil, err
	}
	if !same {
		if len1 < 0 || len2 < 0 {
			return nil, undef.Err()
		}
		return []ir.Element{args[0]}, shapeMismatchError(eval, call, ax1, ax2, len1, len2)
	}
	return []ir.Element{preferredShape(ax1, ax2, len1, len2)}, nil
}

type goFloats interface {
	float32 | float64
}

func buildConstScalar[T goFloats](name string, value T) builtin.Builder {
	kind := irkind.KindGeneric[T]()
	expr := &ir.NumberCastExpr{
		X: &ir.NumberFloat{
			Src: &ast.BasicLit{
				Kind:  token.FLOAT,
				Value: fmt.Sprint(value),
			},
			Val: big.NewFloat(float64(value)),
		},
		Typ: ir.TypeFromKind(kind),
	}
	return builtin.BuildConst(func(*ir.Package) (string, ir.Expr, ir.Type, error) {
		return name, expr, expr.Type(), nil
	})
}

type unaryFunc = func(compute.Value) (compute.Value, error)

func buildUnary(name string, f func(graph compute.Function) unaryFunc) builtin.Builder {
	return builtin.ImplementBuiltin(name, func(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
		mat := builtin.Materialiser(env)
		x, err := materialise.Element(mat, args[0])
		if err != nil {
			return nil, err
		}
		unaryF := f(env.Engine().Graph())
		node, err := unaryF(x)
		if err != nil {
			return nil, err
		}
		return materialise.ElementFromNode(env.ExprEval(), mat, node, fType.Results.Type())
	})
}

type binaryFunc = func(x, y compute.Value) (compute.Value, error)

func buildBinary(name string, f func(graph compute.Function) binaryFunc) builtin.Builder {
	return builtin.ImplementBuiltin(name, func(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
		mat := builtin.Materialiser(env)
		x, err := materialise.Element(mat, args[0])
		if err != nil {
			return nil, err
		}
		y, err := materialise.Element(mat, args[1])
		if err != nil {
			return nil, err
		}
		binaryF := f(env.Engine().Graph())
		node, err := binaryF(x, y)
		if err != nil {
			return nil, err
		}
		return materialise.ElementFromNode(env.ExprEval(), mat, node, fType.Results.Type())
	})
}
