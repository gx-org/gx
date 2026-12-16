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

package ir

import (
	"go/token"
	"math/big"
	"strings"

	"github.com/pkg/errors"
	"github.com/gx-org/gx/internal/undef"
	"github.com/gx-org/gx/src/gx/ast"
)

type (
	// ArrayRank of an array.
	ArrayRank interface {
		Expr
		nodeRank()

		// IsAtomic returns true if the rank has no axes.
		IsAtomic() bool

		// Axes returns all axis in the rank.
		Axes() []AxisLengths

		// Equal returns true if two ranks are equal.
		Equal(TypeEval, ArrayRank) (bool, error)

		// AssignableTo returns true if this rank can be assigned to the destination rank.
		AssignableTo(TypeEval, ArrayRank) (bool, error)

		// ConvertibleTo returns true if this rank can be converted to the destination rank.
		ConvertibleTo(TypeEval, ArrayRank) (bool, error)

		// Specialise a type to a given target.
		Specialise(Specialiser) (ArrayRank, bool)

		// UnifyWith unifies the rank with a given target.
		UnifyWith(Unifier, ArrayRank) bool

		// Instantiate the rank into another rank.
		Instantiate(Fetcher, Specialiser) (ArrayRank, bool)

		// IndexForVarArgs returns a rank specific to a given index in varargs.
		IndexForVarArgs(errsrc ErrSource, i int) (ArrayRank, bool)

		// SubRank returns the rank with the top-axis removed.
		SubRank() (ArrayRank, bool)
	}

	// Rank with a known number of axes.
	// The length of some axes may still be unknown.
	Rank struct {
		Src *ast.ArrayType
		Ax  []AxisLengths
	}
)

var _ ArrayRank = (*Rank)(nil)

func (*Rank) node()     {}
func (*Rank) nodeRank() {}

// NewRank returns a new rank from a slice of axis lengths.
func NewRank(axlens []int) *Rank {
	axes := make([]AxisLengths, len(axlens))
	for i, al := range axlens {
		axes[i] = &AxisExpr{
			X: &NumberCastExpr{
				X:   &NumberInt{Val: big.NewInt(int64(al))},
				Typ: IntType(),
			},
		}
	}
	return &Rank{Ax: axes}
}

// Type returns the rank type.
func (r *Rank) Type() Type { return RankType() }

// Node returns the source node defining the rank.
func (r *Rank) Node() ast.Node { return r.Src }

// Expr returns the AST expression.
func (r *Rank) Expr() ast.Expr { return r.Src.Len }

// Refer returns an AST expression referencing the rank from file.
func (r *Rank) Refer(file *File) ast.Expr {
	var top ast.Expr
	for i := len(r.Ax) - 1; i >= 0; i-- {
		top = &ast.ArrayType{
			Len: r.Ax[i].Refer(file),
			Elt: top,
		}
	}
	return top
}

// UnrollRank unrolls the expressions in the rank.
func (r *Rank) UnrollRank(ev Fetcher, urlr Unroller) (*ast.ArrayType, bool) {
	if len(r.Ax) == 0 {
		return nil, true
	}
	ok := true
	first := &ast.ArrayType{}
	last := first
	for _, ax := range r.Ax {
		var axOk bool
		last.Len, axOk = ax.AsExpr().Unroll(ev, urlr)
		ok = ok && axOk
		last = &ast.ArrayType{}
	}
	return first, ok
}

// Unroll the expression.
func (r *Rank) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	return r.UnrollRank(ev, urlr)
}

// Axes returns all axis in the rank.
func (r *Rank) Axes() []AxisLengths { return r.Ax }

// Equal returns true if other has the same number of axes and each axis has the same length.
func (r *Rank) Equal(tpcmp TypeEval, other ArrayRank) (bool, error) {
	switch otherT := other.(type) {
	case *RankInfer:
		return r.Equal(tpcmp, otherT.rnk)
	case *Rank:
		return r.equalRank(tpcmp, otherT)
	default:
		return false, errors.Errorf("rank type %T not supported", otherT)
	}
}

func evalAxes(tpcmp TypeEval, r ArrayRank) ([]Element, error) {
	var els []Element
	for _, ax := range r.Axes() {
		el, err := tpcmp.EvalExpr(ax.AsExpr())
		if err != nil {
			return nil, err
		}
		axElts := []Element{el}
		if tuple, isTuple := el.(TupleElement); isTuple {
			axElts = tuple.Elements()
		}
		els = append(els, axElts...)
	}
	return els, nil
}

