package elements_test

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/pkg/errors"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/src/gx/ast"
)

type testValue interface {
	ir.Element
	fmt.Stringer
}

var _ testValue = testInt(0)

type customNode struct {
	typ  ir.Type
	text string
}

func (n *customNode) Type() ir.Type { return n.typ }

func mustTestStruct(t *testing.T, typ *ir.StructType, fields map[string]ir.Element) *elements.Struct {
	t.Helper()
	s, err := elements.NewStruct(typ, fields)
	if err != nil {
		t.Fatalf("elements.NewStruct() failed: %v", err)
	}
	return s
}

func makeSampleTree(t *testing.T) (*ir.NamedType, *ir.StructType, *elements.NamedType) {
	t.Helper()
	sliceType := irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1)
	structType := irhelper.StructType(
		irhelper.Field("val", ir.Int32Type(), nil),
		irhelper.Field("items", sliceType, nil),
	)
	namedType := &ir.NamedType{
		Src:        &ast.TypeSpec{Name: irhelper.IdentAST("Sample")},
		FFile:      &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("walktest")}},
		Underlying: ir.TypeExpr(nil, structType),
	}
	sliceEl, err := elements.NewSlice(sliceType, []ir.Element{testInt(2), testInt(3)})
	if err != nil {
		t.Fatalf("elements.NewSlice() failed: %v", err)
	}
	structEl := mustTestStruct(t, structType, map[string]ir.Element{
		"val":   testInt(1),
		"items": sliceEl,
	})
	return namedType, structType, elements.NewNamedType(namedType, structEl)
}

type customFactory struct{}

var _ elements.Factory[*customNode] = customFactory{}

func (customFactory) NewNamedType(typ ir.TypeMethods, under *customNode) (*customNode, error) {
	return &customNode{
		typ:  typ,
		text: fmt.Sprintf("named(%s)", under.text),
	}, nil
}

func (customFactory) NewStruct(typ *ir.StructType, fields map[string]*customNode) (*customNode, error) {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%s", k, fields[k].text)
	}
	return &customNode{
		typ:  typ,
		text: fmt.Sprintf("struct(%s)", strings.Join(parts, ",")),
	}, nil
}

func (customFactory) NewSlice(typ ir.Type, values []*customNode) (*customNode, error) {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = v.text
	}
	return &customNode{
		typ:  typ,
		text: fmt.Sprintf("slice(%s)", strings.Join(parts, ",")),
	}, nil
}

func TestTransformSubInterface(t *testing.T) {
	_, _, tree := makeSampleTree(t)

	got, err := elements.Transform(func(leaf ir.Element) (testValue, error) {
		v, ok := leaf.(testInt)
		if !ok {
			return nil, fmt.Errorf("unexpected leaf type %T", leaf)
		}
		return v * 10, nil
	}, tree)
	if err != nil {
		t.Fatalf("elements.Transform() failed: %v", err)
	}

	want := "walktest.Sample{\n\tval: 10,\n\titems: []int32{20, 30},\n}"
	if gotStr := ir.DefineString(nil, got); gotStr != want {
		t.Errorf("ir.DefineString(nil, got) = %q, want %q", gotStr, want)
	}
}

func TestTransformWithCustomFactory(t *testing.T) {
	_, _, tree := makeSampleTree(t)

	got, err := elements.TransformWith(customFactory{}, func(leaf ir.Element) (*customNode, error) {
		v, ok := leaf.(testInt)
		if !ok {
			return nil, fmt.Errorf("unexpected leaf type %T", leaf)
		}
		return &customNode{
			typ:  leaf.Type(),
			text: fmt.Sprintf("leaf(%d)", v),
		}, nil
	}, tree)
	if err != nil {
		t.Fatalf("elements.TransformWith() failed: %v", err)
	}

	want := "named(struct(items=slice(leaf(2),leaf(3)),val=leaf(1)))"
	if got.text != want {
		t.Errorf("TransformWith() text = %q, want %q", got.text, want)
	}
}

