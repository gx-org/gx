package eagereval

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/notimplemented"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/api/trace"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/build/ir/irhelper"
	"github.com/gx-org/gx/internal/concrete"
	"github.com/gx-org/gx/internal/interp/compeval/cmp"
	"github.com/gx-org/gx/internal/interp/constants"
	"github.com/gx-org/gx/internal/interp/flatten"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/internal/testing/gxtest"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp"
	"github.com/gx-org/gx/interp/materialise"
)

type fakeNode struct {
	NumericalNode
	typ          ir.Type
	shape        shapes.Shape
	fromConstant bool
}

func (n *fakeNode) Type() ir.Type {
	if n.typ == nil {
		return ir.UnknownType()
	}
	return n.typ
}

func (n *fakeNode) Materialise(materialise.Materialiser) (materialise.Node, error) {
	return n, nil
}

func (n *fakeNode) Value() compute.Value {
	return n
}

func (n *fakeNode) UnaryOp(_ *engine.Env, _ *ir.UnaryExpr, typ ir.Type) (engine.NumericalElement, error) {
	return &fakeNode{typ: typ}, nil
}

func (n *fakeNode) BinaryOp(_ *engine.Env, _ *ir.BinaryExpr, _ engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	return &fakeNode{typ: typ}, nil
}

func (n *fakeNode) Cast(_ *engine.Env, _ ir.Expr, target ir.Type) (engine.NumericalElement, error) {
	return &fakeNode{typ: target}, nil
}

func (n *fakeNode) Reshape(_ *engine.Env, _ ir.Expr, _ []engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	return &fakeNode{typ: typ}, nil
}

func (n *fakeNode) SliceAt(_ *engine.Env, _ *ir.IndexExpr, index engine.NumericalElement, _ ir.Type) (ir.Element, error) {
	return nil, fmt.Errorf("cannot index %T with %T: not supported", n, index)
}

func (n *fakeNode) Slice(_ *engine.Env, _ *ir.SliceExpr, _ []engine.SliceAxis, _ ir.Type) (ir.Element, error) {
	return nil, fmt.Errorf("not implemented for %T", n)
}

func (n *fakeNode) SliceArray(_ *engine.Env, _ ir.Expr, index engine.NumericalElement, _ ir.Type) (engine.NumericalElement, error) {
	return nil, fmt.Errorf("cannot slice %T with %T: not supported", n, index)
}

type fakeSlicerNode struct {
	*fakeNode
	sliceAtCalls    int
	sliceArrayCalls int
	sliceArrayEnv   *engine.Env
	sliceCalls      int
}

func (n *fakeSlicerNode) SliceAt(_ *engine.Env, _ *ir.IndexExpr, _ engine.NumericalElement, typ ir.Type) (ir.Element, error) {
	n.sliceAtCalls++
	return &fakeNode{typ: typ}, nil
}

func (n *fakeSlicerNode) Slice(_ *engine.Env, _ *ir.SliceExpr, _ []engine.SliceAxis, typ ir.Type) (ir.Element, error) {
	n.sliceCalls++
	return &fakeNode{typ: typ}, nil
}

func (n *fakeSlicerNode) SliceArray(env *engine.Env, _ ir.Expr, _ engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	n.sliceArrayCalls++
	n.sliceArrayEnv = env
	return &fakeNode{typ: typ}, nil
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
	arrayConstantCalls int
	reshapeDims        [][]int
	concatAxis         int
	concatInputs       []compute.Value
}

func (*fakeFunction) Builder() compute.Builder { return &fakeBuilder{} }

func (f *fakeFunction) Constant(_ any, dims ...int) (compute.Value, error) {
	if len(dims) > 0 {
		f.arrayConstantCalls++
	}
	return &fakeNode{fromConstant: true}, nil
}

func (f *fakeFunction) Reshape(operand compute.Value, dimensions ...int) (compute.Value, error) {
	f.reshapeDims = append(f.reshapeDims, slices.Clone(dimensions))
	return operand, nil
}

func (f *fakeFunction) Concatenate(axis int, operands ...compute.Value) (compute.Value, error) {
	f.concatAxis = axis
	f.concatInputs = slices.Clone(operands)
	return &fakeNode{}, nil
}

func (f *fakeFunction) DynamicUpdateSlice(operand, update compute.Value, startIndices []compute.Value) (compute.Value, error) {
	return &fakeNode{}, nil
}

type fakeBackend struct {
	toElementCalls     int
	leafToElementCalls int
	toElementTypes     []ir.Type
	wrapSlicer         bool
}

func (b *fakeBackend) ToElement(val compute.Value, tp ir.Type) (NumericalNode, error) {
	b.toElementCalls++
	b.toElementTypes = append(b.toElementTypes, tp)
	node, ok := val.(*fakeNode)
	if !ok {
		return nil, fmt.Errorf("cannot convert %T to element", val)
	}
	if !node.fromConstant {
		b.leafToElementCalls++
	}
	res := &fakeNode{typ: tp}
	if b.wrapSlicer {
		return &fakeSlicerNode{fakeNode: res}, nil
	}
	return res, nil
}

func TestConstantCanonical(t *testing.T) {
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, `package testpkg`)
	reg, ops := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, nil, nil)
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
	fn := gxtest.BuildFunc(t, bld, `package testpkg
func GenericFn[N int, Shape []int](x [Shape...]float32) [Shape...]float32 { return x }`, "GenericFn")
	bck := &fakeBackend{}
	reg, ops := newRegistry(bck, bld, &fakeFunction{}, fn.FType, nil)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	fitp, err := itp.ForFile(fn.File())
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

// TestElementFromArgValueStructGenericParam checks that the arrays stored in the value
// of a generic parameter of a structure type are converted into constants.
func TestElementFromArgValueStructGenericParam(t *testing.T) {
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(`package testpkg

type Pair struct {
	A, B int
}

func AddPair[P Pair]() int { return P.A + P.B }`); err != nil {
		t.Fatal(err)
	}
	fn := pkg.IR().FindFunc("AddPair").(*ir.FuncDecl)
	reg, ops := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, fn.FType, nil)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	fitp, err := itp.ForFile(pkg.IR().File(""))
	if err != nil {
		t.Fatal(err)
	}
	pairType := pkg.IR().Decls.TypeByName("Pair")
	fields := make(map[string]ir.Element)
	for name, val := range map[string]int64{"A": 1, "B": 2} {
		arr, err := hostio.NewHostArrayFromFlat(ir.IntType(), []int64{val})
		if err != nil {
			t.Fatal(err)
		}
		fields[name] = arr
	}
	pairStruct, err := elements.NewStruct(pairType.Underlying.Val().(*ir.StructType), fields)
	if err != nil {
		t.Fatal(err)
	}
	pairEl, err := ops.ElementFromArgValue(fitp, fn.FType.GenParams.Fields.Fields()[0], 0, elements.NewNamedType(pairType, pairStruct))
	if err != nil {
		t.Fatalf("ElementFromArgValue(P) failed: %v", err)
	}
	expr, err := ir.ToSingleExpr(fitp, nil, pairEl)
	if err != nil {
		t.Fatalf("ToSingleExpr(P) failed: %v", err)
	}
	if got, want := expr.SourceString(nil), "testpkg.Pair{\n\tA: 1,\n\tB: 2,\n}"; got != want {
		t.Errorf("ToSingleExpr(P) = %q, want %q", got, want)
	}
}

func TestConcatDynamicShape(t *testing.T) {
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, `package testpkg`)
	fn := &fakeFunction{concatAxis: -1}
	reg, ops := newRegistry(&fakeBackend{}, bld, fn, nil, nil)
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

