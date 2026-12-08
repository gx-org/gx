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

package generics

import (
	"fmt"
	"strings"

	"github.com/gx-org/gx/build/builder/builtins"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/src/gx/ast"
)

// FieldPathKey provides info when specialising a fieldpath type.
type FieldPathKey struct {
	fieldIndex *ir.IndexExpr
	fieldPath  *ir.FieldPathType
}

type specialiser struct {
	from         *ir.File
	x            ir.Expr
	gtype        ir.GenericType
	defined      []ir.GenericValue
	tparamFields []*ir.Field
	fetcher      ir.Fetcher
	fieldPathKey *FieldPathKey

	defaultInstErr func(*specialiser, ast.Node, error) bool

	instantiatingResults *ir.FuncType
}

var _ ir.Instantiator = (*specialiser)(nil)

func newSpecialiser(from *ir.File, x ir.Expr, fetcher ir.Fetcher, defaultInstErr func(*specialiser, ast.Node, error) bool, gtype ir.GenericType, defined []ir.GenericValue) *specialiser {
	return &specialiser{
		from:           from,
		x:              x,
		fetcher:        fetcher,
		gtype:          gtype,
		defined:        defined,
		tparamFields:   gtype.Origin().Generics().Fields.Fields(),
		defaultInstErr: defaultInstErr,
	}
}

func (s *specialiser) ProxyFor(typ ir.Type) (ir.Expr, bool) {
	return nil, s.fetcher.Err().AppendInternalf(s.Source(), "not implemented")
}

// AxisExprFromFieldPath returns the axes of the value indexed by a field path,
// that is axlengths(R[k]) where R is the type being indexed and k the field path,
// or nil if the specialiser has no field path key (see SpecialiseFieldIndex).
func (s *specialiser) AxisExprFromFieldPath() *ir.AxisExpr {
	key := s.fieldPathKey
	if key == nil {
		return nil
	}
	values := key.fieldPath.Generics().Values
	idxExpr := &ir.IndexExpr{
		Src:   key.fieldIndex.Src,      // Source of the index expression, e.g. s[k].
		X:     values[0].Value(),       // Type being indexed, e.g. S.
		Index: key.fieldIndex.Index,    // Field path, e.g. k.
		Typ:   values[1].DefinedType(), // Type of the indexed value, e.g. [...]float32.
	}
	shape, err := builtins.CallAxLengths(idxExpr)
	if err != nil {
		s.Err().AppendInternalf(s.Source(), "%v", err)
		return nil
	}
	return &ir.AxisExpr{X: &ir.UnpackExpr{X: shape, EltTyp: ir.IntType()}}
}

func (s *specialiser) StartResults(ftype *ir.FuncType) {
	if s.instantiatingResults != nil {
		return
	}
	s.instantiatingResults = ftype
}

func (s *specialiser) InstantiantingResults() bool {
	return s.instantiatingResults != nil
}

func (s *specialiser) StopResults(ftype *ir.FuncType) {
	if ftype != s.instantiatingResults {
		return
	}
	s.instantiatingResults = nil
}

func (s *specialiser) IsDefined(pos int) bool {
	return s.defined[pos] != nil
}

func (s *specialiser) Fetcher() ir.Fetcher {
	return s.fetcher
}

func (s *specialiser) From() (*ir.File, ir.Expr) {
	return s.from, s.x
}

func (s *specialiser) Target() ir.GenericType {
	return s.gtype
}

func (s *specialiser) valueOf(genParam ir.GenericParam) ir.GenericValue {
	paramField := genParam.OrigField()
	if paramField.Pos >= len(s.tparamFields) {
		return nil
	}
	pos := genParam.OrigField().Pos
	if paramField != s.tparamFields[pos] {
		return nil
	}
	return s.defined[pos]
}

func (s *specialiser) NonTypeFor(genParam ir.GenericParam) *ir.NonTypeGenericValue {
	val := s.valueOf(genParam)
	if val == nil {
		return nil
	}
	axisVal, isAxis := val.(*ir.NonTypeGenericValue)
	if !isAxis {
		return nil
	}
	return axisVal
}

func (s *specialiser) TypeFor(genParam ir.GenericParam) *ir.TypeGenericValue {
	val := s.valueOf(genParam)
	if val == nil {
		return nil
	}
	typeVal, isType := val.(*ir.TypeGenericValue)
	if !isType {
		return nil
	}
	return typeVal
}

