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

package shape

import (
	"go/token"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/stdlib/builtin"
)

func checkConsistent(env *engine.Env, call *ir.FuncCallExpr, ref ir.Element, axisIdx int, refShape []engine.NumericalElement, argNum int, el ir.Element) (engine.NumericalElement, error) {
	argShapeSlice, err := coreiface.ConcreteSlice(env.ExprEval(), el)
	if err != nil {
		return nil, err
	}
	argShape, err := coreiface.MapSlice(coreiface.CastIfDef[engine.NumericalElement], argShapeSlice.Elements())
	if err != nil {
		return nil, err
	}
	if len(argShape) != len(refShape) {
		return nil, ir.CompileErrorF("argument %d has %d axe(s) but argument 1 has %d axe(s)", argNum, len(argShape), len(refShape))
	}
	var concatAxis engine.NumericalElement
	for i, axLen := range argShape {
		if i == axisIdx {
			concatAxis = axLen
			continue
		}
		eq, err := cmp.Equal(env.ExprEval(), refShape[i], axLen)
		if err != nil {
			return nil, err
		}
		if !eq {
			refShapeS := ir.ExprString(env.ExprEval(), call.Expr(), ref)
			iRefS := ir.ExprString(env.ExprEval(), call.Expr(), refShape[i])
			argShapeS := ir.ExprString(env.ExprEval(), call.Expr(), el)
			iArgS := ir.ExprString(env.ExprEval(), call.Expr(), axLen)
			return nil, ir.CompileErrorF("argument %d shape (%s) incompatible with argument 1 shape (%s): [%s] != [%s] for axis %d", argNum, argShapeS, refShapeS, iArgS, iRefS, axisIdx)
		}
	}
	return concatAxis, nil
}

func irAdd(env *engine.Env, src ast.Expr, x, y engine.NumericalElement) (engine.NumericalElement, error) {
	xExpr, err := ir.ToSingleExpr(env.ExprEval(), src, x)
	if err != nil {
		return nil, err
	}
	yExpr, err := ir.ToSingleExpr(env.ExprEval(), src, y)
	if err != nil {
		return nil, err
	}
	return x.BinaryOp(
		env,
		&ir.BinaryExpr{
			Src: &ast.BinaryExpr{
				Op: token.ADD,
				X:  xExpr.Expr(),
				Y:  yExpr.Expr(),
			},
			X:   xExpr,
			Y:   yExpr,
			Typ: ir.IntType(),
		},
		y,
		ir.IntType(),
	)
}

func concatAxis(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) (_ []ir.Element, err error) {
	idx, err := elements.IntFromElement(args[0])
	if err != nil {
		return nil, err
	}
	eval := env.ExprEval()
	varargsSlice, err := coreiface.ConcreteSlice(eval, args[1])
	if err != nil {
		return nil, err
	}
	varargsElts := varargsSlice.Elements()
	if len(varargsElts) == 0 {
		return nil, ir.CompileErrorF("not enough arguments for concat() (expected 1, found 0)")
	}
	firstShapeElts, err := coreiface.ConcreteSlice(eval, varargsElts[0])
	if err != nil {
		return nil, err
	}
	if idx < 0 || idx >= firstShapeElts.Len() {
		err := outOfBoundAxis(env, call, firstShapeElts, idx, "concat")
		return []ir.Element{args[0]}, err
	}
	firstShape, err := coreiface.MapSlice(coreiface.CastIfDef[engine.NumericalElement], firstShapeElts.Elements())
	if err != nil {
		return nil, err
	}
	concatAxis := firstShape[idx]
	for i, el := range varargsElts[1:] {
		toAdd, err := checkConsistent(env, call, firstShapeElts, idx, firstShape, i+2, el)
		if err != nil {
			return nil, err
		}
		concatAxis, err = irAdd(env, call.Expr(), concatAxis, toAdd)
		if err != nil {
			return nil, err
		}
	}
	// Final shape.
	final := append([]ir.Element{}, firstShapeElts.Elements()...)
	final[idx] = concatAxis
	finalShape, err := elements.NewSlice(ir.IntSliceType(), final)
	if err != nil {
		return nil, err
	}
	return []ir.Element{finalShape}, nil
}

func evalConcat(env *engine.Env, call *ir.FuncCallExpr, fType *ir.FuncType, recv ir.Element, genArgs, args []ir.Element) ([]ir.Element, error) {
	axis, err := elements.IntFromElement(genArgs[0])
	if err != nil {
		return nil, err
	}
	arrays, err := elements.SliceFromElement(args[0])
	if err != nil {
		return nil, err
	}
	mat := builtin.Materialiser(env)
	nodes, err := materialise.All(mat, arrays.Elements())
	if err != nil {
		return nil, err
	}
	gr := env.Engine().Graph()
	op, err := gr.Concatenate(axis, nodes...)
	if err != nil {
		return nil, err
	}
	return materialise.ElementFromNode(env.ExprEval(), mat, op, fType.Results.Type())
}
