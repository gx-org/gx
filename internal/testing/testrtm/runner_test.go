package testrtm

import (
	"errors"
	"fmt"
	"go/token"
	"reflect"
	"slices"
	"testing"

	"github.com/gomlx/compute"
	"github.com/gomlx/compute/dtypes"
	"github.com/gomlx/compute/notimplemented"
	"github.com/gomlx/compute/shapes"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/interp/eagereval"
	"github.com/gx-org/gx/interp/engine"
	"github.com/gx-org/gx/interp/materialise"
)

type fakeComputeVal struct {
	data  any
	shape shapes.Shape
}

func toHostArray(typ ir.Type, cv *fakeComputeVal) (*hostio.HostArray, error) {
	switch s := cv.data.(type) {
	case []bool:
		return hostio.NewHostArrayFromFlat(typ, slices.Clone(s), cv.shape.Dimensions...)
	case []int32:
		return hostio.NewHostArrayFromFlat(typ, slices.Clone(s), cv.shape.Dimensions...)
	case []int64:
		return hostio.NewHostArrayFromFlat(typ, slices.Clone(s), cv.shape.Dimensions...)
	case []float32:
		return hostio.NewHostArrayFromFlat(typ, slices.Clone(s), cv.shape.Dimensions...)
	default:
		return nil, fmt.Errorf("unsupported slice type %T", cv.data)
	}
}

func addSlices(a, b any) (any, error) {
	switch x := a.(type) {
	case []int32:
		y := b.([]int32)
		out := make([]int32, len(x))
		for i := range x {
			out[i] = x[i] + y[i]
		}
		return out, nil
	case []float32:
		y := b.([]float32)
		out := make([]float32, len(x))
		for i := range x {
			out[i] = x[i] + y[i]
		}
		return out, nil
	default:
		return nil, fmt.Errorf("addition not supported for %T", a)
	}
}

type fakeEagerNode struct {
	eagereval.NumericalNode
	bck         *fakeEagerBackend
	typ         ir.Type
	val         *fakeComputeVal
	finalized   bool
	toHostCalls int
}

func (n *fakeEagerNode) Type() ir.Type {
	return n.typ
}

func (n *fakeEagerNode) SourceString(*ir.File) string {
	return "FakeObject*"
}

func (n *fakeEagerNode) Materialise(materialise.Materialiser) (materialise.Node, error) {
	return n, nil
}

func (n *fakeEagerNode) Value() compute.Value {
	return n
}

func (n *fakeEagerNode) EvalShape() (shapes.Shape, error) {
	return n.val.shape, nil
}

func (n *fakeEagerNode) ToHostArray() (*hostio.HostArray, error) {
	if n.finalized {
		return nil, errors.New("cannot convert finalized node to host array")
	}
	n.toHostCalls++
	if n.bck.toHostErr != nil {
		return nil, n.bck.toHostErr
	}
	return toHostArray(n.typ, n.val)
}

func (n *fakeEagerNode) Finalize() error {
	n.finalized = true
	return nil
}

func (n *fakeEagerNode) BinaryOp(_ *engine.Env, expr *ir.BinaryExpr, y engine.NumericalElement, typ ir.Type) (engine.NumericalElement, error) {
	if expr.Src.Op != token.ADD {
		return nil, fmt.Errorf("binary operator %s not supported", expr.Src.Op)
	}
	yNode := y.(materialise.Node).Value().(*fakeEagerNode)
	sumData, err := addSlices(n.val.data, yNode.val.data)
	if err != nil {
		return nil, err
	}
	return n.bck.ToElement(&fakeComputeVal{data: sumData, shape: n.val.shape}, typ)
}

type fakeEagerBuilder struct {
	notimplemented.Builder
	fn compute.Function
}

func (b *fakeEagerBuilder) Main() compute.Function {
	return b.fn
}

