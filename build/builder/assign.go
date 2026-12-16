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

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/src/gx/ast"
)

type (
	assignable interface {
		buildStorage(scope resolveScope, typ ir.Type) (_ ir.Storage, newAssign, ok bool)
	}

	identStorage struct {
		target *ident
		tok    token.Token
	}
)

var _ assignable = (*identStorage)(nil)

// findIdentStorage returns the storage of el, the element bound to the target
// name. It reports an error if that storage is a type, for example a generic
// type parameter: a value cannot be assigned to a type.
func (asg *identStorage) findIdentStorage(rscope resolveScope, el ir.Element) (ir.Storage, bool) {
	name := asg.target.src
	storage, ok := storageFromElement(rscope, name, el)
	if !ok {
		return invalidExpr().Store(), false
	}
	if _, isType := storage.(ir.Type); isType {
		return invalidExpr().Store(), rscope.Err().Appendf(name, "cannot assign to %s", name.Name)
	}
	return storage, true
}

func (asg *identStorage) assign(rscope resolveScope, typ ir.Type) (_ ir.Storage, newName, ok bool) {
	name := asg.target.src
	el, ok := findElement(rscope, name)
	if !ok {
		return invalidExpr().Store(), false, false
	}
	storage, ok := asg.findIdentStorage(rscope, el)
	if !ok {
		return storage, false, false
	}
	if ir.IsBuiltin(storage) {
		return invalidExpr().Store(), false, rscope.Err().Appendf(asg.source(), "cannot assign to %s", name.Name)
	}
	target := storage.Type()
	if irkind.IsNumber(typ.Kind()) {
		if arrayType, isArray := nonAtomicArray(target); isArray {
			// A number assigned to an array is broadcast to all the elements of the array
			// (see castNilAndBroadcastNumber). Check that the number can be assigned to an element.
			target = arrayType.DataType()
		}
	}
	return storage, false, assignableToAt(rscope, asg.source(), typ, target)
}

func (asg *identStorage) define(rscope resolveScope, typ ir.Type) (_ ir.Storage, newName, ok bool) {
	name := asg.target.src.Name
	el, isDefined := rscope.nspace().Find(name)
	isBuiltin := false
	if isDefined {
		storage, storageOk := asg.findIdentStorage(rscope, el)
		if !storageOk {
			return storage, false, false
		}
		isBuiltin = ir.IsBuiltin(storage)
	}
	if isBuiltin {
		// Defining a builtin: although the name is already defined,
		// it does not count. For example: true := 3
		isDefined = false
	}
	if irkind.IsNumber(typ.Kind()) {
		typ = ir.DefaultNumberType(typ.Kind())
	}
	assignOk := true
	if el != nil && !isBuiltin {
		// Check the type if the variable has already been defined, except if that is a builtin.
		assignOk = assignableToAt(rscope, asg.source(), typ, el.Type())
	}
	ext := &ir.LocalVarStorage{Src: asg.target.src, Typ: typ}
	if !ir.ValidName(name) {
		return ext, !isDefined, assignOk
	}
	return ext, !isDefined, assignOk
}

func (asg *identStorage) anonymousStorage(rscope resolveScope, typ ir.Type) (_ ir.Storage, newName, ok bool) {
	if irkind.IsNumber(typ.Kind()) {
		typ = ir.DefaultNumberType(typ.Kind())
	}
	return &ir.LocalVarStorage{
		Src: asg.target.src,
		Typ: typ,
	}, false, true
}

func (asg *identStorage) buildStorage(rscope resolveScope, typ ir.Type) (_ ir.Storage, newName, ok bool) {
	if !ir.ValidIdent(asg.target.src) || !ir.IsValid(typ) {
		return asg.anonymousStorage(rscope, typ)
	}
	if asg.tok == token.ASSIGN {
		return asg.assign(rscope, typ)
	}
	return asg.define(rscope, typ)
}

func (asg *identStorage) source() ast.Node {
	return asg.target.source()
}

type selectorStorage struct {
	target *selectorExpr
}

var _ assignable = (*selectorStorage)(nil)

func (asg *selectorStorage) source() ast.Node {
	return asg.target.source()
}

