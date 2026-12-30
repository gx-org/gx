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

package ir_test

import (
	"fmt"
	"go/token"
	"math/big"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/gx-org/gx/api/options"
	gxfmt "github.com/gx-org/gx/base/fmt"
	"github.com/gx-org/gx/build/fmterr"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/build/ir/irkind"
	algcmp "github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/compeval"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/src/gx/ast"
)

func names(vals []*ast.Ident) []string {
	ss := make([]string, len(vals))
	for i, val := range vals {
		ss[i] = val.Name
	}
	return ss
}

type (
	rankFunc func() ir.ArrayRank
	typeFunc func(ir.Type, ir.TypeEval, ir.Type) (bool, error)
)

var (
	testFile = &ir.File{
		Package: &ir.Package{
			Name:  &ast.Ident{Name: "ir_test"},
			Decls: &ir.Declarations{},
		},
	}

	scalarRank         = &ir.Rank{}
	scalarRankFunc     = func() ir.ArrayRank { return scalarRank }
	rank2RankFunc      = func() ir.ArrayRank { return ir.NewRank([]int{2}) }
	rank4RankFunc      = func() ir.ArrayRank { return ir.NewRank([]int{4}) }
	rank2Plus2RankFunc = func() ir.ArrayRank {
		return newRank(&ir.BinaryExpr{
			Src: &ast.BinaryExpr{Op: token.ADD},
			X:   irhelper.IntNumberAs(2, ir.IntType()),
			Y:   irhelper.IntNumberAs(2, ir.IntType()),
			Typ: ir.IntType(),
		})
	}
	rank2SymbolicAxis = func() ir.ArrayRank {
		return newRank(newSymbol("a"), newSymbol("a"))
	}
	rank1SymbolicAddAxis = func() ir.ArrayRank {
		return newRank(&ir.BinaryExpr{
			Src: &ast.BinaryExpr{Op: token.ADD},
			X:   newSymbol("a"),
			Y:   newSymbol("a"),
			Typ: ir.IntType(),
		})
	}
	rank1SymbolicMulAxis = func() ir.ArrayRank {
		return newRank(&ir.BinaryExpr{
			Src: &ast.BinaryExpr{Op: token.MUL},
			X:   newSymbol("a"),
			Y:   newSymbol("a"),
			Typ: ir.IntType(),
		})
	}
	genericRankFunc = func() ir.ArrayRank {
		return ir.NewRankInfer(nil, newRank(newSymbol("a")))
	}
	axisGroupRankFunc = func() ir.ArrayRank {
		symbolicAxisNames["M"] = true
		m := irhelper.AxisGroup("M")
		return newRank(irhelper.Ident(m.OrigField().Storage()))
	}

	exampleRanks = []rankFunc{
		scalarRankFunc,
		rank2RankFunc,
		rank2Plus2RankFunc,
		rank4RankFunc,
		rank2SymbolicAxis,
		rank1SymbolicAddAxis,
		rank1SymbolicMulAxis,
		genericRankFunc,
		axisGroupRankFunc,
	}

	primitiveTypes = []ir.Type{
		ir.BoolType(),
		ir.Int32Type(),
		ir.Int64Type(),
		ir.Bfloat16Type(),
		ir.Float32Type(),
		ir.Float64Type(),
		ir.Uint32Type(),
		ir.Uint64Type(),
	}

	allTypes = append(
		primitiveTypes,
		ir.NumberIntType(), ir.NumberFloatType(), ir.StringType(),
	)

	symbolicAxisNames = make(map[string]bool)
)

func newRank(exprs ...ir.Expr) *ir.Rank {
	axes := make([]ir.AxisLengths, len(exprs))
	for i, expr := range exprs {
		axes[i] = &ir.AxisExpr{X: expr}
	}
	return &ir.Rank{Ax: axes}
}

func newSymbol(name string) *ir.Ident {
	vr := irhelper.LocalVar(name, ir.IntType())
	symbolicAxisNames[name] = true
	return irhelper.Ident(vr)
}

func declareVariable(file *ir.File, name string, opts []options.PackageOption) ([]options.PackageOption, error) {
	decl := &ir.VarSpec{
		FFile: file,
		TypeV: ir.IntType(),
	}
	varExpr := &ir.VarExpr{
		Decl:  decl,
		VName: &ast.Ident{Name: name},
	}
	decl.Exprs = []*ir.VarExpr{varExpr}
	file.Package.Decls.Vars = append(file.Package.Decls.Vars, decl)
	opt, err := compeval.NewOptionVariable(varExpr)
	if err != nil {
		return nil, err
	}
	opts = append(opts, opt)
	return opts, nil
}

func makeArrayTypes(types []ir.Type, ranker rankFunc) []ir.Type {
	result := make([]ir.Type, len(types))
	for i, typ := range types {
		result[i] = ir.NewArrayType(&ast.ArrayType{}, typ, ranker())
	}
	return result
}

func makeNamedType(typ ir.Type) *ir.NamedType {
	return &ir.NamedType{
		Src:        &ast.TypeSpec{Name: irhelper.IdentAST("named_" + typ.ReferString(nil))},
		FFile:      testFile,
		Underlying: ir.TypeExpr(nil, typ),
		Meths:      []ir.PkgFunc{},
	}
}

type fetcherTesting struct {
	file *ir.File
	eval ir.Evaluator
}

var _ ir.Fetcher = (*fetcherTesting)(nil)

func newFetcherTesting() (*fetcherTesting, error) {
	file := testFile
	var packageOptions []options.PackageOption
	for symbol := range symbolicAxisNames {
		var err error
		packageOptions, err = declareVariable(file, symbol, packageOptions)
		if err != nil {
			return nil, err
		}
	}
	hostEval := compeval.NewRegistry(nil, interp.Runners())
	itp, err := interp.New(hostEval, packageOptions)
	if err != nil {
		return nil, err
	}
	ctx, err := itp.ForFile(file)
	if err != nil {
		return nil, err
	}
	return &fetcherTesting{
		file: file,
		eval: ctx,
	}, nil
}
func (f *fetcherTesting) File() *ir.File {
	return f.file
}

func (f *fetcherTesting) EvalExpr(expr ir.Expr) (ir.Element, error) {
	return compeval.EvalExpr(f.eval, expr)
}

func (f *fetcherTesting) BuildExpr(src ast.Expr) (ir.Expr, bool) {
	panic("not implemented")
}

func (*fetcherTesting) IsDefined(string) bool {
	return false
}

func (f *fetcherTesting) Sub(*ir.File, map[string]ir.Element) (ir.Evaluator, error) {
	panic("not implemented")
}

func (f *fetcherTesting) Err() *fmterr.Appender {
	return nil
}

func (f *fetcherTesting) Compare(x, y ir.Element) (bool, error) {
	return algcmp.Equal(f.eval, x, y)
}