func (*fakeEagerBuilder) OpShape(op compute.Value) (shapes.Shape, error) {
	switch v := op.(type) {
	case *fakeEagerNode:
		return v.val.shape, nil
	case *fakeComputeVal:
		return v.shape, nil
	default:
		return shapes.Invalid(), fmt.Errorf("unexpected op %T", op)
	}
}

type fakeEagerFunction struct {
	notimplemented.Function
	bld *fakeEagerBuilder
}

func (f *fakeEagerFunction) Builder() compute.Builder {
	return f.bld
}

func (*fakeEagerFunction) Constant(flat any, dims ...int) (compute.Value, error) {
	var dt dtypes.DType
	switch flat.(type) {
	case []bool:
		dt = dtypes.Bool
	case []int32:
		dt = dtypes.Int32
	case []int64:
		dt = dtypes.Int64
	case []float32:
		dt = dtypes.Float32
	default:
		return nil, fmt.Errorf("unsupported slice type %T", flat)
	}
	return &fakeComputeVal{data: flat, shape: shapes.Make(dt, dims...)}, nil
}

func (*fakeEagerFunction) Reshape(operand compute.Value, dimensions ...int) (compute.Value, error) {
	src := operand.(*fakeComputeVal)
	return &fakeComputeVal{
		data:  src.data,
		shape: shapes.Make(src.shape.DType, dimensions...),
	}, nil
}

func (*fakeEagerFunction) Concatenate(_ int, operands ...compute.Value) (compute.Value, error) {
	first := operands[0].(*fakeComputeVal)
	out := reflect.MakeSlice(reflect.TypeOf(first.data), 0, len(operands))
	for _, op := range operands {
		out = reflect.AppendSlice(out, reflect.ValueOf(op.(*fakeComputeVal).data))
	}
	return &fakeComputeVal{
		data:  out.Interface(),
		shape: shapes.Make(first.shape.DType, out.Len()),
	}, nil
}

type fakeEagerBackend struct {
	notimplemented.Backend
	toHostErr error
	nodes     []*fakeEagerNode
}

var _ eagereval.EagerBackend = (*fakeEagerBackend)(nil)

func (b *fakeEagerBackend) Builder(string) compute.Builder {
	bld := &fakeEagerBuilder{}
	bld.fn = &fakeEagerFunction{bld: bld}
	return bld
}

func (b *fakeEagerBackend) ToElement(val compute.Value, tp ir.Type) (eagereval.NumericalNode, error) {
	cv := val.(*fakeComputeVal)
	node := &fakeEagerNode{
		bck: b,
		typ: tp,
		val: &fakeComputeVal{data: cv.data, shape: cv.shape},
	}
	b.nodes = append(b.nodes, node)
	return node, nil
}

func buildTestPackage(t *testing.T, src string) *ir.Package {
	t.Helper()
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(src); err != nil {
		t.Fatalf("pkg.Build failed: %v", err)
	}
	return pkg.IR()
}

func newEagerRunner(t *testing.T, bck *fakeEagerBackend) *Runner {
	t.Helper()
	rtm := api.NewRuntime(bck, builder.New())
	runner, err := NewRunner(rtm, 0)
	if err != nil {
		t.Fatalf("NewRunner failed: %v", err)
	}
	return runner
}

func assertOutputNodesFinalized(t *testing.T, bck *fakeEagerBackend, requireToHost bool) {
	t.Helper()
	converted := 0
	for i, n := range bck.nodes {
		if n.toHostCalls > 0 {
			converted++
			if !n.finalized {
				t.Errorf("converted backend node %d (%s) was not finalized", i, n.typ.ReferString(nil))
			}
		}
	}
	if requireToHost && converted == 0 {
		t.Errorf("expected at least one backend node to be converted via ToHostArray")
	}
}

