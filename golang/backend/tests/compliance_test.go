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

package tests_test

import (
	"testing"

	"github.com/gx-org/gx/golang/backend/tests"
	"github.com/gx-org/gx/tests/compliance"
	"github.com/gx-org/gx/tests/compliance/goapi"
)

func TestCompliance(t *testing.T) {
	rtm := tests.Run(t, compliance.Sources)
	dev, err := rtm.Device(0)
	if err != nil {
		t.Fatal(err)
	}
	goapi.Run(t, dev, tests.NewRuntime)
}
