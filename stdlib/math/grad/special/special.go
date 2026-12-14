// Copyright 2025 Google LLC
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

// Package special represents values in a gradient expression that can be simplified.
package special

import (
	"go/token"
	"math/big"
	"strconv"
	"strings"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/src/gx/format"
)

// Value being represented.
type Value int

const (
	// anyV is a value that can be anything.
	anyV = iota
	// zeroV is a value equals to 0.
	zeroV
	// oneV is a value equals to 1.
	oneV
)

// Expr is an expression with the type of value it represents.
type Expr struct {
	value Value
	expr  ast.Expr

	// file, structType, and terms represent a symbolic sum of struct-typed
	// expressions accumulated field-by-field instead of with the '+' binary
	// operator.
	file       *ir.File
	structType ir.Type
	terms      []*Expr
}

// New returns a new expression from its AST.
func New(expr ast.Expr) *Expr {
	return &Expr{expr: expr}
}

var (
	bigZeroInt   = big.NewInt(0)
	bigOneInt    = big.NewInt(1)
	bigZeroFloat = big.NewFloat(0)
	bigOneFloat  = big.NewFloat(1)
)

// NewFromIR returns an expression for any value given an IR source node.
func NewFromIR(irexpr ir.Expr) *Expr {
	switch irexprT := irexpr.(type) {
	case *ir.NumberInt:
		if irexprT.Val.Cmp(bigZeroInt) == 0 {
			return zero
		}
		if irexprT.Val.Cmp(bigOneInt) == 0 {
			return one
		}
	case *ir.NumberFloat:
		if irexprT.Val.Cmp(bigZeroFloat) == 0 {
			return zero
		}
		if irexprT.Val.Cmp(bigOneFloat) == 0 {
			return one
		}
	}
	return New(irexpr.Expr())
}

// AST of the expression.
func (r *Expr) AST() ast.Expr {
	if r.structType != nil {
		return r.structCompositeLit()
	}
	return r.expr
}

func (r *Expr) structCompositeLit() *ast.CompositeLit {
	structTyp := ir.Underlying(r.structType).(*ir.StructType)
	fields := structTyp.Fields.Fields()
	elts := make([]ast.Expr, len(fields))
	for i, field := range fields {
		elts[i] = &ast.KeyValueExpr{
			Key:   field.Storage().NameDef(),
			Value: r.Select(field.Name).AST(),
		}
	}
	return &ast.CompositeLit{
		Type: r.structType.Refer(r.file),
		Elts: elts,
	}
}

// Index returns an index expression given a index number.
func (r *Expr) Index(i int) *Expr {
	return New(&ast.IndexExpr{
		X: r.AST(),
		Index: &ast.BasicLit{
			Kind:  token.INT,
			Value: strconv.Itoa(i),
		},
	})
}

// IsAny returns true if the value can be anything.
func (r *Expr) IsAny() bool {
	return r.value == anyV
}

// IsZero returns true if the value is zero.
func (r *Expr) IsZero() bool {
	return r.value == zeroV
}

// Cast builds a cast expression.
func Cast(expr ast.Expr, typ ir.Type) ast.Expr {
	return &ast.CallExpr{
		Fun:  ir.TypeExpr(nil, typ).Expr(),
		Args: []ast.Expr{expr},
	}
}

// Cast returns a new expression with a cast to a target type.
func (r *Expr) Cast(typ ir.Type) *Expr {
	if r.IsZero() {
		return r
	}
	return &Expr{
		value: r.value,
		expr:  Cast(r.expr, typ),
	}
}

// CastIfRequired casts an expression if required.
func CastIfRequired(expr ast.Expr, typ ir.Type) ast.Expr {
	basic, isBasic := expr.(*ast.BasicLit)
	if !isBasic {
		return expr
	}
	if basic.Kind != token.INT && basic.Kind != token.FLOAT {
		return expr
	}
	return Cast(expr, typ)
}

// CastIfRequired returns a new expression with a cast when the expression is a basic literal.
func (r *Expr) CastIfRequired(typ ir.Type) *Expr {
	return &Expr{
		value: r.value,
		expr:  CastIfRequired(r.expr, typ),
	}
}

// RemoveParen removes the top parenthesis if required.
func (r *Expr) RemoveParen() *Expr {
	parent, ok := r.expr.(*ast.ParenExpr)
	if !ok {
		return r
	}
	return (&Expr{expr: parent.X}).RemoveParen()
}

// Select builds a selector expression.
func (r *Expr) Select(sel *ast.Ident) *Expr {
	if r.IsZero() {
		return ZeroExpr()
	}
	if r.structType != nil {
		return r.selectStructField(sel)
	}
	return &Expr{
		expr: &ast.SelectorExpr{
			X:   r.AST(),
			Sel: sel,
		},
	}
}

