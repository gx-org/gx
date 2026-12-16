# Unsupported Upstream Compliance Tests

This file lists upstream tests from `github.com/gomlx/compute`
(`support/backendtest` at commit `fe59b9ac17952b668c416031c2d1e951336d8d77`)
that are not ported to GX, grouped by reason. Each entry uses its full upstream
subtest path; patterns such as `*/Float16` are used where appropriate.

## GX features not supported yet

### `float16`

- `UnaryOps/Neg` (`float16` case)
- `UnaryOps/Expm1` (`float16` case)
- `UnaryOps/IsFinite` (`float16` case)
- `DynamicOps/IsNaNAllFloatDTypes/Float16`
- `DotGeneral/float16/DotProduct-with-f32-acc` (`dotgeneral.go:179-194`)
- `DotGeneral/float16/DotProduct` (`dotgeneral.go:196-210`)
- `DotGeneral/float16/small-matmul/{LayoutNonTransposed,LayoutTransposed}`
  (`dotgeneral.go:309-341`)
- `DotGeneral/ConfigDTypes/{AccumulatorDType,OutputDType}`
  (`dotgeneral.go:379-421`)
- `DotGeneral/DTypes/*` (52 combinations involving `Float16`,
  `dotgeneral.go:446-499`: `Float16_*_*`, `*_Float16_*`, and `*_*_Float16`)
- `ConvGeneral/*/Float16` (12 leaves, `convgeneral.go:78-377`:
  `1D_with_padding`, `1D_with_stride_2`, `1D_with_input_dilation`,
  `1D_with_kernel_dilation`, `1D_with_feature_groups`, `1D_with_batch_groups`,
  `2D`, `3D`, `2D_convolution_with_transposed_output`, `1D_ChannelsLast`,
  `2D_ChannelsLast`, `2D_ChannelsLast_VJP_wrt_Kernel`)
- `SpecialOps/BroadcastInDim/Interspaced` (`special.go:1699-1711`)
- *(See also `DataDependentOps/NonZero/Float16` under dynamic and data-dependent shapes, and `SpecialOps/CumMax/1D_Float16` and `SpecialOps/CumSum/1D_Float16` under XLA PJRT CPU.)*

### `int8`, `uint8`, `int16`, and `uint16`

- `BinaryOps/Bitwise/{And,Or,Xor}` (`uint8`)
- `Bitcast/Uint32ToUint16` (`uint16`; also needs a size-changing `dtype.Reinterpret`)
- `Bitcast/Uint16ToUint32` (`uint16`; also needs a size-changing `dtype.Reinterpret`)
- `UnaryOps/BitCount` (`int8` case; `uint64` case ported in `unary/bits.gx`)
- `UnaryOps/Clz` (`int8` case; `uint64` case ported in `unary/bits.gx`)
- `SpecialOps/Where` (`uint8` scalar-cond case)
- `SpecialOps/Clamp/int8_bounds` (`int8`; `special.go:138-174`)
- `SpecialOps/Clamp/uint8_bounds` (`uint8`; `special.go:138-174`)
- `SpecialOps/ReduceBitwise` (`uint8` `ReduceBitwiseOr` case)
- `SpecialOps/Iota` (`int8` case)
- `SpecialOps/Concatenate` (`int8` rank-2 axis-0 case)
- `SpecialOps/BroadcastInDim/Prefix` (`int8`; `special.go:1689-1697`)
- `SpecialOps/Scatter` (`uint8` indices in `ScatterMax` case 0 and `ScatterSum` case 1; `special.go:1845-1886`)
- `SpecialOps/RNGBitsGenerator/Algorithm/philox/Philox/Uint8[6]` (`uint8`)
- `SpecialOps/RNGBitsGenerator/Algorithm/philox/Philox/Uint16[6]` (`uint16`)
- `SpecialOps/RNGBitsGenerator/Algorithm/three_fry/ThreeFry/Uint8[6]` (`uint8`)
- `SpecialOps/RNGBitsGenerator/Algorithm/three_fry/ThreeFry/Uint16[6]` (`uint16`)

### Sub-byte `int4`, `uint4`, `int2`, and `uint2`

- *(See also `Exec/ConstantFromBuffer/Int4` under GX Go API features and quantized `FusedOps/*` under deferred fused ops.)*

### `complex64` and `complex128`

- `BinaryOps/Complex` (`complex64`)
- `UnaryOps/ComplexUnary` (`complex64`)
- `DotGeneral/complex64/small-matmul` (`dotgeneral.go:623-642`)

### Zero-sized axes

