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

package backend_test

import (
	"testing"

	"github.com/gx-org/gx/build/builder/testbuild"
	"github.com/gx-org/gx/golang/backend"
	"github.com/gx-org/gx/internal/testing/testrtm"
	"github.com/gx-org/gx/tests/compliance/goapi"
	"github.com/gx-org/gx/tests"
)

func TestGoBackend(t *testing.T) {
	rtm, err := backend.New(tests.NewBuilder())
	if err != nil {
		t.Fatal(err)
	}
	testbuild.RunFactory(t,
		rtm.Builder().Loader().Importers(),
		testrtm.Factory(
			rtm,
			tests.All...,
		),
	)
	dev, err := rtm.Device(0)
	if err != nil {
		t.Fatal(err)
	}
	goapi.Run(t, dev)
}