func TestTransformLeafCallbackError(t *testing.T) {
	_, _, tree := makeSampleTree(t)
	errLeaf := errors.New("leaf error")

	if _, err := elements.Transform(func(ir.Element) (testValue, error) {
		return nil, errLeaf
	}, tree); !errors.Is(err, errLeaf) {
		t.Errorf("elements.Transform(tree) error = %v, want %v", err, errLeaf)
	}
}

func TestTransformIncompatibleCompositeTypeError(t *testing.T) {
	_, _, tree := makeSampleTree(t)

	if got, err := elements.Transform(func(leaf ir.Element) (testInt, error) {
		return leaf.(testInt), nil
	}, tree); err == nil {
		t.Errorf("elements.Transform(tree) = %v, want error", got)
	}
}

type walkSlot struct {
	path string
	want ir.Type
	el   ir.Element
}

func TestWalk(t *testing.T) {
	_, structType, tree := makeSampleTree(t)
	underStruct := tree.Underlying().(*elements.Struct)
	sliceEl := underStruct.FieldValue("items").(*elements.Slice)
	sliceType := structType.Fields.Fields()[1].Type()

	var got []walkSlot
	err := elements.Walk(func(path string, want ir.Type, el ir.Element) error {
		got = append(got, walkSlot{path: path, want: want, el: el})
		return nil
	}, ir.AnyType(), tree)
	if err != nil {
		t.Fatalf("elements.Walk() unexpected error: %v", err)
	}

	want := []walkSlot{
		{path: "", want: ir.AnyType(), el: tree},
		{path: "", want: structType, el: underStruct},
		{path: ".val", want: ir.Int32Type(), el: testInt(1)},
		{path: ".items", want: sliceType, el: sliceEl},
		{path: ".items[0]", want: ir.Int32Type(), el: testInt(2)},
		{path: ".items[1]", want: ir.Int32Type(), el: testInt(3)},
	}
	if !slices.Equal(got, want) {
		t.Errorf("elements.Walk() slots =\n%#v\nwant:\n%#v", got, want)
	}
}

func TestWalkNestedNamedTypeAndVarArgs(t *testing.T) {
	file := &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("walktest")}}
	innerNamed := &ir.NamedType{
		Src:        &ast.TypeSpec{Name: irhelper.IdentAST("Inner")},
		FFile:      file,
		Underlying: ir.TypeExpr(nil, ir.Int32Type()),
	}
	outerNamed := &ir.NamedType{
		Src:        &ast.TypeSpec{Name: irhelper.IdentAST("Outer")},
		FFile:      file,
		Underlying: ir.TypeExpr(nil, innerNamed),
	}
	innerEl := elements.NewNamedType(innerNamed, testInt(4))
	outerEl := elements.NewNamedType(outerNamed, innerEl)

	var got []walkSlot
	if err := elements.Walk(func(path string, want ir.Type, el ir.Element) error {
		got = append(got, walkSlot{path: path, want: want, el: el})
		return nil
	}, outerNamed, outerEl); err != nil {
		t.Fatalf("elements.Walk(outerEl) unexpected error: %v", err)
	}
	wantNested := []walkSlot{
		{path: "", want: outerNamed, el: outerEl},
		{path: "", want: innerNamed, el: innerEl},
		{path: "", want: ir.Int32Type(), el: testInt(4)},
	}
	if !slices.Equal(got, wantNested) {
		t.Errorf("nested named Walk() = %#v, want %#v", got, wantNested)
	}

	varArgsType := &ir.VarArgsType{
		Src: &ast.Ellipsis{},
		Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1),
	}
	varArgsEl, err := elements.NewSlice(varArgsType, []ir.Element{testInt(7)})
	if err != nil {
		t.Fatalf("elements.NewSlice(varArgsType) failed: %v", err)
	}
	got = nil
	if err := elements.Walk(func(path string, want ir.Type, el ir.Element) error {
		got = append(got, walkSlot{path: path, want: want, el: el})
		return nil
	}, varArgsType, varArgsEl); err != nil {
		t.Fatalf("elements.Walk(varArgsEl) unexpected error: %v", err)
	}
	wantVarArgs := []walkSlot{
		{path: "", want: varArgsType, el: varArgsEl},
		{path: "[0]", want: ir.Int32Type(), el: testInt(7)},
	}
	if !slices.Equal(got, wantVarArgs) {
		t.Errorf("varargs Walk() = %#v, want %#v", got, wantVarArgs)
	}
}

