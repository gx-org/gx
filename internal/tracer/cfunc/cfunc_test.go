package cfunc_test

import (
	"testing"

	"github.com/gomlx/compute"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/testing/gxtest"
	"github.com/gx-org/gx/internal/tracer/cfunc"
	"github.com/gx-org/gx/internal/tracer/processor"
	"github.com/gx-org/gx/interp/grapheval"
)

type compileSetup struct {
	dev     *api.Device
	fn      *ir.FuncDecl
	cbld    compute.Builder
	outNode *grapheval.BackendNode
}

func newCompileSetup(t *testing.T) *compileSetup {
	t.Helper()
	bld := builder.New()
	fn := gxtest.BuildFunc(t, bld, `package testpkg

func Const() float32 {
	return 1
}
`, "Const")
	dev := gxtest.NewDevice(t, bld)

	fe, err := grapheval.New(dev, "test", nil)
	if err != nil {
		t.Fatalf("grapheval.New() unexpected error: %v", err)
	}
	ops, ok := fe.Interpreter().Registry().HostEngine.(*grapheval.Ops)
	if !ok {
		t.Fatalf("HostEngine returned %T, want *grapheval.Ops", fe.Interpreter().Registry().HostEngine)
	}

	cbld := ops.Graph().Builder()
	node, err := cbld.Main().Constant([]float32{1})
	if err != nil {
		t.Fatalf("Main().Constant() unexpected error: %v", err)
	}
	outNode, err := grapheval.NewBackendNode(ops, ir.Float32Type(), node)
	if err != nil {
		t.Fatalf("grapheval.NewBackendNode() unexpected error: %v", err)
	}

	return &compileSetup{
		dev:     dev,
		fn:      fn,
		cbld:    cbld,
		outNode: outNode,
	}
}

func TestCompile(t *testing.T) {
	s := newCompileSetup(t)

	compiled, err := cfunc.Compile(s.dev, s.fn, processor.New(), nil, s.cbld, []ir.Element{s.outNode})
	if err != nil {
		t.Fatalf("cfunc.Compile() unexpected error: %v", err)
	}
	if compiled == nil {
		t.Fatalf("cfunc.Compile() returned nil CompiledFunc")
	}
}

func TestCompileAfterFinalize(t *testing.T) {
	tests := []struct {
		name string
		outs func(*compileSetup) []ir.Element
	}{
		{
			name: "with_graph_outputs",
			outs: func(s *compileSetup) []ir.Element { return []ir.Element{s.outNode} },
		},
		{
			name: "without_graph_outputs",
			outs: func(s *compileSetup) []ir.Element { return nil },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newCompileSetup(t)
			s.dev.Backend().Finalize()

			if _, err := cfunc.Compile(s.dev, s.fn, processor.New(), nil, s.cbld, tc.outs(s)); !compute.IsBackendFinalized(err) {
				t.Errorf("cfunc.Compile() error = %v, want compute.ErrBackendFinalized", err)
			}
		})
	}
}