func isUndef(err error) (bool, error) {
	if undef.Is(err) {
		return true, nil
	}
	return false, err
}

func (r *Rank) equalRank(tpcmp TypeEval, other ArrayRank) (bool, error) {
	rAxes, err := evalAxes(tpcmp, r)
	if err != nil {
		return isUndef(err)
	}
	otherAxes, err := evalAxes(tpcmp, other)
	if err != nil {
		return isUndef(err)
	}
	if len(rAxes) != len(otherAxes) {
		return false, err
	}
	for i, ri := range rAxes {
		eq, err := tpcmp.Compare(ri, otherAxes[i])
		if !eq || err != nil {
			return false, err
		}
	}
	return true, nil
}

func (r *Rank) assignableTo(tpcmp TypeEval, dst ArrayRank) (bool, error) {
	return r.equalRank(tpcmp, dst)
}

// AssignableTo returns true if this rank can be assigned to the destination rank.
func (r *Rank) AssignableTo(tpcmp TypeEval, dst ArrayRank) (bool, error) {
	switch dstT := dst.(type) {
	case *RankInfer:
		return r.AssignableTo(tpcmp, dstT.rnk)
	case *Rank:
		return r.assignableTo(tpcmp, dstT)
	default:
		return false, errors.Errorf("rank type %T not supported", dstT)
	}
}

// ConvertibleTo returns true if this rank can be converted to the destination rank.
func (r *Rank) ConvertibleTo(tpcmp TypeEval, dst ArrayRank) (bool, error) {
	thisSize, err := rankSize(tpcmp, r)
	if err != nil {
		return isUndef(err)
	}
	otherSize, err := rankSize(tpcmp, dst)
	if err != nil {
		return isUndef(err)
	}
	return areEqual(tpcmp, thisSize, otherSize)
}

// Specialise a type to a given target.
func (r *Rank) Specialise(spec Specialiser) (ArrayRank, bool) {
	var axes []AxisLengths
	ok := true
	for _, ax := range r.Ax {
		subs, axOk := ax.Specialise(spec)
		axes = append(axes, subs...)
		ok = ok && axOk
	}
	return &Rank{Src: r.Src, Ax: axes}, ok
}

func isUnpackAxis(ax AxisLengths) bool {
	_, ok := ax.AsExpr().(*UnpackExpr)
	return ok
}

func exprHasUnifiableParam(uni Unifier, x Expr) bool {
	switch xT := x.(type) {
	case *Ident:
		genParam, ok := xT.Stor.(*GenericNonTypeParam)
		return ok && uni.HasParam(genParam)
	case *UnpackExpr:
		return exprHasUnifiableParam(uni, xT.X)
	case *VarArgsIndex:
		return exprHasUnifiableParam(uni, xT.X)
	default:
		return false
	}
}

func rankHasUnifiableParam(uni Unifier, axes []AxisLengths) bool {
	for _, ax := range axes {
		if exprHasUnifiableParam(uni, ax.AsExpr()) {
			return true
		}
	}
	return false
}

func (r *Rank) findUnpackAxis() (int, int) {
	unpackIdx := -1
	unpackCount := 0
	for i, ax := range r.Ax {
		if !isUnpackAxis(ax) {
			continue
		}
		if unpackIdx < 0 {
			unpackIdx = i
		}
		unpackCount++
	}
	return unpackIdx, unpackCount
}

func unifySingleAxes(uni Unifier, axes, targets []AxisLengths) bool {
	for _, ax := range axes {
		if len(targets) > 0 && isUnpackAxis(targets[0]) {
			return uni.Err().Appendf(uni.Source(), "cannot infer single axis %s from slice unpack %s", ax.SourceString(nil), targets[0].SourceString(nil))
		}
		var ok bool
		targets, ok = ax.UnifyWith(uni, targets)
		if !ok {
			return false
		}
	}
	return true
}

// UnifyWith unifies the rank with a given target.
func (r *Rank) UnifyWith(uni Unifier, arg ArrayRank) bool {
	targets := arg.Axes()
	unpackIdx, unpackCount := r.findUnpackAxis()
	if unpackCount == 0 {
		return unifySingleAxes(uni, r.Ax, targets)
	}
	if !rankHasUnifiableParam(uni, r.Ax) {
		return true
	}
	if unpackCount > 1 {
		return uni.Err().Appendf(uni.Source(), "cannot unify rank %s: multiple slice unpack axes are not supported", r.SourceString(nil))
	}
	minAxes := len(r.Ax) - 1
	if len(targets) < minAxes {
		return uni.Err().Appendf(uni.Source(), "cannot unify rank %s: got %d axis(es), want at least %d", r.SourceString(nil), len(targets), minAxes)
	}
	trailing := len(r.Ax) - unpackIdx - 1
	split := len(targets) - trailing
	if !unifySingleAxes(uni, r.Ax[:unpackIdx], targets[:unpackIdx]) {
		return false
	}
	if !unifySingleAxes(uni, r.Ax[unpackIdx+1:], targets[split:]) {
		return false
	}
	_, ok := r.Ax[unpackIdx].UnifyWith(uni, targets[unpackIdx:split])
	return ok
}

