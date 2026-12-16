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

package revgraph

import (
	"fmt"
	"go/token"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/astbuilder"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/stdlib/math/grad/special"
	"github.com/gx-org/gx/stdlib/math/grad/wrt"
)

type coreStmt[T ir.Stmt] struct {
	node[T]
	fwdStmts *fwdStmts
}

func newCoreStmt[T ir.Stmt](p *processor, isrc T) coreStmt[T] {
	return coreStmt[T]{node: newNodeNoID[T](p, isrc)}
}

type (
	stmt interface {
		build(*astOut) bool
	}

	blockStmt struct {
		stmts []stmt
	}
)

func (p *processor) processBlockStmt(isrc *ir.BlockStmt) (*blockStmt, bool) {
	out := &blockStmt{stmts: make([]stmt, len(isrc.List))}
	for i, isrc := range isrc.List {
		var ok bool
		out.stmts[i], ok = p.processStmt(isrc)
		if !ok {
			return nil, false
		}
	}
	return out, true
}

func (n *blockStmt) build(outStmts *astOut) bool {
	for _, stmt := range n.stmts {
		if ok := stmt.build(outStmts); !ok {
			return false
		}
	}
	return true
}

func (p *processor) processStmt(isrc ir.Stmt) (stmt, bool) {
	switch srcT := isrc.(type) {
	case *ir.AssignExprStmt:
		return p.processAssignExprStmt(srcT)
	case *ir.ReturnStmt:
		return p.processReturnStmt(srcT)
	default:
		return nil, p.fetcher.Err().Appendf(isrc.Node(), "gradient of %T statement not supported", srcT)
	}
}

type returnStmt struct {
	coreStmt[*ir.ReturnStmt]
	exprs []expr
}

func (p *processor) processReturnStmt(isrc *ir.ReturnStmt) (*returnStmt, bool) {
	out := &returnStmt{
		coreStmt: newCoreStmt[*ir.ReturnStmt](p, isrc),
		exprs:    make([]expr, len(isrc.Results)),
	}
	for i, expr := range isrc.Results {
		var ok bool
		out.exprs[i], ok = p.processExpr(expr)
		if !ok {
			return nil, false
		}
	}
	return out, true
}

func (n *returnStmt) buildSweep(out *astOut, bckAll *astOutAll) bool {
	ok := bckAll.withForwardOrder(len(n.exprs), func(i int) bool {
		return buildBackward(bckAll, special.New(
			&ast.Ident{Name: n.graph.nResults.names[i]},
		), n.exprs[i])
	})
	if !ok {
		return false
	}
	for i := len(out.assigned) - 1; i >= 0; i-- {
		assigned := out.assigned[i]
		adj := bckAll.takeAdjoint(assigned)
		if adj.IsZero() {
			continue
		}
		if !buildBackward(bckAll, adj, assigned.expr) {
			return false
		}
	}
	return true
}

func (n *returnStmt) buildTargetResult(out *astOut, bckAll *astOutAll, target *wrtAccum) (*special.Expr, bool) {
	switch wrtT := target.wrt.(type) {
	case *wrt.Array:
		return bckAll.targetResult(target), true
	case *wrt.Struct:
		val := bckAll.targetResult(target)
		fields := wrtT.Fields()
		ext := &ast.CompositeLit{
			Type: wrtT.Type().Refer(n.graph.fn.File()),
			Elts: make([]ast.Expr, len(fields)),
		}
		for i, field := range fields {
			outField, err := bckAll.newFromField(wrtT, val, field)
			if err != nil {
				return nil, n.err().AppendAt(n.source(), err)
			}
			if !n.buildSweep(out, outField) {
				return nil, false
			}
			fieldVal, ok := n.buildTargetResult(out, outField, outField.targets[0])
			if !ok {
				return nil, false
			}
			ext.Elts[i] = &ast.KeyValueExpr{
				Key:   field.Storage().NameDef(),
				Value: fieldVal.AST(),
			}
		}
		return special.New(ext), true
	default:
		return nil, n.err().AppendInternalf(target.wrt.FuncType(), "gradient with respect to %T not supported", wrtT)
	}
}

