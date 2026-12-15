package goapi

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/gomlx/compute"
	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/golang/binder/gobindings/types"
	"github.com/gx-org/gx/interp/elements"
	"github.com/gx-org/gx/tests/compliance/testpkgs/finalize/finalize_go_gx"
	gxtesting "github.com/gx-org/gx/tests/testing"
)

func newFinalizeTestEnv(t *testing.T, newRuntime func() (*api.Runtime, error)) (compute.Backend, *api.Device, *finalize_go_gx.Funcs) {
	t.Helper()
	rtm, err := newRuntime()
	if err != nil {
		t.Fatalf("newRuntime failed: %+v", err)
	}
	bck := rtm.Backend()
	if bck.IsFinalized() {
		t.Fatalf("fresh backend reported IsFinalized() == true")
	}
	dev, err := rtm.Device(0)
	if err != nil {
		t.Fatalf("Device(0) failed: %+v", err)
	}
	funcs, err := finalize_go_gx.BuildFor(dev)
	if err != nil {
		t.Fatalf("finalize_go_gx.BuildFor failed: %+v", err)
	}
	return bck, dev, funcs
}

// TestFinalizePostFinalizeErrors verifies that after Backend.Finalize(), GX
// operations reaching the backend return errors wrapping
// compute.ErrBackendFinalized without panicking, and that finalizing existing
// device arrays after Backend.Finalize() is a safe no-op.
//
// Upstream: Finalize/PostFinalizeErrors
// Source: https://github.com/gomlx/compute/blob/fe59b9ac17952b668c416031c2d1e951336d8d77/support/backendtest/finalize.go#L27-L149
func TestFinalizePostFinalizeErrors(t *testing.T, newRuntime func() (*api.Runtime, error)) {
	bck, dev, funcs := newFinalizeTestEnv(t, newRuntime)

	hostIn := types.ArrayFloat32([]float32{1, 2, 3, 4})
	inBridge, err := hostIn.ToDevice(dev)
	if err != nil {
		t.Fatalf("hostIn.ToDevice failed: %+v", err)
	}
	inDev := inBridge.(types.Array[float32])

	outDev, err := funcs.Add(inDev)
	if err != nil {
		t.Fatalf("initial Add failed: %+v", err)
	}
	if diff := cmp.Diff([]float32{2, 4, 6, 8}, gxtesting.FetchArray(t, outDev)); diff != "" {
		t.Fatalf("initial Add mismatch (-want +got):\n%s", diff)
	}

	// Finalize backend twice to check idempotency.
	bck.Finalize()
	bck.Finalize()
	if !bck.IsFinalized() {
		t.Fatalf("expected IsFinalized() == true after Finalize()")
	}

	if _, err := hostIn.ToDevice(dev); !compute.IsBackendFinalized(err) {
		t.Errorf("hostIn.ToDevice after Finalize: expected ErrBackendFinalized, got: %v", err)
	}
	if _, err := types.Float32(1).SendTo(dev); !compute.IsBackendFinalized(err) {
		t.Errorf("SendTo after Finalize: expected ErrBackendFinalized, got: %v", err)
	}
	if _, err := inBridge.ToDevice(dev); !compute.IsBackendFinalized(err) {
		t.Errorf("inDev.ToDevice after Finalize: expected ErrBackendFinalized, got: %v", err)
	}

	if _, err := funcs.Add(inDev); !compute.IsBackendFinalized(err) {
		t.Errorf("funcs.Add(device input) after Finalize: expected ErrBackendFinalized, got: %v", err)
	}
	if _, err := funcs.Add(hostIn); !compute.IsBackendFinalized(err) {
		t.Errorf("funcs.Add(host input) after Finalize: expected ErrBackendFinalized, got: %v", err)
	}

	if inDev.Shape().Ok() {
		t.Errorf("inDev.Shape().Ok() after Finalize = true (%v), want false", inDev.Shape())
	}
	if outDev.Shape().Ok() {
		t.Errorf("outDev.Shape().Ok() after Finalize = true (%v), want false", outDev.Shape())
	}
	if _, err := inDev.Fetch(); !compute.IsBackendFinalized(err) {
		t.Errorf("inDev.Fetch after Finalize: expected ErrBackendFinalized, got: %v", err)
	}
	if _, err := outDev.Fetch(); !compute.IsBackendFinalized(err) {
		t.Errorf("outDev.Fetch after Finalize: expected ErrBackendFinalized, got: %v", err)
	}

	if err := elements.Finalize(inDev.Bridge().GXValue()); err != nil {
		t.Errorf("inDev Finalize after Backend.Finalize returned error: %+v", err)
	}
	if err := elements.Finalize(outDev.Bridge().GXValue()); err != nil {
		t.Errorf("outDev Finalize after Backend.Finalize returned error: %+v", err)
	}
}