func TestIsExported(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"∇f", false},
		{"_private", false},
		{"1private", false},
		{"private", false},
		{"Public", true},
		{"ℒ", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ir.IsExported(tc.name); got != tc.want {
				t.Errorf("IsExported(%q) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

// testTypeMatrix returns a string representation of the results of typeFunc `f` applied
// to pairs of types drawn from `a` and `b`, with elements of `a` presented as rows and `b`
// in columns.
//
// True is represented with 'X'.
func testTypeMatrix(t *testing.T, a, b []ir.Type, f typeFunc) string {
	maxLen := 0
	for _, typ := range a {
		maxLen = max(maxLen, len(typ.ReferString(nil)))
	}

	fetcher, err := newFetcherTesting()
	if err != nil {
		t.Fatalf("%+v", err)
	}

	var result strings.Builder
	result.WriteString("---\n")
	for _, typeA := range a {
		fmt.Fprintf(&result, "%*s: ", maxLen, ir.Stringer(typeA))
		for _, typeB := range b {
			ok, err := f(typeA, fetcher, typeB)
			if err != nil {
				t.Error(err)
			}
			if ok {
				result.WriteRune('X')
			} else {
				result.WriteRune(' ')
			}
		}
		result.WriteRune('\n')
	}
	return result.String()
}

func TestTypeEquals(t *testing.T) {
	// Types are equal only to themselves:
	const want = (`---
        bool: X          
       int32:  X         
       int64:   X        
    bfloat16:    X       
     float32:     X      
     float64:      X     
      uint32:       X    
      uint64:        X   
  int number:         X  
float number:          X 
      string:           X
`)

	matrix := testTypeMatrix(t, allTypes, allTypes, ir.Type.Equal)
	if matrix != want {
		t.Errorf("Unexpected type Equal() matrix; got:\n%s\nwant:\n%s", matrix, want)
	}
}

func TestTypeAssignableTo(t *testing.T) {
	// Each scalar type is assignable to itself, and numbers additionally assign to concrete types.
	const want = (`---
        bool: X          
       int32:  X         
       int64:   X        
    bfloat16:    X       
     float32:     X      
     float64:      X     
      uint32:       X    
      uint64:        X   
  int number:  XXXXXXXXX 
float number:    XXX   X 
      string:           X
`)

	matrix := testTypeMatrix(t, allTypes, allTypes, ir.Type.AssignableTo)
	if matrix != want {
		t.Errorf("Unexpected type AssignableTo() matrix; got:\n%s\nwant:\n%sdiff:\n%s", matrix, want, cmp.Diff(matrix, want))
	}
}

func TestTypeConvertibleTo(t *testing.T) {
	primitiveGenericRankArrayTypes := makeArrayTypes(primitiveTypes, genericRankFunc)

	cases := []struct {
		name   string
		a, b   []ir.Type
		matrix string
	}{
		// Every type is convertible to all other types except string.
		{"scalar-all", allTypes, allTypes, (`---
        bool: XXXXXXXXXX 
       int32: XXXXXXXXXX 
       int64: XXXXXXXXXX 
    bfloat16: XXXXXXXXXX 
     float32: XXXXXXXXXX 
     float64: XXXXXXXXXX 
      uint32: XXXXXXXXXX 
      uint64: XXXXXXXXXX 
  int number:            
float number:            
      string:           X
`)},
		// [...]T converts to all other [...]U for primitive type T, U.
		{"generic-array-all", primitiveGenericRankArrayTypes, primitiveGenericRankArrayTypes, (`---
    [a]bool: XXXXXXXX
   [a]int32: XXXXXXXX
   [a]int64: XXXXXXXX
[a]bfloat16: XXXXXXXX
 [a]float32: XXXXXXXX
 [a]float64: XXXXXXXX
  [a]uint32: XXXXXXXX
  [a]uint64: XXXXXXXX
`)},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			matrix := testTypeMatrix(t, testCase.a, testCase.b, ir.Type.ConvertibleTo)
			if matrix != testCase.matrix {
				t.Errorf("Unexpected type ConvertibleTo() matrix; got:\n%s\nwant:\n%s", matrix, testCase.matrix)
			}
		})
	}
}

func TestArrayAtomicEqual(t *testing.T) {
	fetcher, err := newFetcherTesting()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		ranker rankFunc
		equal  bool
	}{
		// Ensure that [<nil>]T{...} == T and vice versa.
		{scalarRankFunc, true},
		// However, [2]T{...} != T.
		{rank2RankFunc, false},
		// [...]T{...} != T
		{genericRankFunc, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.ranker().SourceString(nil), func(t *testing.T) {
			for _, typ := range primitiveTypes {
				arrayType := ir.NewArrayType(&ast.ArrayType{}, typ, testCase.ranker())
				equal, err := arrayType.Equal(fetcher, typ)
				if err != nil {
					t.Error(err)
				}
				if equal != testCase.equal {
					t.Errorf("Expected %s.Equal(%s) = %v, got %v", arrayType, typ, testCase.equal, equal)
				}

				equal, err = typ.Equal(fetcher, arrayType)
				if err != nil {
					t.Error(err)
				}
				if equal != testCase.equal {
					t.Errorf("Expected %s.Equal(%s) = %v, got %v", typ, arrayType, testCase.equal, equal)
				}
			}
		})
	}
}

func TestNamedTypes(t *testing.T) {
	for _, typ := range allTypes {
		if irkind.IsNumber(typ.Kind()) {
			continue
		}
		// Named types define a new type that is distinct from the underlying type.
		namedType := makeNamedType(typ)

		if eq, err := namedType.Equal(nil, namedType); !eq || err != nil {
			t.Errorf("Expected %s.Equal(%s) = (true, nil); got (%v, %v)", namedType.Name(), namedType.Name(), eq, err)
		}
		if eq, err := namedType.Equal(nil, typ); eq || err != nil {
			t.Errorf("Expected %s.Equal(%s) = (false, nil); got (%v, %v)", namedType.Name(), typ.ReferString(nil), eq, err)
		}
		if eq, err := typ.Equal(nil, namedType); eq || err != nil {
			t.Errorf("Expected %s.Equal(%s) = (false, nil); got (%v, %v)", typ.ReferString(nil), namedType.Name(), eq, err)
		}

		if eq, err := namedType.AssignableTo(nil, namedType); !eq || err != nil {
			t.Errorf("Expected %s.AssignableTo(%s) = (true, nil); got (%v, %v)", namedType.Name(), namedType.Name(), eq, err)
		}
		if eq, err := namedType.AssignableTo(nil, typ); eq || err != nil {
			t.Errorf("Expected %s.AssignableTo(%s) = (false, nil); got (%v, %v)", namedType.Name(), typ.ReferString(nil), eq, err)
		}
		if eq, err := typ.AssignableTo(nil, namedType); eq || err != nil {
			t.Errorf("Expected %s.AssignableTo(%s) = (false, nil); got (%v, %v)", typ.ReferString(nil), namedType.Name(), eq, err)
		}

		// Named types are convertible to themselves, plus their exact underlying type and vice-versa.
		if eq, err := namedType.ConvertibleTo(nil, namedType); !eq || err != nil {
			t.Errorf("Expected %s.ConvertibleTo(%s) = (true, nil); got (%v, %v)", namedType.Name(), namedType.Name(), eq, err)
		}
		if eq, err := namedType.ConvertibleTo(nil, typ); !eq || err != nil {
			t.Errorf("Expected %s.ConvertibleTo(%s) = (true, nil); got (%v, %v)", namedType.Name(), typ.ReferString(nil), eq, err)
		}
		if eq, err := typ.ConvertibleTo(nil, namedType); !eq || err != nil {
			t.Errorf("Expected %s.ConvertibleTo(%s) = (true, nil); got (%v, %v)", typ.ReferString(nil), namedType.Name(), eq, err)
		}
	}
}

