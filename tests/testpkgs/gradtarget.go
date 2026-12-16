package testpkgs

import (
	"github.com/gx-org/gx/build/builder/testbuild"
)

// TestGradTarget declares a package with exported functions and generic struct
// methods that call @grad.SetVJP-annotated helpers for cross-package VJP tests.
var TestGradTarget = testbuild.DeclarePackage{
	Src: `
package gradtarget

import "math/grad"

type Floats interface {
	float32 | float64
}

func vjpScaleAddOne(x float32) (float32, func(res float32) float32) {
	return scaleAddOne(x), func(res float32) float32 { return 2 * res }
}

//gx:@grad.SetVJP(vjpScaleAddOne)
func scaleAddOne(x float32) float32 {
	return 2*x + 1
}

func Apply(x float32) float32 {
	return scaleAddOne(x)
}

func vjpShift[T Floats, N int](x, b [N]T) ([N]T, func(res [N]T) [N]T, func(res [N]T) [N]T) {
	return shift(x, b), func(res [N]T) [N]T { return 2 * res }, func(res [N]T) [N]T { return res }
}

//gx:@grad.SetVJP(vjpShift)
func shift[T Floats, N int](x, b [N]T) [N]T {
	return 2*x + b
}

type Layer[T Floats, N int] struct {
	Bias [N]T
}

func (l Layer[T, N]) Apply(x [N]T) [N]T {
	return shift(x, l.Bias)
}
`,
}
