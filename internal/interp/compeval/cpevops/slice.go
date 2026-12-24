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

package cpevops

import (
	"fmt"
	"strings"

	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

type sliceAxis struct {
	low, high, stride engine.Element
	slice3            bool
}

type arraySlice struct {
	core
	x    engine.Element
	axes []sliceAxis
	typ  ir.Type
}

func optionalElementSourceString(from *ir.File, el engine.Element) string {
	if el == nil {
		return ""
	}
	return el.SourceString(from)
}

func sliceAxisASTSrc(expr *ir.SliceExpr, axisIndex int) *ast.SliceExpr {
	if expr == nil {
		return nil
	}
	if axisIndex < len(expr.Axes) && expr.Axes[axisIndex].Src != nil {
		return expr.Axes[axisIndex].Src
	}
	// Fall back to expr.Src only on axis 0 so synthetic single-axis callers work
	// without propagating axis 0's Slice3 flag onto later axes.
	if axisIndex == 0 {
		return expr.Src
	}
	return nil
}

// NewSlice returns a slice operation.
func NewSlice(env *engine.Env, expr *ir.SliceExpr, x engine.Element, axes []engine.SliceAxis, typ ir.Type) (_ engine.Element, err error) {
	if len(axes) == 0 {
		return nil, fmterr.Internalf("slice expression has no axes")
	}
	sliceAxes := make([]sliceAxis, len(axes))
	for i, ax := range axes {
		lowEl, err := cast.ToIfNotNil[engine.Element](ax.Low)
		if err != nil {
			return nil, err
		}
		highEl, err := cast.ToIfNotNil[engine.Element](ax.High)
		if err != nil {
			return nil, err
		}
		strideEl, err := cast.ToIfNotNil[engine.Element](ax.Stride)
		if err != nil {
			return nil, err
		}
		axisSrc := sliceAxisASTSrc(expr, i)
		sliceAxes[i] = sliceAxis{
			low:    lowEl,
			high:   highEl,
			stride: strideEl,
			slice3: strideEl != nil || (axisSrc != nil && axisSrc.Slice3),
		}
	}
	el := &arraySlice{
		x:    x,
		axes: sliceAxes,
		typ:  typ,
	}
	el.core = core{el: el}
	return el, nil
}

// Type of the element.
func (a *arraySlice) Type() ir.Type {
	return a.typ
}

// Expr returns the IR expression represented by the variable.
func (a *arraySlice) Expr(ev ir.Evaluator, src ast.Expr) ([]ir.Expr, error) {
	x, err := ir.ToSingleExpr(ev, src, a.x)
	return []ir.Expr{&ir.CastExpr{
		Typ: a.typ,
		X:   x,
	}}, err
}

func (a *arraySlice) SourceString(from *ir.File) string {
	var b strings.Builder
	b.WriteString(a.x.SourceString(from))
	for _, ax := range a.axes {
		low := optionalElementSourceString(from, ax.low)
		high := optionalElementSourceString(from, ax.high)
		if ax.slice3 {
			fmt.Fprintf(&b, "[%s:%s:%s]", low, high, optionalElementSourceString(from, ax.stride))
			continue
		}
		fmt.Fprintf(&b, "[%s:%s]", low, high)
	}
	return b.String()
}