func (s *specialiser) Values() []ir.GenericValue {
	return s.defined
}

func (s *specialiser) Source() ast.Expr {
	return s.x.Expr()
}

func (s *specialiser) File() *ir.File {
	return s.fetcher.File()
}

func (s *specialiser) Err() *fmterr.Appender {
	return s.fetcher.Err()
}

func (s *specialiser) InstantiateError(src ast.Node, err error) bool {
	if s.defaultInstErr != nil {
		return s.defaultInstErr(s, src, err)
	}
	return s.Err().AppendAt(src, err)
}

func isDefInstantiation(fn *ir.FuncValExpr) bool {
	stor, ok := fn.Func().(ir.Storage)
	return ok && stor.NameDef() != nil && fn.Node() == stor.NameDef()
}

func funcTypeInstantiateError(s *specialiser, fn *ir.FuncValExpr, sigSrc ast.Node, err error) bool {
	// sigSrc is the call from the function signature.
	if isDefInstantiation(fn) {
		// The error is from the function signature.
		return s.Err().AppendAt(sigSrc, err)
	}
	// Set the location of the error to the call site of the function instead of its signature.
	src := fn.Node()
	compileErr, isCompileErr := err.(*ir.CompileError)
	if !isCompileErr {
		return s.Err().AppendAt(src, err)
	}
	return s.Err().Appendf(src, "in call to %s: %v", fn.ReferString(s.File()), compileErr)
}

func fTypeError(fn *ir.FuncValExpr) func(*specialiser, ast.Node, error) bool {
	return func(s *specialiser, src ast.Node, err error) bool {
		return funcTypeInstantiateError(s, fn, src, err)
	}
}

func (s *specialiser) String() string {
	b := strings.Builder{}
	fmt.Fprintln(&b, "Scope:")
	fields := s.gtype.Origin().Generics().Fields.Fields()
	for i, v := range s.defined {
		fmt.Fprintf(&b, "\t%d:%s %s->", i, fields[i].Name.Name, fields[i].Type().ReferString(nil))
		s := "nil"
		if v != nil {
			s = v.SourceString(nil)
		}
		fmt.Fprintln(&b, s)
	}
	fmt.Fprintln(&b, "Fetcher:")
	fmt.Fprint(&b, s.Fetcher())
	return b.String()
}

// SpecialiseType specialises a named type given type values.
func SpecialiseType(fetcher ir.Fetcher, expr ir.Expr, nt ir.SpecialisableType, typArgs []ir.GenericValue) (*ir.TypeValExpr, bool) {
	spec := newSpecialiser(fetcher.File(), expr, fetcher, nil, nt, typArgs)
	specType, ok := nt.Specialise(spec)
	return ir.TypeExpr(expr.Expr(), specType), ok
}

// SpecialiseFieldIndex specialises the type of a field path indexing a structure.
func SpecialiseFieldIndex(fetcher ir.Fetcher, index *ir.IndexExpr, fp *ir.FieldPathType) (*ir.TypeValExpr, bool) {
	spec := newSpecialiser(fetcher.File(), index.Index, fetcher, nil, fp, fp.Generics().Values)
	spec.fieldPathKey = &FieldPathKey{fieldIndex: index, fieldPath: fp}
	specType, ok := fp.Specialise(spec)
	return ir.TypeExpr(index.Index.Expr(), specType), ok
}

// SpecialiseParams a function signature for a given type.
func SpecialiseParams(fetcher ir.Fetcher, expr ir.Expr, fun *ir.FuncValExpr, typArgs []ir.GenericValue) (*ir.FuncValExpr, bool) {
	ftype := fun.FuncType()
	spec := newSpecialiser(fetcher.File(), fun, fetcher, fTypeError(fun), ftype, typArgs)
	specType, ok := ftype.SpecialiseFType(spec)
	return ir.NewFuncValExpr(expr, fun.Func()).NewFType(specType), ok
}

// Instantiate specialises the result of a function.
func Instantiate(from *ir.File, fun *ir.FuncValExpr, fetcher ir.Fetcher, ftype *ir.FuncType) (*ir.FuncType, bool) {
	typArgs := ftype.GenParams.Values
	spec := newSpecialiser(from, fun, fetcher, fTypeError(fun), ftype, typArgs)
	instantiateFType, ok := ftype.InstantiateFType(fetcher, spec)
	return instantiateFType, ok
}