// Instantiate the rank into another rank.
func (r *Rank) Instantiate(ev Fetcher, spec Specialiser) (ArrayRank, bool) {
	var axes []AxisLengths
	ok := true
	for _, ax := range r.Ax {
		subs, axOk := ax.Instantiate(ev, spec)
		axes = append(axes, subs...)
		ok = ok && axOk
	}
	return &Rank{Src: r.Src, Ax: axes}, ok
}

// IndexForVarArgs returns a rank specific to a given index in varargs.
func (r *Rank) IndexForVarArgs(errsrc ErrSource, vri int) (ArrayRank, bool) {
	var axes []AxisLengths
	ok := true
	for _, ax := range r.Ax {
		axesI, rankOk := ax.IndexForVarArgs(errsrc, vri)
		axes = append(axes, axesI...)
		ok = ok && rankOk
	}
	return &Rank{Src: r.Src, Ax: axes}, ok
}

var oneSize = &NumberCastExpr{
	X: &NumberInt{
		Src: &ast.BasicLit{
			Kind:  token.INT,
			Value: "1",
		},
		Val: big.NewInt(1),
	},
	Typ: IntType(),
}

// rankSize is the total number of elements across all axes.
func rankSize(tpcmp TypeEval, r ArrayRank) (Expr, error) {
	axes, err := evalAxes(tpcmp, r)
	if err != nil {
		return nil, err
	}
	var expr Expr = oneSize
	for _, el := range axes {
		axExpr, err := ToSingleExpr(tpcmp, nil, el)
		if err != nil {
			return nil, err
		}
		expr = &BinaryExpr{
			Src: &ast.BinaryExpr{
				Op: token.MUL,
				X:  expr.Expr(),
				Y:  axExpr.Expr(),
			},
			X:   expr,
			Y:   axExpr,
			Typ: IntType(),
		}
	}
	return expr, nil
}

// IsAtomic returns true if the rank is equals to zero
// (that is it has no axes).
func (r *Rank) IsAtomic() bool {
	return len(r.Ax) == 0
}

// AxisLengths of the rank.
func (r *Rank) AxisLengths() []AxisLengths {
	return r.Ax
}

// SubRank returns the rank with the top-axis removed
// or nil if the rank is already 0.
func (r *Rank) SubRank() (ArrayRank, bool) {
	if len(r.Ax) == 0 {
		return nil, false
	}
	return &Rank{Ax: append([]AxisLengths{}, r.Ax[1:]...)}, true
}

// SourceString returns the GX source code of the rank.
func (r *Rank) SourceString(from *File) string {
	if r == nil {
		return ""
	}
	bld := strings.Builder{}
	for _, dim := range r.Ax {
		bld.WriteString(dim.SourceString(from))
	}
	return bld.String()
}

// Visit traverses the array rank and its axis length expressions.
func (r *Rank) Visit(f Finder) {
	eltAST := arrayElementAST(r.Src)
	if !f.Consider(r, r.Src.Pos(), eltAST.Pos()) {
		return
	}
	for _, ax := range r.Ax {
		ax.Visit(f)
	}
}

// RankInfer is a rank determined at compile time
// (specified using ...).
type RankInfer struct {
	rnk ArrayRank
	Src *ast.ArrayType
}

var _ ArrayRank = (*RankInfer)(nil)

// NewRankInfer returns a rank specified using ... in the source code
// and inferred as rnk (nil if the rank has not been inferred yet).
func NewRankInfer(src *ast.ArrayType, rnk ArrayRank) *RankInfer {
	return &RankInfer{Src: src, rnk: rnk}
}

func (*RankInfer) node()     {}
func (*RankInfer) nodeRank() {}

// Rank returns the inferred rank or nil if the rank has not been inferred yet.
func (r *RankInfer) Rank() ArrayRank { return r.rnk }

// SetRank sets the inferred rank.
func (r *RankInfer) SetRank(rnk ArrayRank) { r.rnk = rnk }