func TestElementFromValueComposite(t *testing.T) {
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, `package testpkg

type Vec [2]int32

type Inner struct {
	B [3]float32
}

type Outer struct {
	A     [2]int32
	Inner Inner
	Items []int32
}

type WithBlank struct {
	_ int32
	A [2]int32
}

func UseOuter(o Outer) int32 { return o.Items[0] }
func (Outer) UnnamedRecv() int32 { return 0 }
func UseVec(v Vec) Vec { return v }
func UseWithBlank(w WithBlank) [2]int32 { return w.A }`)
	useOuter := pkg.IR().FindFunc("UseOuter").(*ir.FuncDecl)
	useVec := pkg.IR().FindFunc("UseVec").(*ir.FuncDecl)
	useWithBlank := pkg.IR().FindFunc("UseWithBlank").(*ir.FuncDecl)

	vecType := pkg.IR().Decls.TypeByName("Vec")
	innerType := pkg.IR().Decls.TypeByName("Inner")
	innerStructType := innerType.Underlying.Val().(*ir.StructType)
	outerType := pkg.IR().Decls.TypeByName("Outer")
	outerStructType := outerType.Underlying.Val().(*ir.StructType)
	withBlankType := pkg.IR().Decls.TypeByName("WithBlank")
	withBlankStructType := withBlankType.Underlying.Val().(*ir.StructType)
	unnamedRecv := ir.MethodByName(outerType, "UnnamedRecv").(*ir.FuncDecl)

	int32Array2 := irhelper.ArrayType(ir.Int32Type(), 2)
	float32Array3 := irhelper.ArrayType(ir.Float32Type(), 3)
	int32SliceType := outerStructType.Fields.Fields()[2].Type()

	bck := &fakeBackend{}
	fn := &fakeFunction{}
	reg, ops := newRegistry(bck, bld, fn, useOuter.FType, nil)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	fitp, err := itp.ForFile(pkg.IR().File(""))
	if err != nil {
		t.Fatal(err)
	}

	mustInt32HostArray := func(typ ir.Type, flat []int32, dims ...int) *hostio.HostArray {
		t.Helper()
		arr, err := hostio.NewHostArrayFromFlat(typ, flat, dims...)
		if err != nil {
			t.Fatal(err)
		}
		return arr
	}
	mustSlice := func(typ ir.Type, els ...ir.Element) *elements.Slice {
		t.Helper()
		s, err := elements.NewSlice(typ, els)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	mustStruct := func(typ *ir.StructType, fields map[string]ir.Element) *elements.Struct {
		t.Helper()
		s, err := elements.NewStruct(typ, fields)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	makeOuter := func(a, inner, items ir.Element) *elements.NamedType {
		t.Helper()
		return elements.NewNamedType(outerType, mustStruct(outerStructType, map[string]ir.Element{
			"A":     a,
			"Inner": inner,
			"Items": items,
		}))
	}
	validInner := func() *elements.NamedType {
		return elements.NewNamedType(innerType, mustStruct(innerStructType, map[string]ir.Element{
			"B": &fakeNode{typ: float32Array3},
		}))
	}
	validItems := func() *elements.Slice {
		return mustSlice(int32SliceType, &fakeNode{typ: ir.Int32Type()}, &fakeNode{typ: ir.Int32Type()})
	}

	outerField := useOuter.FType.Params.Fields()[0]
	inB := &fakeNode{typ: float32Array3}
	inInner := elements.NewNamedType(innerType, mustStruct(innerStructType, map[string]ir.Element{
		"B": inB,
	}))
	inItem0, inItem1 := &fakeNode{typ: ir.Int32Type()}, &fakeNode{typ: ir.Int32Type()}
	validOuter := makeOuter(
		mustInt32HostArray(int32Array2, []int32{1, 2}, 2),
		inInner,
		mustSlice(int32SliceType, inItem0, inItem1),
	)
	arrayConstantsBefore := fn.arrayConstantCalls
	leafToElementBefore := bck.leafToElementCalls
	gotEl, err := ops.ElementFromArgValue(fitp, outerField, 0, validOuter)
	if err != nil {
		t.Fatalf("ElementFromArgValue(validOuter) unexpected error: %v", err)
	}
	if got := fn.arrayConstantCalls - arrayConstantsBefore; got != 1 {
		t.Errorf("validOuter arrayConstantCalls = %d, want 1", got)
	}
	if got := bck.leafToElementCalls - leafToElementBefore; got != 3 {
		t.Errorf("validOuter leafToElementCalls = %d, want 3", got)
	}
	gotNamed, ok := gotEl.(*elements.NamedType)
	if !ok {
		t.Fatalf("ElementFromArgValue returned %T, want *elements.NamedType", gotEl)
	}
	gotStruct := gotNamed.Underlying().(*elements.Struct)
	if gotA, ok := gotStruct.FieldValue("A").(*fakeNode); !ok || gotA.Type() != int32Array2 {
		t.Errorf("field A = %T (type %v), want *fakeNode with type %v", gotStruct.FieldValue("A"), gotStruct.FieldValue("A").Type(), int32Array2)
	}
	gotInnerStruct := gotStruct.FieldValue("Inner").(*elements.NamedType).Underlying().(*elements.Struct)
	gotB, ok := gotInnerStruct.FieldValue("B").(*fakeNode)
	if !ok || gotB == inB || gotB.Type().ReferString(nil) != "[3]float32" {
		t.Errorf("field Inner.B = %T (same=%v, type=%s), want converted *fakeNode with type [3]float32", gotInnerStruct.FieldValue("B"), gotB == inB, gotInnerStruct.FieldValue("B").Type().ReferString(nil))
	}
	gotItems := gotStruct.FieldValue("Items").(*elements.Slice).Elements()
	if len(gotItems) != 2 {
		t.Fatalf("len(Items) = %d, want 2", len(gotItems))
	}
	for i, inItem := range []*fakeNode{inItem0, inItem1} {
		gotItem, ok := gotItems[i].(*fakeNode)
		if !ok || gotItem == inItem || gotItem.Type() != ir.Int32Type() {
			t.Errorf("Items[%d] = %T (same=%v, type=%v), want converted *fakeNode with type int32", i, gotItems[i], gotItem == inItem, gotItems[i].Type())
		}
	}

	// Unknown-typed backend leaf is accepted for non-composite fields and unnamed receivers.
	unknownAOuter := makeOuter(&fakeNode{}, validInner(), validItems())
	if _, err := ops.ElementFromReceiverValue(fitp, unnamedRecv.FType.ReceiverField(), unknownAOuter); err != nil {
		t.Fatalf("ElementFromReceiverValue(unknownAOuter) unexpected error: %v", err)
	}

	vecField := useVec.FType.Params.Fields()[0]
	validVec := elements.NewNamedType(vecType, mustInt32HostArray(int32Array2, []int32{3, 4}, 2))
	if _, err := ops.ElementFromArgValue(fitp, vecField, 0, validVec); err != nil {
		t.Fatalf("ElementFromArgValue(validVec) unexpected error: %v", err)
	}

	// Blank (_) and unnamed struct fields are skipped during traversal and validation.
	withBlankField := useWithBlank.FType.Params.Fields()[0]
	validWithBlank := elements.NewNamedType(withBlankType, mustStruct(withBlankStructType, map[string]ir.Element{
		"A": mustInt32HostArray(int32Array2, []int32{5, 6}, 2),
	}))
	gotWithBlank, err := ops.ElementFromArgValue(fitp, withBlankField, 0, validWithBlank)
	if err != nil {
		t.Fatalf("ElementFromArgValue(validWithBlank) unexpected error: %v", err)
	}
	gotBlankA := gotWithBlank.(*elements.NamedType).Underlying().(*elements.Struct).FieldValue("A")
	if gotA, ok := gotBlankA.(*fakeNode); !ok || gotA.Type() != int32Array2 {
		t.Errorf("WithBlank.A = %T (type %v), want *fakeNode with type %v", gotBlankA, gotBlankA.Type(), int32Array2)
	}

	unnamedFieldStructType := &ir.StructType{
		Fields: irhelper.Fields(ir.Int32Type(), "A", int32Array2),
	}
	validUnnamedFieldStruct := mustStruct(unnamedFieldStructType, map[string]ir.Element{
		"A": mustInt32HostArray(int32Array2, []int32{7, 8}, 2),
	})
	unnamedField := irhelper.Field("u", unnamedFieldStructType, nil)
	gotUnnamedField, err := ops.ElementFromArgValue(fitp, unnamedField, 0, validUnnamedFieldStruct)
	if err != nil {
		t.Fatalf("ElementFromArgValue(validUnnamedFieldStruct) unexpected error: %v", err)
	}
	gotUnnamedA := gotUnnamedField.(*elements.Struct).FieldValue("A")
	if gotA, ok := gotUnnamedA.(*fakeNode); !ok || gotA.Type() != int32Array2 {
		t.Errorf("unnamedFieldStruct.A = %T (type %v), want *fakeNode with type %v", gotUnnamedA, gotUnnamedA.Type(), int32Array2)
	}

	strVal, err := elements.NewString("bad", ir.StringType())
	if err != nil {
		t.Fatal(err)
	}
	unnamedRecvField := unnamedRecv.FType.ReceiverField()
	badInner := elements.NewNamedType(innerType, mustStruct(innerStructType, map[string]ir.Element{
		"B": &fakeNode{typ: int32Array2},
	}))

	tests := []struct {
		name     string
		receiver bool
		field    *ir.Field
		val      hostio.Value
		wantErr  string
	}{
		{
			name:    "wrong array shape in struct field",
			field:   outerField,
			val:     makeOuter(mustInt32HostArray(irhelper.ArrayType(ir.Int32Type(), 1), []int32{1}, 1), validInner(), validItems()),
			wantErr: "cannot use [1]int32 as [2]int32 for argument o.A",
		},
		{
			name:     "wrong array shape in unnamed receiver struct field",
			receiver: true,
			field:    unnamedRecvField,
			val:      makeOuter(mustInt32HostArray(irhelper.ArrayType(ir.Int32Type(), 1), []int32{1}, 1), validInner(), validItems()),
			wantErr:  "cannot use [1]int32 as [2]int32 for argument A",
		},
		{
			name:    "wrong dtype in struct field",
			field:   outerField,
			val:     makeOuter(&fakeNode{typ: irhelper.ArrayType(ir.Float32Type(), 2)}, validInner(), validItems()),
			wantErr: "cannot use [2]float32 as [2]int32 for argument o.A",
		},
		{
			name:    "non-numeric leaf in struct field",
			field:   outerField,
			val:     makeOuter(strVal, validInner(), validItems()),
			wantErr: "cannot use string as [2]int32 for argument o.A",
		},
		{
			name:    "nested struct field mismatch avoids sibling conversion",
			field:   outerField,
			val:     makeOuter(mustInt32HostArray(int32Array2, []int32{1, 2}, 2), badInner, validItems()),
			wantErr: "cannot use [2]int32 as [3]float32 for argument o.Inner.B",
		},
		{
			name:    "nil struct field",
			field:   outerField,
			val:     makeOuter(nil, validInner(), validItems()),
			wantErr: "cannot use <nil> as [2]int32 for argument o.A",
		},
		{
			name:  "missing struct field",
			field: outerField,
			val: elements.NewNamedType(outerType, mustStruct(outerStructType, map[string]ir.Element{
				"Inner": validInner(),
				"Items": validItems(),
			})),
			wantErr: "cannot use <nil> as [2]int32 for argument o.A",
		},
		{
			name:    "unknown leaf for struct field",
			field:   outerField,
			val:     makeOuter(&fakeNode{typ: int32Array2}, &fakeNode{}, validItems()),
			wantErr: "cannot use *eagereval.fakeNode as testpkg.Inner for argument o.Inner",
		},
		{
			name:    "unknown leaf for slice field",
			field:   outerField,
			val:     makeOuter(&fakeNode{typ: int32Array2}, validInner(), &fakeNode{}),
			wantErr: "cannot use *eagereval.fakeNode as []int32 for argument o.Items",
		},
		{
			name:    "wrong slice element type",
			field:   outerField,
			val:     makeOuter(&fakeNode{typ: int32Array2}, validInner(), mustSlice(int32SliceType, &fakeNode{typ: ir.Float32Type()})),
			wantErr: "cannot use float32 as int32 for argument o.Items[0]",
		},
		{
			name:    "wrong composite type at root",
			field:   outerField,
			val:     inInner,
			wantErr: "cannot use testpkg.Inner as testpkg.Outer for argument o",
		},
		{
			name:    "wrong underlying type for named type",
			field:   vecField,
			val:     elements.NewNamedType(vecType, &fakeNode{typ: float32Array3}),
			wantErr: "cannot use [3]float32 as [2]int32 for argument v",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			arrayConstantBefore := fn.arrayConstantCalls
			leafToElementBefore := bck.leafToElementCalls
			var err error
			if tc.receiver {
				_, err = ops.ElementFromReceiverValue(fitp, tc.field, tc.val)
			} else {
				_, err = ops.ElementFromArgValue(fitp, tc.field, 0, tc.val)
			}
			if err == nil {
				t.Fatalf("ElementFromValue(%s) succeeded, want InputTypeError", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("ElementFromValue(%s) error = %q, want substring %q", tc.name, err.Error(), tc.wantErr)
			}
			if fn.arrayConstantCalls != arrayConstantBefore || bck.leafToElementCalls != leafToElementBefore {
				t.Errorf("ElementFromValue(%s) converted input leaves (arrayConstant=%d->%d, leafToElement=%d->%d), want none on invalid composite",
					tc.name, arrayConstantBefore, fn.arrayConstantCalls, leafToElementBefore, bck.leafToElementCalls)
			}
		})
	}
}

func TestValuesUnwrapsConstants(t *testing.T) {
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, `package testpkg

type S struct {
	C     int
	D     int32
	Items []int
}`)
	sType := pkg.IR().Decls.TypeByName("S")
	sStructType := sType.Underlying.Val().(*ir.StructType)

	reg, ops := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, nil, nil)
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

	topConst := newConst(1)
	topSliceConst := newConst(4)
	fieldConst := newConst(2)
	sliceConst := newConst(3)
	dynNode := &fakeNode{typ: ir.Int32Type()}

	nestedSlice, err := elements.NewSlice(ir.IntSliceType(), []ir.Element{sliceConst})
	if err != nil {
		t.Fatal(err)
	}
	sVal, err := elements.NewStruct(sStructType, map[string]ir.Element{
		"C":     fieldConst,
		"D":     dynNode,
		"Items": nestedSlice,
	})
	if err != nil {
		t.Fatal(err)
	}
	namedS := elements.NewNamedType(sType, sVal)
	topSlice, err := elements.NewSlice(ir.IntSliceType(), []ir.Element{topSliceConst})
	if err != nil {
		t.Fatal(err)
	}

	vals, err := ops.Values([]ir.Element{topConst, topSlice, namedS})
	if err != nil {
		t.Fatalf("Values() unexpected error: %v", err)
	}
	if len(vals) != 3 {
		t.Fatalf("len(Values()) = %d, want 3", len(vals))
	}
	if _, isConst := vals[0].(engine.ConstantElement); isConst {
		t.Errorf("vals[0] is still ConstantElement (%T), want unwrapped node", vals[0])
	}
	if _, ok := vals[0].(*fakeNode); !ok {
		t.Errorf("vals[0] = %T, want *fakeNode", vals[0])
	}
	gotSlice, ok := vals[1].(*elements.Slice)
	if !ok {
		t.Fatalf("vals[1] = %T, want *elements.Slice", vals[1])
	}
	gotSliceEls := gotSlice.Elements()
	if len(gotSliceEls) != 1 {
		t.Fatalf("len(vals[1]) = %d, want 1", len(gotSliceEls))
	}
	if _, isConst := gotSliceEls[0].(engine.ConstantElement); isConst {
		t.Errorf("vals[1][0] is still ConstantElement (%T), want unwrapped node", gotSliceEls[0])
	}
	if _, ok := gotSliceEls[0].(*fakeNode); !ok {
		t.Errorf("vals[1][0] = %T, want *fakeNode", gotSliceEls[0])
	}
	gotNamed, ok := vals[2].(*elements.NamedType)
	if !ok {
		t.Fatalf("vals[2] = %T, want *elements.NamedType", vals[2])
	}
	gotStruct := gotNamed.Underlying().(*elements.Struct)
	if _, ok := gotStruct.FieldValue("C").(*fakeNode); !ok {
		t.Errorf("field C = %T, want unwrapped *fakeNode", gotStruct.FieldValue("C"))
	}
	if gotStruct.FieldValue("D") != dynNode {
		t.Errorf("field D = %v, want %v", gotStruct.FieldValue("D"), dynNode)
	}
	gotItems := gotStruct.FieldValue("Items").(*elements.Slice).Elements()
	if len(gotItems) != 1 {
		t.Fatalf("len(Items) = %d, want 1", len(gotItems))
	}
	if _, ok := gotItems[0].(*fakeNode); !ok {
		t.Errorf("Items[0] = %T, want unwrapped *fakeNode", gotItems[0])
	}
}

