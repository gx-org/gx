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
	"slices"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/src/gx/ast"
	"github.com/gx-org/gx/stdlib/math/grad/special"
)

type (
	expr interface {
		source() ast.Node
		forwardValue() (*special.Expr, bool)
		buildForward(astmts *fwdStmts) ([]ast.Expr, bool)
		buildBackward(bckstmts *astOutAll, bck *special.Expr) bool
		activeLeaves() leafSet
		dependsOnExact(bckstmts *astOutAll) bool
		fieldPath() []*ir.Field
		String() string
	}
)

func (p *processor) processExpr(isrc ir.Expr) (expr, bool) {
	if !ir.IsValid(isrc.Type()) {
		// Invalid type: abort and an error should already has been reported.
		return nil, false
	}
	switch isrcT := isrc.(type) {
	case *ir.ArrayLitExpr:
		return p.processArrayLitExpr(isrcT)
	case *ir.StructLitExpr:
		return p.processStructLitExpr(isrcT)
	case *ir.UnaryExpr:
		return p.processUnaryExpr(isrcT)
	case *ir.BinaryExpr:
		return p.processBinaryExpr(isrcT)
	case *ir.CastExpr:
		return p.processCastExpr(isrcT)
	case *ir.NumberCastExpr:
		return p.processNumberCastExpr(isrcT)
	case *ir.Ident:
		return p.processIdent(isrcT)
	case *ir.FuncCallExpr:
		return p.processFuncCallExpr(isrcT)
	case *ir.ParenExpr:
		return p.processParenExpr(isrcT)
	case *ir.SelectorExpr:
		return p.processSelectorExpr(isrcT)
	default:
		return nil, p.fetcher.Err().Appendf(isrc.Node(), "%T not supported", isrcT)
	}
}

func buildSingleForward(astmts *fwdStmts, node expr) (ast.Expr, bool) {
	exprs, ok := node.buildForward(astmts)
	if !ok {
		return nil, false
	}
	if len(exprs) != 1 {
		return nil, astmts.err().Appendf(node.source(), "%T returns multiple forward expressions in  single-value context", node)
	}
	return exprs[0], true
}

func buildBackward(bckstmts *astOutAll, bck *special.Expr, x expr) bool {
	if bck == nil || bck.IsZero() || !bckstmts.dependsOn(x) {
		return true
	}
	return x.buildBackward(bckstmts, bck)
}

type funcCallExpr struct {
	node[*ir.FuncCallExpr]
	method *ast.Ident
	args   []expr

	fwds []*ast.Ident
	vjps []string
}

func (p *processor) processFuncCallExpr(isrc *ir.FuncCallExpr) (*funcCallExpr, bool) {
	recv, method, ok := p.processReceiver(isrc)
	if !ok {
		return nil, false
	}
	var args []expr
	if recv != nil {
		args = append(args, recv)
	}
	for _, arg := range isrc.Args {
		argExpr, ok := p.processExpr(arg)
		if !ok {
			return nil, false
		}
		args = append(args, argExpr)
	}
	return &funcCallExpr{
		node:   newNode[*ir.FuncCallExpr](p, isrc),
		method: method,
		args:   args,
	}, true
}

func (p *processor) processReceiver(isrc *ir.FuncCallExpr) (expr, *ast.Ident, bool) {
	if isrc.Callee.FuncType().ReceiverField() == nil {
		return nil, nil, true
	}
	fn, _ := splitTypeArgs(isrc.Callee)
	sel, ok := fn.(*ir.SelectorExpr)
	if !ok {
		return nil, nil, p.fetcher.Err().AppendInternalf(isrc.Node(), "callee %T is a method without selector", fn)
	}
	recv, ok := p.processExpr(sel.X)
	if !ok {
		return nil, nil, false
	}
	return recv, sel.Src.Sel, true
}

// splitTypeArgs splits an expression referencing a function into
// the expression referencing the generic function and
// the type arguments explicitly used to specialise that function.
// For example, given F[6][3] (or F[6, 3]), splitTypeArgs returns F and [6, 3].
func splitTypeArgs(x ir.Expr) (ir.Expr, []ast.Expr) {
	switch xT := x.(type) {
	case *ir.FuncValExpr:
		return splitTypeArgs(xT.X())
	case *ir.SpecTypeExpr:
		fn, typeArgs := splitTypeArgs(xT.X)
		return fn, append(typeArgs, xT.Index.Expr())
	case *ir.ParenExpr:
		return splitTypeArgs(xT.X)
	default:
		return x, nil
	}
}

