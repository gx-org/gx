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

package constants

import (
	"github.com/pkg/errors"
	"github.com/gomlx/compute"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

type array struct {
	lit       *ir.ArrayLitExpr
	typ       ir.Type
	vals      []engine.AtomConstant
	axLengths []engine.NumericalElement
}

// NewArray returns a new constant array.
func NewArray(lit *ir.ArrayLitExpr, typ ir.Type, vals []engine.AtomConstant, axLengths []engine.NumericalElement) engine.Constant {
	return &array{
		lit:       lit,
		typ:       typ,
		vals:      vals,
		axLengths: axLengths,
	}
}

func (n *array) Src() ast.Expr {
	return n.lit.Expr()
}

func (n *array) BuildNode(g compute.Function, kind irkind.Kind) (compute.Value, error) {
	axes, err := n.AxisLengths()
	if err != nil {
		return nil, err
	}
	total := 1
	for _, ax := range axes {
		total *= ax
	}
	cvr, err := ConverterFromKind(toBackendKind(kind))
	if err != nil {
		return nil, err
	}
	vals, err := cvr.convertSlice(total, n.vals)
	if err != nil {
		return nil, err
	}
	return g.Constant(vals, axes...)
}

func (n *array) Type() ir.Type {
	return n.typ
}

func (n *array) Number() engine.ScalarNumber {
	return nil
}

func (n *array) Expr(ev ir.Evaluator, src ast.Expr) ([]ir.Expr, error) {
	return []ir.Expr{n.lit}, nil
}

// Shape of the array.
func (n *array) AxisLengths() ([]int, error) {
	return coreiface.MapSlice(func(el ir.Element) (int, error) {
		return Convert[int](CInt, el)
	}, n.axLengths)
}

func (n *array) SourceString(from *ir.File) string {
	return n.lit.SourceString(from)
}

// ArrayElements returns the elements of a constant array.
func ArrayElements(el engine.Constant) ([]engine.AtomConstant, bool) {
	cst, isCst := el.(*array)
	if !isCst {
		return nil, false
	}
	return cst.vals, true
}

func sliceScalar(arr *array, idx int, typ ir.Type, zeroScalar func(ir.Type) Scalar) (engine.Constant, error) {
	if len(arr.vals) > 0 {
		if idx >= len(arr.vals) {
			return nil, errors.Errorf("constant array has %d element(s) for index %d", len(arr.vals), idx)
		}
		return arr.vals[idx], nil
	}
	if typ.Kind() == irkind.Bool {
		return NewBool(false), nil
	}
	return zeroScalar(typ), nil
}

// SliceArray returns the scalar element of a 1D constant array at index,
// returning a nil constant (and no error) when cst or index cannot be folded
// on the host.
func SliceArray(cst engine.Constant, index engine.NumericalElement, typ ir.Type, zeroScalar func(ir.Type) Scalar) (engine.Constant, error) {
	arr, isArray := cst.(*array)
	if !isArray {
		return nil, nil
	}
	cstIdx, isConst, err := coreiface.CastOk[engine.ConstantElement](index)
	if err != nil || !isConst {
		return nil, err
	}
	idx, err := CInt.ConvertT(cstIdx.Constant())
	if err != nil {
		return nil, err
	}
	axes, err := arr.AxisLengths()
	if err != nil {
		return nil, err
	}
	if len(axes) == 0 {
		return nil, errors.Errorf("cannot index scalar element")
	}
	if len(axes) != 1 {
		return nil, nil
	}
	if idx < 0 || idx >= axes[0] {
		return nil, errors.Errorf("index %d out of range [0:%d]", idx, axes[0])
	}
	return sliceScalar(arr, idx, typ, zeroScalar)
}
