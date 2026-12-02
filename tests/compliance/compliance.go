// Package compliance embeds the GX backend compliance test files.
package compliance

import (
	"embed"

	"github.com/gx-org/gx/build/builder/testbuild"
)

//go:embed */*.gx
var fs embed.FS

// Sources contains all the compliance tests to run.
var Sources = &testbuild.SourceFolder{
	Name: "compliance",
	FS:   fs,
}