type nonHostValue struct{}

func (nonHostValue) Type() ir.Type { return ir.IntType() }

type unflattenNumericalNode struct {
	*fakeNode
	unflattenCalled bool
}

func (n *unflattenNumericalNode) Unflatten(*flatten.Parser) (ir.Element, error) {
	n.unflattenCalled = true
	return nil, errors.New("unexpected Unflatten on NumericalNode")
}

func TestValuesRejectsNonHostValue(t *testing.T) {
	_, ops := newRegistry(&fakeBackend{}, builder.New(), &fakeFunction{}, nil, nil)
	badSlice, err := elements.NewSlice(ir.IntSliceType(), []ir.Element{nonHostValue{}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ops.Values([]ir.Element{badSlice}); err == nil {
		t.Errorf("Values(badSlice) = %v, want error", got)
	}
}

func TestValuesUnflattensFunctionsPreservingNumericalNodes(t *testing.T) {
	bld := builder.New()
	fDecl := gxtest.BuildFunc(t, bld, `package testpkg
func Helper() int32 { return 1 }`, "Helper")
	_, ops := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, nil, nil)
	fnEl := elements.NewFunc(fDecl, nil)
	numNode := &unflattenNumericalNode{fakeNode: &fakeNode{typ: ir.Int32Type()}}

	vals, err := ops.Values([]ir.Element{fnEl, numNode})
	if err != nil {
		t.Fatalf("Values() unexpected error: %v", err)
	}
	if len(vals) != 2 {
		t.Fatalf("len(Values()) = %d, want 2", len(vals))
	}
	irNode, ok := vals[0].(*elements.IRNode)
	if !ok {
		t.Fatalf("vals[0] = %T, want *elements.IRNode", vals[0])
	}
	if irNode.Node() != fDecl {
		t.Errorf("vals[0].Node() = %v, want %v", irNode.Node(), fDecl)
	}
	if vals[1] != numNode {
		t.Errorf("vals[1] = %v, want %v", vals[1], numNode)
	}
	if numNode.unflattenCalled {
		t.Errorf("Unflatten unexpectedly called on NumericalNode")
	}
}

func evalTestFuncErr(t *testing.T, src, funcName string, args ...hostio.Value) ([]ir.Element, *Ops, error) {
	t.Helper()
	bld := builder.New()
	fDecl := gxtest.BuildFunc(t, bld, src, funcName)
	reg, ops := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, fDecl.FType, nil)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatalf("interp.New failed: %v", err)
	}
	outs, err := itp.EvalFunc(ops, fDecl, nil, args)
	return outs, ops, err
}

func evalTestFunc(t *testing.T, src, funcName string, args ...hostio.Value) ([]ir.Element, *Ops) {
	t.Helper()
	outs, ops, err := evalTestFuncErr(t, src, funcName, args...)
	if err != nil {
		t.Fatalf("EvalFunc(%s) failed: %v", funcName, err)
	}
	return outs, ops
}

func TestConstantFolding(t *testing.T) {
	const src = `package testpkg

type numbers interface {
	int32 | float32
}

func half[T numbers](x T) T { return x / 2 }

func Unary() (int32, int32) {
	x := int32(5)
	return -x, +x
}

func IntDivRemNeg() (int32, int32) {
	x := int32(-7)
	return x / 2, x % 2
}

func HalfGeneric() (float32, int32) { return half[float32](7), half[int32](7) }

func CastConst() (float32, int64) {
	x := int32(-5)
	return float32(x), int64(x)
}

func FoldedCmp() (bool, bool) {
	a := 5
	return a == 5, a != 5
}

func IfInitTrue() int {
	if a := 5; a == 5 {
		return a
	}
	return 4
}

func IfInitFalse() int {
	if a := 5; a != 5 {
		return a
	}
	return 4
}

func RequirePass() int {
	a := 5
	require(a == 5)
	return a
}

func RequireFail() int {
	a := 5
	require(a == 6)
	return a
}

func NotTrue() bool { return !true }
func LogicFold() (bool, bool, bool, bool, bool, bool) {
	return !false, true && false, false || true, false == false, true != false, true ^ false
}
func NotConstArray() [2]bool { return ![2]bool{true, false} }
func ConstPlusRuntime(x int32) int32 { return 5 + x }
func CastConstArray() [2]float32 { return [2]float32([2]int32{1, 2}) }
`
	outs, _ := evalTestFunc(t, src, "Unary")
	if got, err := constants.Convert(constants.CInt32, outs[0]); err != nil || got != -5 {
		t.Errorf("Unary(-5) = (%v, %v), want (-5, nil)", got, err)
	}
	if got, err := constants.Convert(constants.CInt32, outs[1]); err != nil || got != 5 {
		t.Errorf("Unary(+5) = (%v, %v), want (5, nil)", got, err)
	}

	outs, _ = evalTestFunc(t, src, "IntDivRemNeg")
	if got, err := constants.Convert(constants.CInt32, outs[0]); err != nil || got != -3 {
		t.Errorf("-7 / 2 = (%v, %v), want (-3, nil)", got, err)
	}
	if got, err := constants.Convert(constants.CInt32, outs[1]); err != nil || got != -1 {
		t.Errorf("-7 %% 2 = (%v, %v), want (-1, nil)", got, err)
	}

	outs, _ = evalTestFunc(t, src, "HalfGeneric")
	if got, err := constants.Convert(constants.CFloat32, outs[0]); err != nil || got != 3.5 {
		t.Errorf("half[float32](7) = (%v, %v), want (3.5, nil)", got, err)
	}
	if got, err := constants.Convert(constants.CInt32, outs[1]); err != nil || got != 3 {
		t.Errorf("half[int32](7) = (%v, %v), want (3, nil)", got, err)
	}

	outs, _ = evalTestFunc(t, src, "CastConst")
	if got, err := constants.Convert(constants.CFloat32, outs[0]); err != nil || got != -5 || outs[0].Type() != ir.Float32Type() {
		t.Errorf("float32(int32(-5)) = (%v, type=%v, err=%v), want (-5, float32, nil)", got, outs[0].Type(), err)
	}
	if got, err := constants.Convert(constants.CInt64, outs[1]); err != nil || got != -5 || outs[1].Type() != ir.Int64Type() {
		t.Errorf("int64(int32(-5)) = (%v, type=%v, err=%v), want (-5, int64, nil)", got, outs[1].Type(), err)
	}

	outs, ops := evalTestFunc(t, src, "FoldedCmp")
	if got, err := ops.EvalCond(nil, outs[0]); err != nil || !got {
		t.Errorf("EvalCond(5 == 5) = (%v, %v), want (true, nil)", got, err)
	}
	if got, err := ops.EvalCond(nil, outs[1]); err != nil || got {
		t.Errorf("EvalCond(5 != 5) = (%v, %v), want (false, nil)", got, err)
	}

	for _, tc := range []struct {
		fn   string
		want int
	}{
		{fn: "IfInitTrue", want: 5},
		{fn: "IfInitFalse", want: 4},
		{fn: "RequirePass", want: 5},
	} {
		outs, _ := evalTestFunc(t, src, tc.fn)
		if got, err := constants.Convert(constants.CInt, outs[0]); err != nil || got != tc.want {
			t.Errorf("%s = (%v, %v), want (%d, nil)", tc.fn, got, err, tc.want)
		}
	}
	if _, _, err := evalTestFuncErr(t, src, "RequireFail"); err == nil {
		t.Error("RequireFail succeeded, want error")
	}

	outs, ops = evalTestFunc(t, src, "NotTrue")
	if _, isConst := outs[0].(engine.ConstantElement); !isConst {
		t.Errorf("NotTrue = %T, want engine.ConstantElement", outs[0])
	}
	if got, err := ops.EvalCond(nil, outs[0]); err != nil || got {
		t.Errorf("EvalCond(!true) = (%v, %v), want (false, nil)", got, err)
	}

	outs, ops = evalTestFunc(t, src, "LogicFold")
	wantBools := []bool{true, false, true, true, true, true}
	for i, want := range wantBools {
		if _, isConst := outs[i].(engine.ConstantElement); !isConst {
			t.Errorf("LogicFold[%d] = %T, want engine.ConstantElement", i, outs[i])
		}
		if got, err := ops.EvalCond(nil, outs[i]); err != nil || got != want {
			t.Errorf("EvalCond(LogicFold[%d]) = (%v, %v), want (%v, nil)", i, got, err, want)
		}
	}

	for _, tc := range []struct {
		fn       string
		args     []hostio.Value
		wantType string
	}{
		{fn: "NotConstArray", wantType: "[2]bool"},
		{fn: "ConstPlusRuntime", args: []hostio.Value{&fakeNode{typ: ir.Int32Type()}}, wantType: "int32"},
		{fn: "CastConstArray", wantType: "[2]float32"},
	} {
		outs, _ := evalTestFunc(t, src, tc.fn, tc.args...)
		if _, isConst := outs[0].(engine.ConstantElement); isConst {
			t.Errorf("%s returned ConstantElement (%T), want fallback *fakeNode", tc.fn, outs[0])
		}
		if got, ok := outs[0].(*fakeNode); !ok || got.Type().ReferString(nil) != tc.wantType {
			t.Errorf("%s = %T (type %s), want *fakeNode(%s)", tc.fn, outs[0], outs[0].Type().ReferString(nil), tc.wantType)
		}
	}
}

