package interp_test

import (
	"testing"

	"github.com/gx-org/gx/api/hostio"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/golang/backend"
	"github.com/gx-org/gx/interp/grapheval"
)

func TestEvalFuncLit(t *testing.T) {
	bld := builder.New()
	pkg := bld.NewIncrementalPackage("testpkg")
	if err := pkg.Build(`package testpkg

func CallZeroResultEmpty(x int32) int32 {
	fn := func(v int32) {}
	fn(x)
	return x
}

func CallZeroResultNakedReturn(x int32) int32 {
	fn := func(v int32) { return }
	fn(x)
	return x
}

func CallNamedResultNakedReturn(x int32) int32 {
	fn := func(v int32) (res int32) {
		res = v
		return
	}
	return fn(x)
}
`); err != nil {
		t.Fatalf("pkg.Build() unexpected error: %v", err)
	}

	rtm, err := backend.New(bld)
	if err != nil {
		t.Fatalf("backend.New() unexpected error: %v", err)
	}
	t.Cleanup(rtm.Backend().Finalize)

	dev, err := rtm.Device(0)
	if err != nil {
		t.Fatalf("rtm.Device(0) unexpected error: %v", err)
	}

	arg, err := hostio.AtomIntegerValue(ir.Int32Type(), int32(42))
	if err != nil {
		t.Fatalf("AtomIntegerValue() unexpected error: %v", err)
	}

	for _, funcName := range []string{
		"CallZeroResultEmpty",
		"CallZeroResultNakedReturn",
		"CallNamedResultNakedReturn",
	} {
		t.Run(funcName, func(t *testing.T) {
			fn := pkg.IR().FindFunc(funcName).(*ir.FuncDecl)
			outs, err := grapheval.TraceAndRun(dev, fn, nil, []hostio.Value{arg}, nil, nil)
			if err != nil {
				t.Fatalf("grapheval.TraceAndRun(%s) unexpected error: %v", funcName, err)
			}
			if len(outs) != 1 {
				t.Fatalf("len(outs) = %d, want 1", len(outs))
			}
			hostOut, ok := outs[0].(*hostio.HostArray)
			if !ok {
				t.Fatalf("outs[0] = %T, want *hostio.HostArray", outs[0])
			}
			got, err := hostio.ToAtom[int32](hostOut)
			if err != nil {
				t.Fatalf("hostio.ToAtom[int32]() unexpected error: %v", err)
			}
			if got != 42 {
				t.Errorf("%s() = %d, want 42", funcName, got)
			}
		})
	}
}
