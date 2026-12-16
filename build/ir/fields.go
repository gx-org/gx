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

package ir

import (
	"fmt"
	"strings"

	"github.com/gx-org/gx/src/gx/ast"
)

type (
	groupCloner func(*FieldGroup) *FieldGroup
	fieldCloner func(*FieldGroup, *Field) *Field

	cloner struct {
		group groupCloner
		field fieldCloner
	}
)

// FieldAST builds the AST for a field group.
func (l *FieldGroup) FieldAST(from *File) *ast.Field {
	src := *l.Src
	src.Type = l.Type.Expr()
	src.Names = make([]*ast.Ident, len(l.Fields))
	for i, field := range l.Fields {
		src.Names[i] = field.Name
	}
	return &src
}

// FieldListAST returns the AST of a field list.
func (l *FieldList) FieldListAST(from *File) *ast.FieldList {
	src := *l.Src
	src.List = make([]*ast.Field, len(src.List))
	for i, grp := range l.List {
		src.List[i] = grp.FieldAST(from)
	}
	return &src
}

// Refer returns an AST field referencing the field group from file.
func (l *FieldGroup) Refer(file *File) *ast.Field {
	var names []*ast.Ident
	for _, field := range l.Fields {
		if field.Name != nil {
			names = append(names, field.Name)
		}
	}
	return &ast.Field{
		Names: names,
		Type:  l.Type.Refer(file),
	}
}

// Refer returns an AST field list referencing the field list from file.
func (l *FieldList) Refer(file *File) *ast.FieldList {
	if l == nil {
		return nil
	}
	list := make([]*ast.Field, len(l.List))
	for i, grp := range l.List {
		list[i] = grp.Refer(file)
	}
	return &ast.FieldList{List: list}
}

// ReferString represents the field list for an error message.
func (l *FieldList) ReferString(from *File) string {
	fields := l.Fields()
	types := make([]string, len(fields))
	for i, field := range fields {
		types[i] = field.Type().ReferString(from)
	}
	return strings.Join(types, ", ")
}

// SourceString represents the field list as GX source code.
func (l *FieldList) SourceString(from *File) string {
	groups := make([]string, len(l.List))
	for grpI, grp := range l.List {
		typeS := grp.Type.Val().ReferString(from)
		if len(grp.Fields) == 0 {
			groups[grpI] = typeS
			continue
		}
		names := make([]string, len(grp.Fields))
		for fieldI, field := range grp.Fields {
			name := "_"
			if field.Name != nil {
				name = field.Name.Name
			}
			names[fieldI] = name
		}
		groups[grpI] = fmt.Sprintf("%s %s", strings.Join(names, ", "), typeS)
	}
	return strings.Join(groups, ", ")
}

// Equal reports whether both lists declare the same fields in the same order,
// that is fields with the same names and equal types.
// An unnamed field only matches another unnamed field.
func (l *FieldList) Equal(tpcmp TypeEval, other *FieldList) (bool, error) {
	return l.equal(tpcmp, other, true)
}

// EqualTypes reports whether both lists have the same number of fields
// with pairwise equal types, regardless of the field names.
func (l *FieldList) EqualTypes(tpcmp TypeEval, other *FieldList) (bool, error) {
	return l.equal(tpcmp, other, false)
}

func (l *FieldList) equal(tpcmp TypeEval, other *FieldList, cmpNames bool) (bool, error) {
	lFields := l.Fields()
	oFields := other.Fields()
	if len(lFields) != len(oFields) {
		return false, nil
	}
	for i, lField := range lFields {
		oField := oFields[i]
		if cmpNames && fieldName(lField) != fieldName(oField) {
			return false, nil
		}
		if eq, err := lField.Type().Equal(tpcmp, oField.Type()); !eq || err != nil {
			return eq, err
		}
	}
	return true, nil
}

func fieldName(field *Field) string {
	if field.Name == nil {
		return ""
	}
	return field.Name.Name
}

func cloneFields(list *FieldList, cl *cloner) *FieldList {
	if cl == nil || list == nil {
		return list
	}
	ext := &FieldList{Src: list.Src, Parent: list.Parent}
	for _, group := range list.List {
		cloneGroup := cl.group(group)
		cloneGroup.Parent = ext
		for _, field := range group.Fields {
			cloneField := cl.field(cloneGroup, field)
			if cloneField == nil {
				continue
			}
			cloneField.Group = cloneGroup
			cloneGroup.Fields = append(cloneGroup.Fields, cloneField)
		}
		if len(cloneGroup.Fields) == 0 && len(group.Fields) > 0 {
			continue
		}
		ext.List = append(ext.List, cloneGroup)
	}
	return ext
}

func cloneGroup(grp *FieldGroup) *FieldGroup {
	res := *grp
	res.Fields = nil
	return &res
}

func cloneField(grp *FieldGroup, field *Field) *Field {
	res := *field
	if res.Orig == nil {
		res.Orig = field
	}
	res.Group = grp
	return &res
}