func TestConstantLengthAxesCopyAndString(t *testing.T) {
	const src = `package testpkg

func Len1D() int {
	a := [3]int32{10, 20, 30}
	return len(a)
}

func Len2D() int {
	a := [2][4]float32{}
	return len(a)
}

func LenInIf() int {
	a := [3]int32{10, 20, 30}
	if len(a) == 3 {
		return 1
	}
	return 0
}

func AxLengths1D() []int {
	a := [3]int32{10, 20, 30}
	return axlengths(a)
}

func AxLengths2D() []int {
	a := [2][4]float32{}
	return axlengths(a)
}

func ScalarConst() int32 { return 5 }
func ArrayConst() [2]int32 { return [2]int32{3, 4} }
`
	for _, tc := range []struct {
		fn   string
		want int
	}{
		{fn: "Len1D", want: 3},
		{fn: "Len2D", want: 2},
		{fn: "LenInIf", want: 1},
	} {
		outs, _ := evalTestFunc(t, src, tc.fn)
		if got, err := constants.Convert(constants.CInt, outs[0]); err != nil || got != tc.want {
			t.Errorf("%s = (%v, %v), want (%d, nil)", tc.fn, got, err, tc.want)
		}
	}

	outs, _ := evalTestFunc(t, src, "AxLengths1D")
	if gotAxes, err := elements.AxesFromElement(outs[0]); err != nil || !slices.Equal(gotAxes, []int{3}) {
		t.Errorf("AxLengths1D = (%v, %v), want ([3], nil)", gotAxes, err)
	}

	outs, _ = evalTestFunc(t, src, "AxLengths2D")
	if gotAxes, err := elements.AxesFromElement(outs[0]); err != nil || !slices.Equal(gotAxes, []int{2, 4}) {
		t.Errorf("AxLengths2D = (%v, %v), want ([2 4], nil)", gotAxes, err)
	}

	scalarOuts, _ := evalTestFunc(t, src, "ScalarConst")
	scalarCst := scalarOuts[0].(*constant)
	if gotLen, err := scalarCst.Length(nil); err != nil || gotLen != 1 {
		t.Errorf("scalar.Length() = (%d, %v), want (1, nil)", gotLen, err)
	}
	if gotAxesSlice, err := scalarCst.Axes(nil); err != nil || gotAxesSlice.Len() != 0 {
		t.Errorf("scalar.Axes() = (%v, %v), want (empty, nil)", gotAxesSlice, err)
	}
	if gotCopy := engine.Copy(scalarCst); gotCopy != scalarCst {
		t.Errorf("engine.Copy(scalar) = %p, want %p", gotCopy, scalarCst)
	}
	if got, want := scalarCst.String(), "int32(5)"; got != want {
		t.Errorf("scalar.String() = %q, want %q", got, want)
	}

	arrOuts, _ := evalTestFunc(t, src, "ArrayConst")
	arrCst := arrOuts[0].(*constant)
	if gotCopy := engine.Copy(arrCst); gotCopy != arrCst {
		t.Errorf("engine.Copy(array) = %p, want %p", gotCopy, arrCst)
	}
	if got, want := arrCst.String(), "[2]int32{3, 4}"; got != want {
		t.Errorf("array.String() = %q, want %q", got, want)
	}
}

func TestConstantSlicingDelegation(t *testing.T) {
	const src = `package testpkg

func ArrayConst() [3]int32 { return [3]int32{10, 20, 30} }

func IndexRuntime(i int32) int32 {
	a := [3]int32{10, 20, 30}
	return a[i]
}

func Index2DDelegated() [2]int32 {
	a := [2][2]int32{{1, 2}, {3, 4}}
	return a[0]
}
`
	evalWithBackend := func(t *testing.T, bck *fakeBackend, funcName string, args ...hostio.Value) ([]ir.Element, error) {
		t.Helper()
		bld := builder.New()
		fDecl := gxtest.BuildFunc(t, bld, src, funcName)
		reg, ops := newRegistry(bck, bld, &fakeFunction{}, fDecl.FType, nil)
		itp, err := interp.New(reg, nil)
		if err != nil {
			t.Fatalf("interp.New failed: %v", err)
		}
		return itp.EvalFunc(ops, fDecl, nil, args)
	}

	t.Run("delegates_to_wrapped_slicer", func(t *testing.T) {
		slicerBck := &fakeBackend{wrapSlicer: true}
		outs, err := evalWithBackend(t, slicerBck, "IndexRuntime", &fakeNode{typ: ir.Int32Type()})
		if err != nil {
			t.Fatalf("IndexRuntime failed: %v", err)
		}
		if got, ok := outs[0].(*fakeNode); !ok || got.Type() != ir.Int32Type() {
			t.Errorf("IndexRuntime = %T (type %v), want *fakeNode(int32)", outs[0], outs[0].Type())
		}

		outs, err = evalWithBackend(t, slicerBck, "Index2DDelegated")
		if err != nil {
			t.Fatalf("Index2DDelegated failed: %v", err)
		}
		if _, ok := outs[0].(*fakeNode); !ok {
			t.Errorf("Index2DDelegated = %T, want *fakeNode", outs[0])
		}

		outs, err = evalWithBackend(t, slicerBck, "ArrayConst")
		if err != nil {
			t.Fatalf("ArrayConst failed: %v", err)
		}
		cst := outs[0].(*constant)
		wrapped := cst.Node().(*fakeSlicerNode)
		idx := &fakeNode{typ: ir.Int32Type()}
		env := &engine.Env{}
		if _, err := cst.SliceAt(nil, nil, idx, ir.Int32Type()); err != nil {
			t.Fatalf("SliceAt failed: %v", err)
		}
		if _, err := cst.SliceArray(env, nil, idx, ir.Int32Type()); err != nil {
			t.Fatalf("SliceArray failed: %v", err)
		}
		if _, err := cst.Slice(nil, nil, []engine.SliceAxis{{}}, cst.Type()); err != nil {
			t.Fatalf("Slice failed: %v", err)
		}
		if wrapped.sliceAtCalls != 1 || wrapped.sliceArrayCalls != 1 || wrapped.sliceCalls != 1 {
			t.Errorf("delegation calls = (SliceAt:%d, SliceArray:%d, Slice:%d), want (1, 1, 1)",
				wrapped.sliceAtCalls, wrapped.sliceArrayCalls, wrapped.sliceCalls)
		}
		if wrapped.sliceArrayEnv != env {
			t.Errorf("SliceArray env = %p, want %p", wrapped.sliceArrayEnv, env)
		}
	})

	t.Run("propagates_wrapped_node_errors", func(t *testing.T) {
		if _, err := evalWithBackend(t, &fakeBackend{}, "IndexRuntime", &fakeNode{typ: ir.Int32Type()}); err == nil || !strings.Contains(err.Error(), "not supported") {
			t.Errorf("IndexRuntime error = %v, want not supported", err)
		}
		outs, err := evalWithBackend(t, &fakeBackend{}, "ArrayConst")
		if err != nil {
			t.Fatalf("ArrayConst failed: %v", err)
		}
		cst := outs[0].(*constant)
		idx := &fakeNode{typ: ir.Int32Type()}
		if _, err := cst.SliceArray(nil, nil, idx, ir.Int32Type()); err == nil || !strings.Contains(err.Error(), "not supported") {
			t.Errorf("SliceArray error = %v, want not supported", err)
		}
		if _, err := cst.Slice(nil, nil, []engine.SliceAxis{{}}, cst.Type()); err == nil || !strings.Contains(err.Error(), "not implemented") {
			t.Errorf("Slice error = %v, want not implemented", err)
		}
	})
}

func TestConstantScalarIndexing(t *testing.T) {
	const src = `package testpkg

type Vec [3]int32

func Index1D() int32 {
	a := [3]int32{10, 20, 30}
	return a[1]
}

func IndexZero1D() int32 {
	a := [3]int32{}
	return 5 + a[1]
}

func IndexBool() (bool, bool) {
	a := [2]bool{true, false}
	z := [2]bool{}
	return a[0], z[1]
}

func IndexInIf() int32 {
	a := [3]int32{10, 20, 30}
	if a[1] == 20 {
		b := [2]bool{false, true}
		if b[1] {
			return a[2]
		}
	}
	return 0
}

func RangeIndexConst() int32 {
	a := [3]int32{2, 3, 5}
	total := int32(0)
	for i := range a {
		total += a[i]
	}
	return total
}

func RangeValueConst() int32 {
	a := [3]int32{2, 3, 5}
	total := int32(0)
	for _, v := range a {
		total += v
	}
	return total
}

func NamedArrayIndex() int32 {
	v := Vec([3]int32{10, 20, 30})
	return v[2]
}

func NegativeIndex() int32 {
	a := [3]int32{10, 20, 30}
	i := -1
	return a[i]
}

func OutOfRangeIndex() int32 {
	a := [2]int32{10, 20}
	b := [2]int32{0, 5}
	return a[b[1]]
}

func EmptyArrayIndex() int32 {
	a := [0]int32{}
	i := -1
	return a[i]
}
`
	for _, tc := range []struct {
		fn   string
		want int32
	}{
		{fn: "Index1D", want: 20},
		{fn: "IndexZero1D", want: 5},
		{fn: "IndexInIf", want: 30},
		{fn: "RangeIndexConst", want: 10},
		{fn: "RangeValueConst", want: 10},
		{fn: "NamedArrayIndex", want: 30},
	} {
		outs, _ := evalTestFunc(t, src, tc.fn)
		if _, ok := outs[0].(*constant); !ok {
			t.Errorf("%s returned %T, want *constant", tc.fn, outs[0])
		}
		if got, err := constants.Convert(constants.CInt32, outs[0]); err != nil || got != tc.want {
			t.Errorf("%s = (%v, %v), want (%d, nil)", tc.fn, got, err, tc.want)
		}
	}

	boolOuts, _ := evalTestFunc(t, src, "IndexBool")
	if got, err := constants.Convert(constants.CBool, boolOuts[0]); err != nil || !got {
		t.Errorf("IndexBool[0] = (%v, %v), want (true, nil)", got, err)
	}
	if got, err := constants.Convert(constants.CBool, boolOuts[1]); err != nil || got {
		t.Errorf("IndexBool[1] = (%v, %v), want (false, nil)", got, err)
	}

	for _, tc := range []struct {
		fn      string
		wantErr string
	}{
		{fn: "NegativeIndex", wantErr: "out of range [0:3]"},
		{fn: "OutOfRangeIndex", wantErr: "out of range [0:2]"},
		{fn: "EmptyArrayIndex", wantErr: "out of range [0:0]"},
	} {
		if _, _, err := evalTestFuncErr(t, src, tc.fn); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s error = %v, want containing %q", tc.fn, err, tc.wantErr)
		}
	}
}