func (r *Expr) selectStructField(sel *ast.Ident) *Expr {
	structTyp := ir.Underlying(r.structType).(*ir.StructType)
	field := structTyp.Fields.FindField(sel.Name)
	selected := make([]*Expr, len(r.terms))
	for i, term := range r.terms {
		selected[i] = term.Select(sel)
	}
	return AddForType(r.file, field.Type(), selected...)
}

// String returns the expression as a string
func (r *Expr) String() string {
	var s strings.Builder
	if err := format.Node(&s, token.NewFileSet(), r.AST()); err != nil {
		s.WriteString(err.Error())
	}
	return s.String()
}

// AddForType builds an add expression for values of typ in file, simplifying if possible.
// For struct types, terms are combined symbolically so fields can be selected
// and accumulated without emitting the '+' binary operator on struct values.
func AddForType(file *ir.File, typ ir.Type, xs ...*Expr) *Expr {
	if _, isStruct := ir.Underlying(typ).(*ir.StructType); isStruct {
		return addStruct(file, typ, xs...)
	}
	if IsBoolType(typ) {
		return &Expr{
			value: zeroV,
			expr:  typ.(ir.Zeroer).Zero().Refer(file),
		}
	}
	return Add(xs...)
}

func addStruct(file *ir.File, typ ir.Type, xs ...*Expr) *Expr {
	var terms []*Expr
	for _, x := range xs {
		if x.IsZero() {
			continue
		}
		if len(x.terms) > 0 {
			terms = append(terms, x.terms...)
		} else {
			terms = append(terms, x)
		}
	}
	switch len(terms) {
	case 0:
		return ZeroExpr()
	case 1:
		return terms[0]
	default:
		return &Expr{
			file:       file,
			structType: typ,
			terms:      terms,
		}
	}
}

// Add builds an add expression, simplifying if possible.
func Add(xs ...*Expr) *Expr {
	if len(xs) == 1 {
		return xs[0]
	}
	left := xs[0]
	right := Add(xs[1:]...)
	if left.value == zeroV {
		return right
	}
	if right.value == zeroV {
		return left
	}
	return &Expr{
		expr: &ast.BinaryExpr{
			Op: token.ADD,
			X:  left.expr,
			Y:  right.expr,
		},
	}
}

// Mul builds a multiplication expression, simplifying if possible.
func Mul(x, y *Expr) *Expr {
	// Multiplication by 0.
	if x.value == zeroV {
		return x
	}
	if y.value == zeroV {
		return y
	}
	// Multiplication by 1.
	if x.value == oneV {
		return y
	}
	if y.value == oneV {
		return x
	}
	// All other cases.
	return &Expr{
		expr: &ast.BinaryExpr{
			Op: token.MUL,
			X:  x.expr,
			Y:  y.expr,
		},
	}
}

// UnarySub builds an unary subtraction expression, simplifying if possible.
func UnarySub(x *Expr) *Expr {
	if x.value == zeroV {
		return x
	}
	return &Expr{
		expr: &ast.UnaryExpr{
			Op: token.SUB,
			X:  x.expr,
		},
	}
}

// Sub builds a subtraction expression, simplifying if possible.
func Sub(x, y *Expr) *Expr {
	// Subtraction by 0.
	if y.value == zeroV {
		return x
	}
	// Subtraction from 0.
	if x.value == zeroV {
		return &Expr{
			expr: &ast.UnaryExpr{
				Op: token.SUB,
				X:  y.expr,
			},
		}
	}
	return &Expr{
		expr: &ast.BinaryExpr{
			Op: token.SUB,
			X:  x.expr,
			Y:  y.expr,
		},
	}
}

// Quo builds a quotient expression, simplifying if possible.
func Quo(x, y *Expr) *Expr {
	if y.value == oneV {
		return x
	}
	return &Expr{
		expr: &ast.BinaryExpr{
			Op: token.QUO,
			X:  x.expr,
			Y:  y.expr,
		},
	}
}

var zero = &Expr{
	value: zeroV,
	expr:  &ast.BasicLit{Value: "0", Kind: token.INT},
}

// ZeroExpr returns an expression representing zero.
func ZeroExpr() *Expr {
	return zero
}

// IsBoolType reports whether typ is a bool scalar, bool array, or named bool type.
func IsBoolType(typ ir.Type) bool {
	arr := ir.ToArrayType(typ)
	return arr != nil && arr.DataType().Kind() == irkind.Bool
}

var one = &Expr{
	value: oneV,
	expr:  &ast.BasicLit{Value: "1", Kind: token.INT},
}

// OneExpr returns an expression representing one.
func OneExpr() *Expr {
	return one
}

// Paren returns an expression inside parenthesis if necessary.
func Paren(x *Expr) *Expr {
	if x.value != anyV || x.structType != nil {
		return x
	}
	switch x.expr.(type) {
	case *ast.Ident:
		return x
	case *ast.ParenExpr:
		return x
	}
	return &Expr{
		expr: &ast.ParenExpr{X: x.expr},
	}
}
