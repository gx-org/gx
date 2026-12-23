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

package builder_test

import (
	"fmt"
	"go/token"
	"strings"
	"testing"

	"github.com/gx-org/gx/build/builder/testbuild"
	"github.com/gx-org/gx/build/ir"
	irh "github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/tests/testpkgs"
)

func TestMacro(t *testing.T) {
	testbuild.Run(t,
		testpkgs.TestMacros,
		testbuild.Decl{
			Src: `
import "testmacros"

//gx:=testmacros.ID(f)
func synthetic()

func f() int32 {
	return 2
}
`,
			Want: []ir.IR{
				&ir.FuncDecl{
					FType: irh.FuncType(
						nil, nil,
						irh.Fields(),
						irh.Fields(ir.Int32Type()),
					),
					Body: irh.Block(
						&ir.ReturnStmt{
							Results: []ir.Expr{
								irh.IntNumberAs(2, ir.Int32Type()),
							},
						},
					)},
				&ir.FuncDecl{
					FType: irh.FuncType(
						nil, nil,
						irh.Fields(),
						irh.Fields(ir.Int32Type()),
					),
					Body: irh.Block(
						&ir.ReturnStmt{
							Results: []ir.Expr{
								irh.IntNumberAs(2, ir.Int32Type()),
							},
						},
					)},
			},
		},
		testbuild.Decl{
			Src: `
import "testmacros"

//gx:=testmacros.ID(f)
func synthetic()

func f(x int32) int32 {
	return x
}
`,
		},
		testbuild.Decl{
			Src: `
import "testmacros"

func f(x int32) int32 {
	return x
}

func F() int32 {
	return testmacros.ID(f)(2)
}
`,
		},
		testbuild.Decl{
			Src: `
import "testmacros"

func f(x int32) int32 {
	return x
}

func F() (int32, bool) {
	fn := testmacros.IDWithBool(f)
	return fn(2)
}
`,
		},
		testbuild.Decl{
			Src: `
import "testmacros"

func f(x int32) int32 {
	return x
}

func F() (int32, bool) {
	fn, ok := testmacros.IDWithBool(f) // ERROR assignment mismatch: 2 variable(s) but testmacros.IDWithBool(f) returns 1 values
	return fn(2), ok // ERROR undefined: fn
}
`,
			Err: "undefined: ok",
		},
	)
}

func TestMacroWithGenerics(t *testing.T) {
	testbuild.Run(t,
		testpkgs.TestMacros,
		testbuild.Decl{
			Src: `
import "testmacros"

type floats interface {
	float32 | float64
}

func f[T floats]() T {
	return 2
}

func g[T floats]() T {
	return testmacros.ID(f)[T]()
}
`,
		},
		testbuild.Decl{
			Src: `
import "testmacros"

type floats interface {
	float32 | float64
}

func f[T floats](x T) T {
	return 2*x
}

func g[T floats](x T) T {
	return testmacros.ID(f)[T](x)
}
`,
		},
		testbuild.Decl{
			Src: `
import "testmacros"

type floats interface {
	float32 | float64
}

func f[T floats](x T) T {
	return 2*x
}

func g(x float32) float32 {
	return testmacros.ID(f)(x)
}
`,
			WantExprs: map[string]string{
				"testmacros.ID(f)": `
func[T floats](x T) T {
	return 2 * x
}
`,
			},
		},
		testbuild.Decl{
			Src: `
import "testmacros"

type floats interface {
	float32 | float64
}

func g[T floats](x T) T {
	return 2*x
}

func f(x float32) float32 {
	return g[float32](x)
}

func F(x float32) float32 {
	return testmacros.ID(f)(x)
}
`,
			WantExprs: map[string]string{
				"testmacros.ID(f)": `
func(x float32) float32 {
	return g[float32](x)
}
`,
			},
		},
	)
}