func TestConstantIdentityReshape(t *testing.T) {
	const src = `package testpkg

func ScalarConst() int32 { return 5 }

func ReshapeIdentity() [2]int32 {
	a := [2]int32{10, 20}
	return [2]int32(a)
}

func ReshapeNonIdentity() [3][2]int32 {
	a := [2][3]int32{{1, 2, 3}, {4, 5, 6}}
	return [3][2]int32(a)
}
`
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, src)
	eval := func(funcName string) ([]ir.Element, *interp.Interpreter) {
		t.Helper()
		fDecl := pkg.IR().FindFunc(funcName).(*ir.FuncDecl)
		reg, ops := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, fDecl.FType, nil)
		itp, err := interp.New(reg, nil)
		if err != nil {
			t.Fatalf("interp.New failed: %v", err)
		}
		fitp, err := itp.ForFile(pkg.IR().File(""))
		if err != nil {
			t.Fatalf("ForFile failed: %v", err)
		}
		outs, err := itp.EvalFunc(ops, fDecl, nil, nil)
		if err != nil {
			t.Fatalf("EvalFunc(%s) failed: %v", funcName, err)
		}
		return outs, fitp
	}

	outs, _ := eval("ReshapeIdentity")
	arrCst, ok := outs[0].(*constant)
	if !ok {
		t.Fatalf("ReshapeIdentity returned %T, want *constant", outs[0])
	}
	if got, want := arrCst.String(), "[2]int32{10, 20}"; got != want {
		t.Errorf("ReshapeIdentity.String() = %q, want %q", got, want)
	}
	if gotCopy := engine.Copy(arrCst); gotCopy != arrCst {
		t.Errorf("engine.Copy(ReshapeIdentity) = %p, want %p", gotCopy, arrCst)
	}

	outs, _ = eval("ReshapeNonIdentity")
	if got, ok := outs[0].(*fakeNode); !ok || got.Type().ReferString(nil) != "[3][2]int32" {
		t.Errorf("ReshapeNonIdentity = %T (type %s), want *fakeNode([3][2]int32)", outs[0], outs[0].Type().ReferString(nil))
	}

	outs, fitp := eval("ScalarConst")
	scalarCst := outs[0].(*constant)
	reshaped, err := scalarCst.Reshape(fitp.Env(), nil, nil, ir.Int32Type())
	if err != nil {
		t.Fatalf("ScalarConst.Reshape(int32) failed: %v", err)
	}
	if got, err := constants.Convert(constants.CInt32, reshaped); err != nil || got != 5 {
		t.Errorf("ScalarConst.Reshape(int32) = (%v, %v), want (5, nil)", got, err)
	}
	if diffType, err := scalarCst.Reshape(fitp.Env(), nil, nil, ir.Float32Type()); err != nil {
		t.Fatalf("ScalarConst.Reshape(float32) failed: %v", err)
	} else if _, ok := diffType.(*fakeNode); !ok {
		t.Errorf("ScalarConst.Reshape(float32) = %T, want *fakeNode", diffType)
	}
}

func TestClosureType(t *testing.T) {
	const src = `
package testpkg

type floats interface {
	float32 | float64
}

//gx:compeval
func undef(a int) int {
	if a%2 == 0 {
		return a * 2
	}
	return a * 3
}

func makeGeneric[A int, T floats]() func([undef(A)]T) [undef(A)]T {
	return func(x [undef(A)]T) [undef(A)]T { return x }
}

func CallGeneric() func([4]float32) [4]float32 {
	return makeGeneric[2, float32]()
}

func makeGenericParamOnly[A int, T floats]() func([undef(A)]T) float32 {
	return func(x [undef(A)]T) float32 { return 1 }
}

func CallGenericParamOnly() func([4]float32) float32 {
	return makeGenericParamOnly[2, float32]()
}

func makeGenericResultOnly[A int, T floats]() func(float32) [undef(A)]T {
	return func(x float32) [undef(A)]T { return [undef(A)]T(x) }
}

func CallGenericResultOnly() func(float32) [4]float32 {
	return makeGenericResultOnly[2, float32]()
}

func CallConcrete() func([2]float32) [2]float32 {
	return func(x [2]float32) [2]float32 { return x }
}
`
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, src)
	tests := []struct {
		name         string
		callFunc     string
		sourceFunc   string
		wantType     string
		wantOrigType string
		wantChanged  bool
	}{
		{
			name:         "genericParamAndResult",
			callFunc:     "CallGeneric",
			sourceFunc:   "makeGeneric",
			wantType:     "func(x [4]float32) [4]float32",
			wantOrigType: "func(x [undef(A)]T) [undef(A)]T",
			wantChanged:  true,
		},
		{
			name:         "genericParamOnly",
			callFunc:     "CallGenericParamOnly",
			sourceFunc:   "makeGenericParamOnly",
			wantType:     "func(x [4]float32) float32",
			wantOrigType: "func(x [undef(A)]T) float32",
			wantChanged:  true,
		},
		{
			name:         "genericResultOnly",
			callFunc:     "CallGenericResultOnly",
			sourceFunc:   "makeGenericResultOnly",
			wantType:     "func(x float32) [4]float32",
			wantOrigType: "func(x float32) [undef(A)]T",
			wantChanged:  true,
		},
		{
			name:         "alreadyConcrete",
			callFunc:     "CallConcrete",
			sourceFunc:   "CallConcrete",
			wantType:     "func(x [2]float32) [2]float32",
			wantOrigType: "func(x [2]float32) [2]float32",
			wantChanged:  false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fDecl := pkg.IR().FindFunc(tc.callFunc).(*ir.FuncDecl)
			reg, ops := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, fDecl.FType, nil)
			itp, err := interp.New(reg, nil)
			if err != nil {
				t.Fatalf("interp.New failed: %v", err)
			}
			outs, err := itp.EvalFunc(ops, fDecl, nil, nil)
			if err != nil {
				t.Fatalf("EvalFunc(%s) failed: %v", tc.callFunc, err)
			}
			if len(outs) != 1 {
				t.Fatalf("got %d outputs, want 1", len(outs))
			}
			gotFT, ok := outs[0].Type().(*ir.FuncType)
			if !ok {
				t.Fatalf("output type = %T, want *ir.FuncType", outs[0].Type())
			}
			file := fDecl.FFile
			if got, want := gotFT.ReferString(file), tc.wantType; got != want {
				t.Errorf("got type %q, want %q", got, want)
			}
			srcDecl := pkg.IR().FindFunc(tc.sourceFunc).(*ir.FuncDecl)
			retExpr := srcDecl.Body.List[0].(*ir.ReturnStmt).Results[0]
			if fv, isFV := retExpr.(*ir.FuncValExpr); isFV {
				retExpr = fv.X()
			}
			origFT := retExpr.(*ir.FuncLit).FuncType()
			if got, want := origFT.ReferString(file), tc.wantOrigType; got != want {
				t.Errorf("original FuncLit type mutated to %q, want %q", got, want)
			}
			if (gotFT != origFT) != tc.wantChanged {
				t.Errorf("gotFT != origFT is %v, want %v", gotFT != origFT, tc.wantChanged)
			}
		})
	}
}

func TestTupleCallType(t *testing.T) {
	const src = `
package testpkg

type floats interface {
	float32 | float64
}

//gx:compeval
func undef(a int) int {
	if a%2 == 0 {
		return a * 2
	}
	return a * 3
}

func pairConcrete() (int32, float32)                                            { return 1, 2 }
func callConcretePair() (int32, float32)                                        { return pairConcrete() }
func pairGeneric[A int, T floats](b [undef(A)]T) (float32, [undef(A)]T)         { return 1, b }
func callGenericPair[A int, T floats](b [undef(A)]T) (float32, [undef(A)]T)     { return pairGeneric[A, T](b) }
`
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, src)
	file := pkg.IR().File("")
	concreteDecl := pkg.IR().FindFunc("callConcretePair").(*ir.FuncDecl)
	reg, _ := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, concreteDecl.FType, nil)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatalf("interp.New failed: %v", err)
	}
	fitp, err := itp.ForFile(file)
	if err != nil {
		t.Fatalf("itp.ForFile failed: %v", err)
	}
	tupleTypes := func(tt *ir.TupleType) []string {
		out := make([]string, len(tt.Types))
		for i, tp := range tt.Types {
			out[i] = tp.ReferString(file)
		}
		return out
	}

	concreteCall := concreteDecl.Body.List[0].(*ir.ReturnStmt).Results[0].(*ir.FuncCallExpr)
	concreteTT := concreteCall.Type().(*ir.TupleType)
	if gotConcrete, err := concrete.Concrete(fitp, concreteTT); err != nil {
		t.Fatalf("concrete.Concrete(concreteTT) failed: %v", err)
	} else if gotConcrete != concreteTT {
		t.Errorf("concrete.Concrete(concreteTT) = %p, want %p", gotConcrete, concreteTT)
	}
	concreteEl, err := fitp.EvalExpr(concreteCall)
	if err != nil {
		t.Fatalf("EvalExpr(concreteCall) failed: %v", err)
	}
	if got := tupleTypes(concreteEl.Type().(*ir.TupleType)); !slices.Equal(got, []string{"int32", "float32"}) {
		t.Errorf("concrete call tuple types = %v, want [int32 float32]", got)
	}

	genericDecl := pkg.IR().FindFunc("callGenericPair").(*ir.FuncDecl)
	genericCall := genericDecl.Body.List[0].(*ir.ReturnStmt).Results[0].(*ir.FuncCallExpr)
	aEl, err := fitp.EvalExpr(irhelper.IntNumberAs(2, ir.IntType()))
	if err != nil {
		t.Fatalf("EvalExpr(2) failed: %v", err)
	}
	subFitp, err := fitp.SubInterp(nil, map[string]ir.Element{
		"A": aEl,
		"T": elements.NewGenType(ir.Float32Type()),
		"b": &fakeNode{typ: irhelper.ArrayType(ir.Float32Type(), 4)},
	})
	if err != nil {
		t.Fatalf("SubInterp failed: %v", err)
	}
	genericTT := genericCall.Type().(*ir.TupleType)
	gotGeneric, err := concrete.Concrete(subFitp.Env().For(ir.FuncNature{CompEval: true}).ExprEval(), genericTT)
	if err != nil {
		t.Fatalf("concrete.Concrete(genericTT) failed: %v", err)
	}
	gotGenericTT := gotGeneric.(*ir.TupleType)
	if gotGenericTT == genericTT || gotGenericTT.Types[0] != genericTT.Types[0] {
		t.Errorf("concrete.Concrete(genericTT) copy-on-write failed: got=%p orig=%p", gotGenericTT, genericTT)
	}
	if got := tupleTypes(gotGenericTT); !slices.Equal(got, []string{"float32", "[4]float32"}) {
		t.Errorf("concrete.Concrete(genericTT) types = %v, want [float32 [4]float32]", got)
	}

	genericEl, err := subFitp.EvalExpr(genericCall)
	if err != nil {
		t.Fatalf("EvalExpr(genericCall) failed: %v", err)
	}
	if got := tupleTypes(genericEl.Type().(*ir.TupleType)); !slices.Equal(got, []string{"float32", "[4]float32"}) {
		t.Errorf("generic call tuple types = %v, want [float32 [4]float32]", got)
	}
	if got := genericCall.Callee.FuncType().Results.Fields()[1].Type().ReferString(file); got != "[undef(A)]T" {
		t.Errorf("original result field[1] type mutated to %q, want %q", got, "[undef(A)]T")
	}
}

