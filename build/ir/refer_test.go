// Copyright 2026 Google LLC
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

package ir_test

import (
	"embed"
	"go/token"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	gxfmt "github.com/gx-org/gx/base/fmt"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/importers"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/src/gx/ast"
)

//go:embed testdatarefer/*.gx
var testdataRefer embed.FS

type testdataImporter struct {
	fs embed.FS
}

func (importer testdataImporter) Support(pkgPath string) bool {
	_, err := fs.Stat(importer.fs, path.Join("testdatarefer", pkgPath+".gx"))
	return err == nil
}

func (importer testdataImporter) Import(pkgBuilder importers.Builder, pkgPath string) (importers.Package, error) {
	return pkgBuilder.BuildFiles("", pkgPath, importer.fs, []string{path.Join("testdatarefer", pkgPath+".gx")})
}

type positionedDecl struct {
	pos  token.Pos
	decl ast.Decl
}

func reconstructFile(t *testing.T, pkg *ir.Package, file *ir.File) string {
	t.Helper()
	parts := []string{"package " + pkg.Name.Name}

	if importDecl := referImports(file); importDecl != nil {
		parts = append(parts, gxfmt.Format(importDecl))
	}

	var decls []positionedDecl
	for _, constSpec := range pkg.Decls.Consts {
		if constSpec.FFile == file {
			decls = append(decls, positionedDecl{pos: constSpec.Src.Pos(), decl: referConstSpec(file, constSpec)})
		}
	}
	for _, varSpec := range pkg.Decls.Vars {
		if varSpec.FFile == file {
			decls = append(decls, positionedDecl{
				pos:  varSpec.Src.Pos(),
				decl: &ast.GenDecl{Tok: token.VAR, Specs: []ast.Spec{referVarSpec(file, varSpec)}},
			})
		}
	}
	for _, namedType := range pkg.Decls.Types {
		if namedType.FFile == file {
			decls = append(decls, positionedDecl{pos: namedType.Src.Pos(), decl: referNamedType(file, namedType)})
		}
		for _, method := range namedType.Meths {
			if method.File() == file {
				decls = append(decls, positionedDecl{pos: method.Node().Pos(), decl: referPkgFunc(t, file, method)})
			}
		}
	}
	for _, pkgFunc := range pkg.Decls.Funcs {
		if pkgFunc.File() == file {
			decls = append(decls, positionedDecl{pos: pkgFunc.Node().Pos(), decl: referPkgFunc(t, file, pkgFunc)})
		}
	}

	slices.SortFunc(decls, func(a, b positionedDecl) int {
		return int(a.pos - b.pos)
	})
	for _, item := range decls {
		parts = append(parts, gxfmt.Format(item.decl))
	}
	return strings.Join(parts, "\n\n") + "\n"
}

func referImports(file *ir.File) ast.Decl {
	seen := make(map[*ast.ImportSpec]bool)
	var specs []ast.Spec
	for _, importDecl := range file.Imports {
		if seen[importDecl.Src] {
			continue
		}
		seen[importDecl.Src] = true
		specs = append(specs, &ast.ImportSpec{
			Name: importDecl.Src.Name,
			Path: &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(importDecl.Path)},
		})
	}
	if len(specs) == 0 {
		return nil
	}
	decl := &ast.GenDecl{Tok: token.IMPORT, Specs: specs}
	if len(specs) > 1 {
		decl.Lparen = 1
		decl.Rparen = 1
	}
	return decl
}

func referConstSpec(file *ir.File, constSpec *ir.ConstSpec) ast.Decl {
	names := make([]*ast.Ident, len(constSpec.Exprs))
	values := make([]ast.Expr, len(constSpec.Exprs))
	for i, expr := range constSpec.Exprs {
		names[i] = expr.VName
		values[i] = expr.Val.Refer(file)
	}
	var typ ast.Expr
	if constSpec.Type != nil {
		typ = constSpec.Type.Refer(file)
	}
	return &ast.GenDecl{
		Tok: token.CONST,
		Specs: []ast.Spec{&ast.ValueSpec{
			Names:  names,
			Type:   typ,
			Values: values,
		}},
	}
}

func referVarSpec(file *ir.File, varSpec *ir.VarSpec) *ast.ValueSpec {
	names := make([]*ast.Ident, len(varSpec.Exprs))
	var values []ast.Expr
	for i, expr := range varSpec.Exprs {
		names[i] = expr.VName
		if expr.Val != nil {
			values = append(values, expr.Val.Refer(file))
		}
	}
	if varSpec.Call != nil {
		values = []ast.Expr{varSpec.Call.Refer(file)}
	}
	var typ ast.Expr
	if varSpec.TypeV != nil {
		typ = varSpec.TypeV.Refer(file)
	}
	return &ast.ValueSpec{
		Names:  names,
		Type:   typ,
		Values: values,
	}
}

func referNamedType(file *ir.File, namedType *ir.NamedType) ast.Decl {
	var typeParams *ast.FieldList
	if namedType.GenParams.Fields.Len() > 0 {
		typeParams = namedType.GenParams.Fields.Refer(file)
	}
	return &ast.GenDecl{
		Tok: token.TYPE,
		Specs: []ast.Spec{&ast.TypeSpec{
			Name:       namedType.NameDef(),
			TypeParams: typeParams,
			Type:       namedType.Underlying.Refer(file),
		}},
	}
}