func TestWalkErrSkip(t *testing.T) {
	sliceType := irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1)
	structType := irhelper.StructType(
		irhelper.Field("first", sliceType, nil),
		irhelper.Field("second", ir.Int32Type(), nil),
	)
	sliceEl, err := elements.NewSlice(sliceType, []ir.Element{testInt(10), testInt(20)})
	if err != nil {
		t.Fatalf("elements.NewSlice() failed: %v", err)
	}
	structEl := mustTestStruct(t, structType, map[string]ir.Element{
		"first":  sliceEl,
		"second": testInt(30),
	})

	t.Run("skip_first_continues_siblings", func(t *testing.T) {
		var paths []string
		err := elements.Walk(func(path string, _ ir.Type, _ ir.Element) error {
			paths = append(paths, path)
			if path == ".first" {
				return fmt.Errorf("skip subtree: %w", elements.ErrSkip)
			}
			return nil
		}, structType, structEl)
		if err != nil {
			t.Fatalf("elements.Walk() unexpected error: %v", err)
		}
		want := []string{"", ".first", ".second"}
		if !slices.Equal(paths, want) {
			t.Errorf("visited paths = %v, want %v", paths, want)
		}
	})

	t.Run("skip_root", func(t *testing.T) {
		var paths []string
		err := elements.Walk(func(path string, _ ir.Type, _ ir.Element) error {
			paths = append(paths, path)
			return elements.ErrSkip
		}, structType, structEl)
		if err != nil {
			t.Fatalf("elements.Walk() unexpected error: %v", err)
		}
		want := []string{""}
		if !slices.Equal(paths, want) {
			t.Errorf("visited paths = %v, want %v", paths, want)
		}
	})
}

func TestWalkMissingAndBlankStructFields(t *testing.T) {
	structType := &ir.StructType{
		Fields: irhelper.Fields(
			ir.Int32Type(),
			"_", ir.Int32Type(),
			"present", ir.Int32Type(),
			"missing", ir.Int32Type(),
		),
	}
	structEl := mustTestStruct(t, structType, map[string]ir.Element{
		"present": testInt(1),
	})

	var got []walkSlot
	if err := elements.Walk(func(path string, want ir.Type, el ir.Element) error {
		got = append(got, walkSlot{path: path, want: want, el: el})
		return nil
	}, structType, structEl); err != nil {
		t.Fatalf("elements.Walk() unexpected error: %v", err)
	}

	want := []walkSlot{
		{path: "", want: structType, el: structEl},
		{path: ".present", want: ir.Int32Type(), el: testInt(1)},
		{path: ".missing", want: ir.Int32Type(), el: nil},
	}
	if !slices.Equal(got, want) {
		t.Errorf("elements.Walk() slots = %#v, want %#v", got, want)
	}
}

