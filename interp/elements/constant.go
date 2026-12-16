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

package elements

import (
	"github.com/gomlx/compute"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/concrete"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/constants"
	"github.com/gx-org/gx/internal/interp/csteager"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

// Node is a backend numerical element holding a value in a compute graph.
type Node interface {
	engine.NumericalElement
	engine.Slicer
	ArraySlicer
	Value() compute.Value
}

// ConstantNode pairs a host-side engine.Constant with its backend Node, folding
// constant expressions eagerly via csteager before falling back to the backend node.
//
// Evaluators embedding ConstantNode should implement engine.Copier on their outer
// wrapper type so Copy preserves evaluator-specific interfaces (such as
// flatten.Unflattener or togo.CompileValue).
type ConstantNode[N Node] struct {
	eng  engine.Engine
	node N
	cst  engine.Constant
	ctyp ir.Type
}

var (
	_ cmp.Canonical          = (*ConstantNode[Node])(nil)
	_ engine.ConstantElement = (*ConstantNode[Node])(nil)
	_ engine.Element         = (*ConstantNode[Node])(nil)
	_ ArraySlicer            = (*ConstantNode[Node])(nil)
	_ engine.Slicer          = (*ConstantNode[Node])(nil)
	_ engine.WithAxes        = (*ConstantNode[Node])(nil)
	_ engine.EvalShaper      = (*ConstantNode[Node])(nil)
	_ ir.WithLength          = (*ConstantNode[Node])(nil)
)

// NewConstantNode concretizes cst's type, builds its backend value on eng.Graph(),
// and wraps the node produced by toNode.
func NewConstantNode[N Node](ev ir.Evaluator, eng engine.Engine, cst engine.Constant, toNode func(compute.Value, ir.Type) (N, error)) (*ConstantNode[N], error) {
	ctyp, err := concrete.Concrete(ev, cst.Type())
	if err != nil {
		return nil, err
	}
	cArray := ir.ToArrayType(ctyp)
	if cArray == nil {
		return nil, fmterr.Internalf("cannot get array type from %s", ctyp.ReferString(ev.File()))
	}
	// The constant is built given the kind of its data type,
	// which is different from the kind of the type for arrays.
	val, err := cst.BuildNode(eng.Graph(), cArray.DataType().Kind())
	if err != nil {
		return nil, err
	}
	node, err := toNode(val, ctyp)
	if err != nil {
		return nil, err
	}
	return &ConstantNode[N]{
		eng:  eng,
		node: node,
		cst:  cst,
		ctyp: ctyp,
	}, nil
}

// Node returns the underlying backend node.
func (c *ConstantNode[N]) Node() N {
	return c.node
}

// Constant returns the underlying host-side constant.
func (c *ConstantNode[N]) Constant() engine.Constant {
	return c.cst
}

// Type returns the concrete IR type of the constant.
func (c *ConstantNode[N]) Type() ir.Type {
	return c.ctyp
}

// Axes returns the axis lengths of the constant as a slice of elements.
func (c *ConstantNode[N]) Axes(ev ir.Evaluator) (ir.FixedSlice, error) {
	axlens, err := c.cst.AxisLengths()
	if err != nil {
		return nil, err
	}
	return SliceFromShape(c.eng, ev, axlens)
}

// UnaryOp applies a unary operator, folding eagerly on the host when possible.
func (c *ConstantNode[N]) UnaryOp(env *engine.Env, expr *ir.UnaryExpr, typ ir.Type) (engine.NumericalElement, error) {
	res, err := csteager.Unary(env, expr, typ, c.cst)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return c.node.UnaryOp(env, expr, typ)
	}
	return c.eng.ElementFromHostValue(env.ExprEval(), res)
}

// BinaryOp applies a binary operator, folding eagerly on the host when possible.
func (c *ConstantNode[N]) BinaryOp(env *engine.Env, expr *ir.BinaryExpr, y engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	res, err := csteager.Binary(env, expr, typ, c.cst, y)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return BinaryOpWithDynamicFallback(env, expr, c.node, y, typ)
	}
	return c.eng.ElementFromHostValue(env.ExprEval(), res)
}

