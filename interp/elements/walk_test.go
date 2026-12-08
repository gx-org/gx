package elements_test

import (
	"fmt"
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
		File:       &ir.File{Package: &ir.Package{Name: irhelper.IdentAST("walktest")}},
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