// Node returns the node defining the rank.
func (r *RankInfer) Node() ast.Node { return r.Expr() }

// Expr returns the AST expression.
func (r *RankInfer) Expr() ast.Expr { return r.Src.Len }

// Refer returns an AST expression referencing the inferred rank from file.
func (r *RankInfer) Refer(file *File) ast.Expr {
	if r.rnk != nil {
		return r.rnk.Refer(file)
	}
	return r.Src.Len
}

// Type returns the rank type.
func (r *RankInfer) Type() Type { return RankType() }

// Unroll the inferred rank.
func (r *RankInfer) Unroll(ev Fetcher, urlr Unroller) (ast.Expr, bool) {
	if r.rnk == nil {
		return nil, ev.Err().AppendInternalf(r.Src, "cannot unroll rank %s: rank has not been inferred", r.SourceString(ev.File()))
	}
	return r.rnk.Unroll(ev, urlr)
}

// IsAtomic returns true if the rank has no axes.
func (r *RankInfer) IsAtomic() bool {
	return false
}

// Axes returns all axis in the inferred rank
// or nil if the rank has not been inferred yet.
func (r *RankInfer) Axes() []AxisLengths {
	if r.rnk == nil {
		return nil
	}
	return r.rnk.Axes()
}

// Equal returns true if the inferred rank is equal to other.
// Returns false if the rank has not been inferred yet.
func (r *RankInfer) Equal(tpcmp TypeEval, other ArrayRank) (bool, error) {
	if r.rnk == nil {
		return false, nil
	}
	return r.rnk.Equal(tpcmp, other)
}

// AssignableTo returns true if the inferred rank can be assigned to the destination rank.
// Returns false if the rank has not been inferred yet.
func (r *RankInfer) AssignableTo(tpcmp TypeEval, dst ArrayRank) (bool, error) {
	if r.rnk == nil {
		return false, nil
	}
	return r.rnk.AssignableTo(tpcmp, dst)
}

// ConvertibleTo returns true if the inferred rank can be converted to the destination rank.
// Returns false if the rank has not been inferred yet.
func (r *RankInfer) ConvertibleTo(tpcmp TypeEval, dst ArrayRank) (bool, error) {
	if r.rnk == nil {
		return false, nil
	}
	return r.rnk.ConvertibleTo(tpcmp, dst)
}

// Specialise a type to a given target.
func (r *RankInfer) Specialise(spec Specialiser) (ArrayRank, bool) {
	if r.rnk != nil {
		rnk, ok := r.rnk.Specialise(spec)
		return &RankInfer{
			Src: r.Src,
			rnk: rnk,
		}, ok
	}
	axisExpr := spec.AxisExprFromFieldPath()
	if axisExpr == nil {
		return r, true
	}
	return &RankInfer{
		Src: r.Src,
		rnk: &Rank{
			Src: r.Src,
			Ax:  []AxisLengths{axisExpr},
		},
	}, true
}

// UnifyWith unifies the inferred rank with a given target.
// There is nothing to unify if the rank has not been inferred yet.
func (r *RankInfer) UnifyWith(uni Unifier, arg ArrayRank) bool {
	if r.rnk == nil {
		return true
	}
	return r.rnk.UnifyWith(uni, arg)
}

// Instantiate the inferred rank into another rank.
// Returns the receiver if the rank has not been inferred yet.
func (r *RankInfer) Instantiate(ev Fetcher, spec Specialiser) (ArrayRank, bool) {
	if r.rnk == nil {
		return r, true
	}
	return r.rnk.Instantiate(ev, spec)
}

// IndexForVarArgs returns a rank specific to a given index in varargs.
// Returns the receiver if the rank has not been inferred yet.
func (r *RankInfer) IndexForVarArgs(errsrc ErrSource, i int) (ArrayRank, bool) {
	if r.rnk == nil {
		return r, true
	}
	return r.rnk.IndexForVarArgs(errsrc, i)
}

// SubRank returns the rank with the top-axis removed.
func (r *RankInfer) SubRank() (ArrayRank, bool) {
	if r.rnk == nil {
		return &RankInfer{}, true
	}
	return r.rnk.SubRank()
}

// SourceString returns the GX source code of the rank.
func (r *RankInfer) SourceString(from *File) string {
	if r.rnk == nil {
		return "[...]"
	}
	return r.rnk.SourceString(from)
}

// Visit considers the inferred array rank span.
func (r *RankInfer) Visit(f Finder) {
	eltAST := arrayElementAST(r.Src)
	f.Consider(r, r.Src.Pos(), eltAST.Pos())
}
