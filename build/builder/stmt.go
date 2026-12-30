// Copyright 2024 Google LLC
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

package builder

import (
	"go/token"

	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/internal/interp/compeval/srcstore"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates/storepath"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates"
	"github.com/gx-org/gx/src/gx/ast"
)

type blockStmt struct {
	src   *ast.BlockStmt
	stmts []stmtNode
}

var _ stmtNode = (*blockStmt)(nil)

func processBlockStmt(pscope procScope, src *ast.BlockStmt) (*blockStmt, bool) {
	n := &blockStmt{src: src}
	ok := true
	for _, stmt := range src.List {
		node, nOk := processStmt(pscope, stmt)
		if node != nil {
			n.stmts = append(n.stmts, node)
		}
		ok = ok && nOk
	}
	return n, ok
}

func (n *blockStmt) source() ast.Node {
	return n.src
}

func (n *blockStmt) buildStmt(scope stmtResolveScope) (ir.Stmt, bool, bool) {
	return n.buildBlockStmt(scope)
}

func (n *blockStmt) buildBlockStmt(parentScope fnResolveScope) (*ir.BlockStmt, bool, bool) {
	scope, ok := newBlockScope(parentScope, n)
	if !ok {
		return nil, false, false
	}
	block := &ir.BlockStmt{
		Src:  n.src,
		List: make([]ir.Stmt, len(n.stmts)),
	}
	stop := false
	unreachableReported := false
	for i, node := range n.stmts {
		if stop && !unreachableReported {
			ok = scope.Err().Appendf(node.source(), "unreachable code")
			unreachableReported = true
		}
		var stmtStop, stmtOk bool
		block.List[i], stmtStop, stmtOk = node.buildStmt(scope)
		ok = ok && stmtOk
		stop = stop || stmtStop
	}
	if !ok && scope.Err().Empty() {
		// an error occurred but no explicit error has been added to the list of error.
		// report an error now to help with debugging.
		scope.Err().AppendInternalf(n.src, "failed to build statement but no error reported to the user")
	}
	return block, stop, ok
}

func buildFuncBody(scope fnResolveScope, body *blockStmt) (*ir.BlockStmt, bool) {
	irBody, stop, ok := body.buildBlockStmt(scope)
	if !stop && scope.funcType().Results.Len() > 0 {
		ok = scope.Err().Append(fmterr.Errorf(scope.Err().FSet().FSet, body.src, "missing return"))
	}
	return irBody, ok
}

type exprStmt struct {
	src *ast.ExprStmt
	x   exprNode
}

var _ stmtNode = (*exprStmt)(nil)

func processExprStmt(pscope procScope, src *ast.ExprStmt) (*exprStmt, bool) {
	n := &exprStmt{src: src}
	var ok bool
	n.x, ok = processExpr(pscope, src.X)
	return n, ok
}

func (n *exprStmt) source() ast.Node {
	return n.src
}

// declStmt represents a 'var' declaration statement in a function body.
type declStmt struct {
	src   *ast.DeclStmt
	decls []*varSpec
}

var _ stmtNode = (*declStmt)(nil)

func processDeclStmt(pscope procScope, src *ast.DeclStmt) (stmtNode, bool) {
	genDecl, isGenDecl := src.Decl.(*ast.GenDecl)
	if !isGenDecl || genDecl.Tok != token.VAR {
		return nil, pscope.Err().Appendf(src, "unsupported declaration in function body (only 'var' is supported)")
	}

	n := &declStmt{src: src}
	ok := true

	for _, spec := range genDecl.Specs {
		valueSpec, isValueSpec := spec.(*ast.ValueSpec)
		if !isValueSpec {
			ok = pscope.Err().Appendf(spec, "internal error: expected var declaration to contain value specs, got %T", spec)
			continue
		}

		vs := &varSpec{src: valueSpec}

		if valueSpec.Type != nil {
			var typeOk bool
			typScope := defaultTypeProcScope(pscope)
			vs.typ, typeOk = processTypeExpr(typScope, valueSpec.Type, nil)
			ok = ok && typeOk
		} else if len(valueSpec.Values) == 0 {
			ok = pscope.Err().Appendf(valueSpec, "local variable declaration must have a type or initial value")
			continue
		}

		numNames, numValues := len(valueSpec.Names), len(valueSpec.Values)
		vals := make([]exprNode, numValues)
		for i, expr := range valueSpec.Values {
			var valOk bool
			vals[i], valOk = processExpr(pscope, expr)
			ok = ok && valOk
		}
		if numValues == 1 && numNames > 1 {
			if call, isCall := vals[0].(*callExpr); isCall {
				vs.call = call
				vals = nil
			}
		}
		if vs.call == nil && numValues > 0 && numNames != numValues {
			ok = pscope.Err().Appendf(valueSpec, "assignment mismatch: %d variable(s) but %d value(s)", numNames, numValues)
		}

		namesInSpec := make(map[string]bool)
		for i, name := range valueSpec.Names {
			if ir.ValidIdent(name) {
				if namesInSpec[name.Name] {
					ok = pscope.Err().Appendf(name, "variable %q redeclared in this block", name.Name)
					continue
				}
				namesInSpec[name.Name] = true
			}
			var val exprNode
			if i < len(vals) {
				val = vals[i]
			}
			vs.exprs = append(vs.exprs, &varExpr{spec: vs, name: name, val: val})
		}
		n.decls = append(n.decls, vs)
	}

	return n, ok
}