// testRankMatrix returns a string representation of the results of typeFunc `f` applied
// to pairs of arrays with ranks drawn from `ranks`.
//
// The typeFunc comparison is applied to all primitive types, which are expected to behave
// identically.
//
// True is represented with 'X'.
func testRankMatrix(t *testing.T, ranks []rankFunc, f typeFunc) string {
	maxLen := 0
	for _, rank := range ranks {
		maxLen = max(maxLen, len(rank().SourceString(nil)))
	}

	fetcher, err := newFetcherTesting()
	if err != nil {
		t.Fatal(err)
	}

	var result strings.Builder
	result.WriteString("---\n")
	for _, rankA := range ranks {
		srcA := ir.String(rankA())
		fmt.Fprintf(&result, "%*s: ", maxLen, srcA)
		for _, rankB := range ranks {
			ok := true
			for _, typ := range primitiveTypes {
				typeA := ir.NewArrayType(&ast.ArrayType{}, typ, rankA())
				typeB := ir.NewArrayType(&ast.ArrayType{}, typ, rankB())
				typeOk, err := f(typeA, fetcher, typeB)
				if err != nil {
					t.Errorf("error with types %s and %s:\n%+v", typeA.ReferString(nil), typeB.ReferString(nil), err)
				}
				ok = ok && typeOk
			}
			if ok {
				result.WriteRune('X')
			} else {
				result.WriteRune(' ')
			}
		}
		result.WriteRune('\n')
	}
	return result.String()
}

func TestArrayRanksEqual(t *testing.T) {
	const want = `---
       : X        
    [2]:  X       
[2 + 2]:   XX     
    [4]:   XX     
 [a][a]:     X    
[a + a]:      X   
[a * a]:       X  
    [a]:        X 
    [M]:         X
`

	matrix := testRankMatrix(t, exampleRanks, ir.Type.Equal)
	if matrix != want {
		t.Errorf("Unexpected type Equal() matrix; got:\n%s\nwant:\n%s", matrix, want)
	}
}

func TestArrayRanksAssignableTo(t *testing.T) {
	const want = `---
       : X        
    [2]:  X       
[2 + 2]:   XX     
    [4]:   XX     
 [a][a]:     X    
[a + a]:      X   
[a * a]:       X  
    [a]:        X 
    [M]:         X
`

	matrix := testRankMatrix(t, exampleRanks, ir.Type.AssignableTo)
	if matrix != want {
		t.Errorf("Unexpected type AssignableTo() matrix; got:\n%s\nwant:\n%s", matrix, want)
	}
}

func TestArrayRanksConvertibleTo(t *testing.T) {
	const want = `---
       : X        
    [2]:  X       
[2 + 2]:   XX     
    [4]:   XX     
 [a][a]:     X X  
[a + a]:      X   
[a * a]:     X X  
    [a]:        X 
    [M]:         X
`
	matrix := testRankMatrix(t, exampleRanks, ir.Type.ConvertibleTo)
	if matrix != want {
		t.Errorf("Unexpected type ConvertibleTo() matrix; got:\n%s\nwant:\n%s", matrix, want)
	}
}

func makeTypeSet(typs ...ir.Type) *ir.Interface {
	return ir.NewInterface(nil, typs, nil)
}

var (
	emptySet = makeTypeSet()
	boolSet  = makeTypeSet(ir.BoolType())
	sintSet  = makeTypeSet(ir.Int32Type(), ir.Int64Type())
	uintSet  = makeTypeSet(ir.Uint32Type(), ir.Uint64Type())
	intSet   = makeTypeSet(ir.Int32Type(), ir.Int64Type(), ir.Uint32Type(), ir.Uint64Type())

	allSets = []ir.Type{emptySet, boolSet, sintSet, uintSet, intSet}
)

func TestTypeSetEquals(t *testing.T) {
	const want = (`---
                                    any: X    
                     interface { bool }:  X   
              interface { int32|int64 }:   X  
            interface { uint32|uint64 }:    X 
interface { int32|int64|uint32|uint64 }:     X
`)

	matrix := testTypeMatrix(t, allSets, allSets, ir.Type.Equal)
	if matrix != want {
		t.Errorf("Unexpected type Equal() matrix; got:\n%s\nwant:\n%s", matrix, want)
	}
}

func TestTypeSetAssignableTo(t *testing.T) {
	const want = (`---
                                    any: X    
                     interface { bool }: XX   
              interface { int32|int64 }: X X X
            interface { uint32|uint64 }: X  XX
interface { int32|int64|uint32|uint64 }: X   X
`)

	matrix := testTypeMatrix(t, allSets, allSets, ir.Type.AssignableTo)
	if matrix != want {
		t.Errorf("Unexpected type AssignableTo() matrix; got:\n%s\nwant:\n%s", matrix, want)
	}
}

func TestTypeSetAssignableToAllTypes(t *testing.T) {
	// Note that the horizontal axis here is all types (bool, int32, ..., string).
	const want = (`---
                                    any:            
                     interface { bool }: X          
              interface { int32|int64 }:            
            interface { uint32|uint64 }:            
interface { int32|int64|uint32|uint64 }:            
`)

	matrix := testTypeMatrix(t, allSets, allTypes, ir.Type.AssignableTo)
	if matrix != want {
		t.Errorf("Unexpected type AssignableTo() matrix; got:\n%s\nwant:\n%s", matrix, want)
	}
}

func TestTypeSetAssignableFromAllTypes(t *testing.T) {
	// Note that the horizontal axis here is all type sets.
	const want = (`---
        bool: XX   
       int32: X X X
       int64: X X X
    bfloat16: X    
     float32: X    
     float64: X    
      uint32: X  XX
      uint64: X  XX
  int number:   XXX
float number:      
      string: X    
`)

	matrix := testTypeMatrix(t, allTypes, allSets, ir.Type.AssignableTo)
	if matrix != want {
		t.Errorf("Unexpected type AssignableTo() matrix; got:\n%s\nwant:\n%s", matrix, want)
	}
}

func TestTypeSetConvertibleTo(t *testing.T) {
	const want = (`---
                                    any: X    
                     interface { bool }:  X   
              interface { int32|int64 }:   X  
            interface { uint32|uint64 }:    X 
interface { int32|int64|uint32|uint64 }:     X
`)

	matrix := testTypeMatrix(t, allSets, allSets, ir.Type.ConvertibleTo)
	if matrix != want {
		t.Errorf("Unexpected type ConvertibleTo() matrix; got:\n%s\nwant:\n%s", matrix, want)
	}
}

func TestTypeSetConvertibleToAllTypes(t *testing.T) {
	// Note that the horizontal axis here is all types (bool, int32, ..., string). In short, the non-
	// empty type sets contain only types that can convert to every other type except string.
	const want = (`---
                                    any:            
                     interface { bool }: XXXXXXXXXX 
              interface { int32|int64 }: XXXXXXXXXX 
            interface { uint32|uint64 }: XXXXXXXXXX 
interface { int32|int64|uint32|uint64 }: XXXXXXXXXX 
`)

	matrix := testTypeMatrix(t, allSets, allTypes, ir.Type.ConvertibleTo)
	if matrix != want {
		t.Errorf("Unexpected type ConvertibleTo() matrix; got:\n%s\nwant:\n%s", matrix, want)
	}
}

func TestTypeSetCapabilities(t *testing.T) {
	cases := []struct {
		set *ir.Interface

		supportOperators bool
		isDataType       bool
		isInteger        bool
		isFloat          bool
		isSigned         bool
	}{
		{emptySet, false, false, false, false, false},
		{boolSet, true, true, false, false, false},
		{sintSet, true, true, true, false, true},
		{uintSet, true, true, true, false, false},
		{intSet, true, true, true, false, false},
		{makeTypeSet(ir.DefaultFloatType), true, true, false, true, true},
	}
	for _, testCase := range cases {
		t.Run(testCase.set.ReferString(nil), func(t *testing.T) {
			if got := ir.SupportOperators(testCase.set); got != testCase.supportOperators {
				t.Errorf("SupportsOperator(%s) returned %v; want %v", testCase.set.ReferString(nil), got, testCase.supportOperators)
			}
			if got := ir.IsDataType(testCase.set); got != testCase.isDataType {
				t.Errorf("IsDataType(%s) returned %v; want %v", testCase.set.ReferString(nil), got, testCase.isDataType)
			}
			if got := ir.IsInteger(testCase.set); got != testCase.isInteger {
				t.Errorf("IsInteger(%s) returned %v; want %v", testCase.set.ReferString(nil), got, testCase.isInteger)
			}
			if got := ir.IsFloat(testCase.set); got != testCase.isFloat {
				t.Errorf("IsFloat(%s) returned %v; want %v", testCase.set.ReferString(nil), got, testCase.isFloat)
			}
			if got := ir.IsSigned(testCase.set); got != testCase.isSigned {
				t.Errorf("IsSigned(%s) returned %v; want %v", testCase.set.ReferString(nil), got, testCase.isSigned)
			}
		})
	}
}