func (asg *selectorStorage) buildStorage(scope resolveScope, typ ir.Type) (_ ir.Storage, newName, ok bool) {
	ext := &ir.StructFieldStorage{}
	ext.Sel, ok = asg.target.buildSelectorExpr(scope)
	if !ok {
		return ext, false, false
	}
	if ext.Sel.Type().Kind() == irkind.Func {
		return ext, false, scope.Err().Appendf(asg.source(), "cannot assign to method %s", ext.Sel.Stor.NameDef().Name)
	}
	return ext, false, true
}

type indexStorage struct {
	target *indexExpr
}

var _ assignable = (*indexStorage)(nil)

func (asg *indexStorage) source() ast.Node {
	return asg.target.source()
}

func (asg *indexStorage) buildStorage(scope resolveScope, typ ir.Type) (_ ir.Storage, newName, ok bool) {
	ext := &ir.IndexStorage{}
	if typ.Kind() == irkind.Invalid {
		return ext, false, false
	}
	indexExpr, ok := asg.target.buildExpr(scope)
	if !ok {
		return ext, false, false
	}
	ext.Index, ok = indexExpr.(*ir.IndexExpr)
	if !ok {
		return ext, false, scope.Err().Appendf(asg.source(), "cannot assign to %s", indexExpr.Type().Kind().String())
	}
	return ext, false, true
}

type assignment struct {
	target assignable
	expr   exprNode
}

type assignExprStmt struct {
	src *ast.AssignStmt

	assigns []*assignment
}

func processRightExprs(pscope procScope, stmt *ast.AssignStmt) ([]exprNode, bool) {
	rhsExprs := make([]exprNode, len(stmt.Rhs))
	ok := true
	for i, expr := range stmt.Rhs {
		var eOk bool
		if einsumCall := toEinsumCall(expr); einsumCall != nil {
			rhsExprs[i], eOk = processEinsumExpr(pscope, stmt.Lhs[i], einsumCall)
		} else {
			rhsExprs[i], eOk = processExpr(pscope, expr)
		}
		ok = ok && eOk
	}
	return rhsExprs, ok
}

func processOpAssignStmt(pscope procScope, stmt *ast.AssignStmt) (stmtNode, bool) {
	if len(stmt.Lhs) > 1 {
		pscope.Err().Appendf(stmt, "unexpected %s, expected := or = or comma", stmt.Tok)
		return nil, false
	}
	if len(stmt.Rhs) != 1 {
		pscope.Err().Appendf(stmt, "unexpected comma at end of statement")
		return nil, false
	}

	var op token.Token
	switch stmt.Tok {
	case token.ADD_ASSIGN:
		op = token.ADD
	case token.MUL_ASSIGN:
		op = token.MUL
	case token.SUB_ASSIGN:
		op = token.SUB
	case token.QUO_ASSIGN:
		op = token.QUO
	case token.REM_ASSIGN:
		op = token.REM
	case token.AND_ASSIGN:
		op = token.AND
	case token.OR_ASSIGN:
		op = token.OR
	case token.XOR_ASSIGN:
		op = token.XOR
	case token.SHL_ASSIGN:
		op = token.SHL
	case token.SHR_ASSIGN:
		op = token.SHR
	default:
		return nil, pscope.Err().Appendf(stmt, "%s not supported in assignment", stmt.Tok)
	}

	target, targetOk := leftExprToTarget(pscope, stmt, stmt.Lhs[0], make(map[string]bool))
	expr, exprOk := processBinaryExpr(pscope, &ast.BinaryExpr{
		X:     stmt.Lhs[0],
		Y:     stmt.Rhs[0],
		OpPos: stmt.TokPos,
		Op:    op,
	})
	n := assignExprStmt{
		src:     stmt,
		assigns: []*assignment{&assignment{target: target, expr: expr}},
	}
	return &n, targetOk && exprOk
}