- `BinaryOps/ZeroSizedBroadcast/*` (13 cases: `Add_1x4_0x4`, `Add_0x4_1x4`,
  `Sub_1x4_0x4`, `Sub_0x4_1x4`, `Mul_1x4_0x4`, `Div_1x4_0x4`, `Max_1x4_0x4`,
  `Min_0x4_1x4`, `Add_Scalar_0x4`, `Mul_MidAxis_1x0x3_2x1x3`, `Equal_1x4_0x4`,
  `ShiftLeft_1x4_0x4`, and `Where_1x4_0x4_1x4`; all except `Add_Scalar_0x4`
  also need implicit size-1 broadcasting)
- `DynamicOps/BroadcastZeroDimensions/StaticZero`
- `SpecialOps/RNGBitsGenerator/Algorithm/philox/Philox/Empty`
- `SpecialOps/RNGBitsGenerator/Algorithm/three_fry/ThreeFry/Empty`
- `SpecialOps/Slice/{EmptySlice,EmptySliceMultipleDimensions}` (`special.go:2137-2161`)

### Dynamic and data-dependent shapes

- `BinaryOps/Add/DynamicShapesBroadcasting/{Dim1Broadcast,ScalarBroadcast}`
- `DataDependentOps/NonZero/*` (8 leaves; `DataDependentOps/NonZero/Float16` also needs `float16`)
- `DataDependentOps/ConvAnonymousDynamicAxisDownstream`
- `DynamicOps/*` (`dynamic.go`), except:
  - static leaves ported separately:
    - `DynamicOps/IsNaNAllFloatDTypes/{Float32,Float64,BFloat16}`
    - `DynamicOps/ConvGeneralInputDilations/{StaticInputDilations,NegativePaddingAndInputDilations}`
    - `DynamicOps/GatherWindowsAndDynamic/{Axis1WindowAndClamping,TwoMappedWindowAxes}`
  - leaves listed under other reasons:
    - `DynamicOps/IsNaNAllFloatDTypes/Float16` (`float16`)
    - `DynamicOps/BroadcastZeroDimensions/StaticZero` (zero-sized axes)
    - `DynamicOps/WhereBoolAndAnonymousDynamic/MultidirectionalBroadcast` (`num.Where` on `bool` values with size-1 broadcasting)
    - `DynamicOps/ConstantSliceMutation` (not applicable to GX)
- `SpecialOps/DynamicReshape/*` (`ExplicitDynamicValues`, `MixedDynamicAndInferred`)
- `SpecialOps/DynamicBroadcastInDim/*` (`BroadcastStaticToDynamic`, `BroadcastDynamicOperandPreservingAxis`)
- `SpecialOps/DynamicIota`
- `SpecialOps/DynamicPad/*` (`EdgePadding`, `InteriorPadding`, `NegativePadding`, `NegativeAndInteriorPadding`, `InteriorAndNegative2D`, `CropAllElements`, `PartialAxesConfigWithNegative`)
- `SpecialOps/Reduce/DynamicShapeReduction`
- `SpecialOps/Concatenate/DynamicNonConcatAxis`
- `SpecialOps/Slice/DynamicShapeFullAxis` (`special.go:2163-2215`)

### Implicit size-1 broadcasting (GX only broadcasts scalars)

- `BinaryOps/Add` (case `y4`: `[3][1]int32 + [1][2]int32`)
- `SpecialOps/Where` (2D multidirectional broadcast and 3D broadcast with trailing dimension cases)
- *(See also `BinaryOps/ZeroSizedBroadcast/*` under zero-sized axes and `DynamicOps/WhereBoolAndAnonymousDynamic/MultidirectionalBroadcast` under `num.Where` on `bool` values.)*

### `num.Where` on `bool` values

- `DynamicOps/WhereBoolAndAnonymousDynamic/MultidirectionalBroadcast` (also needs implicit size-1 broadcasting)

### GX Go API features: buffer donation and `ConstantFromBuffer`

- `Exec/BufferReuse`: GX compiled functions always execute without input donation.
- `Exec/ConstantFromBuffer/{share,donate}`: GX never uses `Function.ConstantFromBuffer`.
- `Exec/ConstantFromBuffer/Int4`: GX never uses `Function.ConstantFromBuffer` (also needs `int4`).

## Ops missing on one GX backend

### XLA PJRT CPU

Ops missing on XLA PJRT CPU include `CumSum`, `CumMax`, and the `SplitMix64`,
`PCG`, and `ChaCha8` RNGs.

