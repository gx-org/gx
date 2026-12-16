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

// Package cpevops provides core operators for numerical elements.
package cpevops

import (
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
)

// AxesFromType returns a slice element of axis lengths from an array type.
func AxesFromType(ev ir.Evaluator, typ ir.Type) (*elements.Slice, error) {
	aTyp, ok := typ.(ir.ArrayType)
	if !ok {
		return nil, nil
	}
	rank := aTyp.Rank()
	axes := rank.Axes()
	elts := make([]ir.Element, len(axes))
	for i, ax := range axes {
		var err error
		elts[i], err = ev.EvalExpr(ax.AsExpr())
		if err != nil {
			return nil, err
		}
	}
	return elements.NewSlice(ir.IntSliceType(), elts)
}

// EvalShape returns the shape of an array type.
// Returns an invalid shape if the shape is generic,
// that is if the length of one of its axes is not an integer literal.
func EvalShape(typ ir.Type) (shapes.Shape, error) {
	atyp, err := cast.To[ir.ArrayType](typ)
	if err != nil {
		return shapes.Invalid(), err
	}
	sh := shapes.Shape{DType: atyp.DataType().Kind().DType()}
	rank := atyp.Rank()
	if rank.IsAtomic() {
		return sh, nil
	}
	axes := rank.Axes()
	if len(axes) == 0 {
		// The rank has not been inferred yet.
		return shapes.Invalid(), nil
	}
	sh.Dimensions = make([]int, len(axes))
	for i, axis := range axes {
		var ok bool
		if sh.Dimensions[i], ok = ir.IntLiteral(axis.AsExpr()); !ok {
			return shapes.Invalid(), nil
		}
	}
	return sh, nil
}

type core struct {
	el engine.Element
}

func (c *core) UnaryOp(env *engine.Env, expr *ir.UnaryExpr, typ ir.Type) (engine.NumericalElement, error) {
	return NewUnary(env, expr, c.el, typ)
}

func (c *core) BinaryOp(env *engine.Env, expr *ir.BinaryExpr, y engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	return NewBinaryFrom(env, expr, c.el, y, typ)
}

func (c *core) Cast(env *engine.Env, expr ir.Expr, target ir.Type) (engine.NumericalElement, error) {
	return NewCast(env, expr, c.el, target), nil
}

func (c *core) Reshape(env *engine.Env, expr ir.Expr, axisLengths []engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	return NewReshape(env, expr, c.el, axisLengths, typ)
}

func (c *core) Axes(ev ir.Evaluator) (ir.FixedSlice, error) {
	return AxesFromType(ev, c.el.Type())
}

func (c *core) EvalShape() (shapes.Shape, error) {
	return EvalShape(c.el.Type())
}

func (c *core) SliceAt(env *engine.Env, expr *ir.IndexExpr, index engine.NumericalElement, typ ir.Type) (ir.Element, error) {
	return NewIndex(env, expr, c.el, index, typ)
}

func (c *core) Slice(env *engine.Env, expr *ir.SliceExpr, low, high engine.NumericalElement, typ ir.Type) (ir.Element, error) {
	return NewSlice(env, expr, c.el, low, high, typ)
}