func TestMacroOnMethod(t *testing.T) {
	typeS := &ir.NamedType{
		FFile:      wantFile,
		Src:        &ast.TypeSpec{Name: irh.IdentAST("S")},
		Underlying: ir.TypeExpr(nil, irh.StructType()),
	}
	fType := irh.FuncType(
		nil,
		irh.Fields(typeS),
		irh.Fields(),
		irh.Fields(ir.Int32Type()),
	)
	body := irh.SingleReturn(irh.IntNumberAs(2, ir.Int32Type()))
	typeS.Meths = []ir.PkgFunc{
		&ir.FuncDecl{
			FType: fType,
			Body:  body,
		},
		&ir.FuncDecl{
			FType: fType,
			Body:  body,
		},
	}
	testbuild.Run(t,
		testpkgs.TestMacros,
		testbuild.Decl{
			Src: `
import "testmacros"

type S struct{}

//gx:=testmacros.ID(S.f)
func (S) synthetic()

func (S) f() int32 {
	return 2
}
`,
			Want: []ir.IR{
				typeS,
			},
		},
		testbuild.Decl{
			Src: `
import "testmacros"

type S struct{}

//gx:=testmacros.ID(S.f) 
func synthetic() // ERROR synthetic requires a S type receiver

func (S) f() int32 {
	return 2
}
`,
		},
		testbuild.Decl{
			Src: `
import "testmacros"

type S struct{}

//gx:=testmacros.ID(f)
func (S) synthetic() // ERROR synthetic requires no receiver

func f() int32 {
	return 2
}
`,
		},
		testbuild.Decl{
			Src: `
import "testmacros"

type S struct{}

type T struct{}

//gx:=testmacros.ID(S.f)
func (T) synthetic() // ERROR cannot assign S.synthetic to T.synthetic

func (S) f() int32 {
	return 2
}
`,
		},
	)
}

func TestMacroWithErrors(t *testing.T) {
	testbuild.Run(t,
		testpkgs.TestMacros,
		// First: make sure testmacros.ID(f) as generic types.
		testbuild.Decl{
			Src: `
import "testmacros"

type floats interface {
	float32 | float64
}

func f[T floats](x T) T {
	return 2*x
}

func g[T floats](x T) T {
	return testmacros.ID(f)[T](x)
}
`,
			WantExprs: map[string]string{
				"testmacros.ID(f)": `
func[T floats](x T) T {
	return 2 * x
}
`,
			},
		},
		// Second: check the representation testmacros.ID(f) in the error message.
		testbuild.Decl{
			Src: `
import "testmacros"

type floats interface {
	float32 | float64
}

func f[T floats](x T) T {
	return 2*x
}

func g[T floats](x T) T {
	return testmacros.ID(f)[T]() // ERROR not enough arguments in call to testmacros.ID(f)
}
`,
		},
	)
}

func countBuiltMacroBodies(t *testing.T, node any) int {
	t.Helper()
	switch n := node.(type) {
	case *ir.BlockStmt:
		if n == nil {
			return 0
		}
		calls := 0
		for _, stmt := range n.List {
			calls += countBuiltMacroBodies(t, stmt)
		}
		return calls
	case *ir.ReturnStmt:
		calls := 0
		for _, res := range n.Results {
			calls += countBuiltMacroBodies(t, res)
		}
		return calls
	case *ir.FuncCallExpr:
		return countBuiltMacroBodies(t, n.Callee)
	case *ir.FuncValExpr:
		return countBuiltMacroBodies(t, n.X())
	case *ir.MacroCallExpr:
		synDecl := n.F.(*ir.FuncDecl)
		if synDecl.Body == nil {
			t.Fatalf("macro call %s has nil Body", n.SourceString(nil))
		}
		return 1 + countBuiltMacroBodies(t, synDecl.Body)
	}
	return 0
}

