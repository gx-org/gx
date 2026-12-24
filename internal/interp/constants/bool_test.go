package constants_test

import (
	"go/token"
	"testing"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/internal/interp/compeval"
	"github.com/gx-org/gx/internal/interp/constants"
	"github.com/gx-org/gx/internal/interp/csteager"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/src/gx/ast"
)

func newConstEl(t *testing.T, cst engine.Constant) engine.ConstantElement {
	t.Helper()
	el, err := compeval.Engine().ElementFromHostValue(nil, cst)
	if err != nil {
		t.Fatalf("ElementFromHostValue(%v) unexpected error: %v", cst, err)
	}
	return el
}

type fakeNonConstEl struct {
	engine.NumericalElement
}

func TestBoolEvalUnary(t *testing.T) {
	tests := []struct {
		name    string
		in      engine.Constant
		op      token.Token
		wantNil bool
		wantVal bool
	}{
		{name: "not_true", in: constants.True(), op: token.NOT, wantVal: false},
		{name: "not_false", in: constants.False(), op: token.NOT, wantVal: true},
		{name: "not_storage_true", in: constants.NewBoolFromStorage(ir.TrueStorage()), op: token.NOT, wantVal: false},
		{name: "unsupported_op_returns_nil", in: constants.True(), op: token.SUB, wantNil: true},
	}

	namedBool := &ir.NamedType{Src: &ast.TypeSpec{Name: &ast.Ident{Name: "customBool"}}, Underlying: ir.TypeExpr(nil, ir.BoolType())}
	targetTypes := []struct {
		name string
		typ  ir.Type
	}{
		{name: "bool", typ: ir.BoolType()},
		{name: "named", typ: namedBool},
	}
	for _, tc := range tests {
		for _, tt := range targetTypes {
			t.Run(tc.name+"/"+tt.name, func(t *testing.T) {
				expr := &ir.UnaryExpr{Src: &ast.UnaryExpr{Op: tc.op}}
				got, err := csteager.Unary(nil, expr, tt.typ, tc.in)
				if err != nil {
					t.Fatalf("csteager.Unary(%s) unexpected error: %v", tc.op, err)
				}
				if tc.wantNil {
					if got != nil {
						t.Fatalf("csteager.Unary(%s) = %v, want nil", tc.op, got)
					}
					return
				}
				if got.Type() != tt.typ {
					t.Errorf("csteager.Unary(%s) type = %v, want %v", tc.op, got.Type(), tt.typ)
				}
				gotBool, err := constants.CBool.ConvertT(got)
				if err != nil {
					t.Fatalf("CBool.ConvertT(%v) unexpected error: %v", got, err)
				}
				if gotBool != tc.wantVal {
					t.Errorf("csteager.Unary(%s) = %v, want %v", tc.op, gotBool, tc.wantVal)
				}
			})
		}
	}
}

