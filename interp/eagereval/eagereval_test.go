package eagereval

import (
	"fmt"
	"slices"
	"testing"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/notimplemented"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/interp/materialise"
)

type fakeNode struct {
	NumericalNode
	shape shapes.Shape
}

func (n *fakeNode) Materialise(materialise.Materialiser) (materialise.Node, error) {
	return n, nil
}

func (n *fakeNode) Value() compute.Value {
	return n
}

type fakeBuilder struct {
	notimplemented.Builder
}

func (*fakeBuilder) OpShape(op compute.Value) (shapes.Shape, error) {
	if n, ok := op.(*fakeNode); ok {
		return n.shape, nil
	}
	return shapes.Invalid(), fmt.Errorf("unexpected op %T", op)
}

type fakeFunction struct {
	notimplemented.Function
	reshapeDims  [][]int
	concatAxis   int
	concatInputs []compute.Value
}

func (*fakeFunction) Builder() compute.Builder { return &fakeBuilder{} }

func (*fakeFunction) Constant(any, ...int) (compute.Value, error) { return &fakeNode{}, nil }

func (f *fakeFunction) Reshape(operand compute.Value, dimensions ...int) (compute.Value, error) {
	f.reshapeDims = append(f.reshapeDims, slices.Clone(dimensions))
	return operand, nil
}

func (f *fakeFunction) Concatenate(axis int, operands ...compute.Value) (compute.Value, error) {
	f.concatAxis = axis
	f.concatInputs = slices.Clone(operands)
	return &fakeNode{}, nil
}

type fakeBackend struct {
	toElementCalls int
}

func (b *fakeBackend) ToElement(compute.Value, ir.Type) (NumericalNode, error) {
	b.toElementCalls++
	return &fakeNode{}, nil
}

func TestConstantCanonical(t *testing.T) {
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(`package testpkg`); err != nil {
		t.Fatal(err)
	}
	reg, ops := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, nil)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	fitp, err := itp.ForFile(pkg.IR().File(""))
	if err != nil {
		t.Fatal(err)
	}
	newConst := func(v int) engine.ConstantElement {
		t.Helper()
		cst, err := numbers.NewConstant(ir.IntType(), v)
		if err != nil {
			t.Fatal(err)
		}
		el, err := ops.ElementFromHostValue(fitp, cst)
		if err != nil {
			t.Fatal(err)
		}
		return el
	}
	newSlice := func(els ...ir.Element) *elements.Slice {
		t.Helper()
		s, err := elements.NewSlice(ir.IntSliceType(), els)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	c2, c3, c4 := newConst(2), newConst(3), newConst(4)
	can, ok := c2.(cmp.Canonical)
	if !ok {
		t.Fatalf("%T does not implement cmp.Canonical", c2)
	}
	if got, want := can.SourceString(nil), "int(2)"; got != want {
		t.Errorf("SourceString = %q, want %q", got, want)
	}
	expr, err := ir.ToSingleExpr(fitp, nil, c2)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := expr.SourceString(nil), "2"; got != want {
		t.Errorf("ToSingleExpr = %q, want %q", got, want)
	}

	s23a, s23b, s24 := newSlice(c2, c3), newSlice(c2, c3), newSlice(c2, c4)
	if eq, err := cmp.Equal(fitp, s23a, s23b); err != nil || !eq {
		t.Errorf("cmp.Equal(s23a, s23b) = (%v, %v), want (true, nil)", eq, err)
	}
	if eq, err := cmp.Equal(fitp, s23a, s24); err != nil || eq {
		t.Errorf("cmp.Equal(s23a, s24) = (%v, %v), want (false, nil)", eq, err)
	}
}

