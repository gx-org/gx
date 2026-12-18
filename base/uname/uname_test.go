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

package uname_test

import (
	"testing"

	"github.com/gx-org/gx/base/uname"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/src/gx/ast"
)

func TestName(t *testing.T) {
	tests := []struct {
		name, want string
	}{
		{
			name: "a",
			want: "a",
		},
		{
			name: "a",
			want: "a1",
		},
		{
			name: "a",
			want: "a2",
		},
		{
			name: "b",
			want: "b",
		},
		{
			name: "b",
			want: "b1",
		},
		{
			name: "b",
			want: "b2",
		},
		{
			name: "c",
			want: "c",
		},
	}
	unames := uname.New()
	for i, test := range tests {
		got := unames.Name(test.name)
		if got != test.want {
			t.Errorf("test %d: for name %s, got %s but want %s", i, test.name, got, test.want)
		}
	}
}

func TestRoot(t *testing.T) {
	unames := uname.New()
	for _, name := range []string{"b0", "c1", "c1_1"} {
		unames.Register(name)
	}
	a := unames.Root("a")
	b := unames.Root("b")
	c := unames.Root("c")
	tests := []struct {
		root *uname.Root
		want string
	}{
		{
			root: a,
			want: "a0",
		},
		{
			root: a,
			want: "a1",
		},
		{
			root: b,
			want: "b0_1",
		},
		{
			root: c,
			want: "c0",
		},
		{
			root: c,
			want: "c1_2",
		},
	}
	for i, test := range tests {
		got := test.root.Next().String()
		if got != test.want {
			t.Errorf("test %d: for root %s, got %s but want %s", i, test.root.Root(), got, test.want)
		}
	}
}

func TestNameFor(t *testing.T) {
	unames := uname.New()
	for _, name := range []string{"b1", "b2", "b2_1"} {
		unames.Register(name)
	}
	a := unames.Root("a")
	names := make([]uname.Name, 6)
	for i := range len(names) {
		names[i] = a.Next()
	}
	b := unames.Root("b")
	for i, want := range []string{"b0", "b1_1", "b2_2"} {
		got := names[i].NameFor(b).String()
		if got != want {
			t.Errorf("index %d: got %s but want %s", i, got, want)
		}
	}
}

func TestNameSub(t *testing.T) {
	unames := uname.New()
	for _, name := range []string{"a5X2", "a5X3", "a5X3_1"} {
		unames.Register(name)
	}
	a := unames.Root("a")
	var name uname.Name
	for range 6 {
		name = a.Next()
	}
	root := name.Sub("X")
	for i, want := range []string{"a5X0", "a5X1", "a5X2_1", "a5X3_2"} {
		got := root.Next().String()
		if got != want {
			t.Errorf("index %d: got %s but want %s", i, got, want)
		}
	}
}

func TestNames(t *testing.T) {
	tests := []struct {
		Root string
		Want string
	}{
		{Root: "x", Want: "x"},
		{Root: "x", Want: "x1"},
		{Root: "x1", Want: "x1_1"},
	}
	unames := uname.New()
	for i, test := range tests {
		got := unames.Name(test.Root)
		if got != test.Want {
			t.Errorf("test %d: got %s but want %s", i, got, test.Want)
		}
	}
}

func TestHas(t *testing.T) {
	unames := uname.New()
	if unames.Has("a") {
		t.Errorf("Has(%q) = true before Register, want false", "a")
	}

	unames.Register("a")
	if !unames.Has("a") {
		t.Errorf("Has(%q) = false after Register, want true", "a")
	}
	if unames.Has("b") {
		t.Errorf("Has(%q) = true before registration, want false", "b")
	}

	for _, tc := range []struct {
		root string
		want string
	}{
		{root: "x", want: "x"},
		{root: "x", want: "x1"},
		{root: "x1", want: "x1_1"},
	} {
		got := unames.Name(tc.root)
		if got != tc.want {
			t.Fatalf("Name(%q) = %q, want %q", tc.root, got, tc.want)
		}
		if !unames.Has(got) {
			t.Errorf("Has(%q) = false after Name(%q), want true", got, tc.root)
		}
	}
	if unames.Has("x2") {
		t.Errorf("Has(%q) = true for unused name, want false", "x2")
	}
}

func TestRegisterImports(t *testing.T) {
	file := &ir.File{
		Imports: []*ir.ImportDecl{
			{Src: &ast.ImportSpec{}, Path: "a/b"},
			{Src: &ast.ImportSpec{Name: &ast.Ident{Name: "alias"}}, Path: "c/d"},
			{Src: &ast.ImportSpec{Name: &ast.Ident{Name: "_"}}, Path: "e/f"},
		},
	}
	unames := uname.New()
	unames.RegisterImports(file)
	for _, name := range []string{"b", "alias"} {
		if !unames.Has(name) {
			t.Errorf("Has(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"d", "f", "_"} {
		if unames.Has(name) {
			t.Errorf("Has(%q) = true, want false", name)
		}
	}
}

func TestRegisterDecls(t *testing.T) {
	const src = `
package testpkg

const pkgConst = float32(1.0)

type PkgType struct {
	v float32
}

var pkgVar, pkgVar2 int32

func helper(x float32) float32 {
	return x
}
`
	pkg := builder.New().NewIncrementalPackage("testpkg")
	if err := pkg.Build(src); err != nil {
		t.Fatalf("Build() failed: %v", err)
	}
	unames := uname.New()
	unames.RegisterDecls(pkg.IR().Decls)
	for _, name := range []string{"pkgConst", "PkgType", "pkgVar", "pkgVar2", "helper"} {
		if !unames.Has(name) {
			t.Errorf("Has(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"v", "x", "_", ""} {
		if unames.Has(name) {
			t.Errorf("Has(%q) = true, want false", name)
		}
	}
}