- `SpecialOps/CumMax/*` (`1D_Int32`, `2D_Float32`, `3D_Int64`, `1D_Float16`, `1D_BFloat16`; `1D_Float16` also needs `float16`)
- `SpecialOps/CumSum/*` (`1D_Int32`, `2D_Float32`, `3D_Int64`, `1D_Float16`, `1D_BFloat16`; `1D_Float16` also needs `float16`)
- `SpecialOps/RNGBitsGenerator/Algorithm/split_mix64` and its goldens
  `SpecialOps/RNGBitsGenerator/Algorithm/split_mix64/SplitMix64/{Uint64[3],Uint32[3]}`
  (`rng.go:176-191,341-405`)
- `SpecialOps/RNGBitsGenerator/Algorithm/pcg` and its golden
  `SpecialOps/RNGBitsGenerator/Algorithm/pcg/PCG/Uint64[3]`
  (`rng.go:193-201,341-405`)
- `SpecialOps/RNGBitsGenerator/Algorithm/cha_cha8` and its goldens
  `SpecialOps/RNGBitsGenerator/Algorithm/cha_cha8/ChaCha8/{Uint32[4],Uint64[2]}`
  (`rng.go:203-219,341-405`)

### Go backend of vendored `gomlx/compute` v0.1.33

Ops missing on the Go backend of the vendored `gomlx/compute` v0.1.33 include
`DynamicSlice` and `BatchNorm*`.

- `SpecialOps/DynamicSlice/*` (`1D_Clamped`, `2D_ScalarIndices`, `2D_VectorIndices`)
- `SpecialOps/BatchNorm/{Inference,Training,Gradient}`
- `DotGeneral/DTypes/Float32_BFloat16_{InvalidDType,Float32,Float64,BFloat16}`
  (`dotgeneral.go:446-499`; Go backend has no `DotGeneral` implementation for
  `BFloat16,BFloat16` after converting inputs to the `BFloat16` accumulator
  dtype)
- `DotGeneral/DTypes/Float64_BFloat16_{InvalidDType,Float32,Float64,BFloat16}`
  (`dotgeneral.go:446-499`; same `BFloat16,BFloat16` limitation)

### XLA PJRT GPU

- `ConvGeneral/1D_with_padding/{Int32,Uint64}`,
  `ConvGeneral/1D_with_stride_2/{Int32,Uint64}`,
  `ConvGeneral/1D_with_input_dilation/{Int32,Uint64}`,
  `ConvGeneral/1D_with_kernel_dilation/{Int32,Uint64}`,
  `ConvGeneral/1D_with_feature_groups/{Int32,Uint64}`, and
  `ConvGeneral/1D_with_batch_groups/{Int32,Uint64}` (`convgeneral.go:78-226`;
  XLA GPU cuDNN rejects non-`s8` integer convolutions; `Uint64` also fails on
  XLA PJRT TPU)
- `ConvGeneral/2D/{Int32,Uint64}`, `ConvGeneral/3D/{Int32,Uint64}`, and
  `ConvGeneral/2D_convolution_with_transposed_output/{Int32,Uint64}`
  (`convgeneral.go:227-305`; XLA GPU cuDNN rejects non-`s8` integer
  convolutions; `Uint64` also fails on XLA PJRT TPU)
- `ConvGeneral/1D_ChannelsLast/{Int32,Uint64}`,
  `ConvGeneral/2D_ChannelsLast/{Int32,Uint64}`, and
  `ConvGeneral/2D_ChannelsLast_VJP_wrt_Kernel/{Int32,Uint64}`
  (`convgeneral.go:306-377`; XLA GPU cuDNN rejects non-`s8` integer
  convolutions; `Uint64` also fails on XLA PJRT TPU)

### XLA PJRT TPU

- `DotGeneral/bfloat16/DotProduct-with-f32-acc` (`dotgeneral.go:162-177`;
  vendored `gomlx/go_xla` emits `ALG_DOT_F32_F32_F32` when
  `inputDType != Float32` and `AccumulatorDType == Float32` on non-CUDA PJRT
  plugins, which TPU rejects)
- `DotGeneral/DTypes/BFloat16_Float32_{InvalidDType,Float32,Float64,BFloat16}`
  (`dotgeneral.go:446-499`; same `ALG_DOT_F32_F32_F32` TPU compilation error)
- `DotGeneral/DTypes/Float64_Float32_{InvalidDType,Float32,Float64,BFloat16}`
  (`dotgeneral.go:446-499`; same `ALG_DOT_F32_F32_F32` TPU compilation error)