type fakeTraceNode struct {
	*fakeNode
	bck  *fakeRunBackend
	flat any
	dims []int
}

func (n *fakeTraceNode) Materialise(materialise.Materialiser) (materialise.Node, error) {
	return n, nil
}

func (n *fakeTraceNode) Value() compute.Value {
	return n
}

func (n *fakeTraceNode) BinaryOp(_ *engine.Env, _ *ir.BinaryExpr, _ engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	n.bck.events = append(n.bck.events, "op")
	return &fakeTraceNode{
		fakeNode: &fakeNode{typ: typ},
		bck:      n.bck,
		flat:     fmt.Sprintf("op(%v)", n.flat),
	}, nil
}

type fakeRunBuilder struct {
	notimplemented.Builder
	fn compute.Function
}

func (b *fakeRunBuilder) Main() compute.Function {
	return b.fn
}

type fakeRunFunc struct {
	*fakeFunction
	bld compute.Builder
}

func (f *fakeRunFunc) Builder() compute.Builder {
	return f.bld
}

func (*fakeRunFunc) Constant(flat any, dims ...int) (compute.Value, error) {
	return &fakeTraceNode{flat: flat, dims: slices.Clone(dims)}, nil
}

type fakeRunBackend struct {
	notimplemented.Backend
	events []string
}

func (*fakeRunBackend) Builder(string) compute.Builder {
	bld := &fakeRunBuilder{}
	bld.fn = &fakeRunFunc{fakeFunction: &fakeFunction{}, bld: bld}
	return bld
}

func (b *fakeRunBackend) ToElement(val compute.Value, tp ir.Type) (NumericalNode, error) {
	tn := val.(*fakeTraceNode)
	return &fakeTraceNode{
		fakeNode: &fakeNode{typ: tp},
		bck:      b,
		flat:     tn.flat,
		dims:     tn.dims,
	}, nil
}

type recordedTraceCall struct {
	file   *ir.File
	expr   *ir.FuncCallExpr
	values []hostio.Value
}

type recordingTracer struct {
	bck   *fakeRunBackend
	calls []recordedTraceCall
	err   error
}

func (r *recordingTracer) Trace(file *ir.File, call *ir.FuncCallExpr, values []hostio.Value) error {
	r.bck.events = append(r.bck.events, "trace")
	if r.err != nil {
		return r.err
	}
	r.calls = append(r.calls, recordedTraceCall{
		file:   file,
		expr:   call,
		values: slices.Clone(values),
	})
	return nil
}

func TestRunWithTraceCallback(t *testing.T) {
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(`package testpkg

type SB struct {
	B [2]float32
}

type SA struct {
	A    int32
	B    SB
	Tags []int32
}

func Scalar(x int32) int32 {
	trace(x)
	x = x + 1
	trace(x)
	return x
}

func Array() [2]float64 {
	a := [2]float64{2, 3}
	trace(a)
	return a
}

func Struct() SA {
	sa := SA{A: 1, B: SB{B: [2]float32{3, 4}}, Tags: []int32{6, 7}}
	trace(sa)
	sa.A = 2
	trace(sa)
	return sa
}

func MultiArgs() int32 {
	a := int32(5)
	trace(a, "hi", MultiArgs)
	return a
}

func Slice() []int32 {
	s := []int32{1, 2}
	trace(s)
	return s
}
`); err != nil {
		t.Fatalf("pkg.Build failed: %v", err)
	}
	file := pkg.IR().File("src0.gx")
	if file == nil {
		t.Fatalf("pkg.IR().File(%q) = nil", "src0.gx")
	}

	run := func(t *testing.T, fnName string, tracer trace.Callback, args ...hostio.Value) (*fakeRunBackend, []hostio.Value, error) {
		t.Helper()
		bck := &fakeRunBackend{}
		if r, ok := tracer.(*recordingTracer); ok {
			r.bck = bck
		}
		dev, err := api.NewRuntime(bck, bld).Device(0)
		if err != nil {
			t.Fatalf("Device(0) failed: %v", err)
		}
		outs, err := Run(dev, pkg.IR().FindFunc(fnName).(*ir.FuncDecl), nil, args, nil, tracer)
		return bck, outs, err
	}

	mustRun := func(t *testing.T, fnName string, tracer trace.Callback, args ...hostio.Value) (*fakeRunBackend, []hostio.Value) {
		t.Helper()
		bck, outs, err := run(t, fnName, tracer, args...)
		if err != nil {
			t.Fatalf("Run(%s) failed: %v", fnName, err)
		}
		return bck, outs
	}

	scalarArg, err := hostio.NewHostArrayFromFlat(ir.Int32Type(), []int32{2})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("scalar_and_call_order", func(t *testing.T) {
		tracer := &recordingTracer{}
		bck, _ := mustRun(t, "Scalar", tracer, scalarArg)
		if want := []string{"trace", "op", "trace"}; !slices.Equal(bck.events, want) {
			t.Errorf("events = %v, want %v", bck.events, want)
		}
		if len(tracer.calls) != 2 {
			t.Fatalf("got %d trace calls, want 2", len(tracer.calls))
		}
		if tracer.calls[0].file != file || tracer.calls[0].expr.Src.Pos() == tracer.calls[1].expr.Src.Pos() {
			t.Errorf("unexpected call metadata: %+v", tracer.calls)
		}
		if got := tracer.calls[0].values[0].(*fakeTraceNode).flat.([]int32); !slices.Equal(got, []int32{2}) {
			t.Errorf("call 0 value = %v, want [2]", got)
		}
		if got := tracer.calls[1].values[0].(*fakeTraceNode).flat; got != "op([2])" {
			t.Errorf("call 1 value = %v, want op([2])", got)
		}
	})

	t.Run("array", func(t *testing.T) {
		tracer := &recordingTracer{}
		mustRun(t, "Array", tracer)
		if len(tracer.calls) != 1 || len(tracer.calls[0].values) != 1 {
			t.Fatalf("got %+v, want 1 call with 1 value", tracer.calls)
		}
		node := tracer.calls[0].values[0].(*fakeTraceNode)
		if got := node.flat.([]float64); !slices.Equal(got, []float64{2, 3}) || !slices.Equal(node.dims, []int{2}) {
			t.Errorf("array trace = (%v, dims=%v), want ([2 3], [2])", node.flat, node.dims)
		}
	})

	t.Run("struct_and_snapshot", func(t *testing.T) {
		tracer := &recordingTracer{}
		mustRun(t, "Struct", tracer)
		if len(tracer.calls) != 2 {
			t.Fatalf("got %d trace calls, want 2", len(tracer.calls))
		}
		for i, wantA := range []int32{1, 2} {
			sa := tracer.calls[i].values[0].(*elements.NamedType).Underlying().(*elements.Struct)
			if gotA := sa.FieldValue("A").(*fakeTraceNode).flat.([]int32); !slices.Equal(gotA, []int32{wantA}) {
				t.Errorf("call %d SA.A = %v, want [%d]", i, gotA, wantA)
			}
			sb := sa.FieldValue("B").(*elements.NamedType).Underlying().(*elements.Struct)
			bNode := sb.FieldValue("B").(*fakeTraceNode)
			if gotB := bNode.flat.([]float32); !slices.Equal(gotB, []float32{3, 4}) || !slices.Equal(bNode.dims, []int{2}) {
				t.Errorf("call %d SA.B.B = (%v, dims=%v), want ([3 4], [2])", i, bNode.flat, bNode.dims)
			}
			tags := sa.FieldValue("Tags").(*elements.Slice)
			if tags.Len() != 2 || !slices.Equal(tags.Elements()[1].(*fakeTraceNode).flat.([]int32), []int32{7}) {
				t.Errorf("call %d unexpected SA.Tags: %v", i, tags)
			}
		}
	})

	t.Run("mixed_args", func(t *testing.T) {
		tracer := &recordingTracer{}
		mustRun(t, "MultiArgs", tracer)
		vals := tracer.calls[0].values
		if len(vals) != 3 {
			t.Fatalf("len(values) = %d, want 3", len(vals))
		}
		if got := vals[0].(*fakeTraceNode).flat.([]int32); !slices.Equal(got, []int32{5}) {
			t.Errorf("arg 0 = %v, want [5]", got)
		}
		if got := ir.DefineString(file, vals[1]); got != "hi" {
			t.Errorf("arg 1 = %q, want %q", got, "hi")
		}
		if _, ok := vals[2].(*elements.IRNode); !ok {
			t.Errorf("arg 2 = %T, want *elements.IRNode", vals[2])
		}
	})

	t.Run("nil_tracer", func(t *testing.T) {
		_, outs := mustRun(t, "Slice", nil)
		if sliceVal, ok := outs[0].(*elements.Slice); !ok || sliceVal.Len() != 2 {
			t.Errorf("Run(Slice) = %T (%v), want *elements.Slice of len 2", outs[0], outs[0])
		}
	})

	t.Run("callback_error_stops_execution", func(t *testing.T) {
		wantErr := errors.New("trace callback failed")
		bck, _, err := run(t, "Scalar", &recordingTracer{err: wantErr}, scalarArg)
		if !errors.Is(err, wantErr) {
			t.Fatalf("Run(Scalar) error = %v, want %v", err, wantErr)
		}
		if want := []string{"trace"}; !slices.Equal(bck.events, want) {
			t.Errorf("events = %v, want %v", bck.events, want)
		}
	})
}

