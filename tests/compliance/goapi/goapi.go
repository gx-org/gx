package goapi

import (
	"testing"

	"github.com/gx-org/gx/api"
)

var tests = []struct {
	name string
	test func(*testing.T, func() (*api.Runtime, error))
}{
	{
		name: "TestExecCompileAndExecute",
		test: func(t *testing.T, _ func() (*api.Runtime, error)) {
			TestExecCompileAndExecute(t)
		},
	},
	{
		name: "TestFinalizePostFinalizeErrors",
		test: TestFinalizePostFinalizeErrors,
	},
	{
		name: "TestFinalizeConcurrentExecuteAndFinalize",
		test: TestFinalizeConcurrentExecuteAndFinalize,
	},
}

// Run executes all Go API compliance tests on dev using newRuntime to create fresh runtimes when needed.
func Run(t *testing.T, dev *api.Device, newRuntime func() (*api.Runtime, error)) {
	t.Helper()
	if newRuntime == nil {
		t.Error("cannot run goapi tests: newRuntime is nil")
		return
	}
	if err := setupTest(dev); err != nil {
		t.Errorf("cannot run goapi tests: %+v", err)
		return
	}
	for _, test := range tests {
		t.Run("goapi."+test.name, func(t *testing.T) {
			test.test(t, newRuntime)
		})
	}
}
