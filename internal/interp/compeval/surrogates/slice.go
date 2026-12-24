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

package surrogates

import (
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/algexpr"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates/storepath"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

type slice struct {
	core
	typ *ir.SliceType
}

var _ elements.ISlice = (*slice)(nil)

func newSliceType(path storepath.Path, typ *ir.SliceType) *slice {
	return &slice{
		core: core{path: path},
		typ:  typ,
	}
}

func (f *slice) Type() ir.Type {
	return f.typ
}

func (f *slice) Unpack(ev ir.Evaluator) (ir.Element, error) {
	return newTuple(f)
}

type comparableKey struct {
	val cmp.Comparable
}

func (k comparableKey) Same(other storepath.Key) bool {
	otherK, ok := other.(comparableKey)
	return ok && k.val.Equal(otherK.val)
}

func toComparableKey(eva ir.Evaluator, el engine.NumericalElement) (storepath.Key, error) {
	if el == nil || coreiface.HasUnknown(el) {
		return nil, nil
	}
	elCan, ok := ir.BareValue(el).(cmp.Canonical)
	if !ok {
		return nil, nil
	}
	alg, err := elCan.AlgExpr(eva)
	if err != nil {
		return nil, err
	}
	sim, err := alg.Simplify(eva)
	if err != nil {
		return nil, err
	}
	return comparableKey{val: sim}, nil
}

type evaluatedBound struct {
	expr ir.Expr
	key  storepath.Key
	ok   bool
}

func evalBound(eva ir.Evaluator, src ir.Expr, el engine.NumericalElement) (evaluatedBound, error) {
	key, err := toComparableKey(eva, el)
	if err != nil || key == nil {
		return evaluatedBound{}, err
	}
	var astSrc ast.Expr
	if src != nil {
		astSrc = src.Expr()
	}
	boundExpr, err := ir.ToSingleExpr(eva, astSrc, el)
	if err != nil {
		return evaluatedBound{}, err
	}
	return evaluatedBound{expr: boundExpr, key: key, ok: true}, nil
}

func evalOptionalBound(eva ir.Evaluator, src ir.Expr, el engine.NumericalElement) (evaluatedBound, error) {
	if el == nil {
		return evaluatedBound{ok: true}, nil
	}
	return evalBound(eva, src, el)
}

func (f *slice) SliceAt(env *engine.Env, expr *ir.IndexExpr, index engine.NumericalElement, typ ir.Type) (ir.Element, error) {
	bound, err := evalBound(env.ExprEval(), expr.Index, index)
	if err != nil {
		return nil, err
	}
	if !bound.ok {
		exprCopy := *expr
		exprCopy.Typ = typ
		return New(storepath.NewUniqueIR(&exprCopy), typ)
	}
	return New(storepath.NewSliceIndex(f.path, expr.Src, bound.expr, bound.key, typ), typ)
}

func (f *slice) Slice(env *engine.Env, expr *ir.SliceExpr, axes []engine.SliceAxis, typ ir.Type) (ir.Element, error) {
	if len(axes) == 0 {
		return nil, fmterr.Internalf("slice expression has no axes")
	}
	eva := env.ExprEval()
	pathAxes := make([]storepath.SliceAxis, len(axes))
	allCanonical := true
	for i, ax := range axes {
		irAxis := expr.Axes[i]
		axSrc := irAxis.Src
		if axSrc == nil && len(axes) == 1 {
			axSrc = expr.Src
		}
		low, err := evalOptionalBound(eva, irAxis.Low, ax.Low)
		if err != nil {
			return nil, err
		}
		high, err := evalOptionalBound(eva, irAxis.High, ax.High)
		if err != nil {
			return nil, err
		}
		stride, err := evalOptionalBound(eva, irAxis.Stride, ax.Stride)
		if err != nil {
			return nil, err
		}
		if !low.ok || !high.ok || !stride.ok {
			allCanonical = false
		}
		pathAxes[i] = storepath.SliceAxis{
			Src:        axSrc,
			LowExpr:    low.expr,
			HighExpr:   high.expr,
			StrideExpr: stride.expr,
			Low:        low.key,
			High:       high.key,
			Stride:     stride.key,
		}
	}
	if !allCanonical {
		exprCopy := *expr
		exprCopy.Typ = typ
		return New(storepath.NewUniqueIR(&exprCopy), typ)
	}
	return New(storepath.NewSliceRange(f.path, pathAxes, typ), typ)
}

func (f *slice) Length(ev ir.Evaluator) (int, error) {
	return -1, undef.Err()
}

func (f *slice) Append(call *ir.FuncCallExpr, el []ir.Element) engine.Slice {
	return newSliceType(storepath.NewUniqueIR(call), f.typ)
}

func (f *slice) SourceString(from *ir.File) string {
	return f.path.SourceString(from)
}

// AlgExpr returns an algebraic expression.
func (f *slice) AlgExpr(eva ir.Evaluator) (cmp.Expr, error) {
	tp, err := f.Unpack(eva)
	if err != nil {
		return nil, err
	}
	tpExpr, err := cmp.ToAlgExpr(eva, tp)
	if err != nil {
		return nil, err
	}
	return algexpr.NewSlice(f.typ, []cmp.Expr{tpExpr}), nil
}