// TestFinalizeConcurrentExecuteAndFinalize verifies that concurrent transfers,
// compiled GX function calls, and host fetches race cleanly with concurrent
// Backend.Finalize() calls, with each operation either succeeding or returning
// an error wrapping compute.ErrBackendFinalized.
//
// Upstream: Finalize/ConcurrentExecuteAndFinalize
// Source: https://github.com/gomlx/compute/blob/fe59b9ac17952b668c416031c2d1e951336d8d77/support/backendtest/finalize.go#L151-L262
func TestFinalizeConcurrentExecuteAndFinalize(t *testing.T, newRuntime func() (*api.Runtime, error)) {
	bck, dev, funcs := newFinalizeTestEnv(t, newRuntime)

	const n = 256
	const numWorkers = 4
	const warmupIters = 2

	// Pre-compile ConcurrentAdd before launching workers so concurrent calls
	// execute the compiled graph while Backend.Finalize() runs.
	precompileOut, err := funcs.ConcurrentAdd(types.ArrayFloat32(make([]float32, n)))
	if err != nil {
		t.Fatalf("initial ConcurrentAdd failed: %+v", err)
	}
	_ = elements.Finalize(precompileOut.Bridge().GXValue())

	var completed atomic.Int64
	var wg sync.WaitGroup
	var warmupWG sync.WaitGroup
	wg.Add(numWorkers)
	warmupWG.Add(numWorkers)

	for w := range numWorkers {
		go func(workerID int) {
			defer wg.Done()
			warmed := false
			defer func() {
				if !warmed {
					warmupWG.Done()
				}
			}()
			inData := make([]float32, n)
			for i := range inData {
				inData[i] = float32(workerID + 1)
			}
			inArr := types.ArrayFloat32(inData)
			want := float32(2 * (workerID + 1))

			for iter := 0; ; iter++ {
				inBridge, err := inArr.ToDevice(dev)
				if err != nil {
					if !compute.IsBackendFinalized(err) {
						t.Errorf("worker %d: unexpected ToDevice error: %+v", workerID, err)
					}
					return
				}
				inDev := inBridge.(types.Array[float32])

				outArr, err := funcs.ConcurrentAdd(inDev)
				if err != nil {
					_ = elements.Finalize(inDev.Bridge().GXValue())
					if !compute.IsBackendFinalized(err) {
						t.Errorf("worker %d: unexpected ConcurrentAdd error: %+v", workerID, err)
					}
					return
				}

				outHost, err := outArr.Fetch()
				_ = elements.Finalize(outArr.Bridge().GXValue())
				_ = elements.Finalize(inDev.Bridge().GXValue())
				if err != nil {
					if !compute.IsBackendFinalized(err) {
						t.Errorf("worker %d: unexpected Fetch error: %+v", workerID, err)
					}
					return
				}

				outData := outHost.CopyFlat()
				if outData[0] != want || outData[n-1] != want {
					t.Errorf("worker %d: unexpected output (%v, %v), want %v", workerID, outData[0], outData[n-1], want)
					return
				}
				completed.Add(1)
				if !warmed && iter+1 >= warmupIters {
					warmed = true
					warmupWG.Done()
				}
			}
		}(w)
	}

	warmupWG.Wait()

	var finWG sync.WaitGroup
	finWG.Add(2)
	for range 2 {
		go func() {
			defer finWG.Done()
			bck.Finalize()
		}()
	}
	finWG.Wait()
	wg.Wait()

	if !bck.IsFinalized() {
		t.Fatalf("expected backend to be finalized")
	}
	if completed.Load() == 0 {
		t.Errorf("expected at least one successful execution before Finalize")
	}
}