func TestMacroCrossPackageNested(t *testing.T) {
	bld := testbuild.NewLocalBuilder(testpkgs.TestMacros)
	bld.Continue(t,
		testbuild.DeclarePackage{Src: `
package p2
import "testmacros"
func leaf() int32 { return 7 }
func Call() int32 { return testmacros.ID(leaf)() }
`},
		testbuild.DeclarePackage{Src: `
package p1
import ("p2"; "testmacros")
func leaf() int32 { return 2 }
func CallLocal() int32 { return testmacros.ID(leaf)() }
func CallP2() int32 { return testmacros.ID(p2.Call)() }
`},
	)
	pkg, err := bld.Build("", `
package caller
import ("p1"; "testmacros")
func Expr2() int32 { return testmacros.ID(p1.CallLocal)() }
//gx:=testmacros.ID(p1.CallLocal)
func Dir2() int32
func Expr3() int32 { return testmacros.ID(p1.CallP2)() }
//gx:=testmacros.ID(p1.CallP2)
func Dir3() int32
`)
	if err != nil {
		t.Fatalf("Build failed: %+v", err)
	}
	for name, minCalls := range map[string]int{"Expr2": 2, "Dir2": 1, "Expr3": 3, "Dir3": 2} {
		fn := pkg.IR().FindFunc(name).(*ir.FuncDecl)
		if fn.Body == nil {
			t.Fatalf("%s has nil Body", name)
		}
		if got := countBuiltMacroBodies(t, fn.Body); got < minCalls {
			t.Errorf("%s: checked %d macro call(s), want >= %d", name, got, minCalls)
		}
	}
	expr, err := pkg.BuildExpr("testmacros.ID(p1.CallP2)",
		&ast.ImportSpec{Path: &ast.BasicLit{Kind: token.STRING, Value: `"p1"`}},
		&ast.ImportSpec{Path: &ast.BasicLit{Kind: token.STRING, Value: `"testmacros"`}},
	)
	if err != nil {
		t.Fatalf("BuildExpr failed: %+v", err)
	}
	if got := countBuiltMacroBodies(t, expr); got < 3 {
		t.Errorf("BuildExpr: checked %d macro call(s), want >= 3", got)
	}
}

type toggleFailMacro struct {
	elements.MacroCall
	file *ir.File
	fail *bool
}

func (m *toggleFailMacro) BuildDecl(ir.PkgFunc) (*ir.File, ir.Expr, *ast.FuncDecl, bool) {
	return m.file, nil, &ast.FuncDecl{
		Type: &ast.FuncType{
			Params:  &ast.FieldList{},
			Results: &ast.FieldList{List: []*ast.Field{{Type: &ast.Ident{Name: "int32"}}}},
		},
	}, true
}

func (m *toggleFailMacro) BuildBody(ir.Fetcher, ir.Func) (*ast.BlockStmt, bool) {
	var res ast.Expr = &ast.BasicLit{Kind: token.INT, Value: "1"}
	if *m.fail {
		res = &ast.Ident{Name: "undefinedIdentifier"}
	}
	return &ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{res}}}}, true
}

func TestMacroCrossPackageNestedErrors(t *testing.T) {
	failNested := false
	bld := testbuild.NewLocalBuilder(testpkgs.TestMacros)
	bld.Continue(t,
		testbuild.DeclarePackage{
			Src: "package errmacro\n//gx:irmacro\nfunc MaybeFail() any",
			Post: func(pkg *ir.Package) {
				mac := pkg.FindFunc("MaybeFail").(*ir.Macro)
				mac.BuildSynthetic = ir.MacroImpl(func(file *ir.File, call *ir.FuncCallExpr, m *ir.Macro, _ []ir.Element) (ir.MacroElement, error) {
					return &toggleFailMacro{MacroCall: elements.NewMacroCall(m, file, call), file: file, fail: &failNested}, nil
				})
			},
		},
		testbuild.DeclarePackage{Src: "package target\nimport \"errmacro\"\nfunc Call() int32 { return errmacro.MaybeFail()() }"},
	)
	failNested = true
	for name, src := range map[string]string{
		"expr":      "package caller\nimport (\"target\"; \"testmacros\")\nfunc F() int32 { return testmacros.ID(target.Call)() }",
		"directive": "package caller\nimport (\"target\"; \"testmacros\")\n//gx:=testmacros.ID(target.Call)\nfunc F() int32",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := bld.Build("", src)
			if err == nil || !strings.Contains(err.Error(), "undefined: undefinedIdentifier") {
				t.Fatalf("got err=%v, want undefined: undefinedIdentifier", err)
			}
			if name == "expr" && !strings.Contains(err.Error(), "error while calling macro") {
				t.Fatalf("got err=%v, want outer macro context", err)
			}
		})
	}
}