func (n *returnStmt) buildBackwardFunction(out *astOut, funcType *ast.FuncType) (*ast.FuncLit, bool) {
	bckAll := out.newASTOutAll(n.graph.wrts)
	if !n.buildSweep(out, bckAll) {
		return nil, false
	}
	results := make([]ast.Expr, len(bckAll.targets))
	for i, target := range bckAll.targets {
		result, ok := n.buildTargetResult(out, bckAll, target)
		if !ok {
			return nil, false
		}
		results[i] = result.AST()
	}
	var body []ast.Stmt
	body = append(body, bckAll.stmts...)
	body = append(body, &ast.ReturnStmt{Results: results})
	return &ast.FuncLit{
		Type: funcType,
		Body: &ast.BlockStmt{List: body},
	}, true
}

func (n *returnStmt) buildBackwardAllFuncType() (*ast.FuncType, bool) {
	params, err := astbuilder.Clone(n.graph.nResults.fields, nil)
	if err != nil {
		return nil, n.err().AppendInternalf(n.source(), "cannot clone result parameters: %v", err)
	}
	resultFields := make([]*ast.Field, len(n.graph.wrts))
	for i, gradParam := range n.graph.wrts {
		cloned, err := astbuilder.Clone(gradParam.FuncType().Results.List[0], nil)
		if err != nil {
			return nil, n.err().AppendInternalf(n.source(), "cannot clone parameter type: %v", err)
		}
		resultFields[i] = cloned
	}
	return &ast.FuncType{
		Params:  params,
		Results: &ast.FieldList{List: resultFields},
	}, true
}

func (n *returnStmt) projectionVariableName() string {
	for i := 0; ; i++ {
		candidate := "g"
		if i > 0 {
			candidate = fmt.Sprintf("g_%d", i)
		}
		if !n.graph.unames.Has(candidate) {
			return candidate
		}
	}
}

func (n *returnStmt) buildProjectionFunction(backwardAllName string, gradParam wrt.WRT, paramIndex int) *ast.FuncLit {
	args := make([]ast.Expr, len(n.graph.nResults.names))
	for i, resultName := range n.graph.nResults.names {
		args[i] = &ast.Ident{Name: resultName}
	}
	projectionName := n.projectionVariableName()
	lhs := make([]ast.Expr, len(n.graph.wrts))
	for i := range lhs {
		if i == paramIndex {
			lhs[i] = &ast.Ident{Name: projectionName}
		} else {
			lhs[i] = &ast.Ident{Name: ir.Blank}
		}
	}
	body := []ast.Stmt{
		&ast.AssignStmt{
			Tok: token.DEFINE,
			Lhs: lhs,
			Rhs: []ast.Expr{&ast.CallExpr{
				Fun:  &ast.Ident{Name: backwardAllName},
				Args: args,
			}},
		},
		&ast.ReturnStmt{
			Results: []ast.Expr{&ast.Ident{Name: projectionName}},
		},
	}
	return &ast.FuncLit{
		Type: gradParam.FuncType(),
		Body: &ast.BlockStmt{List: body},
	}
}