// Cast converts the constant to target, folding eagerly on the host when possible.
func (c *ConstantNode[N]) Cast(env *engine.Env, expr ir.Expr, target ir.Type) (engine.NumericalElement, error) {
	res, err := csteager.Cast(env, expr, target, c.cst)
	if err != nil {
		return nil, err
	}
	if res == nil {
		return c.node.Cast(env, expr, target)
	}
	return c.eng.ElementFromHostValue(env.ExprEval(), res)
}

func (c *ConstantNode[N]) isIdentityReshape(ev ir.Evaluator, axisLengths []engine.NumericalElement, typ ir.Type) bool {
	dims, err := c.cst.AxisLengths()
	if err != nil || len(axisLengths) != len(dims) {
		return false
	}
	for i, ax := range axisLengths {
		dim, err := IntFromElement(ax)
		if err != nil || dim != dims[i] {
			return false
		}
	}
	tpcmp, ok := ev.(ir.TypeEval)
	if !ok {
		return false
	}
	eq, err := ir.Equal(tpcmp, c.ctyp, typ)
	return err == nil && eq
}

// Reshape preserves constant identity when target shape and type are unchanged,
// otherwise delegating to the underlying backend node.
func (c *ConstantNode[N]) Reshape(env *engine.Env, expr ir.Expr, axisLengths []engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	ev := env.ExprEval()
	if c.isIdentityReshape(ev, axisLengths, typ) {
		return c.eng.ElementFromHostValue(ev, c.cst)
	}
	return c.node.Reshape(env, expr, axisLengths, typ)
}

func (c *ConstantNode[N]) sliceConstant(env *engine.Env, index engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	res, err := constants.SliceArray(c.cst, index, typ, numbers.NewZero)
	if err != nil || res == nil {
		return nil, err
	}
	return c.eng.ElementFromHostValue(env.ExprEval(), res)
}

// SliceAt returns the element on the first axis at index, folding constant
// lookups on the host when possible before delegating to the wrapped node.
func (c *ConstantNode[N]) SliceAt(env *engine.Env, expr *ir.IndexExpr, index engine.NumericalElement, typ ir.Type) (ir.Element, error) {
	el, err := c.sliceConstant(env, index, typ)
	if err != nil || el != nil {
		return el, err
	}
	return c.node.SliceAt(env, expr, index, typ)
}

// Slice returns a slice of the array.
func (c *ConstantNode[N]) Slice(env *engine.Env, expr *ir.SliceExpr, low, high engine.NumericalElement, typ ir.Type) (ir.Element, error) {
	return c.node.Slice(env, expr, low, high, typ)
}

// SliceArray returns the element on the first axis at index, folding constant
// lookups on the host when possible before delegating to the wrapped node.
func (c *ConstantNode[N]) SliceArray(env *engine.Env, expr ir.Expr, index engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	el, err := c.sliceConstant(env, index, typ)
	if err != nil || el != nil {
		return el, err
	}
	return c.node.SliceArray(env, expr, index, typ)
}

// EvalShape returns the evaluated shape of the constant.
func (c *ConstantNode[N]) EvalShape() (shapes.Shape, error) {
	dims, err := c.cst.AxisLengths()
	if err != nil {
		return shapes.Invalid(), err
	}
	cArray := ir.ToArrayType(c.ctyp)
	return shapes.Make(cArray.DataType().Kind().DType(), dims...), nil
}

// Length returns the value corresponding to calling the built-in len.
func (c *ConstantNode[N]) Length(ir.Evaluator) (int, error) {
	sh, err := c.EvalShape()
	if err != nil {
		return 0, err
	}
	if len(sh.Dimensions) == 0 {
		return 1, nil
	}
	return sh.Dimensions[0], nil
}

// Value returns the compute value held by the underlying backend node.
func (c *ConstantNode[N]) Value() compute.Value {
	return c.node.Value()
}

// AlgExpr returns an algebraic expression.
func (c *ConstantNode[N]) AlgExpr(eva ir.Evaluator) (cmp.Expr, error) {
	return cmp.ToAlgExpr(eva, c.cst)
}

// Expr returns the IR expressions representing the constant.
func (c *ConstantNode[N]) Expr(ev ir.Evaluator, src ast.Expr) ([]ir.Expr, error) {
	return c.cst.Expr(ev, src)
}

// SourceString returns the GX source representation of the constant.
func (c *ConstantNode[N]) SourceString(from *ir.File) string {
	return c.cst.SourceString(from)
}

func (c *ConstantNode[N]) String() string {
	return c.cst.SourceString(nil)
}