func TestEagerRunnerTest(t *testing.T) {
	const src = `package testpkg

type myInt int32

type pair struct {
	count  int32
	values [2]float32
	tags   []int32
}

func TestScalar() int32 {
	return 7
	// Want:
	// int32(7)
}

func TestNamedScalar() myInt {
	return 7
	// Want:
	// myInt(7)
}

func TestString() string {
	return "ok"
	// Want:
	// ok
}

func TestArrayAdd() [2]float32 {
	a := [2]float32{1, 2}
	b := [2]float32{3, 4}
	return a + b
	// Want:
	// [2]float32{4, 6}
}

func TestSlice() []int32 {
	return []int32{1, 2, 3}
	// Want:
	// []int32{1, 2, 3}
}

func TestEmptySlice() []int32 {
	return []int32{}
	// Want:
	// []int32{}
}

func TestStruct() pair {
	return pair{
		count:  7,
		values: [2]float32{1.5, 2.5},
		tags:   []int32{4, 5},
	}
	// Want:
	// pair{
	// 	count: int32(7),
	// 	values: [2]float32{1.5, 2.5},
	// 	tags: []int32{4, 5},
	// }
}

func TestMultipleResults() (int32, []int32, pair) {
	return 7, []int32{1, 2}, pair{
		count:  3,
		values: [2]float32{0.5, 1.5},
		tags:   []int32{8},
	}
	// Want:
	// 0: int32(7)
	// 1: []int32{1, 2}
	// 2: pair{
	// 	count: int32(3),
	// 	values: [2]float32{0.5, 1.5},
	// 	tags: []int32{8},
	// }
}
`
	pkg := buildTestPackage(t, src)
	for _, fnName := range []string{
		"TestScalar",
		"TestNamedScalar",
		"TestString",
		"TestArrayAdd",
		"TestSlice",
		"TestEmptySlice",
		"TestStruct",
		"TestMultipleResults",
	} {
		t.Run(fnName, func(t *testing.T) {
			bck := &fakeEagerBackend{}
			runner := newEagerRunner(t, bck)
			fn := pkg.FindFunc(fnName).(*ir.FuncDecl)
			if err := runner.Test(fn, nil); err != nil {
				t.Fatalf("Runner.Test(%s) failed: %v", fnName, err)
			}
			requireToHost := fnName != "TestEmptySlice" && fnName != "TestString"
			assertOutputNodesFinalized(t, bck, requireToHost)
		})
	}
}

func TestEagerRunWithArgsReturnsHostArrays(t *testing.T) {
	pkg := buildTestPackage(t, `package testpkg

func Add(x, y int32) int32 {
	return x + y
}
`)
	bck := &fakeEagerBackend{}
	runner := newEagerRunner(t, bck)
	fn := pkg.FindFunc("Add").(*ir.FuncDecl)
	x, err := hostio.AtomIntegerValue[int32](ir.Int32Type(), 5)
	if err != nil {
		t.Fatal(err)
	}
	y, err := hostio.AtomIntegerValue[int32](ir.Int32Type(), 7)
	if err != nil {
		t.Fatal(err)
	}
	outs, got, err := runner.RunWithArgs(fn, nil, []hostio.Value{x, y}, nil)
	if err != nil {
		t.Fatalf("RunWithArgs failed: %v", err)
	}
	if want := "int32(12)"; got != want {
		t.Errorf("RunWithArgs got = %q, want %q", got, want)
	}
	if len(outs) != 1 {
		t.Fatalf("len(outs) = %d, want 1", len(outs))
	}
	hostOut, ok := outs[0].(*hostio.HostArray)
	if !ok {
		t.Fatalf("outs[0] = %T, want *hostio.HostArray", outs[0])
	}
	gotVal, err := hostio.ToAtom[int32](hostOut)
	if err != nil {
		t.Fatalf("ToAtom failed: %v", err)
	}
	if gotVal != 12 {
		t.Errorf("ToAtom = %d, want 12", gotVal)
	}
	assertOutputNodesFinalized(t, bck, true)
}