func (n *funcCallExpr) vjpFunc(astmts *fwdStmts, recvFwd ast.Expr) (string, ast.Expr, bool) {
	src, ok := n.irnode.Callee.(*ir.FuncValExpr)
	if !ok {
		return "", nil, astmts.err().AppendInternalf(n.irnode.Node(), "callee type %T not supported", n.irnode.Callee)
	}
	name := "Fun"
	if pkgFunc, ok := src.Func().(ir.PkgFunc); ok {
		name = pkgFunc.Name()
	}
	macro := n.graph.macro.From()
	// The macro builds the VJP of the generic function: the type arguments of its argument are ignored.
	// Explicit type arguments are applied to the function returned by the macro instead
	// (e.g. F[6](x) becomes grad.Reverse(F)[6](x)) so that type parameters that cannot be
	// inferred from the call arguments are still specified.
	fn, typeArgs := splitTypeArgs(src)
	fnAST := fn.Expr()
	if recvFwd != nil {
		fnAST = &ast.SelectorExpr{
			X:   recvFwd,
			Sel: n.method,
		}
	}
	var vjpFun ast.Expr = &ast.Ident{Name: macro.Name()}
	if gradIdent := n.graph.EnsureImport(macro.File().Package.Path()); gradIdent != "" {
		vjpFun = &ast.SelectorExpr{
			X:   &ast.Ident{Name: gradIdent},
			Sel: &ast.Ident{Name: macro.Name()},
		}
	}
	var vjp ast.Expr = &ast.CallExpr{
		Fun:  vjpFun,
		Args: []ast.Expr{fnAST},
	}
	for _, typeArg := range typeArgs {
		vjp = &ast.IndexExpr{X: vjp, Index: typeArg}
	}
	return name, vjp, true
}

func (n *funcCallExpr) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	ftype := n.irnode.Callee.FuncType()
	if len(n.args) == 0 {
		n.fwds = astmts.assignExprs(n.id, []ast.Expr{n.irnode.Src}, ftype.Results.Len(), "")
		return toExprs(n.fwds), true
	}
	args := make([]ast.Expr, len(n.args))
	for i, argI := range n.args {
		var ok bool
		args[i], ok = buildSingleForward(astmts, argI)
		if !ok {
			return nil, false
		}
	}
	var recvFwd ast.Expr
	if n.method != nil {
		recvFwd = args[0]
		args = args[1:]
	}
	fnName, buildVJPCall, ok := n.vjpFunc(astmts, recvFwd)
	if !ok {
		return nil, false
	}
	call := &ast.CallExpr{
		Fun:  buildVJPCall,
		Args: args,
	}
	n.fwds, n.vjps = astmts.assignFuncCall(n.id, ftype, fnName, call)
	return toExprs(n.fwds), true
}

func (n *funcCallExpr) forwardValue() (*special.Expr, bool) {
	if len(n.fwds) < 1 {
		return nil, n.err().Appendf(n.irnode.Src, "%s used as value", n.irnode.Callee.SourceString(n.file()))
	}
	if len(n.fwds) > 1 {
		return nil, n.err().Appendf(n.irnode.Src, "multiple-value %s in single-value context", n.irnode.Callee.SourceString(n.file()))
	}
	return special.New(n.fwds[0]), true
}

func (n *funcCallExpr) activeLeaves() leafSet {
	if special.IsBoolType(n.irnode.Type()) {
		return nil
	}
	return n.activeCache.getOrCompute(func() leafSet {
		var leaves leafSet
		for _, arg := range n.args {
			leaves = leaves.union(arg.activeLeaves())
		}
		return leaves
	})
}

func (n *funcCallExpr) dependsOnExact(bckstmts *astOutAll) bool {
	if special.IsBoolType(n.irnode.Type()) {
		return false
	}
	for _, arg := range n.args {
		if arg.dependsOnExact(bckstmts) {
			return true
		}
	}
	return false
}

func (n *funcCallExpr) fieldPath() []*ir.Field {
	return nil
}

func paramSuffix(n int, name *ast.Ident) string {
	if name == nil {
		return fmt.Sprintf("Arg%d", n)
	}
	return name.Name
}