func TestWalkErrors(t *testing.T) {
	t.Run("short_circuits_on_callback_error", func(t *testing.T) {
		_, _, tree := makeSampleTree(t)
		errStop := errors.New("stop walk")
		var paths []string
		err := elements.Walk(func(path string, _ ir.Type, _ ir.Element) error {
			paths = append(paths, path)
			if path == ".val" {
				return errStop
			}
			return nil
		}, ir.AnyType(), tree)
		if !errors.Is(err, errStop) {
			t.Fatalf("elements.Walk() error = %v, want %v", err, errStop)
		}
		want := []string{"", "", ".val"}
		if !slices.Equal(paths, want) {
			t.Errorf("visited paths = %v, want %v", paths, want)
		}
	})

	t.Run("rank_zero_slice", func(t *testing.T) {
		rank0Slice := irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 0)
		sliceEl, err := elements.NewSlice(rank0Slice, nil)
		if err != nil {
			t.Fatalf("elements.NewSlice() failed: %v", err)
		}
		if err := elements.Walk(func(string, ir.Type, ir.Element) error {
			return nil
		}, rank0Slice, sliceEl); err == nil || !strings.Contains(err.Error(), "cannot get element type") {
			t.Errorf("elements.Walk(rank0Slice) error = %v, want 'cannot get element type'", err)
		}
	})

	t.Run("named_type_nil_underlying", func(t *testing.T) {
		badNamed := &ir.NamedType{
			Src:   &ast.TypeSpec{Name: irhelper.IdentAST("Bad")},
			FFile: &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("walktest")}},
		}
		namedEl := elements.NewNamedType(badNamed, testInt(1))
		if err := elements.Walk(func(string, ir.Type, ir.Element) error {
			return nil
		}, badNamed, namedEl); err == nil || !strings.Contains(err.Error(), "no underlying type") {
			t.Errorf("elements.Walk(badNamed) error = %v, want 'no underlying type'", err)
		}
	})
}

type finalizerLeaf struct {
	calls int
	err   error
}

func (*finalizerLeaf) Type() ir.Type                { return ir.Int32Type() }
func (*finalizerLeaf) SourceString(*ir.File) string { return "finalizer" }
func (f *finalizerLeaf) Finalize() error {
	f.calls++
	return f.err
}

func TestFinalize(t *testing.T) {
	sliceType := irhelper.SliceType(ir.TypeExpr(nil, ir.Int32Type()), 1)
	structType := irhelper.StructType(
		irhelper.Field("leaf", ir.Int32Type(), nil),
		irhelper.Field("plain", ir.Int32Type(), nil),
		irhelper.Field("missing", ir.Int32Type(), nil),
		irhelper.Field("items", sliceType, nil),
	)
	namedType := &ir.NamedType{
		Src:        &ast.TypeSpec{Name: irhelper.IdentAST("WithFinalizers")},
		FFile:      &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("walktest")}},
		Underlying: ir.TypeExpr(nil, structType),
	}

	leaf1 := &finalizerLeaf{}
	leaf2 := &finalizerLeaf{}
	sliceEl, err := elements.NewSlice(sliceType, []ir.Element{leaf2})
	if err != nil {
		t.Fatalf("elements.NewSlice() failed: %v", err)
	}
	tree := elements.NewNamedType(namedType, mustTestStruct(t, structType, map[string]ir.Element{
		"leaf":  leaf1,
		"plain": testInt(5),
		"items": sliceEl,
	}))

	if err := elements.Finalize(tree); err != nil {
		t.Fatalf("elements.Finalize(tree) unexpected error: %v", err)
	}
	if leaf1.calls != 1 || leaf2.calls != 1 {
		t.Errorf("Finalize() call counts = (%d, %d), want (1, 1)", leaf1.calls, leaf2.calls)
	}

	errBoom := errors.New("finalize failed")
	failLeaf := &finalizerLeaf{err: errBoom}
	afterLeaf := &finalizerLeaf{}
	if err := elements.Finalize[ir.Element](failLeaf, afterLeaf); !errors.Is(err, errBoom) {
		t.Fatalf("elements.Finalize() error = %v, want %v", err, errBoom)
	}
	if failLeaf.calls != 1 || afterLeaf.calls != 0 {
		t.Errorf("Finalize() call counts after error = (%d, %d), want (1, 0)", failLeaf.calls, afterLeaf.calls)
	}
}

func TestTransformNilElement(t *testing.T) {
	var called bool
	got, err := elements.Transform(func(leaf ir.Element) (ir.Element, error) {
		called = true
		if leaf != nil {
			t.Errorf("leaf = %v, want nil", leaf)
		}
		return testInt(42), nil
	}, nil)
	if err != nil {
		t.Fatalf("elements.Transform(nil) failed: %v", err)
	}
	if !called {
		t.Error("elements.Transform(nil) did not call callback")
	}
	if got != testInt(42) {
		t.Errorf("elements.Transform(nil) = %v, want 42", got)
	}
}

