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
	"fmt"

	"github.com/gx-org/gx/build/builder/irb"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/internal/interp/compeval/srcstore"
	"github.com/gx-org/gx/internal/interp/compeval/surrogates"
	"github.com/gx-org/gx/src/gx/ast"
)

type funcType struct {
	src    *ast.FuncType
	nature ir.FuncNature

	receiver *namedType

	typeParams *fieldList

	recv    *fieldList
	params  *fieldList
	results *fieldList

	varargs *varargsType

	namedResults bool
}

func indexedExprIndices(node ast.Node) []ast.Expr {
	switch expr := node.(type) {
	case *ast.IndexExpr:
		return []ast.Expr{expr.Index}
	case *ast.IndexListExpr:
		return expr.Indices
	}
	return nil
}

func processFuncType(pscope procScope, src *ast.FuncType, recv *ast.FieldList, nature ir.FuncNature) (*funcType, bool) {
	n := &funcType{
		src:    src,
		nature: nature,
	}
	var recvOk, typesOk, paramsOk, resultsOk bool
	fieldNS := &fieldNamespace{names: make(map[string]*field)}
	n.recv, recvOk = processFieldList(
		defaultTypeProcScope(pscope),
		recv,
		fieldNS.assignField,
	)
	if n.recv != nil && n.recv.numFields() > 1 {
		recvOk = pscope.Err().Appendf(recv, "method has multiple receivers")
	}
	if recv != nil && len(recv.List) > 0 {
		for _, indexExpr := range indexedExprIndices(recv.List[0].Type) {
			if ident, ok := indexExpr.(*ast.Ident); ok && ir.ValidIdent(ident) {
				recvOk = fieldNS.assignTypeField(pscope, &field{src: ident}) && recvOk
			}
		}
	}
	n.typeParams, typesOk = processFieldList(
		defaultTypeProcScope(pscope),
		src.TypeParams,
		fieldNS.assignTypeField,
	)
	n.params, paramsOk = processFieldList(
		&funcParamScope{
			defaultAxLenTypeScope: &defaultAxLenTypeScope{
				procScope: pscope,
			},
			ftype: n,
		},
		src.Params,
		fieldNS.assignField,
	)
	n.results, resultsOk = processFieldList(
		defaultTypeProcScope(pscope),
		src.Results,
		fieldNS.assignResultField,
	)
	return n, recvOk && typesOk && paramsOk && resultsOk
}

func rankInferOk(rscope resolveScope, src ast.Node, typ ir.Type) bool {
	array, isArray := typ.(ir.ArrayType)
	if !isArray {
		return true
	}

	if _, isInfered := array.Rank().(*ir.RankInfer); isInfered {
		return rscope.Err().Appendf(src, "cannot use an inferred rank in fields")
	}
	return true
}

func defineFieldForStorage(s localScope, field *ir.Field, storage ir.Storage) bool {
	el, err := surrogates.FieldRoot(field, storage)
	ok := true
	if err != nil {
		return s.Err().AppendAt(storage.Node(), err)
	}
	linkedEl, err := srcstore.Link(storage, el)
	if err != nil {
		ok = s.Err().AppendAt(storage.Node(), err)
	}
	return s.update(storage, linkedEl) && ok
}

func defineField(s localScope, storage *ir.FieldStorage) bool {
	// Skip creating a surrogate while a named type is still resolving; it cannot be used as an axis length.
	if nType, isNamed := storage.Type().(*ir.NamedType); isNamed && nType.Underlying == nil {
		return true
	}
	return defineFieldForStorage(s, storage.Field, storage)
}

func checkUnrollResultTypes(rscope resolveScope, ftype *ir.FuncType) bool {
	fields := ftype.Results.Fields()
	if len(fields) == 0 {
		return rscope.Err().Appendf(ftype.Node(), "function missing results for unroll")
	}
	if len(fields) > 1 {
		return rscope.Err().Appendf(ftype.Results.Node(), "function got %d results for unroll but expect 1", len(fields))
	}
	tp := fields[0].Type()
	if tp.Kind() != irkind.Slice {
		return rscope.Err().Appendf(ftype.Results.Node(), "function returns %s (kind %s) for unroll but expect slice", tp.ReferString(rscope.fileScope().File()), tp.Kind().String())
	}
	return true
}

