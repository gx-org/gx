package context_test

import (
	"go/token"
	"testing"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/compeval"
	"github.com/gx-org/gx/interp/context"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/src/gx/ast"
)

func newTestFileContext(t *testing.T) (*context.Context, *ir.File) {
	t.Helper()
	itp, err := interp.New(compeval.NewRegistry(nil, interp.Runners()), nil)
	if err != nil {
		t.Fatalf("interp.New() unexpected error: %v", err)
	}
	file := &ir.File{
		Src: &ast.File{Name: &ast.Ident{Name: "test.gx"}},
		Package: &ir.Package{
			FSet:  token.NewFileSet(),
			Name:  &ast.Ident{Name: "testpkg"},
			Decls: &ir.Declarations{},
		},
	}
	core := context.New(itp, nil)
	ctx, err := core.NewFileContext(file)
	if err != nil {
		t.Fatalf("NewFileContext() unexpected error: %v", err)
	}
	return ctx, file
}

func TestFuncLitFrame(t *testing.T) {
	ctx, file := newTestFileContext(t)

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

func TestContextClone(t *testing.T) {
	ctx, file := newTestFileContext(t)

	xIdent := &ast.Ident{Name: "x"}
	yIdent := &ast.Ident{Name: "y"}
	zIdent := &ast.Ident{Name: "z"}
	ctx.CurrentFrame().Define(xIdent, ir.Int32Type())

	lit := &ir.FuncLit{FFile: file}
	litCtx := ctx.FuncLitFrame(lit)
	clone := litCtx.Clone()

	if clone.CurrentFunc() != lit {
		t.Errorf("clone.CurrentFunc() = %v, want %v", clone.CurrentFunc(), lit)
	}
	if clone.File() != file {
		t.Errorf("clone.File() = %v, want %v", clone.File(), file)
	}
	if clone.Core() != litCtx.Core() {
		t.Errorf("clone.Core() = %p, want %p", clone.Core(), litCtx.Core())
	}
	got, err := clone.CurrentFrame().Find(xIdent)
	if err != nil || got != ir.Int32Type() {
		t.Fatalf("clone.CurrentFrame().Find(%q) = (%v, %v), want (%v, nil)", xIdent.Name, got, err, ir.Int32Type())
	}

	// Assign before Define shadowing to exercise the collected parent scope.
	if err := clone.CurrentFrame().Assign(xIdent.Name, ir.Float32Type()); err != nil {
		t.Fatalf("clone.CurrentFrame().Assign(%q) unexpected error: %v", xIdent.Name, err)
	}
	gotClone, err := clone.CurrentFrame().Find(xIdent)
	if err != nil || gotClone != ir.Float32Type() {
		t.Errorf("clone.CurrentFrame().Find(%q) after clone assign = (%v, %v), want (%v, nil)", xIdent.Name, gotClone, err, ir.Float32Type())
	}
	gotOrig, err := litCtx.CurrentFrame().Find(xIdent)
	if err != nil || gotOrig != ir.Int32Type() {
		t.Errorf("litCtx.CurrentFrame().Find(%q) after clone assign = (%v, %v), want (%v, nil)", xIdent.Name, gotOrig, err, ir.Int32Type())
	}

	if err := litCtx.CurrentFrame().Assign(xIdent.Name, ir.Float64Type()); err != nil {
		t.Fatalf("litCtx.CurrentFrame().Assign(%q) unexpected error: %v", xIdent.Name, err)
	}
	gotOrig, err = litCtx.CurrentFrame().Find(xIdent)
	if err != nil || gotOrig != ir.Float64Type() {
		t.Errorf("litCtx.CurrentFrame().Find(%q) after litCtx assign = (%v, %v), want (%v, nil)", xIdent.Name, gotOrig, err, ir.Float64Type())
	}
	gotClone, err = clone.CurrentFrame().Find(xIdent)
	if err != nil || gotClone != ir.Float32Type() {
		t.Errorf("clone.CurrentFrame().Find(%q) after litCtx assign = (%v, %v), want (%v, nil)", xIdent.Name, gotClone, err, ir.Float32Type())
	}

	clone.CurrentFrame().Define(xIdent, ir.BoolType())
	clone.CurrentFrame().Define(yIdent, ir.Int64Type())
	gotClone, err = clone.CurrentFrame().Find(xIdent)
	if err != nil || gotClone != ir.BoolType() {
		t.Errorf("clone.CurrentFrame().Find(%q) after clone define = (%v, %v), want (%v, nil)", xIdent.Name, gotClone, err, ir.BoolType())
	}
	gotOrig, err = litCtx.CurrentFrame().Find(xIdent)
	if err != nil || gotOrig != ir.Float64Type() {
		t.Errorf("litCtx.CurrentFrame().Find(%q) after clone define = (%v, %v), want (%v, nil)", xIdent.Name, gotOrig, err, ir.Float64Type())
	}
	gotY, err := clone.CurrentFrame().Find(yIdent)
	if err != nil || gotY != ir.Int64Type() {
		t.Errorf("clone.CurrentFrame().Find(%q) = (%v, %v), want (%v, nil)", yIdent.Name, gotY, err, ir.Int64Type())
	}
	if gotOrigY, err := litCtx.CurrentFrame().Find(yIdent); err == nil {
		t.Errorf("litCtx.CurrentFrame().Find(%q) = (%v, nil), want undefined error", yIdent.Name, gotOrigY)
	}

	litCtx.CurrentFrame().Define(zIdent, ir.Uint32Type())
	gotZ, err := litCtx.CurrentFrame().Find(zIdent)
	if err != nil || gotZ != ir.Uint32Type() {
		t.Errorf("litCtx.CurrentFrame().Find(%q) = (%v, %v), want (%v, nil)", zIdent.Name, gotZ, err, ir.Uint32Type())
	}
	if gotCloneZ, err := clone.CurrentFrame().Find(zIdent); err == nil {
		t.Errorf("clone.CurrentFrame().Find(%q) = (%v, nil), want undefined error", zIdent.Name, gotCloneZ)
	}
}