func (n *returnStmt) build(out *astOut) bool {
	retStmt := &ast.ReturnStmt{
		Results: make([]ast.Expr, len(n.irnode.Results)),
	}
	n.fwdStmts = out.newStmt()
	for i, expr := range n.exprs {
		var ok bool
		retStmt.Results[i], ok = buildSingleForward(n.fwdStmts, expr)
		if !ok {
			return false
		}
	}
	defineLocal := func(root string, rhs ast.Expr) string {
		name := n.graph.unames.Name(root)
		out.append(&ast.AssignStmt{
			Tok: token.DEFINE,
			Lhs: []ast.Expr{&ast.Ident{Name: name}},
			Rhs: []ast.Expr{rhs},
		})
		return name
	}
	// Build a single shared backward function for all parameters, with thin per-parameter projections when multiple parameters exist.
	switch len(n.graph.wrts) {
	case 0:
	case 1:
		gradParam := n.graph.wrts[0]
		vjpFuncLit, ok := n.buildBackwardFunction(out, gradParam.FuncType())
		if !ok {
			return false
		}
		vjpFuncName := defineLocal("selfVJPFunc", vjpFuncLit)
		retStmt.Results = append(retStmt.Results, &ast.Ident{Name: vjpFuncName})
	default:
		backwardAllType, ok := n.buildBackwardAllFuncType()
		if !ok {
			return false
		}
		backwardAllFunction, ok := n.buildBackwardFunction(out, backwardAllType)
		if !ok {
			return false
		}
		backwardAllName := defineLocal("bwdAll", backwardAllFunction)
		for i, gradParam := range n.graph.wrts {
			vjpFuncLit := n.buildProjectionFunction(backwardAllName, gradParam, i)
			vjpFuncName := defineLocal("selfVJPFuncWRT"+wrt.ToName(gradParam.Name()), vjpFuncLit)
			retStmt.Results = append(retStmt.Results, &ast.Ident{Name: vjpFuncName})
		}
	}
	out.append(retStmt)
	return true
}

type assignExprStmt struct {
	coreStmt[*ir.AssignExprStmt]
	exprs []expr
}

func (p *processor) processAssignExprStmt(isrc *ir.AssignExprStmt) (*assignExprStmt, bool) {
	out := &assignExprStmt{
		coreStmt: newCoreStmt[*ir.AssignExprStmt](p, isrc),
		exprs:    make([]expr, len(isrc.List)),
	}
	for i, expr := range isrc.List {
		var ok bool
		out.exprs[i], ok = p.processExpr(expr.X)
		if !ok {
			return nil, false
		}
	}
	return out, true
}

type assignedExpr struct {
	expr
	typ         ir.Type
	name        string
	fwd         *ast.Ident
	activeCache leafCache
}

func (n *assignedExpr) activeLeaves() leafSet {
	return n.activeCache.getOrCompute(func() leafSet {
		return n.expr.activeLeaves()
	})
}

func (n *assignedExpr) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	return []ast.Expr{n.fwd}, true
}

func (n *assignedExpr) forwardValue() (*special.Expr, bool) {
	return special.New(n.fwd), true
}

func (n *assignedExpr) dependsOnExact(bckstmts *astOutAll) bool {
	if dep, ok := bckstmts.depends[n]; ok {
		return dep
	}
	dep := n.expr.dependsOnExact(bckstmts)
	bckstmts.depends[n] = dep
	return dep
}

func (n *assignedExpr) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	bckstmts.addAdjoint(n, bck)
	return true
}

func (n *assignExprStmt) build(outStmts *astOut) bool {
	out := &ast.AssignStmt{
		Tok: token.DEFINE,
		Lhs: make([]ast.Expr, len(n.exprs)),
		Rhs: make([]ast.Expr, len(n.exprs)),
	}
	n.fwdStmts = outStmts.newStmt()
	for i, x := range n.exprs {
		var ok bool
		out.Rhs[i], ok = buildSingleForward(n.fwdStmts, x)
		if !ok {
			return false
		}
		out.Rhs[i] = special.CastIfRequired(out.Rhs[i], n.irnode.List[i].Type())
	}
	for i, x := range n.exprs {
		name := n.irnode.List[i].NameDef().Name
		uname := &ast.Ident{Name: n.graph.unames.Name(name)}
		out.Lhs[i] = uname
		assigned := &assignedExpr{
			expr: x,
			typ:  n.irnode.List[i].Type(),
			name: name,
			fwd:  uname,
		}
		outStmts.setIdentExpr(name, assigned)
		outStmts.assigned = append(outStmts.assigned, assigned)
	}
	outStmts.append(out)
	return true
}