func (n *funcType) buildReceiverTypeParams(typeParamsScope *defineLocalScope) ([]*ir.FieldGroup, bool) {
	if n.recv == nil || len(n.recv.list) == 0 {
		return nil, true
	}
	var baseType typeExprNode
	switch receiverType := n.recv.list[0].typ.(type) {
	case *indexExprType:
		baseType = receiverType.x
	case *indexExprListType:
		baseType = receiverType.x
	default:
		return nil, true
	}
	typeExpr, ok := baseType.buildTypeExpr(newGenericTypeScope(typeParamsScope))
	if !ok {
		return nil, false
	}
	named, ok := typeExpr.Val().(*ir.NamedType)
	if !ok {
		return nil, true
	}
	originFields := named.OriginNamed().GenParams.Fields.Fields()
	indices := indexedExprIndices(n.recv.list[0].src.Type)
	if len(indices) > len(originFields) {
		from := typeParamsScope.fileScope().File()
		return nil, typeParamsScope.Err().Appendf(baseType.source(), "type %s got %d type arguments but want %d", named.Refer(from), len(indices), len(originFields))
	}
	var groups []*ir.FieldGroup
	for i, indexExpr := range indices {
		ident, ok := indexExpr.(*ast.Ident)
		if !ok {
			continue
		}
		originField := originFields[i]
		group := &ir.FieldGroup{Src: originField.Group.Src, Type: originField.Group.Type}
		field := &ir.Field{Group: group, Name: ident, Pos: i}
		group.Fields = []*ir.Field{field}
		if ir.ValidIdent(ident) {
			typeParamsScope.define(field.Storage())
		}
		groups = append(groups, group)
	}
	return groups, true
}

func (n *funcType) buildFuncSignature(rscope resolveScope) (*ir.FuncType, bool) {
	ext := &ir.FuncType{
		BaseType: ir.BaseType[*ast.FuncType]{Src: n.src},
		Nature:   n.nature,
	}
	var recvOk, paramsOk, resultsOk bool
	sigscope, ephemeralOk := newEphemeralResolveScope(rscope, n.src)
	if !ephemeralOk {
		return ext, false
	}
	typeParamsScope := newDefineScope(sigscope, defineGenericParam)
	receiverTypeParamGroups, receiverTypeParamsOk := n.buildReceiverTypeParams(typeParamsScope)
	genParams, tParamsOk := n.typeParams.buildFieldList(typeParamsScope)
	if !receiverTypeParamsOk || !tParamsOk {
		return ext, false
	}
	if len(receiverTypeParamGroups) > 0 {
		if genParams == nil {
			genParams = &ir.FieldList{Parent: typeParamsScope.owner()}
		}
		for _, group := range receiverTypeParamGroups {
			group.Parent = genParams
		}
		genParams.List = append(receiverTypeParamGroups, genParams.List...)
		for i, field := range genParams.Fields() {
			field.Pos = i
		}
	}
	ext.GenParams.SetFields(genParams)
	ext.Receiver, recvOk = n.recv.buildFieldList(newDefineScope(sigscope, nil))
	if recvOk && ext.Receiver != nil {
		if field := ext.ReceiverField(); field.Name != nil {
			defineFieldForStorage(sigscope, field, field.Storage())
		}
	}
	sigChildScope := withDeferNamedType(sigscope, true)
	paramScope := newDefineScope(sigChildScope, defineField)
	paramScope.ftype = ext
	ext.Params, paramsOk = n.params.buildFieldList(paramScope)
	if n.varargs != nil {
		if params := ext.Params.Fields(); len(params) > 0 {
			// Use a dynamic cast in case the type is invalid.
			varArgsType, _ := params[len(params)-1].Type().(*ir.VarArgsType)
			ext.VarArgs = varArgsType
		}
	}
	ext.Results, resultsOk = n.results.buildFieldList(newDefineScope(sigChildScope, nil))
	if !tParamsOk || !paramsOk || !resultsOk || !recvOk {
		return ext, false
	}
	for _, field := range ext.Results.Fields() {
		if !rankInferOk(rscope, field.Type().Node(), field.Type()) {
			resultsOk = false
		}
	}
	if ext.Nature.Unroll {
		resultsOk = resultsOk && checkUnrollResultTypes(rscope, ext)
	}
	return ext, resultsOk
}

func (n *funcType) buildFuncType(rscope resolveScope) (*ir.FuncType, *funcResolveScope, bool) {
	ext, ok := n.buildFuncSignature(rscope)
	if !ok {
		return ext, nil, false
	}
	fnscope, fnscopeOk := newFuncScope(rscope, ext)
	return ext, fnscope, fnscopeOk
}