func TestConcreteFuncTypeAndBuiltin(t *testing.T) {
	const src = `package testpkg
type floats interface { float32 | float64 }
type Box[A int, T floats] struct { v [A]T }
func (b Box[A, T]) scale(s T) [A]T { return b.v * s }
type ConcreteBox struct { v [2]float32 }
func (b ConcreteBox) scale(s float32) [2]float32 { return b.v * s }
func collectVar[A int, T floats](xs ...[A]T) [][A]T { return xs }
func collectConcrete(xs ...float32) []float32 { return xs }
`
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(src); err != nil {
		t.Fatalf("pkg.Build failed: %v", err)
	}
	file := pkg.IR().File("")
	concreteDecl := pkg.IR().FindFunc("collectConcrete").(*ir.FuncDecl)
	reg, _ := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, concreteDecl.FType, nil)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatalf("interp.New failed: %v", err)
	}
	fitp, err := itp.ForFile(file)
	if err != nil {
		t.Fatalf("itp.ForFile failed: %v", err)
	}
	aEl, err := fitp.EvalExpr(irhelper.IntNumberAs(4, ir.IntType()))
	if err != nil {
		t.Fatalf("EvalExpr(4) failed: %v", err)
	}
	subFitp, err := fitp.SubInterp(nil, map[string]ir.Element{"A": aEl, "T": elements.NewGenType(ir.Float32Type())})
	if err != nil {
		t.Fatalf("SubInterp failed: %v", err)
	}
	for _, tc := range []struct {
		name, gotStr, origStr string
		concreteFT, genericFT *ir.FuncType
		extract               func(*ir.FuncType) string
	}{
		{"VarArgs", "[][4]float32", "[][A]T", concreteDecl.FType, pkg.IR().FindFunc("collectVar").(*ir.FuncDecl).FType, func(ft *ir.FuncType) string { return ft.VarArgs.Typ.ReferString(file) }},
		{"Receiver", "Box[4, float32]", "Box[A, T]", pkg.IR().Decls.TypeByName("ConcreteBox").Meths[0].FuncType(), pkg.IR().Decls.TypeByName("Box").Meths[0].FuncType(), func(ft *ir.FuncType) string { return ft.Receiver.Fields()[0].Type().ReferString(file) }},
	} {
		if got, err := concrete.Concrete(fitp, tc.concreteFT); err != nil || got != tc.concreteFT {
			t.Errorf("%s concrete.Concrete = (%p, %v), want (%p, nil)", tc.name, got, err, tc.concreteFT)
		}
		got, err := concrete.Concrete(subFitp, tc.genericFT)
		if err != nil {
			t.Fatalf("%s concrete.Concrete(generic) failed: %v", tc.name, err)
		}
		if gotFT := got.(*ir.FuncType); gotFT == tc.genericFT || tc.extract(gotFT) != tc.gotStr || tc.extract(tc.genericFT) != tc.origStr {
			t.Errorf("%s got=%q orig=%q same=%v, want (%q, %q, false)", tc.name, tc.extract(gotFT), tc.extract(tc.genericFT), gotFT == tc.genericFT, tc.gotStr, tc.origStr)
		}
		if got, err := concrete.FuncType(fitp, tc.concreteFT); err != nil || got != tc.concreteFT {
			t.Errorf("%s concrete.FuncType = (%p, %v), want (%p, nil)", tc.name, got, err, tc.concreteFT)
		}
		gotFT, err := concrete.FuncType(subFitp, tc.genericFT)
		if err != nil {
			t.Fatalf("%s concrete.FuncType(generic) failed: %v", tc.name, err)
		}
		if gotFT == tc.genericFT || tc.extract(gotFT) != tc.gotStr || tc.extract(tc.genericFT) != tc.origStr {
			t.Errorf("%s FuncType got=%q orig=%q same=%v, want (%q, %q, false)", tc.name, tc.extract(gotFT), tc.extract(tc.genericFT), gotFT == tc.genericFT, tc.gotStr, tc.origStr)
		}
	}
	badFitp, err := fitp.SubInterp(nil, map[string]ir.Element{"A": aEl, "T": aEl})
	if err != nil {
		t.Fatalf("SubInterp(bad) failed: %v", err)
	}
	if got, err := concrete.FuncType(badFitp, pkg.IR().FindFunc("collectVar").(*ir.FuncDecl).FType); err == nil || got != nil || !strings.Contains(err.Error(), "is not a type") {
		t.Errorf("concrete.FuncType(non-type T) = (%v, %v), want (nil, error containing %q)", got, err, "is not a type")
	}
	bt := &ir.BuiltinType{}
	if got, err := concrete.Concrete(fitp, bt); err != nil || got != bt {
		t.Errorf("concrete.Concrete(BuiltinType) = (%p, %v), want (%p, nil)", got, err, bt)
	}
}

func TestConcreteFieldListParents(t *testing.T) {
	const src = `package testpkg
type floats interface { float32 | float64 }
func scale[A int, T floats](x [A]T, n int32) [A]T { return x }
`
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, src)
	file := pkg.IR().File("")
	decl := pkg.IR().FindFunc("scale").(*ir.FuncDecl)
	reg, _ := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, decl.FType, nil)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatalf("interp.New failed: %v", err)
	}
	fitp, err := itp.ForFile(file)
	if err != nil {
		t.Fatalf("itp.ForFile failed: %v", err)
	}
	aEl, err := fitp.EvalExpr(irhelper.IntNumberAs(4, ir.IntType()))
	if err != nil {
		t.Fatalf("EvalExpr(4) failed: %v", err)
	}
	subFitp, err := fitp.SubInterp(nil, map[string]ir.Element{"A": aEl, "T": elements.NewGenType(ir.Float32Type())})
	if err != nil {
		t.Fatalf("SubInterp failed: %v", err)
	}
	got, err := concrete.Concrete(subFitp, decl.FType)
	if err != nil {
		t.Fatalf("concrete.Concrete failed: %v", err)
	}
	params := decl.FType.Params
	cParams := got.(*ir.FuncType).Params
	if cParams == params {
		t.Fatalf("concrete.Concrete did not concretize the parameters %s", params.SourceString(file))
	}
	if cParams.Parent != decl {
		t.Errorf("concrete parameters have parent %T %p, want the function declaration %p", cParams.Parent, cParams.Parent, decl)
	}
	// The type of x changes: its group is a new group belonging to the concrete parameters.
	if group := cParams.List[0]; group == params.List[0] || group.Parent != cParams {
		t.Errorf("concrete group of x = %p with parent %p, want a new group with parent %p", group, group.Parent, cParams)
	}
	// The type of n does not change: its group is shared with the generic parameters and keeps them
	// as its parent.
	if group := cParams.List[1]; group != params.List[1] || group.Parent != params {
		t.Errorf("concrete group of n = %p with parent %p, want the generic group %p with parent %p", group, group.Parent, params.List[1], params)
	}
	for i, group := range params.List {
		if group.Parent != params {
			t.Errorf("generic group %d has parent %p, want the generic parameters %p", i, group.Parent, params)
		}
	}
}

func TestGenericSet(t *testing.T) {
	const src = `package testpkg
type floats interface { float32 | float64 }

//gx:compeval
func undef(a int) int {
	if a%2 == 0 {
		return a * 2
	}
	return a * 3
}

func setGeneric[A int, T floats](x [undef(A)]T, val T, idx int32) [undef(A)]T {
	return set(x, val, idx)
}

func CallSet() [4]float32 {
	return setGeneric[2, float32]([4]float32{1, 2, 3, 4}, 42, 2)
}
`
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, src)
	file := pkg.IR().File("")
	callDecl := pkg.IR().FindFunc("CallSet").(*ir.FuncDecl)
	bck := &fakeBackend{}
	reg, ops := newRegistry(bck, bld, &fakeFunction{}, callDecl.FType, nil)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatalf("interp.New failed: %v", err)
	}
	outs, err := itp.EvalFunc(ops, callDecl, nil, nil)
	if err != nil {
		t.Fatalf("EvalFunc(CallSet) failed: %v", err)
	}
	if len(outs) != 1 {
		t.Fatalf("len(outs) = %d, want 1", len(outs))
	}
	if got, want := outs[0].Type().ReferString(file), "[4]float32"; got != want {
		t.Errorf("outs[0].Type() = %q, want %q", got, want)
	}
	if len(bck.toElementTypes) == 0 {
		t.Fatalf("ToElement was not called")
	}
	if got, want := bck.toElementTypes[len(bck.toElementTypes)-1].ReferString(file), "[4]float32"; got != want {
		t.Errorf("last ToElement type = %q, want %q", got, want)
	}
	setDecl := pkg.IR().FindFunc("setGeneric").(*ir.FuncDecl)
	setCall := setDecl.Body.List[0].(*ir.ReturnStmt).Results[0].(*ir.FuncCallExpr)
	if got, want := setCall.Callee.FuncType().Results.Type().ReferString(file), "[undef(A)]T"; got != want {
		t.Errorf("original set result type mutated to %q, want %q", got, want)
	}
}

type nilTypeLeaf struct{}

func (nilTypeLeaf) Type() ir.Type { return nil }

