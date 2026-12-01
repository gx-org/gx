package elements_test

import (
	"testing"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/src/gx/ast"
)

func TestNilConcreteType(t *testing.T) {
	nilIdent := &ir.Ident{Src: &ast.Ident{Name: "nil"}, Stor: elements.NilStorage()}
	origType := &ir.SliceType{DType: ir.TypeExpr(nil, ir.UnknownType()), Rank: 1}
	wantType := &ir.SliceType{DType: ir.TypeExpr(nil, ir.Float32Type()), Rank: 1}
	orig := &ir.NilCastExpr{X: nilIdent, Typ: origType}

	el := elements.NewNil(orig, wantType)
	if el.Type() != wantType {
		t.Errorf("el.Type() = %v, want %v", el.Type(), wantType)
	}
	if orig.Type() != origType {
		t.Errorf("orig.Type() was mutated to %v, want %v", orig.Type(), origType)
	}

	expr, err := ir.ToSingleExpr(nil, nil, el)
	if err != nil {
		t.Fatalf("ir.ToSingleExpr() failed: %v", err)
	}
	if got, ok := expr.(*ir.NilCastExpr); !ok || got.X != nilIdent || got.Type() != wantType {
		t.Errorf("ir.ToSingleExpr() = %#v, want *ir.NilCastExpr with X=%v Typ=%v", expr, nilIdent, wantType)
	}

	algX, err := cmp.ToAlgExpr(nil, el)
	if err != nil {
		t.Fatalf("cmp.ToAlgExpr() failed: %v", err)
	}
	simplified, err := algX.Simplify(nil)
	if err != nil {
		t.Fatalf("algX.Simplify() failed: %v", err)
	}
	built := simplified.BuildIR()
	if got, ok := built.(*ir.NilCastExpr); !ok || got.X != nilIdent || got.Type() != wantType {
		t.Errorf("BuildIR() = %#v, want *ir.NilCastExpr with X=%v Typ=%v", built, nilIdent, wantType)
	}
	if orig.Type() != origType {
		t.Errorf("orig.Type() was mutated to %v, want %v", orig.Type(), origType)
	}
}