- `ConvGeneral/1D_with_padding/Uint64`,
  `ConvGeneral/1D_with_stride_2/Uint64`,
  `ConvGeneral/1D_with_input_dilation/Uint64`,
  `ConvGeneral/1D_with_kernel_dilation/Uint64`,
  `ConvGeneral/1D_with_feature_groups/Uint64`, and
  `ConvGeneral/1D_with_batch_groups/Uint64` (`convgeneral.go:78-226`; XLA TPU
  does not implement 64-bit element-type rewriting for `u64` `convolution` HLO;
  also fails on XLA PJRT GPU)
- `ConvGeneral/2D/Uint64`, `ConvGeneral/3D/Uint64`, and
  `ConvGeneral/2D_convolution_with_transposed_output/Uint64`
  (`convgeneral.go:227-305`; XLA TPU does not implement 64-bit element-type
  rewriting for `u64` `convolution` HLO; also fails on XLA PJRT GPU)
- `ConvGeneral/1D_ChannelsLast/Uint64`,
  `ConvGeneral/2D_ChannelsLast/Uint64`, and
  `ConvGeneral/2D_ChannelsLast_VJP_wrt_Kernel/Uint64`
  (`convgeneral.go:306-377`; XLA TPU does not implement 64-bit element-type
  rewriting for `u64` `convolution` HLO; also fails on XLA PJRT GPU)

## Not applicable to GX

### Backend validation and error paths that GX rejects before reaching the backend

- `BinaryOps/ZeroSizedBroadcast/InvalidNonUnitBroadcastToZero` (GX rejects mismatched shapes at compile time, so backend validation is not reachable)
- `Exec/WrongNumberOfParameters`: GX validates argument count before calling `compute.Executable.Execute`.
- `Exec/IncompatibleParameters`: GX validates argument shapes and dtypes before calling `compute.Executable.Execute`.
- `SpecialOps/RNGBitsGenerator/Default/InvalidOutputDType` (`rng.go:326-337`;
  GX `rand` sources only expose `Uint32` and `Uint64`, so backend validation
  of float output dtypes is not reachable from GX)

### Backend API internals

- `DynamicOps/ConstantSliceMutation`
- Cross-execution determinism check of
  `SpecialOps/RNGBitsGenerator/Default/{Uint32,Uint64}` (`rng.go:255-267`; GX
  compliance tests run a single function invocation rather than comparing
  separate backend executions)
- `Functions/Capabilities` (`function.go:16-21`; GX code cannot query backend capabilities)
- `Finalize/PostFinalizeErrors` (`Builder.Compile`, `finalize.go:59-72,111-114`;
  GX does not expose an uncompiled `compute.Builder` separately from tracing,
  and tracing an uncompiled function after `Backend.Finalize()` panics on XLA
  PJRT because `xla.Backend.Builder` returns `nil`)
- `Finalize/PostFinalizeErrors` (`HasSharedBuffers`, `NewSharedBuffer`,
  `sharedBuf.Data`, `sharedBuf.Finalize`,
  `finalize.go:85-92,105-109,129-133,142-146`; GX does not expose shared-buffer
  allocation or direct buffer data access)
- `Finalize/PostFinalizeErrors` (`exec.Finalize`, `finalize.go:147-148`; GX Go
  bindings manage compiled executables internally and do not expose
  `Executable.Finalize`)

### Compiler and scheduling barriers

- `Barriers/OptimizationBarrier` (`barriers.go:13-50`; GX does not expose compiler optimization barriers in stdlib)
- `Barriers/SchedulingBarrier` (`barriers.go:52-78`; GX does not expose compiler scheduling barriers in stdlib)

## Deferred: fused ops

Fused ops are skipped for now.

- `FusedOps/*`: all 244 leaves of `TestFusedOps`, in `fusedops.go`,
  `fused_activation.go`, `fused_rope.go`, `quantized_dense.go`,
  `quantized_dense_ggml.go`, `quantized_dense_vjp.go`, and
  `quantized_gather.go`. The quantized tests (`FusedQuantizedDense`,
  `FusedQuantizedDenseVJP`, and `QuantizedGather`) also need `int8`, `uint8`,
  and sub-byte dtypes.
- `DataDependentOps/FusedTopK/*` (17 leaves, `data_dependent.go:110-297`).

## Not ported: benchmarks

Benchmarks (`BenchmarkCompliance`, calling `backendtest.RunAllBenchmarks` in
`benchmarks.go`, `bench_dotgeneral.go`, and `bench_convgeneral.go`) are not
ported to GX:

- `BenchmarkCompliance/*`: `Softmax/*`, `ScaledDotProductAttention/*`,
  `FusedActivation/*`, `Gelu/*`, `LayerNorm/*`, `RoPE/*`, `Dense/*`,
  `QuantizedDense/*`, `DotGeneral/*`, and `ConvGeneral/*`.