func TestTransformTypedSampleTree(t *testing.T) {
	_, _, tree := makeSampleTree(t)

	var seen []string
	// Pass a root want type distinct from every leaf slot to verify composite child types override it.
	got, err := elements.TransformTyped(func(want ir.Type, leaf ir.Element) (testValue, error) {
		v, ok := leaf.(testInt)
		if !ok {
			return nil, fmt.Errorf("unexpected leaf type %T", leaf)
		}
		seen = append(seen, fmt.Sprintf("%d:%s", v, want.ReferString(nil)))
		return v * 10, nil
	}, ir.Float64Type(), tree)
	if err != nil {
		t.Fatalf("elements.TransformTyped() failed: %v", err)
	}

	wantSeen := []string{"1:int32", "2:int32", "3:int32"}
	if !slices.Equal(seen, wantSeen) {
		t.Errorf("TransformTyped() visited %v, want %v", seen, wantSeen)
	}
	wantStr := "walktest.Sample{\n\tval: 10,\n\titems: []int32{20, 30},\n}"
	if gotStr := ir.DefineString(nil, got); gotStr != wantStr {
		t.Errorf("ir.DefineString(nil, got) = %q, want %q", gotStr, wantStr)
	}
}

func TestTransformTypedSlots(t *testing.T) {
	t.Run("root_leaf", func(t *testing.T) {
		var gotWant ir.Type
		got, err := elements.TransformTyped(func(want ir.Type, leaf ir.Element) (testValue, error) {
			gotWant = want
			return leaf.(testInt) + 1, nil
		}, ir.Float64Type(), testInt(7))
		if err != nil {
			t.Fatalf("elements.TransformTyped(root leaf) failed: %v", err)
		}
		if gotWant != ir.Float64Type() {
			t.Errorf("root leaf want = %v, want %v", gotWant, ir.Float64Type())
		}
		if got != testInt(8) {
			t.Errorf("elements.TransformTyped(root leaf) = %v, want 8", got)
		}
	})

	t.Run("named_scalar_underlying", func(t *testing.T) {
		namedScalar := &ir.NamedType{
			Src:        &ast.TypeSpec{Name: irhelper.IdentAST("Score")},
			FFile:      &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("walktest")}},
			Underlying: ir.TypeExpr(nil, ir.Float32Type()),
		}
		el := elements.NewNamedType(namedScalar, testInt(5))
		var gotWant ir.Type
		if _, err := elements.TransformTyped(func(want ir.Type, leaf ir.Element) (ir.Element, error) {
			gotWant = want
			return leaf, nil
		}, ir.BoolType(), el); err != nil {
			t.Fatalf("elements.TransformTyped(named scalar) failed: %v", err)
		}
		if gotWant != ir.Float32Type() {
			t.Errorf("named scalar want = %v, want %v", gotWant, ir.Float32Type())
		}
	})

	t.Run("struct_distinct_slots_and_skipped_fields", func(t *testing.T) {
		floatSliceType := irhelper.SliceType(ir.TypeExpr(nil, ir.Float64Type()), 1)
		structType := &ir.StructType{
			Fields: irhelper.Fields(
				"_", ir.BoolType(),
				ir.Int64Type(),
				"present", ir.Float32Type(),
				"missing", ir.Int64Type(),
				"items", floatSliceType,
			),
		}
		sliceEl, err := elements.NewSlice(floatSliceType, []ir.Element{testInt(2), testInt(3)})
		if err != nil {
			t.Fatalf("elements.NewSlice() failed: %v", err)
		}
		structEl := mustTestStruct(t, structType, map[string]ir.Element{
			"present": testInt(1),
			"items":   sliceEl,
		})

		var seen []string
		if _, err := elements.TransformTyped(func(want ir.Type, leaf ir.Element) (ir.Element, error) {
			seen = append(seen, fmt.Sprintf("%d:%s", leaf.(testInt), want.ReferString(nil)))
			return leaf, nil
		}, ir.BoolType(), structEl); err != nil {
			t.Fatalf("elements.TransformTyped(struct) failed: %v", err)
		}
		wantSeen := []string{"1:float32", "2:float64", "3:float64"}
		if !slices.Equal(seen, wantSeen) {
			t.Errorf("TransformTyped(struct) visited %v, want %v", seen, wantSeen)
		}
	})

	t.Run("varargs", func(t *testing.T) {
		varArgsType := &ir.VarArgsType{
			Src: &ast.Ellipsis{},
			Typ: irhelper.SliceType(ir.TypeExpr(nil, ir.Float32Type()), 1),
		}
		varArgsEl, err := elements.NewSlice(varArgsType, []ir.Element{testInt(7)})
		if err != nil {
			t.Fatalf("elements.NewSlice(varArgsType) failed: %v", err)
		}
		var gotWant ir.Type
		if _, err := elements.TransformTyped(func(want ir.Type, leaf ir.Element) (ir.Element, error) {
			gotWant = want
			return leaf, nil
		}, ir.BoolType(), varArgsEl); err != nil {
			t.Fatalf("elements.TransformTyped(varargs) failed: %v", err)
		}
		if gotWant != ir.Float32Type() {
			t.Errorf("varargs element want = %v, want %v", gotWant, ir.Float32Type())
		}
	})
}