type definerAndSourcer struct {
	defined string
	sourced string
}

func (d definerAndSourcer) Type() ir.Type                { return ir.IntType() }
func (d definerAndSourcer) DefineString(*ir.File) string { return d.defined }
func (d definerAndSourcer) SourceString(*ir.File) string { return d.sourced }

func TestDefineString(t *testing.T) {
	named := newNamedType("S", ir.Int32Type())
	genericNamed := newNamedType("GenS", ir.Int32Type())
	genericNamed.GenParams.SetFields(irhelper.Fields("T", ir.AnyType()))
	fn := &ir.FuncDecl{
		FFile: testFile,
		Src:   &ast.FuncDecl{Name: irhelper.IdentAST("f")},
		FType: irhelper.FuncType(nil, nil, irhelper.Fields(), irhelper.Fields(ir.Int32Type())),
		Body:  irhelper.SingleReturn(irhelper.IntNumberAs(42, ir.Int32Type())),
	}
	for _, tc := range []struct {
		name string
		from *ir.File
		el   ir.Element
		want string
	}{
		{
			name: "StringDefiner/FuncDecl",
			from: testFile,
			el:   fn,
			want: "func f() int32 {\n\treturn 42\n}",
		},
		{
			name: "StringDefiner/NamedTypeFromOtherFile",
			from: nil,
			el:   named,
			want: "ir_test.S",
		},
		{
			name: "StringDefiner/NamedTypeFromSameFile",
			from: testFile,
			el:   named,
			want: "S",
		},
		{
			name: "StringDefiner/GenericNamedTypeFromOtherFile",
			from: nil,
			el:   genericNamed,
			want: "ir_test.GenS[T any]",
		},
		{
			name: "StringDefiner/GenericNamedTypeFromSameFile",
			from: testFile,
			el:   genericNamed,
			want: "GenS[T any]",
		},
		{
			name: "StringDefinerAndSourcer",
			from: testFile,
			el:   definerAndSourcer{defined: "defined", sourced: "sourced"},
			want: "defined",
		},
		{
			name: "StringSourcer/Number",
			from: testFile,
			el:   irhelper.IntNumberAs(42, ir.Int32Type()),
			want: "42",
		},
		{
			name: "StringSourcer/TypeValExprFromOtherFile",
			from: nil,
			el:   ir.TypeExpr(nil, named),
			want: "ir_test.S",
		},
		{
			name: "StringSourcer/TypeValExprFromSameFile",
			from: testFile,
			el:   ir.TypeExpr(nil, named),
			want: "S",
		},
		{
			name: "StringSourcer/GenericTypeValExprFromOtherFile",
			from: nil,
			el:   ir.TypeExpr(nil, genericNamed),
			want: "ir_test.GenS",
		},
		{
			name: "StringSourcer/GenericTypeValExprFromSameFile",
			from: testFile,
			el:   ir.TypeExpr(nil, genericNamed),
			want: "GenS",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ir.DefineString(tc.from, tc.el); got != tc.want {
				t.Errorf("DefineString(%v, %T) = %q, want %q", tc.from, tc.el, got, tc.want)
			}
		})
	}
}

func TestUnknownAndNamedTypeAssignableTo(t *testing.T) {
	arr := irhelper.ArrayType(ir.Float32Type(), 2)
	namedA, namedACopy, namedB := newNamedType("A", ir.Int32Type()), newNamedType("A", ir.Int32Type()), newNamedType("B", ir.Int32Type())
	namedVec, namedVecCopy := newNamedType("Vec", arr), newNamedType("Vec", arr)
	for _, tc := range []struct {
		from, to ir.Type
		want     bool
	}{
		{ir.UnknownType(), arr, true},
		{arr, ir.UnknownType(), true},
		{ir.UnknownType(), ir.UnknownType(), true},
		{ir.UnknownType(), namedA, false},
		{namedA, namedACopy, true},
		{namedA, namedB, false},
		{namedVec, namedVecCopy, true},
		{namedVec, namedB, false},
	} {
		t.Run(fmt.Sprintf("%s_to_%s", tc.from.ReferString(nil), tc.to.ReferString(nil)), func(t *testing.T) {
			got, err := ir.AssignableTo(nil, tc.from, tc.to)
			if err != nil || got != tc.want {
				t.Errorf("AssignableTo(%s, %s) = (%v, %v), want (%v, nil)", tc.from.ReferString(nil), tc.to.ReferString(nil), got, err, tc.want)
			}
		})
	}
}

type unknownElement struct{}

func (unknownElement) Type() ir.Type { return ir.UnknownType() }

func TestInterpreterCompare(t *testing.T) {
	itp, err := interp.New(compeval.NewRegistry(nil, interp.Runners()), nil)
	if err != nil {
		t.Fatalf("interp.New failed: %v", err)
	}
	fitp, err := itp.ForFile(testFile)
	if err != nil {
		t.Fatalf("itp.ForFile failed: %v", err)
	}
	two, err := fitp.EvalExpr(irhelper.IntNumberAs(2, ir.IntType()))
	if err != nil {
		t.Fatalf("EvalExpr(2) failed: %v", err)
	}
	three, err := fitp.EvalExpr(irhelper.IntNumberAs(3, ir.IntType()))
	if err != nil {
		t.Fatalf("EvalExpr(3) failed: %v", err)
	}
	for _, tc := range []struct {
		name string
		x, y ir.Element
		want bool
	}{
		{"equal_ints", two, two, true},
		{"unequal_ints", two, three, false},
		{"rhs_unknown", two, unknownElement{}, true},
		{"lhs_unknown", unknownElement{}, two, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := fitp.Compare(tc.x, tc.y)
			if err != nil || got != tc.want {
				t.Errorf("Compare(%v, %v) = (%v, %v), want (%v, nil)", tc.x, tc.y, got, err, tc.want)
			}
		})
	}
	if ok, err := ir.AssignableTo(fitp, irhelper.ArrayType(ir.Float32Type(), 2), irhelper.ArrayType(ir.Float32Type(), 3)); err != nil || ok {
		t.Errorf("AssignableTo([2]float32, [3]float32) = (%v, %v), want (false, nil)", ok, err)
	}
}