func TestEagerRunToHostErrorFinalizesBackendValues(t *testing.T) {
	pkg := buildTestPackage(t, `package testpkg

func TestScalars() (int32, int32) {
	return 7, 8
	// Want:
	// 0: int32(7)
	// 1: int32(8)
}
`)
	wantErr := errors.New("to host failed")
	bck := &fakeEagerBackend{toHostErr: wantErr}
	runner := newEagerRunner(t, bck)
	fn := pkg.FindFunc("TestScalars").(*ir.FuncDecl)
	_, _, err := runner.RunWithArgs(fn, nil, nil, nil)
	if !errors.Is(err, wantErr) {
		t.Fatalf("Runner.RunWithArgs error = %v, want %v", err, wantErr)
	}
	for i, n := range bck.nodes {
		if n.typ.Kind() == ir.Int32Type().Kind() && !n.finalized {
			t.Errorf("output node %d (%s) was not finalized on error", i, n.typ.ReferString(nil))
		}
	}
	assertOutputNodesFinalized(t, bck, true)
}

func TestEagerRunnerTrace(t *testing.T) {
	const src = `package testpkg

type pair struct {
	count  int32
	values [2]float32
	tags   []int32
}

func TestTraceArrayAndString() [2]float32 {
	a := [2]float32{1, 2}
	b := [2]float32{3, 4}
	sum := a + b
	trace("sum", sum)
	return sum
	// Want:
	// [2]float32{4, 6}
	// Trace:
	// src0.gx:0
	// 	sum
	// 	[2]float32{4, 6}
}

func TestTraceMultipleCallsAndStruct() (int32, pair) {
	x := int32(1)
	trace(x)
	p := pair{
		count:  7,
		values: [2]float32{1.5, 2.5},
		tags:   []int32{4, 5},
	}
	trace(p)
	return x, p
	// Want:
	// 0: int32(1)
	// 1: pair{
	// 	count: int32(7),
	// 	values: [2]float32{1.5, 2.5},
	// 	tags: []int32{4, 5},
	// }
	// Trace:
	// src0.gx:0
	// 	int32(1)
	// src0.gx:1
	// 	pair{
	// 		count: int32(7),
	// 		values: [2]float32{1.5, 2.5},
	// 		tags: []int32{4, 5},
	// 	}
}

func TestTraceOnly() {
	trace(int32(1))
	trace([2]float32{1, 2} + [2]float32{3, 4})
	// Want:
	// Trace:
	// src0.gx:0
	// 	int32(1)
	// src0.gx:1
	// 	[2]float32{4, 6}
}
`
	pkg := buildTestPackage(t, src)
	for _, fnName := range []string{"TestTraceArrayAndString", "TestTraceMultipleCallsAndStruct", "TestTraceOnly"} {
		t.Run(fnName, func(t *testing.T) {
			bck := &fakeEagerBackend{}
			runner := newEagerRunner(t, bck)
			fn := pkg.FindFunc(fnName).(*ir.FuncDecl)
			if err := runner.Test(fn, nil); err != nil {
				t.Fatalf("Runner.Test(%s) failed: %v", fnName, err)
			}
			if fnName == "TestTraceOnly" {
				converted := 0
				for _, n := range bck.nodes {
					converted += n.toHostCalls
				}
				if converted < 2 {
					t.Errorf("got %d ToHostArray call(s) on traced nodes, want >= 2", converted)
				}
				return
			}
			assertOutputNodesFinalized(t, bck, true)
		})
	}
	t.Run("to host error during trace", func(t *testing.T) {
		wantErr := errors.New("trace to host failed")
		runner := newEagerRunner(t, &fakeEagerBackend{toHostErr: wantErr})
		fn := pkg.FindFunc("TestTraceOnly").(*ir.FuncDecl)
		if _, _, err := runner.RunWithArgs(fn, nil, nil, nil); !errors.Is(err, wantErr) {
			t.Fatalf("RunWithArgs error = %v, want %v", err, wantErr)
		}
	})
}