func TestElementFromArgValueGenericParams(t *testing.T) {
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(`package testpkg
func GenericFn[N int, Shape []int](x [Shape...]float32) [Shape...]float32 { return x }`); err != nil {
		t.Fatal(err)
	}
	fn := pkg.IR().FindFunc("GenericFn").(*ir.FuncDecl)
	bck := &fakeBackend{}
	reg, ops := newRegistry(bck, bld, &fakeFunction{}, fn.FType)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	fitp, err := itp.ForFile(pkg.IR().File(""))
	if err != nil {
		t.Fatal(err)
	}
	genFields := fn.FType.GenParams.Fields.Fields()

	nHost, err := hostio.NewHostArrayFromFlat(ir.IntType(), []int64{shapes.DynamicDim})
	if err != nil {
		t.Fatal(err)
	}
	nEl, err := ops.ElementFromArgValue(fitp, genFields[0], 0, nHost)
	if err != nil {
		t.Fatalf("ElementFromArgValue(N) failed: %v", err)
	}
	if gotN, err := elements.IntFromElement(nEl); err != nil || gotN != shapes.DynamicDim {
		t.Errorf("IntFromElement(N) = (%d, %v), want (%d, nil)", gotN, err, shapes.DynamicDim)
	}
	if gotShape, err := elements.ShapeFromElement(nEl); err != nil || !gotShape.Equal(shapes.Make(dtypes.Int64)) {
		t.Errorf("ShapeFromElement(N) = (%v, %v), want (scalar Int64, nil)", gotShape, err)
	}

	shapeHost, err := hostio.NewHostArrayFromFlat(irhelper.ArrayType(ir.IntType(), 2), []int64{shapes.DynamicDim, 3}, 2)
	if err != nil {
		t.Fatal(err)
	}
	shapeEl, err := ops.ElementFromArgValue(fitp, genFields[1], 1, shapeHost)
	if err != nil {
		t.Fatalf("ElementFromArgValue(Shape) failed: %v", err)
	}
	wantAxes := []int{shapes.DynamicDim, 3}
	if gotAxes, err := elements.AxesFromElement(shapeEl); err != nil || !slices.Equal(gotAxes, wantAxes) {
		t.Errorf("AxesFromElement(Shape) = (%v, %v), want (%v, nil)", gotAxes, err, wantAxes)
	}

	toElementBefore := bck.toElementCalls
	tfShape := &fakeNode{}
	gotPassthrough, err := ops.ElementFromArgValue(fitp, genFields[1], 1, tfShape)
	if err != nil {
		t.Fatalf("ElementFromArgValue(tfShape) failed: %v", err)
	}
	if gotPassthrough != tfShape || bck.toElementCalls != toElementBefore {
		t.Errorf("passthrough = (%v, toElementCalls=%d), want (%v, %d)", gotPassthrough, bck.toElementCalls, tfShape, toElementBefore)
	}
}

func TestConcatDynamicShape(t *testing.T) {
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(`package testpkg`); err != nil {
		t.Fatal(err)
	}
	fn := &fakeFunction{concatAxis: -1}
	reg, ops := newRegistry(&fakeBackend{}, bld, fn, nil)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	fitp, err := itp.ForFile(pkg.IR().File(""))
	if err != nil {
		t.Fatal(err)
	}

	dynNode := &fakeNode{shape: shapes.Shape{DType: dtypes.Float32, Dimensions: []int{shapes.DynamicDim, 3}}}
	staticNode := &fakeNode{shape: shapes.Make(dtypes.Float32, 2, 3)}
	got, err := ops.Concat(fitp, nil, []engine.NumericalElement{dynNode, staticNode}, irhelper.ArrayType(ir.Float32Type(), 1))
	if err != nil {
		t.Fatalf("Concat() unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("Concat() returned nil element")
	}
	wantReshapeDims := [][]int{{shapes.DynamicDim}, {6}}
	if !slices.EqualFunc(fn.reshapeDims, wantReshapeDims, slices.Equal) {
		t.Errorf("Reshape dims = %v, want %v", fn.reshapeDims, wantReshapeDims)
	}
	wantInputs := []compute.Value{dynNode, staticNode}
	if fn.concatAxis != 0 || !slices.Equal(fn.concatInputs, wantInputs) {
		t.Errorf("Concatenate(axis=%d, inputs=%v), want (axis=0, inputs=%v)", fn.concatAxis, fn.concatInputs, wantInputs)
	}
}