func (n *funcType) source() ast.Node {
	return n.src
}

func (n *funcType) buildTypeExpr(rscope resolveScope) (*ir.TypeValExpr, bool) {
	tp, ok := n.buildFuncSignature(rscope)
	if !ok {
		return nil, false
	}
	return ir.TypeExpr(n.src, tp), true
}

func (n *funcType) String() string {
	typeParams := ""
	if !n.typeParams.empty() {
		typeParams = fmt.Sprintf("[%s]", n.typeParams.String())
	}

	results := n.results.String()
	if n.results.numFields() > 1 {
		results = fmt.Sprintf("(%s)", results)
	}
	return fmt.Sprintf("func%s(%s) %s", typeParams, n.params.String(), results)
}

type funcDecl struct {
	bFile *file
	src   *ast.FuncDecl
	fType *funcType
	body  *blockStmt
}

var _ function = (*funcDecl)(nil)

func (bFile *file) processFunc(fileScope procScope, src *ast.FuncDecl) bool {
	dir, dirComment, dirOk := processFuncAttribute(fileScope, src)
	var fn function
	var ok bool
	switch dir {
	case none:
		fn, ok = bFile.processDeclaredFunc(fileScope, src, ir.FuncNature{})
	case irmacro: // IR Macro function that will be called by the compiler via gx:irmacro
		fn, ok = bFile.processIRMacroFunc(fileScope, src, dirComment)
	case cpeval:
		fn, ok = bFile.processDeclaredFunc(fileScope, src, ir.FuncNature{
			CompEval: true,
		})
	case unrollLoop:
		fn, ok = bFile.processDeclaredFunc(fileScope, src, ir.FuncNature{
			CompEval: true,
			Unroll:   true,
		})
	case funcAnnotator:
		fn, ok = bFile.processAnnotatorFunc(fileScope, src, dirComment)
	case fieldAnnotator:
		fn, ok = bFile.processAnnotatorField(fileScope, src, dirComment)
	default:
		return fileScope.Err().AppendInternalf(dirComment, "directive %s not supported", dir)
	}
	if !ok {
		return false
	}
	fn, ok = processFuncAnnotations(fileScope, src, fn)
	if !ok {
		return false
	}
	_, ok = fileScope.decls().registerFunc(fn)
	return dirOk && ok
}

func (bFile *file) processDeclaredFunc(fileScope procScope, src *ast.FuncDecl, nature ir.FuncNature) (function, bool) {
	if src.Body == nil {
		return bFile.processBuiltinFunc(fileScope, src, nature)
	}
	return bFile.processFuncDecl(fileScope, src, nature)
}

func newFuncDecl(scope procScope, fn *ast.FuncDecl, nature ir.FuncNature) (*funcDecl, bool) {
	f := &funcDecl{bFile: scope.file(), src: fn}
	var ok bool
	f.fType, ok = processFuncType(scope, fn.Type, fn.Recv, nature)
	return f, ok
}

func (bFile *file) processFuncDecl(pscope procScope, src *ast.FuncDecl, nature ir.FuncNature) (function, bool) {
	f, declOk := newFuncDecl(pscope, src, nature)
	var bodyOk bool
	f.body, bodyOk = processBlockStmt(pscope, f.src.Body)
	return f, declOk && bodyOk
}

func (f *funcDecl) file() *file {
	return f.bFile
}

func (f *funcDecl) isMethod() bool {
	return f.fType.recv != nil
}

func (f *funcDecl) compEval() bool {
	return f.fType.nature.CompEval
}

func (f *funcDecl) source() ast.Node {
	return f.src
}

func (f *funcDecl) resolveOrder() int {
	return 0
}

func (f *funcDecl) buildSignature(fScope *fileResolveScope) (ir.Func, fnResolveScope, bool) {
	ext := &ir.FuncDecl{Src: f.src, FFile: fScope.File()}
	var fnscope *funcResolveScope
	var ok bool
	ext.FType, fnscope, ok = f.fType.buildFuncType(newOwnerScope(fScope, ext))
	return ext, fnscope, ok && fnscope.setFuncValue(ext)
}

