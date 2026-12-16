package elements_test

import (
	"testing"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/src/gx/ast"
)

func TestGenericTypeSourceStringAndExpr(t *testing.T) {
	pkgFile := &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("pkg")}}
	otherFile := &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("other")}}
	named := &ir.NamedType{
		Src:        &ast.TypeSpec{Name: irhelper.IdentAST("MyType")},
		FFile:      pkgFile,
		Underlying: ir.TypeExpr(nil, ir.Float32Type()),
	}

	tests := []struct {
		name    string
		gt      *elements.GenericType
		from    *ir.File
		wantVal ir.Type
		wantSrc string
	}{
		{name: "builtin", gt: elements.NewGenType(ir.Float32Type()), wantVal: ir.Float32Type(), wantSrc: "float32"},
		{name: "named_nil_file", gt: elements.NewGenType(named), wantVal: named, wantSrc: "pkg.MyType"},
		{name: "named_same_file", gt: elements.NewGenType(named), from: pkgFile, wantVal: named, wantSrc: "MyType"},
		{name: "named_other_file", gt: elements.NewGenType(named), from: otherFile, wantVal: named, wantSrc: "pkg.MyType"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.gt.Value(); got != tc.wantVal {
				t.Errorf("Value() = %v, want %v", got, tc.wantVal)
			}
			if got := tc.gt.Type(); got != ir.MetaType() {
				t.Errorf("Type() = %v, want %v", got, ir.MetaType())
			}
			if got := tc.gt.SourceString(tc.from); got != tc.wantSrc {
				t.Errorf("SourceString() = %q, want %q", got, tc.wantSrc)
			}
			expr, err := ir.ToSingleExpr(nil, nil, tc.gt)
			if err != nil {
				t.Fatalf("ir.ToSingleExpr() failed: %v", err)
			}
			tv, ok := expr.(*ir.TypeValExpr)
			if !ok || tv.Val() != tc.wantVal {
				t.Errorf("ir.ToSingleExpr() = %#v, want *ir.TypeValExpr(%v)", expr, tc.wantVal)
			}
		})
	}
}
