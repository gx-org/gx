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
	"fmt"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/coreiface"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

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

type operand struct {
	arg     ir.Element
	axes    elements.ISlice // nil if arg is undef.
	rank    int             // -1 if unknown.
	quality int
}

func newOperand(eval ir.Evaluator, arg ir.Element) (*operand, error) {
	axes, rank, err := resolveSliceShape(eval, arg)
	if err != nil {
		return nil, err
	}
	op := &operand{arg: arg, axes: axes, rank: rank}
	// Prefer non-unknown slices over unknown ones, then known rank over unknown,
	// so concrete GX axes take precedence over "rank N".
	if axes != nil {
		if !coreiface.HasUnknown(axes) {
			op.quality += 2
		}
		if rank >= 0 {
			op.quality++
		}
	}
	return op, nil
}

func (o *operand) elem() ir.Element {
	if o.axes != nil {
		return o.axes
	}
	return o.arg
}

func better(cur, op *operand) *operand {
	if cur == nil || op.quality > cur.quality {
		return op
	}
	return cur
}

// compare reports whether a and b have the same shape, and whether that answer is final
// (as opposed to undecidable until generic or unknown shapes are resolved).
func compare(eval ir.Evaluator, a, b *operand) (same, final bool, err error) {
	if a.axes == nil || b.axes == nil {
		return false, false, nil
	}
	ranksKnown := a.rank >= 0 && b.rank >= 0
	if ranksKnown && a.rank != b.rank {
		return false, true, nil
	}
	if same, err = cmp.Equal(eval, a.axes, b.axes); err != nil {
		return false, false, err
	}
	return same, same || ranksKnown, nil
}

func shapeMismatchError(eval ir.Evaluator, call *ir.FuncCallExpr, a, b *operand) error {
	return ir.CompileErrorF("cannot use array of shape %s as scalar or array of shape %s (expect same shape)",
		shapeString(eval, call.Expr(), a.axes, a.rank),
		shapeString(eval, call.Expr(), b.axes, b.rank))
}

func sameOrScalar(env *engine.Env, call *ir.FuncCallExpr, _ *ir.FuncType, _ ir.Element, _, args []ir.Element) ([]ir.Element, error) {
	coreArg, err := coreiface.ToCore(args[0])
	if err != nil {
		return nil, err
	}
	shapesArg, ok := coreArg.(coreiface.WithElements)
	if !ok {
		return nil, undef.Err()
	}
	shapeArgs := shapesArg.Elements()
	if len(shapeArgs) == 0 {
		return nil, ir.CompileErrorF("not enough arguments for shape.SameOrScalar (expected at least 1, found 0)")
	}
	eval := env.ExprEval()
	var scalar, ref *operand
	unresolved := false
	for _, arg := range shapeArgs {
		op, err := newOperand(eval, arg)
		if err != nil {
			return nil, err
		}
		if op.rank == 0 {
			scalar = better(scalar, op)
			continue
		}
		if ref != nil {
			same, final, err := compare(eval, ref, op)
			if err != nil {
				return nil, err
			}
			if final && !same {
				// Also return the first shape so callers can keep going after the error.
				return []ir.Element{ref.elem()}, shapeMismatchError(eval, call, ref, op)
			}
			unresolved = unresolved || !final
		}
		ref = better(ref, op)
	}
	if unresolved {
		return nil, undef.Err()
	}
	if ref == nil {
		ref = scalar
	}
	return []ir.Element{ref.elem()}, nil
}
