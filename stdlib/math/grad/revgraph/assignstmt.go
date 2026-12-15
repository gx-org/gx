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
	"strconv"
	"strings"

	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/base/scope"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/src/gx/format"
	"github.com/gx-org/gx/stdlib/math/grad/special"
	"github.com/gx-org/gx/stdlib/math/grad/wrt"
)

type astOutCore struct {
	graph       *Graph
	fetcher     ir.Fetcher
	uroot       string
	identToExpr *scope.RWScope[expr]
}

func (a *astOut) err() *fmterr.Appender {
	return a.fetcher.Err()
}

type astOut struct {
	*astOutCore
	stmts    []ast.Stmt
	assigned []*assignedExpr
}

func (g *Graph) newASTOut(fetcher ir.Fetcher) *astOut {
	return &astOut{
		astOutCore: &astOutCore{
			graph:       g,
			fetcher:     fetcher,
			uroot:       "fwd",
			identToExpr: scope.NewScope[expr](nil),
		},
	}
}

func (a *astOut) setIdentExpr(name string, x expr) {
	a.identToExpr.Define(name, x)
}

func (a *astOut) append(s ast.Stmt) {
	a.stmts = append(a.stmts, s)
}

func (a *astOut) assignExpr(id nodeID, expr ast.Expr) *ast.Ident {
	return a.assignExprs(id, []ast.Expr{expr}, 1, "")[0]
}

func (a *astOut) buildIdents(id nodeID, n int, suffix string) []*ast.Ident {
	idents := make([]*ast.Ident, n)
	for i := range n {
		idS := ""
		if id >= 0 {
			idS = strconv.Itoa(int(id))
		}
		var root string
		if n == 1 {
			root = fmt.Sprintf("%s%s%s", a.uroot, idS, suffix)
		} else {
			root = fmt.Sprintf("%s%sr%d%s", a.uroot, idS, i, suffix)
		}
		idents[i] = &ast.Ident{Name: a.graph.unames.Name(root)}
	}
	return idents
}

func toExprs(idents []*ast.Ident) []ast.Expr {
	exprs := make([]ast.Expr, len(idents))
	for i, ident := range idents {
		exprs[i] = ident
	}
	return exprs
}

func (a *astOut) assignExprs(id nodeID, expr []ast.Expr, n int, suffix string) []*ast.Ident {
	idents := a.buildIdents(id, n, suffix)
	a.stmts = append(a.stmts, &ast.AssignStmt{
		Tok: token.DEFINE,
		Lhs: toExprs(idents),
		Rhs: expr,
	})
	return idents
}

func (a *astOut) callTraceSpecials(exprs []*special.Expr) {
	if !traceAll {
		return
	}
	var idents []*ast.Ident
	for _, expr := range exprs {
		id, ok := expr.AST().(*ast.Ident)
		if !ok {
			continue
		}
		idents = append(idents, id)
	}
	a.callTrace(idents)
}

func (a *astOut) callTrace(idents []*ast.Ident) {
	if !traceAll {
		return
	}
	if len(idents) == 0 {
		return
	}
	var traceArgs []ast.Expr
	for _, ident := range idents {
		traceArgs = append(traceArgs,
			&ast.BasicLit{Value: strconv.Quote(ident.Name)},
			ident,
		)

	}
	a.stmts = append(a.stmts, &ast.ExprStmt{
		X: &ast.CallExpr{
			Fun:  &ast.Ident{Name: "trace"},
			Args: traceArgs,
		},
	})
}

func (a *astOut) assignFuncCall(id nodeID, ftype *ir.FuncType, calleeName string, call *ast.CallExpr) ([]*ast.Ident, []string) {
	nVals := ftype.Results.Len()
	idents := a.buildIdents(id, nVals, "")
	stmt := &ast.AssignStmt{
		Tok: token.DEFINE,
		Lhs: toExprs(idents),
		Rhs: []ast.Expr{call},
	}
	a.stmts = append(a.stmts, stmt)
	root := fmt.Sprintf("%sVJP", calleeName)
	calleeParams := append(ftype.Receiver.Fields(), ftype.Params.Fields()...)
	vjps := make([]string, len(calleeParams))
	for i, calleeParam := range calleeParams {
		vjpFuncName := root
		if len(calleeParams) > 1 {
			vjpFuncName += paramSuffix(i, calleeParam.Name)
		}
		vjps[i] = a.graph.unames.Name(vjpFuncName)
		stmt.Lhs = append(stmt.Lhs, &ast.Ident{Name: vjps[i]})
	}
	a.callTrace(idents)
	return idents, vjps
}