func (n *declStmt) source() ast.Node {
	return n.src
}

func defineVarExpr(scope localScope, varExpr *ir.VarExpr) bool {
	path := storepath.NewVar(varExpr)
	value, err := surrogates.New(path, varExpr.Type())
	ok := true
	if err != nil {
		ok = scope.Err().AppendAt(varExpr.Node(), err)
	}
	var el ir.Element = value
	if el == nil {
		el = surrogates.NewInvalid()
	}
	if _, hasStore := el.(ir.WithStore); !hasStore {
		el, err = srcstore.Link(varExpr, el)
		if err != nil {
			ok = scope.Err().AppendAt(varExpr.Node(), err)
		}
	}
	return scope.update(varExpr, el) && ok
}

// buildStmt builds the IR for a declaration statement.
func (n *declStmt) buildStmt(scope stmtResolveScope) (ir.Stmt, bool, bool) {
	decls := make([]*ir.VarSpec, 0, len(n.decls))
	declsOk := true

	for _, d := range n.decls {
		varSpec, declOk := d.buildDecl(scope)
		if !declOk {
			declsOk = false
		}
		defined := false
		if declOk && varSpec.Call != nil {
			storages := make([]ir.Storage, len(varSpec.Exprs))
			for i, varExpr := range varSpec.Exprs {
				storages[i] = varExpr
			}
			defined = defineStoresFromCall(scope, varSpec.Src, varSpec.Call, storages)
			declsOk = defined && declsOk
		}
		if !defined {
			for _, varExpr := range varSpec.Exprs {
				if declOk && varExpr.Val != nil {
					declsOk = defineStoreWithValue(scope, varExpr, varExpr.Val) && declsOk
					continue
				}
				declsOk = defineVarExpr(scope, varExpr) && declsOk
			}
		}
		decls = append(decls, varSpec)
	}

	return &ir.DeclStmt{Src: n.src, Decls: decls}, false, declsOk
}

func (n *exprStmt) buildStmt(scope stmtResolveScope) (ir.Stmt, bool, bool) {
	x, ok := buildExpr(scope, n.x)
	if ok {
		kind := x.Type().Kind()
		if kind != irkind.Void && kind != irkind.Unknown {
			ok = scope.Err().Appendf(n.src, "cannot use an expression returning a value as a statement")
		}
	}
	return &ir.ExprStmt{Src: n.src, X: x}, false, ok
}

func processStmt(pscope procScope, stmt ast.Stmt) (node stmtNode, ok bool) {
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		node, ok = processAssign(pscope, s)
	case *ast.RangeStmt:
		node, ok = processRangeStmt(pscope, s)
	case *ast.ReturnStmt:
		node, ok = processReturnStmt(pscope, s)
	case *ast.IfStmt:
		node, ok = processIfStmt(pscope, s)
	case *ast.BlockStmt:
		node, ok = processBlockStmt(pscope, s)
	case *ast.ExprStmt:
		node, ok = processExprStmt(pscope, s)
	case *ast.DeclStmt:
		node, ok = processDeclStmt(pscope, s)
	default:
		ok = pscope.Err().Appendf(stmt, "statement type not supported: %T", stmt)
	}
	return
}

func buildStmt(rscope stmtResolveScope, block *ast.BlockStmt) (*ir.BlockStmt, bool) {
	pscope := rscope.fileScope().procScope()
	bBlock, ok := processBlockStmt(pscope, block)
	if !ok {
		return nil, false
	}
	bScope, ok := newBlockScope(rscope, bBlock)
	if !ok {
		return nil, false
	}
	irBlock, _, ok := bBlock.buildBlockStmt(bScope)
	return irBlock, ok
}
