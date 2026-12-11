package context_test

import (
	"testing"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/compeval"
	"github.com/gx-org/gx/interp/context"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/src/gx/ast"
)

func TestFuncLitFrame(t *testing.T) {
	itp, err := interp.New(compeval.NewRegistry(nil, interp.Runners()), nil)
	if err != nil {
		t.Fatalf("interp.New() unexpected error: %v", err)
	}
	file := &ir.File{
		Src: &ast.File{Name: &ast.Ident{Name: "test.gx"}},
		Package: &ir.Package{
			Name:  &ast.Ident{Name: "testpkg"},
			Decls: &ir.Declarations{},
		},
	}
	core := context.New(itp, nil)
	ctx, err := core.NewFileContext(file)
	if err != nil {
		t.Fatalf("NewFileContext() unexpected error: %v", err)
	}

	xIdent := &ast.Ident{Name: "x"}
	ctx.CurrentFrame().Define(xIdent, ir.Int32Type())

	lit := &ir.FuncLit{FFile: file}
	litCtx := ctx.FuncLitFrame(lit)

	if litCtx.CurrentFunc() != lit {
		t.Errorf("litCtx.CurrentFunc() = %v, want %v", litCtx.CurrentFunc(), lit)
	}
	if litCtx.File() != file {
		t.Errorf("litCtx.File() = %v, want %v", litCtx.File(), file)
	}
	got, err := litCtx.CurrentFrame().Find(xIdent)
	if err != nil || got != ir.Int32Type() {
		t.Fatalf("litCtx.CurrentFrame().Find(%q) = (%v, %v), want (%v, nil)", xIdent.Name, got, err, ir.Int32Type())
	}

	if err := ctx.CurrentFrame().Assign(xIdent.Name, ir.Float32Type()); err != nil {
		t.Fatalf("ctx.CurrentFrame().Assign() unexpected error: %v", err)
	}
	gotAfter, err := litCtx.CurrentFrame().Find(xIdent)
	if err != nil || gotAfter != ir.Int32Type() {
		t.Errorf("litCtx.CurrentFrame().Find(%q) after outer assign = (%v, %v), want (%v, nil)", xIdent.Name, gotAfter, err, ir.Int32Type())
	}
}