func (a *astOut) String() string {
	var s strings.Builder
	fset := token.NewFileSet()
	for _, stmt := range a.stmts {
		if err := format.Node(&s, fset, stmt); err != nil {
			s.WriteString(err.Error())
		}
		fmt.Fprintln(&s)
	}
	return s.String()
}

type fwdStmts struct {
	*astOut

	idents scope.Scope[expr]
}

func (a *astOut) newStmt() *fwdStmts {
	return &fwdStmts{
		astOut: a,
		idents: a.identToExpr.Collect(),
	}
}

type astOutWRT struct {
	*astOut
	wrt    wrt.WRT
	leaves leafSet
	// TODO(b/594341933): Remove exact-path matching once struct cotangents accumulate per leaf instead of re-walking per field.
	exactPath bool
	whole     *special.Expr
	adjoints  map[*assignedExpr][]*special.Expr
	depends   map[*assignedExpr]bool
}

func (a *astOutCore) newASTOutWRT(w wrt.WRT) *astOutWRT {
	var leaves leafSet
	arr, isArray := w.(*wrt.Array)
	if isArray && !special.IsBoolType(arr.Type()) {
		leaves = leafSet{arr: true}
	}
	return &astOutWRT{
		astOut: &astOut{
			astOutCore: &astOutCore{
				graph:   a.graph,
				fetcher: a.fetcher,
				uroot:   "bck",
			},
		},
		wrt:       w,
		leaves:    leaves,
		exactPath: !isArray,
		whole:     special.ZeroExpr(),
		adjoints:  make(map[*assignedExpr][]*special.Expr),
		depends:   make(map[*assignedExpr]bool),
	}
}

func (a *astOutWRT) dependsOn(x expr) bool {
	if !a.exactPath {
		return x.activeLeaves().intersects(a.leaves)
	}
	return x.dependsOn(a)
}

func (a *astOutWRT) addAdjoint(assigned *assignedExpr, expr *special.Expr) {
	a.adjoints[assigned] = append(a.adjoints[assigned], expr)
}

func (a *astOutWRT) takeAdjoint(assigned *assignedExpr) *special.Expr {
	terms := a.adjoints[assigned]
	switch len(terms) {
	case 0:
		return special.ZeroExpr()
	case 1:
		return terms[0]
	default:
		// Reverse terms pushed during right-to-left traversal so sums match forward operand order.
		ordered := make([]*special.Expr, len(terms))
		for i, t := range terms {
			ordered[len(terms)-1-i] = t
		}
		sum := special.AddForType(a.graph.fn.File(), assigned.typ, ordered...)
		return a.assignSpecialExprSuffix(-1, sum, assigned.name)
	}
}

func (a *astOutWRT) assignSpecialExpr(id nodeID, expr *special.Expr) *special.Expr {
	return a.assignSpecialExprSuffix(id, expr, "")
}

func (a *astOutWRT) assignSpecialExprSuffix(id nodeID, expr *special.Expr, suffix string) *special.Expr {
	if !expr.IsAny() {
		return expr
	}
	return special.New(a.assignExprs(id, []ast.Expr{expr.AST()}, 1, suffix)[0])
}

func (a *astOutWRT) add(xs ...*special.Expr) *special.Expr {
	return special.AddForType(a.graph.fn.File(), a.wrt.Type(), xs...)
}

type astOutWRTArray struct {
	*astOutWRT
	wrtArray *wrt.Array
}

func (a *astOutWRT) newASTOutWRTArray(param *wrt.Array) *astOutWRTArray {
	return &astOutWRTArray{
		astOutWRT: a,
		wrtArray:  param,
	}
}

type astOutWRTStruct struct {
	*astOutWRT
	wrtStruct *wrt.Struct
}

func (a *astOutWRT) newASTOutWRTStruct(param *wrt.Struct) *astOutWRTStruct {
	return &astOutWRTStruct{
		astOutWRT: a,
		wrtStruct: param,
	}
}

func (a *astOutWRTStruct) newASTOutFromField(whole *special.Expr, field *ir.Field) (*astOutWRT, error) {
	wrtField, err := a.wrtStruct.NewFromField(field)
	if err != nil {
		return nil, err
	}
	return &astOutWRT{
		astOut:    a.astOut,
		wrt:       wrtField,
		exactPath: true,
		whole:     whole.Select(field.Name),
		adjoints:  make(map[*assignedExpr][]*special.Expr),
		depends:   make(map[*assignedExpr]bool),
	}, nil
}