func processAssign(pscope procScope, stmt *ast.AssignStmt) (stmtNode, bool) {
	if stmt.Tok != token.ASSIGN && stmt.Tok != token.DEFINE {
		return processOpAssignStmt(pscope, stmt)
	}

	rhsExprs, ok := processRightExprs(pscope, stmt)
	if !ok {
		return nil, false
	}
	if len(stmt.Lhs) == 1 || len(stmt.Rhs) > 1 {
		return processAssignStmt(pscope, stmt, rhsExprs)
	}
	// We have multiple elements on the left and only one on the right.
	// We check that we call a function (and it is not a type cast) on the right
	// to expand the function return tuple.
	call, ok := rhsExprs[0].(*callExpr)
	if ok {
		return processAssignCall(pscope, stmt, call)
	}
	return processAssignStmt(pscope, stmt, rhsExprs)
}

func leftExprToTarget(pscope procScope, stmt *ast.AssignStmt, expr ast.Expr, done map[string]bool) (assignable, bool) {
	ok := true
	switch exprT := expr.(type) {
	case *ast.Ident:
		if done[exprT.Name] {
			ok = pscope.Err().Appendf(exprT, "%s repeated on left side of %s", exprT.Name, stmt.Tok.String())
		}
		if ir.ValidIdent(exprT) {
			done[exprT.Name] = true
		}
		identExpr, identExprOk := processIdent(pscope, exprT)
		return &identStorage{target: identExpr, tok: stmt.Tok}, identExprOk && ok
	case *ast.SelectorExpr:
		target := &selectorStorage{}
		var exprOk bool
		target.target, exprOk = processSelectorExpr(pscope, exprT)
		if stmt.Tok == token.DEFINE {
			ok = pscope.Err().Appendf(exprT, "non-name %s on left side of :=", target.target.String())
		}
		return target, ok && exprOk
	case *ast.CompositeLit:
		return leftExprToTarget(pscope, stmt, exprT.Type, done)
	case *ast.IndexExpr:
		target := &indexStorage{}
		var exprOk bool
		target.target, exprOk = processIndexExpr(pscope, exprT)
		if stmt.Tok == token.DEFINE {
			ok = pscope.Err().Appendf(exprT, "non-name %s on left side of :=", target.target.String())
		}
		return target, ok && exprOk
	default:
		return nil, pscope.Err().Appendf(expr, "non-name on left side of %s", stmt.Tok)
	}
}

func leftToTargets(pscope procScope, stmt *ast.AssignStmt) ([]assignable, bool) {
	targets := make([]assignable, len(stmt.Lhs))
	done := make(map[string]bool)
	ok := true
	for i, expr := range stmt.Lhs {
		var exprOk bool
		targets[i], exprOk = leftExprToTarget(pscope, stmt, expr, done)
		ok = ok && exprOk
	}
	return targets, ok
}

func processAssignStmt(pscope procScope, src *ast.AssignStmt, rhsExprs []exprNode) (stmtNode, bool) {
	n := assignExprStmt{src: src}
	lenLeft := len(src.Lhs)
	lenRight := len(rhsExprs)
	equalOk := true
	if lenLeft != lenRight {
		equalOk = pscope.Err().Appendf(src, "assignment mismatch: %d variable(s) but %d value(s)", lenLeft, lenRight)
	}
	total := min(lenLeft, lenRight)
	targets, targetsOk := leftToTargets(pscope, src)
	n.assigns = make([]*assignment, total)
	for i := range total {
		n.assigns[i] = &assignment{
			target: targets[i],
			expr:   rhsExprs[i],
		}
	}
	return &n, equalOk && targetsOk
}

func checkNewVariables(scope resolveScope, stmt *ast.AssignStmt, newVariables bool) bool {
	if !newVariables && stmt.Tok == token.DEFINE {
		return scope.Err().Appendf(stmt, "no new variables on left side of :=")
	}
	return true
}

