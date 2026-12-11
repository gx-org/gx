// Package gxtest provides shared helpers for GX unit tests.
package gxtest

import (
	"testing"

	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/golang/backend"
)

// BuildPackage builds src into a new incremental package named "testpkg".
func BuildPackage(t testing.TB, bld *builder.Builder, src string) *builder.IncrementalPackage {
	t.Helper()
	if bld == nil {
		t.Fatal("gxtest.BuildPackage: builder must not be nil")
	}
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(src); err != nil {
		t.Fatalf("pkg.Build() failed: %v", err)
	}
	return pkg
}

// BuildFunc builds src and returns the function declaration called name.
func BuildFunc(t testing.TB, bld *builder.Builder, src, name string) *ir.FuncDecl {
	t.Helper()
	pkg := BuildPackage(t, bld, src)
	pkgFn := pkg.IR().FindFunc(name)
	fn, ok := pkgFn.(*ir.FuncDecl)
	if !ok {
		t.Fatalf("FindFunc(%q) returned %T, want *ir.FuncDecl", name, pkgFn)
	}
	return fn
}

// NewDevice returns device 0 of a new Go backend runtime for bld.
// The backend is finalized when the test ends.
func NewDevice(t testing.TB, bld *builder.Builder) *api.Device {
	t.Helper()
	rtm, err := backend.New(bld)
	if err != nil {
		t.Fatalf("backend.New() unexpected error: %v", err)
	}
	t.Cleanup(rtm.Backend().Finalize)
	dev, err := rtm.Device(0)
	if err != nil {
		t.Fatalf("rtm.Device(0) unexpected error: %v", err)
	}
	return dev
}