func (n *funcCallExpr) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	ftype := n.irnode.Callee.FuncType()
	calleeParams := append(ftype.Receiver.Fields(), ftype.Params.Fields()...)
	backwardIdents := make([]*special.Expr, len(calleeParams))
	for i, calleeParam := range calleeParams {
		if !bckstmts.dependsOn(n.args[i]) {
			continue
		}
		vjpCall := &ast.CallExpr{
			Fun:  &ast.Ident{Name: n.vjps[i]},
			Args: []ast.Expr{bck.AST()},
		}
		bckSuffix := ""
		if len(calleeParams) > 1 {
			bckSuffix = paramSuffix(i, calleeParam.Name)
		}
		bckIdent := bckstmts.assignExprs(n.id, []ast.Expr{vjpCall}, 1, bckSuffix)
		backwardIdents[i] = special.New(bckIdent[0])
	}
	bckstmts.callTraceSpecials(backwardIdents)
	for i := len(n.args) - 1; i >= 0; i-- {
		if !buildBackward(bckstmts, backwardIdents[i], n.args[i]) {
			return false
		}
	}
	return true
}

type unaryExpr struct {
	node[*ir.UnaryExpr]
	x expr

	fwd *ast.Ident
}

func (p *processor) processUnaryExpr(isrc *ir.UnaryExpr) (*unaryExpr, bool) {
	x, ok := p.processExpr(isrc.X)
	return &unaryExpr{
		node: newNode[*ir.UnaryExpr](p, isrc),
		x:    x,
	}, ok
}

func (n *unaryExpr) activeLeaves() leafSet {
	if special.IsBoolType(n.irnode.Type()) {
		return nil
	}
	return n.activeCache.getOrCompute(func() leafSet {
		return n.x.activeLeaves()
	})
}

func (n *unaryExpr) dependsOnExact(bckstmts *astOutAll) bool {
	if special.IsBoolType(n.irnode.Type()) {
		return false
	}
	return n.x.dependsOnExact(bckstmts)
}

func (n *unaryExpr) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	x, ok := buildSingleForward(astmts, n.x)
	if !ok {
		return nil, false
	}
	n.fwd = astmts.assignExpr(n.id, &ast.UnaryExpr{
		Op: n.irnode.Src.Op,
		X:  x,
	})
	return []ast.Expr{n.fwd}, true
}

func (n *unaryExpr) forwardValue() (*special.Expr, bool) {
	return special.New(n.fwd), true
}

func (n *unaryExpr) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	var xbck *special.Expr
	switch n.irnode.Src.Op {
	case token.SUB:
		xbck = special.UnarySub(bck)
	default:
		return bckstmts.err().Appendf(n.irnode.Src, "gradient of unary operator %s not supported", n.irnode.Src.Op)
	}
	xbck = bckstmts.assignSpecialExpr(n.id, xbck)
	return buildBackward(bckstmts, xbck, n.x)
}

func (n *unaryExpr) fieldPath() []*ir.Field {
	return nil
}

type binaryExpr struct {
	node[*ir.BinaryExpr]
	x expr
	y expr

	fwd *ast.Ident
}

func (p *processor) processBinaryExpr(isrc *ir.BinaryExpr) (*binaryExpr, bool) {
	x, xOk := p.processExpr(isrc.X)
	y, yOk := p.processExpr(isrc.Y)
	return &binaryExpr{
		node: newNode[*ir.BinaryExpr](p, isrc),
		x:    x,
		y:    y,
	}, xOk && yOk
}

func (n *binaryExpr) activeLeaves() leafSet {
	if special.IsBoolType(n.irnode.Type()) {
		return nil
	}
	return n.activeCache.getOrCompute(func() leafSet {
		return n.x.activeLeaves().union(n.y.activeLeaves())
	})
}

func (n *binaryExpr) dependsOnExact(bckstmts *astOutAll) bool {
	if special.IsBoolType(n.irnode.Type()) {
		return false
	}
	return n.x.dependsOnExact(bckstmts) || n.y.dependsOnExact(bckstmts)
}

func (n *binaryExpr) fieldPath() []*ir.Field {
	return nil
}

func (n *binaryExpr) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	x, xOk := buildSingleForward(astmts, n.x)
	y, yOk := buildSingleForward(astmts, n.y)
	if !xOk || !yOk {
		return nil, false
	}
	n.fwd = astmts.assignExpr(n.id, &ast.BinaryExpr{
		Op: n.irnode.Src.Op,
		X:  x,
		Y:  y,
	})
	return []ast.Expr{n.fwd}, true
}