func TestExprSourceString(t *testing.T) {
	ident := func(name string) *ir.Ident {
		return &ir.Ident{Src: irhelper.IdentAST(name)}
	}
	bin := func(op token.Token, x, y ir.Expr) *ir.BinaryExpr {
		return &ir.BinaryExpr{
			Src: &ast.BinaryExpr{Op: op},
			X:   x,
			Y:   y,
		}
	}
	otherFile := &ir.File{
		Package: &ir.Package{
			Name:  &ast.Ident{Name: "other"},
			Decls: &ir.Declarations{},
		},
	}
	pkgFn := &ir.FuncDecl{
		FFile: testFile,
		Src:   &ast.FuncDecl{Name: irhelper.IdentAST("F")},
		FType: irhelper.FuncType(nil, nil, irhelper.Fields(), irhelper.Fields(ir.Int32Type())),
	}

	for _, tc := range []struct {
		from *ir.File
		expr ir.Expr
		want string
	}{
		{
			expr: bin(token.EQL, bin(token.REM, ident("n"), irhelper.IntNumberAs(2, ir.IntType())), irhelper.IntNumberAs(0, ir.IntType())),
			want: "n%2 == 0",
		},
		{
			expr: bin(token.MUL, bin(token.ADD, ident("a"), ident("b")), ident("c")),
			want: "(a + b) * c",
		},
		{
			expr: bin(token.SUB, ident("a"), bin(token.SUB, ident("b"), ident("c"))),
			want: "a - (b - c)",
		},
		{
			expr: bin(token.ADD, ident("a"), bin(token.MUL, ident("b"), ident("c"))),
			want: "a + b*c",
		},
		{
			expr: &ir.NumberInt{Val: big.NewInt(7)},
			want: "7",
		},
		{
			expr: &ir.NumberInt{Src: &ast.BasicLit{}, Val: big.NewInt(9)},
			want: "9",
		},
		{
			expr: &ir.NumberFloat{Val: big.NewFloat(1.5)},
			want: "1.5",
		},
		{
			expr: &ir.NumberFloat{Src: &ast.BasicLit{}, Val: big.NewFloat(2.5)},
			want: "2.5",
		},
		{
			expr: &ir.Ident{Stor: pkgFn},
			want: "F",
		},
		{
			from: otherFile,
			expr: &ir.Ident{Src: pkgFn.NameDef(), Stor: pkgFn},
			want: "ir_test.F",
		},
		{
			expr: &ir.SelectorExpr{
				X:    ident("s"),
				Stor: &ir.LocalVarStorage{Src: irhelper.IdentAST("a"), Typ: ir.Float32Type()},
			},
			want: "s.a",
		},
		{
			expr: &ir.SelectorExpr{
				Src: &ast.SelectorExpr{Sel: irhelper.IdentAST("b")},
				X:   &ir.PackageRef{X: ident("pkg")},
			},
			want: "pkg.b",
		},
		{
			expr: &ir.PackageRef{X: ident("pkg")},
			want: "pkg",
		},
		{
			expr: &ir.SliceExpr{
				X: ident("s"),
				Axes: []ir.SliceAxis{
					{Low: ident("i")},
					{High: &ir.NumberInt{Src: &ast.BasicLit{Kind: token.INT, Value: "2"}, Val: big.NewInt(2)}},
				},
			},
			want: "s[i:][:2]",
		},
		{
			expr: &ir.SliceExpr{X: ident("s"), Axes: []ir.SliceAxis{{Low: irhelper.IntNumberAs(1, ir.IntType()), High: irhelper.IntNumberAs(3, ir.IntType()), Stride: irhelper.IntNumberAs(2, ir.IntType())}}},
			want: "s[1:3:2]",
		},
		{
			expr: &ir.SliceExpr{X: ident("s"), Axes: []ir.SliceAxis{{Stride: irhelper.IntNumberAs(2, ir.IntType())}}},
			want: "s[::2]",
		},
		{
			expr: &ir.SliceExpr{X: ident("s"), Axes: []ir.SliceAxis{{Src: &ast.SliceExpr{Slice3: true}, Low: irhelper.IntNumberAs(1, ir.IntType()), High: irhelper.IntNumberAs(3, ir.IntType())}}},
			want: "s[1:3:]",
		},
		{
			expr: &ir.SliceExpr{X: ident("s"), Axes: []ir.SliceAxis{{Src: &ast.SliceExpr{Slice3: true}}}},
			want: "s[::]",
		},
	} {
		t.Run(tc.want, func(t *testing.T) {
			if got := tc.expr.SourceString(tc.from); got != tc.want {
				t.Errorf("SourceString() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFieldListEqual(t *testing.T) {
	fetcher, err := newFetcherTesting()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name           string
		a, b           *ir.FieldList
		equal, eqTypes bool
	}{
		{
			name:    "nil lists",
			equal:   true,
			eqTypes: true,
		},
		{
			name:    "empty and nil lists",
			a:       irhelper.Fields(),
			equal:   true,
			eqTypes: true,
		},
		{
			name:    "same names and types",
			a:       irhelper.Fields("x", ir.Float32Type(), "y", ir.Int32Type()),
			b:       irhelper.Fields("x", ir.Float32Type(), "y", ir.Int32Type()),
			equal:   true,
			eqTypes: true,
		},
		{
			name:    "grouped and ungrouped fields",
			a:       irhelper.Fields("x", "y", ir.Float32Type()),
			b:       irhelper.Fields("x", ir.Float32Type(), "y", ir.Float32Type()),
			equal:   true,
			eqTypes: true,
		},
		{
			name:    "different names",
			a:       irhelper.Fields("x", ir.Float32Type()),
			b:       irhelper.Fields("y", ir.Float32Type()),
			eqTypes: true,
		},
		{
			name:    "named and unnamed fields",
			a:       irhelper.Fields("x", ir.Float32Type()),
			b:       irhelper.Fields(ir.Float32Type()),
			eqTypes: true,
		},
		{
			name:    "unnamed fields",
			a:       irhelper.Fields(ir.Float32Type(), ir.Int32Type()),
			b:       irhelper.Fields(ir.Float32Type(), ir.Int32Type()),
			equal:   true,
			eqTypes: true,
		},
		{
			name: "different types",
			a:    irhelper.Fields("x", ir.Float32Type()),
			b:    irhelper.Fields("x", ir.Float64Type()),
		},
		{
			name: "different lengths",
			a:    irhelper.Fields("x", ir.Float32Type()),
			b:    irhelper.Fields("x", ir.Float32Type(), "y", ir.Float32Type()),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, dir := range []struct{ x, y *ir.FieldList }{{tc.a, tc.b}, {tc.b, tc.a}} {
				equal, err := dir.x.Equal(fetcher, dir.y)
				if err != nil {
					t.Fatal(err)
				}
				if equal != tc.equal {
					t.Errorf("(%s).Equal(%s) = %v, want %v", fieldListString(dir.x), fieldListString(dir.y), equal, tc.equal)
				}
				eqTypes, err := dir.x.EqualTypes(fetcher, dir.y)
				if err != nil {
					t.Fatal(err)
				}
				if eqTypes != tc.eqTypes {
					t.Errorf("(%s).EqualTypes(%s) = %v, want %v", fieldListString(dir.x), fieldListString(dir.y), eqTypes, tc.eqTypes)
				}
			}
		})
	}
}

func fieldListString(l *ir.FieldList) string {
	if l == nil {
		return "<nil>"
	}
	return l.SourceString(nil)
}

type testSpecialiser struct {
	ir.Specialiser
	errs   fmterr.Errors
	tParam *ir.GenericTypeParam
	nParam *ir.GenericNonTypeParam
	nVal   ir.Expr
}

func (s *testSpecialiser) Err() *fmterr.Appender { return s.errs.NewAppender(token.NewFileSet()) }
func (s *testSpecialiser) TypeFor(ir.GenericParam) *ir.TypeGenericValue {
	return ir.NewTypeExprGenericValue(s.tParam, ir.TypeExpr(nil, ir.Int32Type()))
}
func (s *testSpecialiser) NonTypeFor(param ir.GenericParam) *ir.NonTypeGenericValue {
	if param == s.nParam && s.nVal != nil {
		return ir.NewNonTypeGenericValue(s.nParam, s.nVal)
	}
	return nil
}

func TestSliceExprSpecialise(t *testing.T) {
	tParam := ir.NewGenericTypeParam(irhelper.Field("T", ir.AnyType(), nil))
	nParam := irhelper.AxisLenName("stride")
	strideVal := irhelper.IntNumberAs(2, ir.IntType())
	spec, m, x := &testSpecialiser{tParam: tParam, nParam: nParam, nVal: strideVal}, irhelper.IdentAST("m"), &ir.Ident{Src: irhelper.IdentAST("s")}
	macro := &ir.FuncCallExpr{Src: &ast.CallExpr{Fun: m}, Callee: &ir.MacroCallExpr{X: &ir.FuncCallExpr{Src: &ast.CallExpr{Fun: m}, Callee: irhelper.FuncDeclCallee("m", irhelper.FuncType(nil, nil, irhelper.Fields(), irhelper.Fields(ir.IntType())))}}}
	validTyp := irhelper.SliceType(ir.TypeExpr(nil, tParam), 1)
	got, ok := (&ir.SliceExpr{X: x, Axes: []ir.SliceAxis{{Low: irhelper.IntNumberAs(1, ir.IntType())}}, Typ: validTyp}).Specialise(spec)
	if !ok || got.Type().ReferString(nil) != "[]int32" || got.(*ir.SliceExpr).Axes[0].High != nil || got.(*ir.SliceExpr).Axes[0].Stride != nil {
		t.Fatalf("Specialise() = (%v, %v), want ([]int32, nil High, nil Stride, true)", got, ok)
	}
	gotStride, ok := (&ir.SliceExpr{X: x, Axes: []ir.SliceAxis{{Low: irhelper.IntNumberAs(1, ir.IntType()), Stride: irhelper.Ident(nParam)}}, Typ: validTyp}).Specialise(spec)
	if !ok {
		t.Fatalf("Specialise(with stride) = (%v, false), want true", gotStride)
	}
	if gotStride.(*ir.SliceExpr).Axes[0].Stride != strideVal || gotStride.SourceString(nil) != "s[1::2]" {
		t.Fatalf("Specialise(with stride) = %q, want %q", gotStride.SourceString(nil), "s[1::2]")
	}
	for _, expr := range []*ir.SliceExpr{
		{X: macro, Axes: []ir.SliceAxis{{}}, Typ: validTyp},
		{X: x, Axes: []ir.SliceAxis{{Low: macro}}, Typ: validTyp},
		{X: x, Axes: []ir.SliceAxis{{High: macro}}, Typ: validTyp},
		{X: x, Axes: []ir.SliceAxis{{Stride: macro}}, Typ: validTyp},
		{X: x, Axes: []ir.SliceAxis{{}}, Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.NewArrayType(&ast.ArrayType{}, ir.IntType(), &ir.Rank{Ax: []ir.AxisLengths{&ir.AxisExpr{X: macro}}})), 1)},
	} {
		if _, ok := expr.Specialise(spec); ok {
			t.Errorf("Specialise(%v) = true, want false", expr)
		}
	}
}

func TestParenExprSpecialise(t *testing.T) {
	tParam := ir.NewGenericTypeParam(irhelper.Field("T", ir.AnyType(), nil))
	nParam := irhelper.AxisLenName("stride")
	strideVal := irhelper.IntNumberAs(2, ir.IntType())
	spec := &testSpecialiser{tParam: tParam, nParam: nParam, nVal: strideVal}
	sIdent := &ir.Ident{Src: irhelper.IdentAST("s")}
	validTyp := irhelper.SliceType(ir.TypeExpr(nil, tParam), 1)
	sliceExpr := &ir.SliceExpr{
		X:    sIdent,
		Axes: []ir.SliceAxis{{Low: irhelper.IntNumberAs(1, ir.IntType()), Stride: irhelper.Ident(nParam)}},
		Typ:  validTyp,
	}

	t.Run("specialises_inner_expr_and_preserves_src", func(t *testing.T) {
		src := &ast.ParenExpr{Lparen: 1, Rparen: 10, X: irhelper.IdentAST("stride")}
		origX := irhelper.Ident(nParam)
		orig := &ir.ParenExpr{Src: src, X: origX}
		got, ok := orig.Specialise(spec)
		gotParen, isParen := got.(*ir.ParenExpr)
		if !ok || !isParen || gotParen == orig || gotParen.Src != src || gotParen.X != strideVal || orig.X != origX {
			t.Fatalf("Specialise() = (%v, %v), want copy with Src=%p, X=%v, orig.X unchanged", got, ok, src, strideVal)
		}
	})

	t.Run("specialises_inner_slice_expr", func(t *testing.T) {
		src := &ast.ParenExpr{Lparen: 2, Rparen: 15, X: &ast.SliceExpr{X: sIdent.Src}}
		got, ok := (&ir.ParenExpr{Src: src, X: sliceExpr}).Specialise(spec)
		gotParen, isParen := got.(*ir.ParenExpr)
		if !ok || !isParen || gotParen.Src != src {
			t.Fatalf("Specialise() = (%v, %v), want *ir.ParenExpr with Src=%p, ok=true", got, ok, src)
		}
		if gotParen.Type().ReferString(nil) != "[]int32" || gotParen.SourceString(nil) != "(s[1::2])" {
			t.Errorf("Specialise() = (%q, %q), want (%q, %q)", gotParen.Type().ReferString(nil), gotParen.SourceString(nil), "[]int32", "(s[1::2])")
		}
	})

	t.Run("non_specialisable_inner_expr", func(t *testing.T) {
		num := &ir.NumberInt{Val: big.NewInt(1)}
		src := &ast.ParenExpr{Lparen: 3, Rparen: 5}
		orig := &ir.ParenExpr{Src: src, X: num}
		got, ok := orig.Specialise(spec)
		gotParen, isParen := got.(*ir.ParenExpr)
		if !ok || !isParen || gotParen == orig || gotParen.Src != src || gotParen.X != num {
			t.Errorf("Specialise() = (%v, %v), want new copy with Src=%p, X=%v", got, ok, src, num)
		}
	})

	t.Run("inner_specialise_failure", func(t *testing.T) {
		m := irhelper.IdentAST("m")
		macro := &ir.FuncCallExpr{Src: &ast.CallExpr{Fun: m}, Callee: &ir.MacroCallExpr{X: &ir.FuncCallExpr{Src: &ast.CallExpr{Fun: m}, Callee: irhelper.FuncDeclCallee("m", irhelper.FuncType(nil, nil, irhelper.Fields(), irhelper.Fields(ir.IntType())))}}}
		src := &ast.ParenExpr{Lparen: 4, Rparen: 8, X: macro.Src}
		got, ok := (&ir.ParenExpr{Src: src, X: macro}).Specialise(spec)
		if ok {
			t.Fatalf("Specialise(macro) = (%v, true), want false", got)
		}
		if gotParen, isParen := got.(*ir.ParenExpr); !isParen || gotParen.Src != src {
			t.Errorf("Specialise(macro) = (%v, %T), want *ir.ParenExpr with Src=%p", got, got, src)
		}
	})
}

type testUnroller struct{ subst, fail *ir.Ident }

func (u *testUnroller) SubstituteIdent(_ ir.Fetcher, id *ir.Ident) (ast.Expr, bool) {
	if id == u.fail {
		return id.Src, false
	}
	if id == u.subst {
		return &ast.BasicLit{Kind: token.INT, Value: "2"}, true
	}
	return id.Src, true
}

func (*testUnroller) SubstituteIndex(ir.Fetcher, *ir.IndexExpr) (ast.Expr, bool) { return nil, false }

type testFinder struct{ nodes []ir.IR }

func (f *testFinder) Consider(node ir.IR, _, _ token.Pos) bool {
	f.nodes = append(f.nodes, node)
	return true
}

func TestSliceExprUnrollAndVisit(t *testing.T) {
	id := func(name string) *ir.Ident { return &ir.Ident{Src: irhelper.IdentAST(name)} }
	s, a, b, k, bad := id("s"), id("a"), id("b"), id("k"), id("bad")
	urlr := &testUnroller{subst: k, fail: bad}
	for _, tc := range []struct {
		expr *ir.SliceExpr
		want string
	}{
		{&ir.SliceExpr{X: s, Axes: []ir.SliceAxis{{Low: a, High: b, Stride: k}}}, "s[a:b:2]"},
		{&ir.SliceExpr{X: s, Axes: []ir.SliceAxis{{Src: &ast.SliceExpr{Slice3: true}, Low: a, High: b}}}, "s[a:b:]"},
		{&ir.SliceExpr{X: s, Axes: []ir.SliceAxis{{Src: &ast.SliceExpr{Slice3: true}}}}, "s[::]"},
	} {
		astExpr, ok := tc.expr.Unroll(nil, urlr)
		if !ok || gxfmt.Format(astExpr) != tc.want {
			t.Errorf("Unroll() = (%q, %v), want (%q, true)", gxfmt.Format(astExpr), ok, tc.want)
		}
	}
	if _, ok := (&ir.SliceExpr{X: s, Axes: []ir.SliceAxis{{Stride: bad}}}).Unroll(nil, urlr); ok {
		t.Errorf("Unroll(bad stride) = true, want false")
	}
	sliceExpr := &ir.SliceExpr{Src: &ast.SliceExpr{X: s.Src}, X: s, Axes: []ir.SliceAxis{{Low: a, Stride: k}}}
	var f testFinder
	sliceExpr.Visit(&f)
	if len(f.nodes) != 4 || f.nodes[0] != sliceExpr || f.nodes[1] != s || f.nodes[2] != a || f.nodes[3] != k {
		t.Errorf("Visit() = %v, want [sliceExpr, s, a, k]", f.nodes)
	}
}

func TestSliceConvertibleTo(t *testing.T) {
	intSlice := ir.IntSliceType()
	floatSlice := irhelper.SliceType(ir.TypeExpr(nil, ir.Float32Type()), 1)
	mySlice := makeNamedType(intSlice)
	nestedSlice := makeNamedType(mySlice)
	myFloatSlice := makeNamedType(floatSlice)

	cases := []struct {
		name string
		src  ir.Type
		dst  ir.Type
		want bool
	}{
		{name: "slice_to_same_slice", src: intSlice, dst: intSlice, want: true},
		{name: "slice_to_named_slice", src: intSlice, dst: mySlice, want: true},
		{name: "slice_to_nested_named_slice", src: intSlice, dst: nestedSlice, want: true},
		{name: "named_slice_to_slice", src: mySlice, dst: intSlice, want: true},
		{name: "nested_named_slice_to_slice", src: nestedSlice, dst: intSlice, want: true},
		{name: "slice_to_different_slice", src: intSlice, dst: floatSlice, want: false},
		{name: "slice_to_different_named_slice", src: intSlice, dst: myFloatSlice, want: false},
		{name: "named_slice_to_different_slice", src: mySlice, dst: floatSlice, want: false},
		{name: "slice_to_scalar", src: intSlice, dst: ir.IntType(), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.src.ConvertibleTo(nil, tc.dst)
			if err != nil {
				t.Fatalf("ConvertibleTo() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("%s.ConvertibleTo(%s) = %v, want %v", tc.src.ReferString(nil), tc.dst.ReferString(nil), got, tc.want)
			}
		})
	}
}

func TestFuncDeclReferString(t *testing.T) {
	otherPkg := &ir.Package{Name: &ast.Ident{Name: "other"}}
	otherFile := &ir.File{Package: otherPkg}
	fn := &ir.FuncDecl{
		FFile: otherFile,
		Src:   &ast.FuncDecl{Name: irhelper.IdentAST("Foo")},
	}
	if got := fn.ReferString(nil); got != "Foo" {
		t.Errorf("ReferString(nil) = %q, want %q", got, "Foo")
	}
	if got := fn.ReferString(otherFile); got != "Foo" {
		t.Errorf("ReferString(same) = %q, want %q", got, "Foo")
	}
	if got := fn.ReferString(testFile); got != "other.Foo" {
		t.Errorf("ReferString(other) = %q, want %q", got, "other.Foo")
	}
	unnamed := &ir.FuncDecl{Src: &ast.FuncDecl{}}
	if got := unnamed.ReferString(testFile); got != "func" {
		t.Errorf("ReferString(unnamed nil FType) = %q, want %q", got, "func")
	}
}

func TestGenericTypeParamMethods(t *testing.T) {
	getMethod := &ir.IMethod{
		Src: &ast.Field{Names: []*ast.Ident{irhelper.IdentAST("Get")}},
		FType: irhelper.FuncType(
			nil, nil, irhelper.Fields(), irhelper.Fields(ir.Float32Type()),
		),
	}
	iface := ir.NewInterface(nil, nil, []*ir.IMethod{getMethod})
	namedIface := makeNamedType(iface)
	aliasedIface := makeNamedType(namedIface)
	unresolvedNamed := &ir.NamedType{
		Src:   &ast.TypeSpec{Name: irhelper.IdentAST("Unresolved")},
		FFile: testFile,
	}

	cases := []struct {
		name string
		tp   *ir.GenericTypeParam
		want []string
	}{
		{"inline_interface", ir.NewGenericTypeParam(irhelper.Field("G", iface, nil)), []string{"Get"}},
		{"named_interface", ir.NewGenericTypeParam(irhelper.Field("G", namedIface, nil)), []string{"Get"}},
		{"aliased_named_interface", ir.NewGenericTypeParam(irhelper.Field("G", aliasedIface, nil)), []string{"Get"}},
		{"type_set_without_methods", ir.NewGenericTypeParam(irhelper.Field("T", irhelper.TypeSet(ir.Int32Type(), ir.Int64Type()), nil)), nil},
		{"non_interface_constraint", ir.NewGenericTypeParam(irhelper.Field("F", ir.Float32Type(), nil)), nil},
		{"unresolved_named_type", ir.NewGenericTypeParam(irhelper.Field("U", unresolvedNamed, nil)), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			meths := tc.tp.Methods()
			if len(meths) != len(tc.want) {
				t.Fatalf("Methods() returned %d methods, want %d", len(meths), len(tc.want))
			}
			for i, wantName := range tc.want {
				if got := meths[i].Name(); got != wantName {
					t.Errorf("Methods()[%d].Name() = %q, want %q", i, got, wantName)
				}
			}
		})
	}
}