func (f *funcDecl) buildScopeBody(rscope resolveScope, extF *irFunc) (*funcResolveScope, bool) {
	ce, compEvalOk := rscope.compEval()
	if !compEvalOk {
		return nil, false
	}
	ftype := extF.irFunc.FuncType()
	genVals, ok := evalGenericValues(ce, ftype)
	if !ok {
		return nil, false
	}
	ce, ok = ce.sub(nil, genVals)
	if !ok {
		return nil, false
	}
	ftype, ok = instantiateFType(ce, ir.NewFuncValExpr(ir.NewIdent(extF.irFunc), extF.irFunc), ftype)
	if !ok {
		return nil, false
	}
	return newFuncScope(newOwnerScope(rscope, extF.irFunc), ftype)
}

func (f *funcDecl) buildBody(fnscope fnResolveScope, extF *irFunc) bool {
	// Rebuilding the function scope to make sure all function declarations are included.
	fScope, ok := fnscope.fileScope().pkgResolveScope.fileScope(f.bFile)
	if !ok {
		return false
	}
	fnScope, ok := f.buildScopeBody(fScope, extF)
	if !ok {
		return false
	}
	ext := extF.irFunc.(*ir.FuncDecl)
	ext.Body, ok = buildFuncBody(fnScope, f.body)
	return ok
}

func (f *funcDecl) fnSource() *ast.FuncDecl {
	return f.src
}

func (f *funcDecl) buildAnnotations(*fileResolveScope, *irFunc) bool {
	return true
}

// String returns a string representation of the function.
func (f *funcDecl) String() string {
	return fnName(f)
}

// funcBuiltin is a function imported from a package.
type funcBuiltin struct {
	*funcDecl
}

var _ function = (*funcBuiltin)(nil)

func (bFile *file) processBuiltinFunc(scope procScope, src *ast.FuncDecl, nature ir.FuncNature) (function, bool) {
	fDecl, declOk := newFuncDecl(scope, src, nature)
	fn := &funcBuiltin{funcDecl: fDecl}
	return fn, declOk
}

func (f *funcBuiltin) buildSignature(fScope *fileResolveScope) (ir.Func, fnResolveScope, bool) {
	ext := &ir.FuncBuiltin{Src: f.src, FFile: fScope.File()}
	var fnScope *funcResolveScope
	var ok bool
	ext.FType, fnScope, ok = f.fType.buildFuncType(newOwnerScope(fScope, ext))
	if !ok {
		return ext, nil, false
	}
	setOk := fnScope.setFuncValue(ext)
	return ext, fnScope, ok && setOk
}

func (f *funcBuiltin) buildBody(fnResolveScope, *irFunc) bool {
	return true
}

type funcLiteral struct {
	src   *ast.FuncLit
	file  *file
	ftype *funcType
	body  *blockStmt
}

var _ exprNode = (*funcLiteral)(nil)

func processFuncLit(pscope procScope, src *ast.FuncLit) (*funcLiteral, bool) {
	ftype, ftypeOk := processFuncType(pscope, src.Type, nil, ir.FuncNature{})
	body, bodyOk := processBlockStmt(pscope, src.Body)
	return &funcLiteral{
		src:   src,
		file:  pscope.file(),
		ftype: ftype,
		body:  body,
	}, ftypeOk && bodyOk
}

func (fn *funcLiteral) buildFuncLit(rscope resolveScope) (*ir.FuncLit, bool) {
	lit := &ir.FuncLit{
		Src:   fn.src,
		FFile: rscope.fileScope().File(),
	}
	var ok bool
	var fnscope *funcResolveScope
	lit.FType, fnscope, ok = fn.ftype.buildFuncType(newOwnerScope(rscope, lit))
	if !ok {
		return lit, false
	}
	lit.Body, ok = buildFuncBody(fnscope, fn.body)
	return lit, ok
}

func (fn *funcLiteral) buildExpr(rscope resolveScope) (ir.Expr, bool) {
	lit, ok := fn.buildFuncLit(rscope)
	if !ok {
		return invalidExpr(), false
	}
	return ir.NewFuncValExpr(lit, lit), true
}

func (fn *funcLiteral) source() ast.Node {
	return fn.src
}

func (fn *funcLiteral) String() string {
	return fmt.Sprintf("%s{...}", fn.ftype.String())
}

func funcDeclarator(fn ir.PkgFunc) irb.Declarator {
	return func(decls *ir.Declarations) {
		decls.Funcs = append(decls.Funcs, fn)
	}
}