func TestTransformTypedWithCustomFactory(t *testing.T) {
	_, _, tree := makeSampleTree(t)

	got, err := elements.TransformTypedWith(customFactory{}, func(want ir.Type, leaf ir.Element) (*customNode, error) {
		v, ok := leaf.(testInt)
		if !ok {
			return nil, fmt.Errorf("unexpected leaf type %T", leaf)
		}
		return &customNode{
			typ:  want,
			text: fmt.Sprintf("leaf(%s:%d)", want.ReferString(nil), v),
		}, nil
	}, ir.Float64Type(), tree)
	if err != nil {
		t.Fatalf("elements.TransformTypedWith() failed: %v", err)
	}

	want := "named(struct(items=slice(leaf(int32:2),leaf(int32:3)),val=leaf(int32:1)))"
	if got.text != want {
		t.Errorf("TransformTypedWith() text = %q, want %q", got.text, want)
	}
}

func TestTransformTypedErrors(t *testing.T) {
	t.Run("slice_without_element_type", func(t *testing.T) {
		badSliceType := &ir.SliceType{DType: ir.TypeExpr(nil, ir.Int32Type()), Rank: 0}
		sliceEl, err := elements.NewSlice(badSliceType, []ir.Element{testInt(1)})
		if err != nil {
			t.Fatalf("elements.NewSlice() failed: %v", err)
		}
		if got, err := elements.TransformTyped(func(_ ir.Type, leaf ir.Element) (ir.Element, error) {
			return leaf, nil
		}, badSliceType, sliceEl); err == nil || !strings.Contains(err.Error(), "cannot get element type") {
			t.Errorf("TransformTyped(rank-0 slice) = (%v, %v), want error containing %q", got, err, "cannot get element type")
		}
	})

	t.Run("named_type_without_underlying", func(t *testing.T) {
		badNamed := &ir.NamedType{
			Src:   &ast.TypeSpec{Name: irhelper.IdentAST("Broken")},
			FFile: &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("walktest")}},
		}
		el := elements.NewNamedType(badNamed, testInt(1))
		if got, err := elements.TransformTyped(func(_ ir.Type, leaf ir.Element) (ir.Element, error) {
			return leaf, nil
		}, badNamed, el); err == nil || !strings.Contains(err.Error(), "no underlying type") {
			t.Errorf("TransformTyped(nil underlying) = (%v, %v), want error containing %q", got, err, "no underlying type")
		}
	})
}