func TestInterfaceDefineString(t *testing.T) {
	meth := func(name string, params, results *ir.FieldList) *ir.IMethod {
		return &ir.IMethod{
			Src:   &ast.Field{Names: []*ast.Ident{irhelper.IdentAST(name)}},
			FType: irhelper.FuncType(nil, nil, params, results),
		}
	}
	getMethod := meth("Get", irhelper.Fields(), irhelper.Fields(ir.Float32Type()))
	setMethod := meth("Set", irhelper.Fields("x", ir.Float32Type()), irhelper.Fields())
	cases := []struct {
		name  string
		iface *ir.Interface
		want  string
	}{
		{"empty", ir.NewInterface(nil, nil, nil), "any"},
		{"types_only", ir.NewInterface(nil, []ir.Type{ir.Int32Type(), ir.Int64Type()}, nil), "interface { int32|int64 }"},
		{"single_method", ir.NewInterface(nil, nil, []*ir.IMethod{getMethod}), "interface { Get() float32 }"},
		{"multiple_methods", ir.NewInterface(nil, nil, []*ir.IMethod{getMethod, setMethod}), "interface { Get() float32; Set(x float32) }"},
		{"types_and_methods", ir.NewInterface(nil, []ir.Type{ir.Int32Type(), ir.Int64Type()}, []*ir.IMethod{getMethod}), "interface { int32|int64; Get() float32 }"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.iface.DefineString(nil); got != tc.want {
				t.Errorf("DefineString() = %q, want %q", got, tc.want)
			}
			if got := tc.iface.ReferString(nil); got != tc.want {
				t.Errorf("ReferString() = %q, want %q", got, tc.want)
			}
		})
	}
}