func TestMacroExtraImports(t *testing.T) {
	valFunc := &ir.FuncDecl{
		Src: &ast.FuncDecl{Name: irh.IdentAST("Val")},
		FType: irh.FuncType(
			nil, nil,
			irh.Fields(),
			irh.Fields(ir.Float32Type()),
		),
		Body: irh.SingleReturn(irh.IntNumberAs(7, ir.Float32Type())),
	}
	hImportDecl := &ir.ImportDecl{
		Src:  &ast.ImportSpec{Name: irh.IdentAST("h")},
		Path: "testextraimporthelper",
	}
	synthFunc := &ir.FuncDecl{
		Src: &ast.FuncDecl{Name: irh.IdentAST("synth")},
		FType: irh.FuncType(
			nil, nil,
			irh.Fields(),
			irh.Fields(ir.Float32Type()),
		),
		Body: irh.SingleReturn(&ir.FuncCallExpr{
			Callee: ir.NewFuncValExpr(
				&ir.SelectorExpr{
					X:    irh.Ident(hImportDecl),
					Stor: valFunc,
				},
				valFunc,
			),
		}),
	}
	callFunc := &ir.FuncDecl{
		Src: &ast.FuncDecl{Name: irh.IdentAST("call")},
		FType: irh.FuncType(
			nil, nil,
			irh.Fields(),
			irh.Fields(ir.Float32Type()),
		),
		Body: irh.SingleReturn(&ir.FuncCallExpr{
			Callee: irh.FuncExpr(synthFunc),
		}),
	}

	bld := testbuild.NewLocalBuilder(testpkgs.TestExtraImportHelper, testpkgs.TestExtraImports, testpkgs.TestPkg1)
	pkg, err := (testbuild.Decl{
		Src: `
import "testextraimports"
//gx:=testextraimports.Make("h", "\"testextraimporthelper\"")
func synth() float32
func call() float32 { return synth() }
`,
		Want: []ir.IR{synthFunc, callFunc},
	}).Run(bld)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.FindFunc("synth").(*ir.FuncDecl).File().FindImport("testextraimporthelper") == nil {
		t.Errorf("synth.File().FindImport(%q) = nil, want non-nil", "testextraimporthelper")
	}
	callFile := pkg.FindFunc("call").(*ir.FuncDecl).File()
	if callFile.FindImport("testextraimporthelper") != nil {
		t.Errorf("call.File().FindImport(%q) != nil, want nil", "testextraimporthelper")
	}

	bld.Continue(t,
		testbuild.Decl{
			Src: `
import "testextraimports"
//gx:=testextraimports.Make("h", "\"testextraimporthelper\"")
func synth() float32
func h() float32 { return 1 }
func call() float32 { return synth() + h() }
`,
		},
		testbuild.Decl{
			Src: `
import (
	"testextraimports"
	testextraimporthelper "pkg1"
)
//gx:=testextraimports.Make("h", "\"testextraimporthelper\"")
func synth() float32
func call() int32 { return testextraimporthelper.Const42() }
`,
		},
		testbuild.Decl{
			Src: `
import "testextraimports"
//gx:=testextraimports.Make("h", "\"testextraimporthelper\"")
func synth() float32
func bad() float32 { return h.Val() } // ERROR undefined: h
`,
		},
	)

	// Verify that invalid extra imports fail cleanly without mutating the target file.
	for _, tc := range []struct {
		name    string
		pathLit string
		wantErr string
	}{
		{
			name:    "unresolvable",
			pathLit: `"missing/pkg"`,
			wantErr: "missing/pkg",
		},
		{
			name:    "malformed",
			pathLit: "notquoted",
			wantErr: "malformed path: notquoted",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pkg, err := bld.Build("", fmt.Sprintf("package caller\nimport \"testextraimports\"\n//gx:=testextraimports.Make(\"h\", %q)\nfunc synth() float32\n", tc.pathLit))
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got err=%v, want substring %q", err, tc.wantErr)
			}
			targetFile := pkg.IR().Files["src0.gx"]
			if targetFile == nil {
				t.Fatalf("targetFile src0.gx not found")
			}
			if len(targetFile.Src.Imports) != len(callFile.Src.Imports) {
				t.Errorf("targetFile.Src.Imports mutated: got %d, want %d", len(targetFile.Src.Imports), len(callFile.Src.Imports))
			}
			if len(targetFile.Imports) != len(callFile.Imports) {
				t.Errorf("targetFile.Imports mutated: got %d, want %d", len(targetFile.Imports), len(callFile.Imports))
			}
		})
	}
}

