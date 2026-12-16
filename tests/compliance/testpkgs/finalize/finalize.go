// Package finalize encapsulates GX source files
// into a Go package.
//
// Automatically generated from google3/third_party/gxlang/gx/golang/packager/package.go.
//
// DO NOT EDIT
package finalize

import (
	"embed"

	"github.com/gx-org/gx/build/importers"
	"github.com/gx-org/gx/build/importers/embedpkg"

)

//go:embed finalize.gx 
var srcs embed.FS

var inputFiles = []string{
"finalize.gx",
}

func init() {
	embedpkg.RegisterPackage("github.com/gx-org/gx/tests/compliance/testpkgs/finalize", Build)
}

var _ embedpkg.BuildFunc = Build

// Build GX package.
func Build(bld importers.Builder) (importers.Package, error) {
	return bld.BuildFiles("github.com/gx-org/gx/tests/compliance/testpkgs", "finalize", srcs, inputFiles)
}