func TestRebuildFromTemplate(t *testing.T) {
	const src = `package testpkg

type scale float32

type flag bool

type pair struct {
	a int32
	s scale
}
`
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, src)
	file := pkg.IR().File("")
	scaleType := pkg.IR().Decls.TypeByName("scale")
	flagType := pkg.IR().Decls.TypeByName("flag")
	pairType := pkg.IR().Decls.TypeByName("pair")
	pairStructType := pairType.Underlying.Val().(*ir.StructType)

	bck := &fakeBackend{}
	reg, ops := newRegistry(bck, bld, &fakeFunction{}, nil, nil)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	fitp, err := itp.ForFile(file)
	if err != nil {
		t.Fatal(err)
	}
	env := fitp.Env()

	mustConst := func(cst engine.Constant, err error) engine.ConstantElement {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		el, err := ops.ElementFromHostValue(fitp, cst)
		if err != nil {
			t.Fatal(err)
		}
		return el
	}
	newFloatConst := func(tp ir.Type, v float32) engine.ConstantElement {
		return mustConst(numbers.NewConstant(tp, v))
	}
	newInt32Const := func(v int32) engine.ConstantElement {
		return mustConst(numbers.NewConstant(ir.Int32Type(), v))
	}

	t.Run("preserves_constant_folding_and_aligns_leaf_type", func(t *testing.T) {
		tmpl := elements.NewNamedType(scaleType, newFloatConst(ir.Float32Type(), 1))
		got, err := ops.RebuildFromTemplate(env, newFloatConst(scaleType, 4), tmpl)
		if err != nil {
			t.Fatalf("RebuildFromTemplate failed: %v", err)
		}
		named, ok := got.(*elements.NamedType)
		if !ok {
			t.Fatalf("rebuilt = %T, want *elements.NamedType", got)
		}
		under := named.Underlying()
		if _, isConst := under.(engine.ConstantElement); !isConst || under.Type() != ir.Float32Type() {
			t.Fatalf("underlying = %T (type %v), want ConstantElement(float32)", under, under.Type())
		}
		if gotStr, wantStr := ir.DefineString(file, named), "scale(float32(4))"; gotStr != wantStr {
			t.Errorf("DefineString = %q, want %q", gotStr, wantStr)
		}
	})

	t.Run("non_caster_constant_falls_back_to_node", func(t *testing.T) {
		boolConst := mustConst(constants.NewBool(true), nil)
		tmpl := elements.NewNamedType(flagType, &fakeNode{typ: flagType})
		callsBefore := bck.toElementCalls
		got, err := ops.RebuildFromTemplate(env, boolConst, tmpl)
		if err != nil {
			t.Fatalf("RebuildFromTemplate(boolConst) failed: %v", err)
		}
		if under, ok := got.(*elements.NamedType).Underlying().(*fakeNode); !ok || under.Type() != flagType {
			t.Errorf("underlying = %T (type %v), want *fakeNode(flag)", got.(*elements.NamedType).Underlying(), got.(*elements.NamedType).Underlying().Type())
		}
		if gotCalls := bck.toElementCalls - callsBefore; gotCalls != 1 {
			t.Errorf("ToElement calls on non-caster constant = %d, want 1", gotCalls)
		}
	})

	t.Run("retags_or_keeps_runtime_node", func(t *testing.T) {
		tmpl := elements.NewNamedType(scaleType, &fakeNode{typ: ir.Float32Type()})
		callsBefore := bck.toElementCalls
		got, err := ops.RebuildFromTemplate(env, &fakeNode{typ: scaleType}, tmpl)
		if err != nil {
			t.Fatalf("RebuildFromTemplate(retag) failed: %v", err)
		}
		if under, ok := got.(*elements.NamedType).Underlying().(*fakeNode); !ok || under.Type() != ir.Float32Type() {
			t.Errorf("underlying = %T (type %v), want *fakeNode(float32)", got.(*elements.NamedType).Underlying(), got.(*elements.NamedType).Underlying().Type())
		}
		if gotCalls := bck.toElementCalls - callsBefore; gotCalls != 1 {
			t.Errorf("ToElement calls on mismatch = %d, want 1", gotCalls)
		}

		leaf := &fakeNode{typ: ir.Float32Type()}
		got, err = ops.RebuildFromTemplate(env, leaf, tmpl)
		if err != nil {
			t.Fatalf("RebuildFromTemplate(match) failed: %v", err)
		}
		if got.(*elements.NamedType).Underlying() != leaf {
			t.Errorf("matching underlying leaf was replaced")
		}
		if bck.toElementCalls != callsBefore+1 {
			t.Errorf("ToElement called on matching leaf")
		}
	})

	t.Run("composite_struct", func(t *testing.T) {
		tmplStruct, err := elements.NewStruct(pairStructType, map[string]ir.Element{
			"a": newInt32Const(0),
			"s": elements.NewNamedType(scaleType, newFloatConst(ir.Float32Type(), 1)),
		})
		if err != nil {
			t.Fatal(err)
		}
		valStruct, err := elements.NewStruct(pairStructType, map[string]ir.Element{
			"a": newInt32Const(7),
			"s": newFloatConst(scaleType, 3),
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := ops.RebuildFromTemplate(env, valStruct, elements.NewNamedType(pairType, tmplStruct))
		if err != nil {
			t.Fatalf("RebuildFromTemplate(struct) failed: %v", err)
		}
		gotPair := got.(*elements.NamedType).Underlying().(*elements.Struct)
		if gotA, err := constants.Convert(constants.CInt32, gotPair.FieldValue("a")); err != nil || gotA != 7 {
			t.Errorf("pair.a = (%v, %v), want (7, nil)", gotA, err)
		}
		if gotS, ok := gotPair.FieldValue("s").(*elements.NamedType); !ok || gotS.Underlying().Type() != ir.Float32Type() {
			t.Errorf("pair.s = %T (type %v), want *elements.NamedType(float32)", gotPair.FieldValue("s"), gotPair.FieldValue("s").Type())
		}
	})

	t.Run("unknown_nil_template_and_non_node_passthrough", func(t *testing.T) {
		leaf := &fakeNode{typ: scaleType}
		if got, err := ops.RebuildFromTemplate(env, leaf, &fakeNode{}); err != nil || got != leaf {
			t.Errorf("unknown tmpl = (%v, %v), want (%v, nil)", got, err, leaf)
		}
		if got, err := ops.RebuildFromTemplate(env, leaf, nilTypeLeaf{}); err != nil || got != leaf {
			t.Errorf("nil-type tmpl = (%v, %v), want (%v, nil)", got, err, leaf)
		}
		if got, err := ops.RebuildFromTemplate(env, nilTypeLeaf{}, &fakeNode{typ: ir.Int32Type()}); err != nil || got != (nilTypeLeaf{}) {
			t.Errorf("nil-type leaf = (%v, %v), want (%v, nil)", got, err, nilTypeLeaf{})
		}
		strEl, err := elements.NewString("hi", ir.StringType())
		if err != nil {
			t.Fatal(err)
		}
		if got, err := ops.RebuildFromTemplate(env, strEl, &fakeNode{typ: ir.Int32Type()}); err != nil || got != strEl {
			t.Errorf("non-node leaf = (%v, %v), want (%v, nil)", got, err, strEl)
		}
	})

	t.Run("errors", func(t *testing.T) {
		twoSlice, err := elements.NewSlice(ir.IntSliceType(), []ir.Element{newInt32Const(1), newInt32Const(2)})
		if err != nil {
			t.Fatal(err)
		}
		oneSlice, err := elements.NewSlice(ir.IntSliceType(), []ir.Element{newInt32Const(1)})
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name string
			val  ir.Element
			tmpl ir.Element
			want string
		}{
			{"fewer_leaves", oneSlice, twoSlice, "not enough elements"},
			{"extra_leaves", twoSlice, oneSlice, "1 unexpected trailing elements"},
			{"nil_template", newInt32Const(1), nil, "nil template"},
		} {
			if _, err := ops.RebuildFromTemplate(env, tc.val, tc.tmpl); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s error = %v, want substring %q", tc.name, err, tc.want)
			}
		}
	})
}

func TestElementFromArgValueEagerArrayCompatibility(t *testing.T) {
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, `package testpkg

type (
	ConcreteFloat  float32
	ConcreteFloat2 float32
	Vec            [2]int32
	OtherVec       [2]int32
	floats         interface{ float32 | float64 }
)

func UseConcreteArray(x [2]ConcreteFloat) [2]ConcreteFloat { return x }
func UseGenericArrayFloats[T floats](x [2]T) [2]T { return x }
func UseVec(v Vec) Vec { return v }
func UseAny(x any) any { return x }`)

	useConcrete := pkg.IR().FindFunc("UseConcreteArray").(*ir.FuncDecl)
	reg, _ := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, useConcrete.FType, nil)
	itp, err := interp.New(reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	fitp, err := itp.ForFile(pkg.IR().File(""))
	if err != nil {
		t.Fatal(err)
	}
	concreteFloatType := pkg.IR().Decls.TypeByName("ConcreteFloat")
	subFitp, err := fitp.SubInterp(nil, map[string]ir.Element{"T": elements.NewGenType(concreteFloatType)})
	if err != nil {
		t.Fatalf("SubInterp failed: %v", err)
	}

	concreteFloatArray2 := irhelper.ArrayType(concreteFloatType, 2)
	float32Array2 := irhelper.ArrayType(ir.Float32Type(), 2)
	float32Array3 := irhelper.ArrayType(ir.Float32Type(), 3)
	int32Array2 := irhelper.ArrayType(ir.Int32Type(), 2)
	otherNamed := irhelper.ArrayType(pkg.IR().Decls.TypeByName("ConcreteFloat2"), 2)
	float32Host, err := hostio.NewHostArrayFromFlat(float32Array2, []float32{1, 2}, 2)
	if err != nil {
		t.Fatal(err)
	}
	concreteFloatHost, err := hostio.NewHostArrayFromFlat(concreteFloatArray2, []float32{1, 2}, 2)
	if err != nil {
		t.Fatal(err)
	}

	tParamAny := ir.NewGenericTypeParam(irhelper.Field("T", ir.AnyType(), nil))
	anyGenericArrayField := irhelper.Field("x", irhelper.ArrayType(tParamAny, 2), nil)
	floatsGenericFn := pkg.IR().FindFunc("UseGenericArrayFloats").(*ir.FuncDecl)
	wantType := concreteFloatArray2.ReferString(nil)
	for _, fnTC := range []struct {
		name  string
		ev    ir.Evaluator
		fType *ir.FuncType
		field *ir.Field
	}{
		{"concrete_named_element_array", fitp, useConcrete.FType, useConcrete.FType.Params.Fields()[0]},
		{"generic_any_named_element_array", subFitp, nil, anyGenericArrayField},
		{"generic_constrained_named_element_array", subFitp, floatsGenericFn.FType, floatsGenericFn.FType.Params.Fields()[0]},
	} {
		t.Run(fnTC.name, func(t *testing.T) {
			_, ops := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, fnTC.fType, nil)
			for _, tc := range []struct {
				name string
				val  hostio.Value
			}{
				{"host_float32", float32Host},
				{"node_float32", &fakeNode{typ: float32Array2}},
				{"host_concrete", concreteFloatHost},
				{"node_concrete", &fakeNode{typ: concreteFloatArray2}},
			} {
				got, err := ops.ElementFromArgValue(fnTC.ev, fnTC.field, 0, tc.val)
				if err != nil {
					t.Fatalf("%s unexpected error: %v", tc.name, err)
				}
				if gotType := got.Type().ReferString(nil); gotType != wantType {
					t.Errorf("%s type = %q, want %q", tc.name, gotType, wantType)
				}
			}
			for _, tc := range []struct {
				name string
				val  hostio.Value
				want string
			}{
				{"other_named_element", &fakeNode{typ: otherNamed}, "cannot use [2]testpkg.ConcreteFloat2 as [2]testpkg.ConcreteFloat"},
				{"int32_rejected", &fakeNode{typ: int32Array2}, "cannot use [2]int32 as [2]testpkg.ConcreteFloat"},
				{"rank_mismatch", &fakeNode{typ: float32Array3}, "cannot use [3]float32 as [2]testpkg.ConcreteFloat"},
			} {
				if _, err := ops.ElementFromArgValue(fnTC.ev, fnTC.field, 0, tc.val); err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("%s error = %v, want substring %q", tc.name, err, tc.want)
				}
			}
		})
	}

	t.Run("distinct_named_array_rejected", func(t *testing.T) {
		fn := pkg.IR().FindFunc("UseVec").(*ir.FuncDecl)
		_, ops := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, fn.FType, nil)
		otherVecType := pkg.IR().Decls.TypeByName("OtherVec")
		if _, err := ops.ElementFromArgValue(fitp, fn.FType.Params.Fields()[0], 0, &fakeNode{typ: otherVecType}); err == nil || !strings.Contains(err.Error(), "cannot use testpkg.OtherVec as testpkg.Vec") {
			t.Errorf("got error %v, want substring %q", err, "cannot use testpkg.OtherVec as testpkg.Vec")
		}
	})

	t.Run("any_preserves_leaf_type", func(t *testing.T) {
		anyFn := pkg.IR().FindFunc("UseAny").(*ir.FuncDecl)
		_, anyOps := newRegistry(&fakeBackend{}, bld, &fakeFunction{}, anyFn.FType, nil)
		got, err := anyOps.ElementFromArgValue(fitp, anyFn.FType.Params.Fields()[0], 0, &fakeNode{typ: int32Array2})
		if err != nil {
			t.Fatalf("any unexpected error: %v", err)
		}
		if got.Type() != int32Array2 {
			t.Errorf("any converted type = %v, want %v", got.Type(), int32Array2)
		}
	})
}
