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

	"github.com/gx-org/gx/base/ordered"
	"github.com/gx-org/gx/build/builder/irb"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/src/gx/ast"
)

// namedType is a node representing a named type declaration in GX source code.
type namedType struct {
	src        *ast.TypeSpec
	file       *file
	typeParams *fieldList
	underlying typeExprNode
}

func processTypeDecl(scope procScope, decl *ast.GenDecl) bool {
	ok := true
	for _, spec := range decl.Specs {
		ok = processType(scope, spec.(*ast.TypeSpec)) && ok
	}
	return ok
}

func processType(pscope procScope, src *ast.TypeSpec) bool {
	n := &namedType{
		src:  src,
		file: pscope.file(),
	}
	var genParamOk bool
	fieldNS := &fieldNamespace{names: make(map[string]*field)}
	n.typeParams, genParamOk = processFieldList(
		defaultTypeProcScope(pscope),
		src.TypeParams,
		fieldNS.assignTypeField,
	)
	var underOk bool
	n.underlying, underOk = processTypeExpr(defaultTypeProcScope(pscope), src.Type, fieldNS)
	if !genParamOk || !underOk {
		return false
	}
	pNode := newProcessNode(token.TYPE, src.Name, n)
	return pscope.decls().declarePackageName(pNode) && underOk
}

func (n *namedType) source() ast.Node {
	return n.src
}

type irNamedType struct {
	bType *namedType
	ext   *ir.NamedType
}

func (n *namedType) build(ibld irBuilder) (*irNamedType, bool) {
	ext := &ir.NamedType{
		Src: n.src,
	}
	var ok bool
	ext.FFile, ok = irBuild[*ir.File](ibld, n.file)
	nType := &irNamedType{
		bType: n,
		ext:   ext,
	}
	ibld.Register(namedTypeDeclarator(ibld.Scope(), ext))
	return nType, ok
}

func (n *namedType) buildUnderlying(pkgScope *pkgResolveScope, nType *ir.NamedType) bool {
	rscope, scopeOk := pkgScope.fileScope(n.file)
	ephemeral, ephemeralOk := newEphemeralResolveScope(newOwnerScope(rscope, nType), n.src)
	typeParamsScope := newDefineScope(ephemeral, defineGenericParam)
	genParams, tParamsOk := n.typeParams.buildFieldList(typeParamsScope)
	if !tParamsOk {
		nType.Underlying = invalidTypeExprVal
		return false
	}
	nType.GenParams.SetFields(genParams)
	var underOk bool
	nType.Underlying, underOk = n.underlying.buildTypeExpr(ephemeral)
	if nType.Underlying == nil {
		nType.Underlying = invalidTypeExprVal
	}
	if structType, isStruct := ir.Underlying(nType.Underlying.Val()).(*ir.StructType); isStruct {
		structType.GenParams = &nType.GenParams
	}
	return scopeOk && ephemeralOk && underOk
}

// resolveNamedType builds the type parameters and the underlying type of a named type
// declared in the package if they have not been built yet.
//
// Named types are resolved in declaration order. Specialising a generic type or using a
// named type in a package-level variable or constant requires its underlying type, so a
// named type used before being resolved is resolved on demand.
func (s *pkgResolveScope) resolveNamedType(src ast.Node, nType *ir.NamedType) (ok bool) {
	bType, unresolved := s.unresolvedTypes[nType]
	if !unresolved {
		return true
	}
	if bType == nil {
		return s.Err().Appendf(src, "invalid recursive type %s", nType.Name())
	}
	s.unresolvedTypes[nType] = nil
	s.resolveDepth++
	defer func() {
		delete(s.unresolvedTypes, nType)
		s.resolveDepth--
		if s.resolveDepth == 0 && len(s.typeChecks) > 0 {
			checks := s.typeChecks
			s.typeChecks = nil
			for _, check := range checks {
				ok = check() && ok
			}
		}
	}()
	return bType.buildUnderlying(s, nType)
}

func (s *pkgResolveScope) isResolvingNamedType(typ ir.Type) bool {
	nType, isNamed := typ.(*ir.NamedType)
	if !isNamed {
		return false
	}
	bType, unresolved := s.unresolvedTypes[nType]
	return unresolved && bType == nil
}

func (s *pkgResolveScope) deferTypeCheck(check func() bool) {
	s.typeChecks = append(s.typeChecks, check)
}

func resolveNamed(rscope resolveScope, src ast.Node, typ ir.Type) bool {
	nType, isNamed := typ.(*ir.NamedType)
	if !isNamed {
		return true
	}
	return rscope.fileScope().resolveNamedType(src, nType)
}

func assignMethod(scope *fileResolveScope, ext *ir.NamedType, fn *irFunc) bool {
	ext = ext.OriginNamed()
	underlying := ir.Underlying(ext)
	// Check if a field with the same name has already been defined.
	structType, ok := underlying.(*ir.StructType)
	if ok {
		if defined := structType.Fields.FindField(fn.irFunc.Name()); defined != nil {
			return scope.Err().Appendf(fn.irFunc.Node(), "field and method with the same name %s", fn.irFunc.Name())
		}
	}
	// Check if a method has already been defined.
	methods, exist := scope.methods.Load(ext)
	if !exist {
		methods = ordered.NewMap[string, *irFunc]()
		scope.methods.Store(ext, methods)
	}
	if prev, hasPrev := methods.Load(fn.irFunc.Name()); hasPrev {
		return scope.Err().Appendf(fn.irFunc.Node(), "method %s.%s already declared at %s", ext.Name(), fn.irFunc.Name(), funcPos(scope, prev.bFunc))
	}
	methods.Store(fn.irFunc.Name(), fn)
	ext.Meths = updateMethods(scope.pkgResolveScope, ext)
	return true
}

func updateMethods(scope *pkgResolveScope, ext *ir.NamedType) []ir.PkgFunc {
	methods, exist := scope.methods.Load(ext)
	if !exist {
		return nil
	}
	var irMethods []ir.PkgFunc
	for method := range methods.Values() {
		irMethods = append(irMethods, method.irFunc)
	}
	return irMethods
}

func funcPos(scope *fileResolveScope, fn function) string {
	fnPos, ok := fn.(interface{ source() ast.Node })
	if !ok {
		return "as a builtin"
	}
	return fmterr.At(scope.Err().FSet().FSet, fnPos.source()).String()
}

func (n *namedType) String() string {
	return n.src.Name.Name
}

func namedTypeDeclarator(scope *pkgResolveScope, ext *ir.NamedType) irb.Declarator {
	return func(decls *ir.Declarations) {
		decls.Types = append(decls.Types, ext)
	}
}