func referPkgFunc(t *testing.T, file *ir.File, pkgFunc ir.PkgFunc) ast.Decl {
	t.Helper()
	switch fn := pkgFunc.(type) {
	case *ir.FuncDecl:
		return &ast.FuncDecl{
			Recv: fn.FType.Receiver.Refer(file),
			Name: fn.NameDef(),
			Type: fn.FType.Refer(file).(*ast.FuncType),
			Body: referBlock(t, file, fn.Body),
		}
	case *ir.FuncBuiltin:
		return &ast.FuncDecl{
			Recv: fn.FType.Receiver.Refer(file),
			Name: fn.NameDef(),
			Type: fn.FType.Refer(file).(*ast.FuncType),
		}
	default:
		t.Fatalf("unsupported package function %T", pkgFunc)
		return nil
	}
}

func referBlock(t *testing.T, file *ir.File, block *ir.BlockStmt) *ast.BlockStmt {
	t.Helper()
	list := make([]ast.Stmt, len(block.List))
	for i, stmt := range block.List {
		list[i] = referStmt(t, file, stmt)
	}
	return &ast.BlockStmt{List: list}
}

func referStorage(file *ir.File, storage ir.Storage) ast.Expr {
	if fieldStorage, ok := storage.(*ir.StructFieldStorage); ok {
		return fieldStorage.Sel.Refer(file)
	}
	return storage.NameDef()
}

func referStmt(t *testing.T, file *ir.File, stmt ir.Stmt) ast.Stmt {
	t.Helper()
	switch s := stmt.(type) {
	case *ir.BlockStmt:
		return referBlock(t, file, s)
	case *ir.ReturnStmt:
		results := make([]ast.Expr, len(s.Results))
		for i, result := range s.Results {
			results[i] = result.Refer(file)
		}
		return &ast.ReturnStmt{Results: results}
	case *ir.AssignExprStmt:
		lhs := make([]ast.Expr, len(s.List))
		rhs := make([]ast.Expr, len(s.List))
		isOpAssign := s.Src.Tok != token.ASSIGN && s.Src.Tok != token.DEFINE
		for i, assign := range s.List {
			lhs[i] = referStorage(file, assign.Storage)
			expr := assign.X
			if isOpAssign {
				expr = expr.(*ir.BinaryExpr).Y
			}
			rhs[i] = expr.Refer(file)
		}
		return &ast.AssignStmt{Lhs: lhs, Tok: s.Src.Tok, Rhs: rhs}
	case *ir.AssignCallStmt:
		lhs := make([]ast.Expr, len(s.List))
		for i, result := range s.List {
			lhs[i] = referStorage(file, result.Storage)
		}
		return &ast.AssignStmt{Lhs: lhs, Tok: s.Src.Tok, Rhs: []ast.Expr{s.Call.Refer(file)}}
	case *ir.IfStmt:
		var initStmt ast.Stmt
		if s.Init != nil {
			initStmt = referStmt(t, file, s.Init)
		}
		var elseStmt ast.Stmt
		if s.Else != nil {
			elseStmt = referStmt(t, file, s.Else)
		}
		return &ast.IfStmt{
			Init: initStmt,
			Cond: s.Cond.Refer(file),
			Body: referBlock(t, file, s.Body),
			Else: elseStmt,
		}
	case *ir.RangeStmt:
		var key, value ast.Expr
		if s.Key != nil {
			key = referStorage(file, s.Key)
		}
		if s.Value != nil {
			value = referStorage(file, s.Value)
		}
		return &ast.RangeStmt{
			Key:   key,
			Value: value,
			Tok:   s.Src.Tok,
			X:     s.X.Refer(file),
			Body:  referBlock(t, file, s.Body),
		}
	case *ir.ExprStmt:
		return &ast.ExprStmt{X: s.X.Refer(file)}
	case *ir.DeclStmt:
		specs := make([]ast.Spec, len(s.Decls))
		for i, decl := range s.Decls {
			specs[i] = referVarSpec(file, decl)
		}
		return &ast.DeclStmt{Decl: &ast.GenDecl{Tok: token.VAR, Specs: specs}}
	default:
		t.Fatalf("unsupported statement %T", stmt)
		return nil
	}
}

func TestRefer(t *testing.T) {
	entries, err := fs.ReadDir(testdataRefer, "testdatarefer")
	if err != nil {
		t.Fatalf("failed to read testdatarefer: %v", err)
	}
	var gxFiles []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".gx") {
			gxFiles = append(gxFiles, entry.Name())
		}
	}
	if len(gxFiles) == 0 {
		t.Fatal("no .gx files found in testdatarefer")
	}

	for _, name := range gxFiles {
		pkgName := strings.TrimSuffix(name, ".gx")
		t.Run(pkgName, func(t *testing.T) {
			filePath := path.Join("testdatarefer", name)
			wantBytes, err := testdataRefer.ReadFile(filePath)
			if err != nil {
				t.Fatalf("ReadFile(%q): %v", filePath, err)
			}
			pkgBuilder := builder.New(testdataImporter{fs: testdataRefer})
			pkg, err := pkgBuilder.BuildFiles("", pkgName, testdataRefer, []string{filePath})
			if err != nil {
				t.Fatalf("BuildFiles(%q): %+v", filePath, err)
			}
			file := pkg.IR().File(filePath)
			if file == nil {
				t.Fatalf("File(%q) returned nil", filePath)
			}
			got := reconstructFile(t, pkg.IR(), file)
			if diff := cmp.Diff(string(wantBytes), got); diff != "" {
				t.Errorf("reconstructed %s differs from source (-want +got):\n%s", filePath, diff)
			}
		})
	}
}
