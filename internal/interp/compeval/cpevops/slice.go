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

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/cast"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

type arraySlice struct {
	core
	x         engine.Element
	low, high engine.Element
	typ       ir.Type
}

// NewSlice returns a slice operation.
func NewSlice(env *engine.Env, expr *ir.SliceExpr, x engine.Element, low, high engine.NumericalElement, typ ir.Type) (_ engine.Element, err error) {
	lowEl, err := cast.To[engine.Element](low)
	if err != nil {
		return nil, err
	}
	highEl, err := cast.To[engine.Element](high)
	if err != nil {
		return nil, err
	}
	el := &arraySlice{
		x:    x,
		low:  lowEl,
		high: highEl,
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
	return fmt.Sprintf("%s[%s:%s]", a.x.SourceString(from), a.low.SourceString(from), a.high.SourceString(from))
}