func (n *binaryExpr) forwardValue() (*special.Expr, bool) {
	return special.New(n.fwd), true
}

func (n *binaryExpr) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	x, xOk := n.x.forwardValue()
	y, yOk := n.y.forwardValue()
	if !xOk || !yOk {
		return false
	}
	var xres, yres *special.Expr
	switch n.irnode.Src.Op {
	case token.ADD:
		xres = bck
		yres = bck
	case token.SUB:
		xres = bck
		yres = special.UnarySub(bck)
	case token.MUL:
		xres = special.Mul(bck, y)
		yres = special.Mul(x, bck)
	case token.QUO:
		xres = special.Quo(bck, y)
		yres = special.Quo(
			special.UnarySub(special.Mul(x, bck)),
			special.Mul(y, y),
		)
	default:
		return bckstmts.err().Appendf(n.irnode.Src, "gradient of binary operator %s not supported", n.irnode.Src.Op)
	}
	if !buildBinaryOperandBackward(bckstmts, n, bck, n.y, n.irnode.Y.Type(), yres, "y") {
		return false
	}
	return buildBinaryOperandBackward(bckstmts, n, bck, n.x, n.irnode.X.Type(), xres, "x")
}

func buildBinaryOperandBackward(
	bckstmts *astOutAll,
	parent *binaryExpr,
	bck *special.Expr,
	child expr,
	operandType ir.Type,
	cotangent *special.Expr,
	suffix string,
) bool {
	if bckstmts.dependsOn(child) {
		cotangent = bckstmts.reduceScalarCotangent(cotangent, operandType, parent.irnode.Type())
		if cotangent != bck {
			cotangent = bckstmts.assignSpecialExprSuffix(parent.id, cotangent, suffix)
		}
	}
	return buildBackward(bckstmts, cotangent, child)
}

type castExpr struct {
	node[*ir.CastExpr]
	x expr

	fwd *ast.Ident
}

func (p *processor) processCastExpr(isrc *ir.CastExpr) (*castExpr, bool) {
	x, ok := p.processExpr(isrc.X)
	return &castExpr{
		node: newNode[*ir.CastExpr](p, isrc),
		x:    x,
	}, ok
}

func (n *castExpr) activeLeaves() leafSet {
	if special.IsBoolType(n.irnode.Typ) {
		return nil
	}
	return n.activeCache.getOrCompute(func() leafSet {
		return n.x.activeLeaves()
	})
}

func (n *castExpr) dependsOnExact(bckstmts *astOutAll) bool {
	if special.IsBoolType(n.irnode.Typ) {
		return false
	}
	return n.x.dependsOnExact(bckstmts)
}

func (n *castExpr) fieldPath() []*ir.Field {
	return nil
}

func (n *castExpr) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	x, ok := buildSingleForward(astmts, n.x)
	if !ok {
		return nil, false
	}
	n.fwd = astmts.assignExpr(n.id, special.Cast(x, n.irnode.Typ))
	return []ast.Expr{n.fwd}, true
}

func (n *castExpr) forwardValue() (*special.Expr, bool) {
	return special.New(n.fwd), true
}

func (n *castExpr) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	reduced := bckstmts.reduceScalarCotangent(bck, n.irnode.X.Type(), n.irnode.Type())
	xbck := reduced.Cast(n.irnode.X.Type())
	xbck = bckstmts.assignSpecialExpr(n.id, xbck)
	return buildBackward(bckstmts, xbck, n.x)
}

func isScalarType(typ ir.Type) bool {
	arr := ir.ToArrayType(typ)
	return arr != nil && arr.Rank().IsAtomic()
}

func isNonScalarArrayType(typ ir.Type) bool {
	arr := ir.ToArrayType(typ)
	return arr != nil && !arr.Rank().IsAtomic()
}

func (bckstmts *astOutAll) reduceScalarCotangent(cotangent *special.Expr, operandType, resultType ir.Type) *special.Expr {
	if cotangent.IsZero() || !isScalarType(operandType) || !isNonScalarArrayType(resultType) {
		return cotangent
	}
	if _, isNamed := resultType.(*ir.NamedType); isNamed {
		cotangent = cotangent.RemoveParen().Cast(ir.ToArrayType(resultType))
	}
	return bckstmts.graph.sumAllExpr(cotangent)
}

