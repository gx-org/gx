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

package flatten

import (
	"fmt"
	"strings"

	"github.com/gomlx/compute"
	gxfmt "github.com/gx-org/gx/base/fmt"
)

// Parser unflattens the output of a graph computation
// into values.
type Parser struct {
	// Handles to unflatten.
	compOutput []compute.Buffer
	nextPos    int
}

// NewParser returns a new parser given the output of a graph computation.
func NewParser(handles []compute.Buffer) *Parser {
	return &Parser{
		compOutput: handles,
	}
}

// Next returns the next handle and moves the cursor to the succeeding handle.
func (h *Parser) Next() compute.Buffer {
	n := h.compOutput[h.nextPos]
	h.nextPos++
	return n
}

func (h *Parser) String() string {
	var s strings.Builder
	fmt.Fprintf(&s, "%T{", h)
	for i, hdl := range h.compOutput {
		prefix := "  "
		if i == h.nextPos {
			prefix = "->"
		}
		fmt.Fprintf(&s, "%s%d: %s\n", prefix, i, gxfmt.String(hdl))
	}
	s.WriteString("}")
	return s.String()
}