func newTestIMethod(name string) *ir.IMethod {
	return &ir.IMethod{
		Src:   &ast.Field{Names: []*ast.Ident{irhelper.IdentAST(name)}},
		FType: irhelper.FuncType(nil, nil, irhelper.Fields(), irhelper.Fields(ir.Float32Type())),
	}
}

func TestInterfaceOf(t *testing.T) {
	iface := ir.NewInterface(nil, []ir.Type{ir.Int32Type(), ir.Int64Type()}, []*ir.IMethod{newTestIMethod("Get")})
	namedIface := makeNamedType(iface)
	structT := irhelper.StructType(irhelper.Field("x", ir.Int32Type(), nil))
	unresolvedNamed := &ir.NamedType{
		Src:   &ast.TypeSpec{Name: irhelper.IdentAST("Unresolved")},
		FFile: testFile,
	}
	gtpIface := ir.NewGenericTypeParam(irhelper.Field("T", iface, nil))
	errIface, errOK := ir.InterfaceOf(ir.ErrorType())
	if !errOK || errIface == nil || len(errIface.IMethods()) != 1 || errIface.IMethods()[0].Name() != "Error" {
		t.Fatalf("InterfaceOf(ErrorType()) = (%v, %v), want *Interface with Error method", errIface, errOK)
	}

	for _, tc := range []struct {
		name      string
		typ       ir.Type
		wantIFace *ir.Interface
		wantOK    bool
	}{
		{"interface", iface, iface, true},
		{"any", ir.AnyType(), ir.AnyType().(*ir.Interface), true},
		{"named_interface", namedIface, iface, true},
		{"nested_named_interface", makeNamedType(namedIface), iface, true},
		{"error", ir.ErrorType(), errIface, true},
		{"named_error", makeNamedType(ir.ErrorType()), errIface, true},
		{"generic_type_param_interface", gtpIface, nil, false},
		{"generic_type_param_named_interface", ir.NewGenericTypeParam(irhelper.Field("T", namedIface, nil)), nil, false},
		{"atomic_array_generic_type_param", ir.NewArrayType(nil, gtpIface, &ir.Rank{}), nil, false},
		{"atomic_array_unresolved_named", ir.NewArrayType(nil, unresolvedNamed, &ir.Rank{}), nil, false},
		{"atomic_array_interface", ir.NewArrayType(nil, iface, &ir.Rank{}), nil, false},
		{"int32", ir.Int32Type(), nil, false},
		{"struct", structT, nil, false},
		{"named_struct", newNamedType("Struct", structT), nil, false},
		{"unresolved_named", unresolvedNamed, nil, false},
		{"nil", nil, nil, false},
		{"typed_nil_interface", (*ir.Interface)(nil), nil, false},
		{"typed_nil_named", (*ir.NamedType)(nil), nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, ok := ir.InterfaceOf(tc.typ); ok != tc.wantOK || got != tc.wantIFace {
				t.Errorf("InterfaceOf(%s) = (%p, %v), want (%p, %v)", tc.name, got, ok, tc.wantIFace, tc.wantOK)
			}
		})
	}
}