func (g *Graph) pkgFuncExpr(pkgPath, name string) ast.Expr {
	ident := g.EnsureImport(pkgPath)
	if ident == "" {
		return &ast.Ident{Name: name}
	}
	return &ast.SelectorExpr{
		X:   &ast.Ident{Name: ident},
		Sel: &ast.Ident{Name: name},
	}
}

func (g *Graph) sumAllExpr(cotangent *special.Expr) *special.Expr {
	return special.New(&ast.CallExpr{
		Fun:  g.pkgFuncExpr("num", "SumAll"),
		Args: []ast.Expr{cotangent.RemoveParen().AST()},
	})
}

type numberCastExpr struct {
	node[*ir.NumberCastExpr]
}

func (p *processor) processNumberCastExpr(isrc *ir.NumberCastExpr) (*numberCastExpr, bool) {
	return &numberCastExpr{
		node: newNodeNoID[*ir.NumberCastExpr](p, isrc),
	}, true
}

func (n *numberCastExpr) activeLeaves() leafSet {
	return nil
}

func (n *numberCastExpr) dependsOnExact(bckstmts *astOutAll) bool {
	return false
}

func (n *numberCastExpr) fieldPath() []*ir.Field {
	return nil
}

func (n *numberCastExpr) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	return []ast.Expr{n.irnode.X.Expr()}, true
}

func (n *numberCastExpr) forwardValue() (*special.Expr, bool) {
	return special.NewFromIR(n.irnode.X), true
}

func (n *numberCastExpr) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	return true
}

type constRef struct {
	node[ir.Expr]
}

func (n *constRef) activeLeaves() leafSet {
	return nil
}

func (n *constRef) dependsOnExact(bckstmts *astOutAll) bool {
	return false
}

func (n *constRef) fieldPath() []*ir.Field {
	return nil
}

func (n *constRef) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	return []ast.Expr{n.irnode.Refer(astmts.graph.fn.File())}, true
}

func (n *constRef) forwardValue() (*special.Expr, bool) {
	return special.New(n.irnode.Refer(n.graph.fn.File())), true
}

func (n *constRef) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	return true
}

type fieldRef struct {
	*ident
	field *ir.Field
}

func (n *fieldRef) activeLeaves() leafSet {
	if special.IsBoolType(n.field.Type()) {
		return nil
	}
	return n.graph.leavesForPath(n.fieldPath())
}

func (n *fieldRef) dependsOnExact(bckstmts *astOutAll) bool {
	if special.IsBoolType(n.field.Type()) {
		return false
	}
	return bckstmts.matchesExact(n.fieldPath())
}

func (n *fieldRef) fieldPath() []*ir.Field {
	return []*ir.Field{n.field}
}

func (n *fieldRef) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	return []ast.Expr{n.field.Name}, true
}

func (n *fieldRef) forwardValue() (*special.Expr, bool) {
	return special.New(n.field.Name), true
}

func (n *fieldRef) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	if special.IsBoolType(n.field.Type()) {
		return true
	}
	bckstmts.addParamGrad(n.fieldPath(), bck)
	return true
}

type ident struct {
	node[*ir.Ident]

	fwd expr
}

// isStaticVar reports whether vr is a package level static variable rather
// than a local variable declaration, which also uses *ir.VarExpr.
func isStaticVar(vr *ir.VarExpr) bool {
	if vr == nil || vr.Decl == nil || vr.Decl.FFile == nil || vr.Decl.FFile.Package == nil || vr.Decl.FFile.Package.Decls == nil {
		return false
	}
	return slices.Contains(vr.Decl.FFile.Package.Decls.Vars, vr.Decl)
}

func isConstStorage(stor ir.Storage) bool {
	switch s := stor.(type) {
	case *ir.ConstExpr:
		return true
	case *ir.VarExpr:
		return isStaticVar(s)
	default:
		return false
	}
}

func (p *processor) processIdent(isrc *ir.Ident) (expr, bool) {
	if isConstStorage(isrc.Stor) {
		return &constRef{
			node: newNodeNoID[ir.Expr](p, isrc),
		}, true
	}
	return &ident{
		node: newNodeNoID[*ir.Ident](p, isrc),
	}, true
}

func (n *ident) activeLeaves() leafSet {
	return n.activeCache.getOrCompute(func() leafSet {
		return n.fwd.activeLeaves()
	})
}