func buildAssignExpr(rscope localScope, asgm *assignment) (*ir.AssignExpr, bool, bool) {
	ext := &ir.AssignExpr{}
	var exprOk bool
	ext.X, exprOk = buildExpr(rscope, asgm.expr)
	if exprOk {
		exprOk = checkSingleValue(rscope, asgm.expr.source(), ext.X)
	}
	if !exprOk {
		ext.X = invalidExpr()
	}
	var newAsgm, targetOk bool
	ext.Storage, newAsgm, targetOk = asgm.target.buildStorage(rscope, ext.X.Type())
	if !targetOk {
		return ext, false, false
	}
	ext.X, exprOk = castNilAndBroadcastNumber(rscope, ext.X, ext.Storage.Type())
	// Only check if the value can be assigned to the storage if the cast succeeded
	// (an error has already been reported otherwise) and if the type of the storage
	// is known (e.g. a structure indexed by a field path has an unknown type).
	assignOk := exprOk
	if exprOk && ext.Storage.Type().Kind() != irkind.Unknown {
		assignOk = assignableToAt(rscope, asgm.expr.source(), ext.X.Type(), ext.Storage.Type())
	}
	definedOk := defineStoreWithValue(rscope, ext, ext.X)
	return ext, newAsgm, exprOk && targetOk && definedOk && assignOk
}

func (n *assignExprStmt) buildStmt(scope stmtResolveScope) (ir.Stmt, bool, bool) {
	ext := &ir.AssignExprStmt{Src: n.src, List: make([]*ir.AssignExpr, len(n.assigns))}
	ok := true
	newVariables := false
	for i, asgm := range n.assigns {
		var asgmNew, asgmOk bool
		ext.List[i], asgmNew, asgmOk = buildAssignExpr(scope, asgm)
		newVariables = newVariables || asgmNew
		ok = ok && asgmOk
	}
	return ext, false, ok && checkNewVariables(scope, n.src, newVariables)
}

func (n *assignExprStmt) source() ast.Node {
	return n.src
}

// assignCallStmt is a statement assigning the results of a function call to one or more variables.
type assignCallStmt struct {
	src     *ast.AssignStmt
	call    exprNode
	targets []assignable
}

func processAssignCall(pscope procScope, src *ast.AssignStmt, call *callExpr) (stmtNode, bool) {
	targets, ok := leftToTargets(pscope, src)
	return &assignCallStmt{
		src:     src,
		call:    call,
		targets: targets,
	}, ok
}
func (n *assignCallStmt) defineLeftAsInvalid(rscope stmtResolveScope) bool {
	for _, target := range n.targets {
		storage, _, _ := target.buildStorage(rscope, invalidExpr().Type())
		defineStoreWithValue(rscope, storage, invalidExpr())
	}
	return false
}

func (n *assignCallStmt) buildStmt(rscope stmtResolveScope) (ir.Stmt, bool, bool) {
	ext := &ir.AssignCallStmt{Src: n.src}
	var callOk bool
	ext.Call, callOk = buildCall(rscope, n.call)
	lenTargets := len(n.targets)
	var funType *ir.FuncType
	if callOk {
		funType = ext.Call.FuncCall().Callee.FuncType()
	} else {
		return ext, false, n.defineLeftAsInvalid(rscope)
	}
	lenCallResults := funType.Results.Len()
	if lenTargets != funType.Results.Len() {
		return ext, false, rscope.Err().Appendf(n.source(), "assignment mismatch: %d variable(s) but %s returns %d values", lenTargets, ext.Call.SourceString(rscope.fileScope().File()), lenCallResults)
	}
	ext.List = make([]*ir.AssignCallResult, lenCallResults)
	storages := make([]ir.Storage, lenCallResults)
	total := min(lenTargets, lenCallResults)
	ok := true
	newVariables := false
	results := funType.Results.Fields()
	for i := range total {
		storage, asgmNew, asgmOk := n.targets[i].buildStorage(rscope, results[i].Type())
		ok = ok && asgmOk
		if !asgmOk {
			continue
		}
		res := &ir.AssignCallResult{
			Storage:     storage,
			Call:        ext.Call,
			ResultIndex: i,
		}
		ext.List[i] = res
		storages[i] = res
		newVariables = newVariables || asgmNew
	}
	if !defineStoresFromCall(rscope, ext.Node(), ext.Call, storages) {
		ok = false
	}
	return ext, false, ok && callOk && checkNewVariables(rscope, n.src, newVariables)
}

// Pos returns the position of the statement in the file.
func (n *assignCallStmt) source() ast.Node {
	return n.src
}
