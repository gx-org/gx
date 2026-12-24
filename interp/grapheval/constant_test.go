package grapheval_test

import (
	"testing"

	"github.com/gomlx/compute"
	"github.com/gx-org/gx/build/builder"
	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/internal/interp/numbers"
	"github.com/gx-org/gx/internal/testing/gxtest"
	"github.com/gx-org/gx/interp/grapheval"
	"github.com/gx-org/gx/interp/materialise"
)

type wrongGraphMaterialiser struct {
	materialise.Materialiser
	fn compute.Function
}

func (m *wrongGraphMaterialiser) Graph() compute.Function { return m.fn }

func TestConstantMaterialiseCrossGraph(t *testing.T) {
	bld := builder.New()
	pkg := gxtest.BuildPackage(t, bld, "package testpkg")
	dev := gxtest.NewDevice(t, bld)
	fe, err := grapheval.New(dev, "test_const_materialise", nil)
	if err != nil {
		t.Fatalf("grapheval.New() unexpected error: %v", err)
	}
	fitp, err := fe.Interpreter().ForFile(pkg.IR().File(""))
	if err != nil {
		t.Fatalf("Interpreter().ForFile() unexpected error: %v", err)
	}
	mainOps := fitp.Env().Engine().(*grapheval.Ops)

	cstVal, err := numbers.NewConstant(ir.Int32Type(), int32(4))
	if err != nil {
		t.Fatalf("numbers.NewConstant() failed: %v", err)
	}
	cstEl, err := mainOps.ElementFromHostValue(nil, cstVal)
	if err != nil {
		t.Fatalf("ElementFromHostValue() failed: %v", err)
	}
	origNode := cstEl.(materialise.Node).Value()

	sameGraphVal, err := materialise.Element(mainOps, cstEl)
	if err != nil {
		t.Fatalf("materialise.Element(mainOps) failed: %v", err)
	}
	if sameGraphVal != origNode {
		t.Errorf("same-graph Materialise returned new node %v, want %v", sameGraphVal, origNode)
	}

	subEng, err := mainOps.SubGraph("closure")
	if err != nil {
		t.Fatalf("SubGraph() failed: %v", err)
	}
	subOps := subEng.(*grapheval.Ops)

	subGraphVal, err := materialise.Element(subOps, cstEl)
	if err != nil {
		t.Fatalf("materialise.Element(subOps) failed: %v", err)
	}
	if subGraphVal == origNode {
		t.Errorf("cross-graph Materialise reused parent node %v, want new node on subgraph", origNode)
	}
	if err := subOps.Graph().Return([]compute.Value{subGraphVal}, nil); err != nil {
		t.Errorf("subOps.Graph().Return(subGraphVal) failed: %v", err)
	}

	if _, err := materialise.Element(&wrongGraphMaterialiser{fn: subOps.Graph()}, cstEl); err == nil {
		t.Errorf("materialise.Element(non-*Ops) succeeded, want error")
	}
}