func TestBoolEvalBinary(t *testing.T) {
	storageTrue := constants.NewBoolFromStorage(ir.TrueStorage())
	storageFalse := constants.NewBoolFromStorage(ir.FalseStorage())

	tests := []struct {
		name    string
		x       engine.Constant
		y       engine.Constant
		op      token.Token
		wantVal bool
	}{
		{name: "and_true_true", x: constants.True(), y: storageTrue, op: token.LAND, wantVal: true},
		{name: "and_true_false", x: storageTrue, y: constants.False(), op: token.LAND, wantVal: false},
		{name: "or_false_true", x: storageFalse, y: storageTrue, op: token.LOR, wantVal: true},
		{name: "or_false_false", x: constants.False(), y: storageFalse, op: token.LOR, wantVal: false},
		{name: "xor_true_false", x: storageTrue, y: storageFalse, op: token.XOR, wantVal: true},
		{name: "xor_true_true", x: storageTrue, y: constants.True(), op: token.XOR, wantVal: false},
		{name: "eql_false_false", x: storageFalse, y: constants.False(), op: token.EQL, wantVal: true},
		{name: "eql_true_false", x: storageTrue, y: constants.False(), op: token.EQL, wantVal: false},
		{name: "neq_true_false", x: storageTrue, y: storageFalse, op: token.NEQ, wantVal: true},
		{name: "neq_false_false", x: constants.False(), y: storageFalse, op: token.NEQ, wantVal: false},
	}

	namedBool := &ir.NamedType{Src: &ast.TypeSpec{Name: &ast.Ident{Name: "customBool"}}, Underlying: ir.TypeExpr(nil, ir.BoolType())}
	targetTypes := []struct {
		name string
		typ  ir.Type
	}{
		{name: "bool", typ: ir.BoolType()},
		{name: "named", typ: namedBool},
	}
	for _, tc := range tests {
		for _, tt := range targetTypes {
			t.Run(tc.name+"/"+tt.name, func(t *testing.T) {
				expr := &ir.BinaryExpr{Src: &ast.BinaryExpr{Op: tc.op}}
				got, err := csteager.Binary(nil, expr, tt.typ, tc.x, newConstEl(t, tc.y))
				if err != nil {
					t.Fatalf("csteager.Binary(%s) unexpected error: %v", tc.op, err)
				}
				if got.Type() != tt.typ {
					t.Errorf("csteager.Binary(%s) type = %v, want %v", tc.op, got.Type(), tt.typ)
				}
				gotVal, err := constants.CBool.ConvertT(got)
				if err != nil {
					t.Fatalf("CBool.ConvertT(%v) unexpected error: %v", got, err)
				}
				if gotVal != tc.wantVal {
					t.Errorf("csteager.Binary(%s) = %v, want %v", tc.op, gotVal, tc.wantVal)
				}
			})
		}
	}

	t.Run("linked_storage_true", func(t *testing.T) {
		linkedTrue, err := compeval.Engine().DefineGlobalConst(ir.TrueStorage(), newConstEl(t, storageTrue))
		if err != nil {
			t.Fatalf("DefineGlobalConst() unexpected error: %v", err)
		}
		expr := &ir.BinaryExpr{Src: &ast.BinaryExpr{Op: token.LAND}}
		got, err := csteager.Binary(nil, expr, ir.BoolType(), constants.True(), linkedTrue.(engine.NumericalElement))
		if err != nil {
			t.Fatalf("csteager.Binary(&&) unexpected error: %v", err)
		}
		gotVal, err := constants.CBool.ConvertT(got)
		if err != nil {
			t.Fatalf("CBool.ConvertT(%v) unexpected error: %v", got, err)
		}
		if !gotVal {
			t.Errorf("csteager.Binary(&&) = %v, want true", gotVal)
		}
	})
}

func TestBoolEvalBinaryFallback(t *testing.T) {
	intConst, err := numbers.NewConstant(ir.Int32Type(), 1)
	if err != nil {
		t.Fatalf("numbers.NewConstant() unexpected error: %v", err)
	}
	arrConst := constants.NewArray(
		nil,
		irhelper.ArrayType(ir.BoolType(), 2),
		[]engine.AtomConstant{constants.True(), constants.False()},
		nil,
	)

	tests := []struct {
		name string
		y    engine.NumericalElement
		op   token.Token
	}{
		{name: "non_bool_scalar_operand", y: newConstEl(t, intConst), op: token.LAND},
		{name: "array_operand", y: newConstEl(t, arrConst), op: token.XOR},
		{name: "non_constant_operand", y: &fakeNonConstEl{}, op: token.LAND},
		{name: "unsupported_op", y: newConstEl(t, constants.True()), op: token.ADD},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			expr := &ir.BinaryExpr{Src: &ast.BinaryExpr{Op: tc.op}}
			got, err := csteager.Binary(nil, expr, ir.BoolType(), constants.True(), tc.y)
			if err != nil {
				t.Fatalf("csteager.Binary() unexpected error: %v", err)
			}
			if got != nil {
				t.Errorf("csteager.Binary() = %v, want nil fallback", got)
			}
		})
	}
}
