// Copyright 2024 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package tests provides helpers to run GX tests on the Go backend.
package tests

import (
	"testing"

	"github.com/gx-org/gx/api"
	"github.com/gx-org/gx/build/builder/testbuild"
	"github.com/gx-org/gx/golang/backend"
	"github.com/gx-org/gx/internal/testing/testrtm"
	gxtests "github.com/gx-org/gx/tests"
)

// NewRuntime builds a Go backend runtime for GX tests.
func NewRuntime() (*api.Runtime, error) {
	return backend.New(gxtests.NewBuilder())
}

// Run builds a Go backend runtime and runs all GX tests in folder.
func Run(t *testing.T, folder *testbuild.SourceFolder) *api.Runtime {
	t.Helper()
	rtm, err := NewRuntime()
	if err != nil {
		t.Fatal(err)
	}
	testbuild.RunFactory(t,
		rtm.Builder().Loader().Importers(),
		testrtm.Factory(rtm, folder),
	)
	return rtm
}
