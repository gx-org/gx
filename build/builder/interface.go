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

package builder

import (
	"fmt"
	"go/token"
	"reflect"
	"strings"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/src/gx/ast"
)

type (
	iMethod struct {
		src   *ast.Field
		fType *funcType
	}

	ifaceTypeElem struct {
		src   ast.Expr
		terms []typeExprNode
	}

	iface struct {
		src *ast.InterfaceType

		typs    []ifaceTypeElem
		methods []*iMethod
	}
)

var _ typeExprNode = (*iface)(nil)

func toStringList(names []*ast.Ident) []string {
	ss := make([]string, len(names))
	for i, name := range names {
		ss[i] = name.Name
	}
	return ss
}

func processInterfaceType(pscope procScope, src *ast.InterfaceType) (*iface, bool) {
	s := &iface{src: src}
	ok := true
	for _, elem := range src.Methods.List {
		if len(elem.Names) > 1 {
			ok = pscope.Err().Appendf(elem, "more than one interface elements not supported: got %v", toStringList(elem.Names))
			continue
		}
		if len(elem.Names) == 1 {
			method, methodOk := processMethodSignature(pscope, elem, elem.Type)
			if !methodOk {
				ok = false
				continue
			}
			s.methods = append(s.methods, method)
			continue
		}
		terms, elemOk := flattenTypeList(pscope, elem.Type)
		if !elemOk {
			ok = false
			continue
		}
		s.typs = append(s.typs, ifaceTypeElem{
			src:   elem.Type,
			terms: terms,
		})
	}
	return s, ok
}

func processMethodSignature(pscope procScope, field *ast.Field, tp ast.Expr) (*iMethod, bool) {
	name := field.Names[0]
	astFType, isFType := tp.(*ast.FuncType)
	if !isFType {
		return nil, pscope.Err().Appendf(name, "cannot process method definition: expected type %s but got %T", reflect.TypeFor[*ast.FuncType]().String(), tp)
	}
	ftype, ok := processFuncType(pscope, astFType, nil, ir.FuncNature{})
	if !ok {
		return nil, false
	}
	return &iMethod{
		src:   field,
		fType: ftype,
	}, true
}

func flattenTypeList(pscope procScope, expr ast.Expr) ([]typeExprNode, bool) {
	var result []typeExprNode
	if bExpr, ok := expr.(*ast.BinaryExpr); ok && bExpr.Op == token.OR {
		result, ok = flattenTypeList(pscope, bExpr.X)
		if !ok {
			return nil, false
		}
		expr = bExpr.Y
	}
	typScope := defaultTypeProcScope(pscope)
	typ, ok := processTypeExpr(typScope, expr, nil)
	return append(result, typ), ok
}

func (s *iface) buildTypeExpr(rscope resolveScope) (*ir.TypeValExpr, bool) {
	ok := true
	var numTerms int
	for _, elem := range s.typs {
		numTerms += len(elem.terms)
	}
	types := make([]ir.Type, 0, numTerms) // Do not allocate numTerms length because we exclude types with errors.
	rtypeNames := map[string]ir.Type{}
	for _, elem := range s.typs {
		for _, typ := range elem.terms {
			typeExpr, typOk := typ.buildTypeExpr(rscope)
			if !typOk {
				ok = false
				continue
			}
			types = append(types, typeExpr.Val())
			if prev, exists := rtypeNames[typ.String()]; exists {
				ok = rscope.Err().Appendf(s.source(), "overlapping terms %s and %s", prev, typeExpr)
			}
			from := rscope.fileScope().File()
			rtypeNames[typeExpr.SourceString(from)] = typeExpr.Val()
		}
	}
	var imeths []*ir.IMethod
	for _, method := range s.methods {
		imeth := &ir.IMethod{Src: method.src}
		var methOk bool
		imeth.FType, methOk = method.fType.buildFuncSignature(newOwnerScope(rscope, imeth))
		if !methOk {
			ok = false
			continue
		}
		imeths = append(imeths, imeth)
	}
	ext := ir.NewInterface(s.src, types, imeths)
	ext.FFile = rscope.fileScope().File()
	return ir.TypeExpr(s.src, ext), ok
}

func (s *iface) source() ast.Node {
	return s.src
}

func (s *iface) String() string {
	var all []string
	for _, elem := range s.typs {
		for _, typ := range elem.terms {
			all = append(all, typ.String())
		}
	}
	return fmt.Sprintf("interface { %s }", strings.Join(all, "|"))
}
