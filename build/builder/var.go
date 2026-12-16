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
	"go/token"

	"github.com/gx-org/gx/build/builder/irb"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irkind"
	"github.com/gx-org/gx/src/gx/ast"
)

type varSpec struct {
	src   *ast.ValueSpec
	bFile *file
	exprs []*varExpr
	typ   typeExprNode
	call  *callExpr
}

var _ irb.Node[*pkgResolveScope] = (*varSpec)(nil)

func processVarDecl(pscope procScope, decl *ast.GenDecl) bool {
	ok := true
	for _, spec := range decl.Specs {
		ok = processVarSpec(pscope, spec.(*ast.ValueSpec)) && ok
	}
	return ok
}

func processVarSpec(pscope procScope, src *ast.ValueSpec) bool {
	if len(src.Values) > 0 {
		pscope.Err().Appendf(src, "cannot assign a value to a static variable")
	}
	spec := &varSpec{
		src:   src,
		bFile: pscope.file(),
	}
	var typeOk bool
	if src.Type != nil {
		typScope := defaultTypeProcScope(pscope)
		spec.typ, typeOk = processTypeExpr(typScope, src.Type, nil)
	} else {
		typeOk = pscope.Err().Appendf(src, "static variable has no type")
	}
	spec.exprs = make([]*varExpr, len(src.Names))
	for i, name := range src.Names {
		spec.exprs[i] = &varExpr{spec: spec, name: name}
	}
	return typeOk && pscope.decls().registerStaticVar(spec)
}

func (spec *varSpec) Build(ibld irBuilder) (ir.IR, bool) {
	ext := &ir.VarSpec{Src: spec.src}
	ibld.Register(varDeclarator(ext))
	var ok bool
	ext.FFile, ok = irBuild[*ir.File](ibld, spec.bFile)
	if !ok {
		return ext, false
	}
	if spec.typ == nil {
		return ext, false
	}
	fScope, ok := ibld.Scope().fileScope(spec.bFile)
	if !ok {
		return nil, false
	}
	typeRef, ok := spec.typ.buildTypeExpr(newOwnerScope(fScope, ext))
	if !ok {
		return ext, false
	}
	ext.TypeV = typeRef.Val()
	return ext, true
}

type varExpr struct {
	spec *varSpec
	name *ast.Ident
	val  exprNode
}

func (vr *varExpr) build(ibld irBuilder) (*ir.VarExpr, bool) {
	ext := &ir.VarExpr{VName: vr.name}
	var ok bool
	ext.Decl, ok = irBuild[*ir.VarSpec](ibld, vr.spec)
	if !ok {
		return ext, false
	}
	ext.Decl.Exprs = append(ext.Decl.Exprs, ext)
	return ext, ok
}

func (vr *varExpr) pNode() processNode {
	return newProcessNode[*varExpr](token.VAR, vr.name, vr)
}

func varDeclarator(spec *ir.VarSpec) irb.Declarator {
	return func(decls *ir.Declarations) {
		decls.Vars = append(decls.Vars, spec)
	}
}

func (vr *varExpr) String() string {
	return fmt.Sprintf("var %s", vr.name.Name)
}

// buildLocal converts a builder's varExpr into an IR *ir.VarExpr for a local variable.
func (vr *varExpr) buildLocal(scope fnResolveScope, targetType ir.Type) (*ir.VarExpr, bool) {
	ext := &ir.VarExpr{VName: vr.name}
	if vr.val == nil {
		return ext, true
	}
	val, ok := buildExpr(scope, vr.val)
	if ok {
		ok = checkSingleValue(scope, vr.val.source(), val)
	}
	if ok && val.Type().Kind() == irkind.Void {
		ok = scope.Err().Appendf(vr.val.source(), "%s used as value", val.SourceString(scope.fileScope().File()))
	}
	if !ok {
		return ext, false
	}
	inferType := targetType == nil
	if inferType {
		targetType = val.Type()
		if irkind.IsNumber(targetType.Kind()) {
			targetType = ir.DefaultNumberType(targetType.Kind())
		}
	}
	val, ok = castNilAndBroadcastNumber(scope, val, targetType)
	if ok && !inferType {
		ok = assignableToAt(scope, vr.val.source(), val.Type(), targetType)
	}
	if !ok {
		return ext, false
	}
	if inferType {
		ext.Typ = targetType
	}
	ext.Val = val
	return ext, true
}

// buildDecl builds an ir.VarSpec for a local variable declaration.
func (spec *varSpec) buildDecl(scope fnResolveScope) (*ir.VarSpec, bool) {
	if spec.typ == nil && len(spec.src.Values) == 0 {
		// This case is already checked in the processing phase, but as a safeguard.
		return nil, scope.Err().Appendf(spec.src, "local variable declaration is missing a type or initial value")
	}

	irSpec := &ir.VarSpec{
		FFile: scope.fileScope().File(),
		Src:   spec.src,
	}
	ok := true
	if spec.typ != nil {
		var typeExpr *ir.TypeValExpr
		typeExpr, ok = spec.typ.buildTypeExpr(scope)
		if typeExpr != nil {
			irSpec.TypeV = typeExpr.Val()
		}
		if irSpec.TypeV == nil {
			irSpec.TypeV = ir.InvalidType()
		}
	}

	if spec.call != nil {
		callOk := spec.buildDeclCall(scope, irSpec, ok)
		return irSpec, ok && callOk
	}

	for _, childVarExpr := range spec.exprs {
		irVar, childOk := childVarExpr.buildLocal(scope, irSpec.TypeV)
		if !childOk {
			ok = false
		}
		irVar.Decl = irSpec
		irSpec.Exprs = append(irSpec.Exprs, irVar)
	}

	return irSpec, ok
}

func (spec *varSpec) buildDeclCall(scope fnResolveScope, irSpec *ir.VarSpec, typeOk bool) bool {
	irSpec.Exprs = make([]*ir.VarExpr, len(spec.exprs))
	for i, childVarExpr := range spec.exprs {
		irSpec.Exprs[i] = &ir.VarExpr{
			Decl:  irSpec,
			VName: childVarExpr.name,
		}
	}
	expr, callOk := spec.call.buildExpr(scope)
	if !callOk {
		return false
	}
	call, isCall := expr.(ir.CallExpr)
	if !isCall {
		return scope.Err().Appendf(spec.src, "assignment mismatch: %d variable(s) but 1 value(s)", len(spec.exprs))
	}
	irSpec.Call = call
	results := call.FuncCall().Callee.FuncType().Results.Fields()
	if len(spec.exprs) != len(results) {
		return scope.Err().Appendf(spec.src, "assignment mismatch: %d variable(s) but %s returns %d values", len(spec.exprs), call.SourceString(scope.fileScope().File()), len(results))
	}

	inferType := spec.typ == nil
	ok := true
	for i, irVar := range irSpec.Exprs {
		resType := results[i].Type()
		if inferType {
			if irkind.IsNumber(resType.Kind()) {
				resType = ir.DefaultNumberType(resType.Kind())
			}
			irVar.Typ = resType
		} else if typeOk && !assignableToAt(scope, spec.call.source(), resType, irSpec.TypeV) {
			ok = false
		}
	}
	return ok
}
