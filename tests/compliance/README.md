# GX Backend Compliance Tests

This directory holds GX ports of the `github.com/gomlx/compute` backend
compliance tests.

## Upstream Pin

- Repository: `github.com/gomlx/compute`, package `support/backendtest`
- Commit: [`fe59b9ac17952b668c416031c2d1e951336d8d77`](https://github.com/gomlx/compute/tree/fe59b9ac17952b668c416031c2d1e951336d8d77/support/backendtest)

## Directory Layout

- `.gx` compliance tests live exactly one level down:
  `tests/compliance/<suite>/<name>.gx`.
  The suites are `binary`, `unary`, `convert`, `bitcast`, `special`,
  `dotgeneral`, `convgeneral`, `functions`, `barriers`, and `dynamic`.
  `compliance.go` embeds them with `//go:embed */*.gx`.
- GX packages used by Go API tests and benchmarks live two levels down, in
  `tests/compliance/testpkgs/<pkg>/`, so that the `//go:embed */*.gx` pattern
  does not pick them up.

## Porting Rules

1. **Pass on both backends.** Every compliance test must pass on both
   `//third_party/gxlang/gx/golang/backend/tests:compliance_test` (Go backend)
   and `//third_party/gxlang/xlapjrt/plugin/tests:compliance_test` (XLA PJRT
   CPU). Never add skip mechanisms, backend-specific test lists, or
   single-backend tests. An upstream test that cannot pass on both backends is
   listed in `UNSUPPORTED.md`.
2. **Port faithfully.** Keep the same inputs, shapes, dtypes, and expected
   values as upstream. Do not substitute dtypes or change semantics. When only
   some cases of an upstream subtest are expressible in GX, port those cases and
   list the others in `UNSUPPORTED.md`.
3. **File and comment conventions.** Write one `.gx` file per upstream subtest
   group. Every test function starts with a `// Upstream: <full subtest path>`
   comment followed immediately by a `// Source:` permalink to the upstream
   subtest at the pinned commit with line anchors. When several test functions
   port cases of the same upstream subtest, they all link the lines of that
   subtest. For example:

   ```
   // Upstream: SpecialOps/Pad/EdgePadding
   // Source: https://github.com/gomlx/compute/blob/fe59b9ac17952b668c416031c2d1e951336d8d77/support/backendtest/special.go#L1907-L1928
   ```
4. **Upstream expected values.** Expected values come from upstream. When
   upstream computes them at runtime (reference implementations, generated
   data), compute them once with the upstream Go code and embed them, with a
   comment explaining how.
5. **Tolerance checks.** Upstream tolerance checks (`testutil.IsInDelta`) become
   checks computed in GX, such as `num.ReduceMax[...](math.Abs(got-want)) <= tol`
   with `// Want: bool(true)`. `stdlib/rand/testdata/rand_test.gx` already uses
   this idiom. Skip the check when the GX print precision (`float32` `%.6f`,
   `float64` `%.10f`) is at least as strict.
6. **Prevent constant folding and construct special floats.** GX folds
   arithmetic on scalar constants at trace time. Use array operands, or the
   `T([1]T{v})` array-to-scalar cast, so that the op under test reaches the
   backend. Build NaN, ±Inf, and -0 inputs with `dtype.Reinterpret` from integer
   bit patterns: GX has no NaN constant.
7. **New stdlib wrappers.** New stdlib functions that wrap a compute op are
   named after the op, as `stdlib/math/math.go` does. They take static
   configuration (axes, sizes, strides, paddings) as generic arguments, like
   `num.ArgMax[Axis]` and `shape.Split[Axis][NumSplit]`. They come with tests in
   the package `testdata` folder.