func TestInterfaceInspectionHelpers(t *testing.T) {
	getMethod := newTestIMethod("Get")
	iface := ir.NewInterface(nil, []ir.Type{ir.Int32Type(), ir.Int64Type()}, []*ir.IMethod{getMethod})

	gotTypes := iface.Types()
	if len(gotTypes) != 2 || gotTypes[0] != ir.Int32Type() || gotTypes[1] != ir.Int64Type() {
		t.Fatalf("Types() = %v, want [int32 int64]", gotTypes)
	}
	gotTypes[0] = ir.BoolType()
	if again := iface.Types(); again[0] != ir.Int32Type() {
		t.Errorf("Types()[0] after mutating returned slice = %v, want int32", again[0])
	}

	gotMeths := iface.IMethods()
	if len(gotMeths) != 1 || gotMeths[0] != getMethod {
		t.Fatalf("IMethods() = %v, want [getMethod]", gotMeths)
	}
	gotMeths[0] = nil
	if again := iface.IMethods(); again[0] != getMethod {
		t.Errorf("IMethods()[0] after mutating returned slice = %v, want getMethod", again[0])
	}

	if got := ir.AnyType().(*ir.Interface).Types(); len(got) != 0 {
		t.Errorf("AnyType().Types() = %v, want empty", got)
	}
	if got := ir.AnyType().(*ir.Interface).IMethods(); len(got) != 0 {
		t.Errorf("AnyType().IMethods() = %v, want empty", got)
	}
}

func TestNewInterfacePreservesIFace(t *testing.T) {
	fileA := &ir.File{Package: &ir.Package{Name: &ast.Ident{Name: "a"}}}
	fileB := &ir.File{Package: &ir.Package{Name: &ast.Ident{Name: "b"}}}
	methA, methB := newTestIMethod("A"), newTestIMethod("B")

	ifaceA := ir.NewInterface(nil, nil, []*ir.IMethod{methA})
	ifaceA.FFile = fileA
	ifaceB := ir.NewInterface(nil, nil, []*ir.IMethod{methA, methB})
	ifaceB.FFile = fileB

	if methA.IFace != ifaceA || methA.File() != fileA {
		t.Errorf("methA.IFace/File = (%p, %v), want (%p, %v)", methA.IFace, methA.File(), ifaceA, fileA)
	}
	if methB.IFace != ifaceB || methB.File() != fileB {
		t.Errorf("methB.IFace/File = (%p, %v), want (%p, %v)", methB.IFace, methB.File(), ifaceB, fileB)
	}
}

func TestGenericTypeParamEqual(t *testing.T) {
	fieldA := irhelper.Field("T", ir.AnyType(), nil)
	fieldA.Pos = 0
	fieldB := irhelper.Field("T", ir.AnyType(), nil)
	fieldB.Pos = 0
	clonedFieldA := &ir.Field{
		Group: fieldA.Group,
		Name:  fieldA.Name,
		Pos:   fieldA.Pos,
		Orig:  fieldA,
	}

	paramA1 := ir.NewGenericTypeParam(fieldA)
	paramA2 := ir.NewGenericTypeParam(fieldA)
	paramAClone := ir.NewGenericTypeParam(clonedFieldA)
	paramB := ir.NewGenericTypeParam(fieldB)
	nilParam1 := ir.NewGenericTypeParam(nil)
	nilParam2 := ir.NewGenericTypeParam(nil)

	cases := []struct {
		name string
		a, b *ir.GenericTypeParam
		want bool
	}{
		{"same_field", paramA1, paramA2, true},
		{"cloned_field_same_origin", paramA1, paramAClone, true},
		{"different_fields_same_pos", paramA1, paramB, false},
		{"nil_fields", nilParam1, nilParam2, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.a.Equal(nil, tc.b)
			if err != nil {
				t.Fatalf("Equal() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("Equal() = %v, want %v", got, tc.want)
			}
		})
	}
}