func (n *ident) dependsOnExact(bckstmts *astOutAll) bool {
	return n.fwd.dependsOnExact(bckstmts)
}

func (n *ident) fieldPath() []*ir.Field {
	return n.fwd.fieldPath()
}

func (n *ident) buildForwardForField(astmts *fwdStmts) (expr, bool) {
	fieldStorage, isField := n.irnode.Stor.(*ir.FieldStorage)
	if !isField {
		return nil, n.err().Appendf(n.irnode.Src, "identifier node %s has not been registered in the reverse graph and is not a field", n.irnode.Src.Name)
	}
	return &fieldRef{
		ident: n,
		field: fieldStorage.Field,
	}, true
}

func (n *ident) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	var found bool
	n.fwd, found = astmts.idents.Find(n.irnode.Src.Name)
	if !found {
		var ok bool
		n.fwd, ok = n.buildForwardForField(astmts)
		if !ok {
			return nil, false
		}
	}
	return n.fwd.buildForward(astmts)
}

func (n *ident) forwardValue() (*special.Expr, bool) {
	return n.fwd.forwardValue()
}

func (n *ident) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	return buildBackward(bckstmts, bck, n.fwd)
}

type parenExpr struct {
	node[*ir.ParenExpr]
	x   expr
	fwd ast.Expr
}

func (p *processor) processParenExpr(isrc *ir.ParenExpr) (*parenExpr, bool) {
	x, ok := p.processExpr(isrc.X)
	return &parenExpr{
		node: newNodeNoID[*ir.ParenExpr](p, isrc),
		x:    x,
	}, ok
}

func (n *parenExpr) activeLeaves() leafSet {
	return n.activeCache.getOrCompute(func() leafSet {
		return n.x.activeLeaves()
	})
}

func (n *parenExpr) dependsOnExact(bckstmts *astOutAll) bool {
	return n.x.dependsOnExact(bckstmts)
}

func (n *parenExpr) fieldPath() []*ir.Field {
	return n.x.fieldPath()
}

func (n *parenExpr) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	var ok bool
	n.fwd, ok = buildSingleForward(astmts, n.x)
	return []ast.Expr{n.fwd}, ok
}

func (n *parenExpr) forwardValue() (*special.Expr, bool) {
	return special.New(n.fwd), true
}

func (n *parenExpr) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	return buildBackward(bckstmts, bck, n.x)
}

type arrayLitExpr struct {
	node[*ir.ArrayLitExpr]
	xs  []expr
	fwd ast.Expr
}

func (p *processor) processArrayLitExpr(isrc *ir.ArrayLitExpr) (*arrayLitExpr, bool) {
	xs := make([]expr, len(isrc.Elts))
	ok := true
	for i, el := range isrc.Elts {
		var elOk bool
		xs[i], elOk = p.processExpr(el)
		ok = ok && elOk
	}
	return &arrayLitExpr{
		node: newNodeNoID[*ir.ArrayLitExpr](p, isrc),
		xs:   xs,
	}, ok
}

func (n *arrayLitExpr) activeLeaves() leafSet {
	if special.IsBoolType(n.irnode.Type()) {
		return nil
	}
	return n.activeCache.getOrCompute(func() leafSet {
		var leaves leafSet
		for _, x := range n.xs {
			leaves = leaves.union(x.activeLeaves())
		}
		return leaves
	})
}

func (n *arrayLitExpr) dependsOnExact(bckstmts *astOutAll) bool {
	if special.IsBoolType(n.irnode.Type()) {
		return false
	}
	for _, x := range n.xs {
		if x.dependsOnExact(bckstmts) {
			return true
		}
	}
	return false
}

func (n *arrayLitExpr) fieldPath() []*ir.Field {
	return nil
}

func (n *arrayLitExpr) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	ok := true
	fwds := make([]ast.Expr, len(n.xs))
	for i, x := range n.xs {
		var fwdOk bool
		fwds[i], fwdOk = buildSingleForward(astmts, x)
		ok = ok && fwdOk
	}
	n.fwd = &ast.CompositeLit{
		Type: n.node.irnode.Src.Type,
		Elts: fwds,
	}
	return []ast.Expr{n.fwd}, ok
}

func (n *arrayLitExpr) forwardValue() (*special.Expr, bool) {
	return special.New(n.fwd), true
}

func (n *arrayLitExpr) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	return bckstmts.withForwardOrder(len(n.xs), func(i int) bool {
		return buildBackward(bckstmts, bck.Index(i), n.xs[i])
	})
}

