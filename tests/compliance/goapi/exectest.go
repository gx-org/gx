// Package goapi runs GX backend compliance tests that cannot be expressed using
// GX code only (for example, compiling a function once and executing it
// multiple times with runtime host and device inputs, or exercising backend
// finalization).
package goapi

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/golang/binder/gobindings/types"
	"github.com/gx-org/gx/tests/compliance/testpkgs/exec/exec_go_gx"
	gxtesting "github.com/gx-org/gx/tests/testing"
)

var exec *exec_go_gx.Funcs

// TestExecCompileAndExecute verifies that a GX function with a runtime
// parameter compiles once via its generated Go binding cache and executes
// repeatedly with different inputs (both host arrays transferred to the device
// and a device-resident output array fed back as input), returning both the
// parameter-dependent result (-x) and a constant output on every invocation.
//
// This cannot be tested using GX code only because embedded .gx Want tests in
// tests/compliance run zero-argument functions once, without runtime parameters
// or executable reuse across calls.
//
// Upstream: Exec/CompileAndExecute
// Source: https://github.com/gomlx/compute/blob/fe59b9ac17952b668c416031c2d1e951336d8d77/support/backendtest/exec.go#L16-L70
func TestExecCompileAndExecute(t *testing.T) {
	wantConst := []int64{1, 2, 3}
	cases := []struct {
		in      []float32
		wantNeg []float32
	}{
		{
			in:      []float32{3, 5, 7},
			wantNeg: []float32{-3, -5, -7},
		},
		{
			in:      []float32{-1, 2, -4},
			wantNeg: []float32{1, -2, 4},
		},
		{
			in:      []float32{0.5, -2.5, 10},
			wantNeg: []float32{-0.5, 2.5, -10},
		},
	}

	var lastNeg types.Array[float32]
	for _, tc := range cases {
		negX, c, err := exec.NegAndConst(types.ArrayFloat32(tc.in))
		if err != nil {
			t.Fatalf("NegAndConst(%v) failed: %+v", tc.in, err)
		}
		if diff := cmp.Diff(tc.wantNeg, gxtesting.FetchArray(t, negX)); diff != "" {
			t.Errorf("NegAndConst(%v) negX mismatch (-want +got):\n%s", tc.in, diff)
		}
		if diff := cmp.Diff(wantConst, gxtesting.FetchArray(t, c)); diff != "" {
			t.Errorf("NegAndConst(%v) constant mismatch (-want +got):\n%s", tc.in, diff)
		}
		lastNeg = negX
	}

	doubleNeg, c, err := exec.NegAndConst(lastNeg)
	if err != nil {
		t.Fatalf("NegAndConst(device output) failed: %+v", err)
	}
	wantDoubleNeg := cases[len(cases)-1].in
	if diff := cmp.Diff(wantDoubleNeg, gxtesting.FetchArray(t, doubleNeg)); diff != "" {
		t.Errorf("NegAndConst(device output) negX mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantConst, gxtesting.FetchArray(t, c)); diff != "" {
		t.Errorf("NegAndConst(device output) constant mismatch (-want +got):\n%s", diff)
	}
}

func setupTest(dev *api.Device) error {
	var err error
	exec, err = exec_go_gx.BuildFor(dev)
	return err
}