type specWrapMacro struct {
	elements.MacroCall
	file     *ir.File
	fn       *ir.FuncDecl
	specArgs []ir.Expr
}

var (
	_ ir.FuncASTBuilder     = (*specWrapMacro)(nil)
	_ ir.FuncASTSpecializer = (*specWrapMacro)(nil)
)

func (m *specWrapMacro) SpecArgs() []ir.Expr {
	return m.specArgs
}

func (m *specWrapMacro) BuildDecl(ir.PkgFunc) (*ir.File, ir.Expr, *ast.FuncDecl, bool) {
	ftype := m.fn.FType
	paramsAST := &ast.FieldList{
		List: make([]*ast.Field, len(ftype.Params.List)),
	}
	for i, grp := range ftype.Params.List {
		name := "_"
		if len(grp.Fields) > 0 && grp.Fields[0].Name != nil {
			name = grp.Fields[0].Name.Name
		}
		paramsAST.List[i] = &ast.Field{
			Names: []*ast.Ident{{Name: name}},
			Type:  &ast.ArrayType{Len: &ast.Ident{Name: "OutLen"}, Elt: &ast.Ident{Name: "T"}},
		}
	}
	tpList := append([]*ast.Field{}, ftype.Src.TypeParams.List...)
	tpList = append(tpList, &ast.Field{
		Names: []*ast.Ident{{Name: "OutLen"}},
		Type:  &ast.Ident{Name: "int"},
	})
	return m.file, nil, &ast.FuncDecl{
		Type: &ast.FuncType{
			TypeParams: &ast.FieldList{List: tpList},
			Params:     paramsAST,
			Results: &ast.FieldList{
				List: []*ast.Field{{
					Type: &ast.ArrayType{Len: &ast.Ident{Name: "OutLen"}, Elt: &ast.Ident{Name: "T"}},
				}},
			},
		},
	}, true
}

func (m *specWrapMacro) BuildBody(ir.Fetcher, ir.Func) (*ast.BlockStmt, bool) {
	return &ast.BlockStmt{
		List: []ast.Stmt{
			&ast.ReturnStmt{Results: []ast.Expr{&ast.Ident{Name: "x"}}},
		},
	}, true
}

func TestMacroSpecArgs(t *testing.T) {
	bld := testbuild.NewLocalBuilder(testpkgs.TestMacros)
	bld.Continue(t,
		testbuild.DeclarePackage{
			Src: `package specpkg
//gx:irmacro
func Wrap(fn any) any`,
			Post: func(pkg *ir.Package) {
				mac := pkg.FindFunc("Wrap").(*ir.Macro)
				mac.BuildSynthetic = ir.MacroImpl(func(file *ir.File, call *ir.FuncCallExpr, m *ir.Macro, _ []ir.Element) (ir.MacroElement, error) {
					fv, ok := call.Args[0].(*ir.FuncValExpr)
					if !ok {
						return nil, fmt.Errorf("expected *ir.FuncValExpr, got %T", call.Args[0])
					}
					fnDecl, ok := fv.Func().(*ir.FuncDecl)
					if !ok {
						return nil, fmt.Errorf("expected *ir.FuncDecl, got %T", fv.Func())
					}
					var specArgs []ir.Expr
					for _, gv := range fv.FuncType().GenParams.Values {
						if gv != nil {
							specArgs = append(specArgs, gv.Value())
						}
					}
					return &specWrapMacro{
						MacroCall: elements.NewMacroCall(m, file, call),
						file:      file,
						fn:        fnDecl,
						specArgs:  specArgs,
					}, nil
				})
			},
		},
	)
	_, err := bld.Build("", `package caller
import "specpkg"

type floats interface {
	float32 | float64
}

//gx:compeval
func blockLength(n int) int {
	if n < 4 {
		return n
	}
	return 4
}

func inner[T floats, B int](x [B]T) [B]T {
	return x
}

func Caller[T floats, N int](x [N]T) [N]T {
	return specpkg.Wrap(inner[T, blockLength(N)])(x)
}

func Concrete(x [8]float32) [8]float32 {
	return Caller(x)
}
`)
	if err != nil {
		t.Fatalf("Build failed: %+v", err)
	}
}