type structLitExpr struct {
	node[*ir.StructLitExpr]
	fields []*ir.Field
	xs     []expr
	fwd    ast.Expr
}

func (p *processor) processStructLitExpr(isrc *ir.StructLitExpr) (*structLitExpr, bool) {
	var fields []*ir.Field
	var xs []expr
	ok := true
	for _, el := range isrc.Elts {
		if el.X == nil {
			continue
		}
		x, elOk := p.processExpr(el.X)
		ok = ok && elOk
		fields = append(fields, el.Field)
		xs = append(xs, x)
	}
	return &structLitExpr{
		node:   newNodeNoID[*ir.StructLitExpr](p, isrc),
		fields: fields,
		xs:     xs,
	}, ok
}

func (n *structLitExpr) activeLeaves() leafSet {
	return n.activeCache.getOrCompute(func() leafSet {
		var leaves leafSet
		for _, x := range n.xs {
			leaves = leaves.union(x.activeLeaves())
		}
		return leaves
	})
}

func (n *structLitExpr) dependsOnExact(bckstmts *astOutAll) bool {
	for _, x := range n.xs {
		if x.dependsOnExact(bckstmts) {
			return true
		}
	}
	return false
}

func (n *structLitExpr) fieldPath() []*ir.Field {
	return nil
}

func (n *structLitExpr) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	ok := true
	elts := make([]ast.Expr, len(n.xs))
	for i, x := range n.xs {
		val, fwdOk := buildSingleForward(astmts, x)
		ok = ok && fwdOk
		elts[i] = &ast.KeyValueExpr{Key: n.fields[i].Name, Value: val}
	}
	n.fwd = &ast.CompositeLit{
		Type: n.irnode.Src.Type,
		Elts: elts,
	}
	return []ast.Expr{n.fwd}, ok
}

func (n *structLitExpr) forwardValue() (*special.Expr, bool) {
	return special.New(n.fwd), true
}

func (n *structLitExpr) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	return bckstmts.withForwardOrder(len(n.xs), func(i int) bool {
		return buildBackward(bckstmts, bck.Select(n.fields[i].Name), n.xs[i])
	})
}

type selectorExpr struct {
	node[*ir.SelectorExpr]
	x            expr
	fieldStorage *ir.FieldStorage
	fwd          ast.SelectorExpr
}

func (p *processor) processSelectorExpr(isrc *ir.SelectorExpr) (expr, bool) {
	if isConstStorage(isrc.Store()) {
		return &constRef{
			node: newNodeNoID[ir.Expr](p, isrc),
		}, true
	}
	switch stor := isrc.Store().(type) {
	case *ir.FieldStorage:
		x, xOk := p.processExpr(isrc.X)
		return &selectorExpr{
			fwd:          *isrc.Src,
			fieldStorage: stor,
			node:         newNodeNoID[*ir.SelectorExpr](p, isrc),
			x:            x,
		}, xOk
	default:
		return nil, p.fetcher.Err().Appendf(isrc.Src, "reverse of type %T not supported", isrc.Store())
	}
}

func (n *selectorExpr) activeLeaves() leafSet {
	if special.IsBoolType(n.irnode.Type()) {
		return nil
	}
	return n.activeCache.getOrCompute(func() leafSet {
		return n.graph.leavesForPath(n.fieldPath())
	})
}

func (n *selectorExpr) dependsOnExact(bckstmts *astOutAll) bool {
	if special.IsBoolType(n.irnode.Type()) {
		return false
	}
	return bckstmts.matchesExact(n.fieldPath())
}

func (n *selectorExpr) fieldPath() []*ir.Field {
	return append(n.x.fieldPath(), n.fieldStorage.Field)
}

func (n *selectorExpr) buildForward(astmts *fwdStmts) ([]ast.Expr, bool) {
	var ok bool
	n.fwd.X, ok = buildSingleForward(astmts, n.x)
	return []ast.Expr{&n.fwd}, ok
}

func (n *selectorExpr) forwardValue() (*special.Expr, bool) {
	return special.New(&n.fwd), true
}

func (n *selectorExpr) buildBackward(bckstmts *astOutAll, bck *special.Expr) bool {
	if special.IsBoolType(n.irnode.Type()) {
		return true
	}
	bckstmts.addParamGrad(n.fieldPath(), bck)
	return true
}
