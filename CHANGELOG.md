# Changelog

## [Unreleased]

### Changed

- **Compiled tensor work over one shape shares one loop.** The fusion pass used
  to move a value into its reader only when it had exactly one, so a gradient
  was dozens of loops passing arrays to each other. It now assigns levels and
  puts everything on the same level and shape in one loop. The tracer that
  reaches this code is still off by default.

### Fixed

- Compiled `maximum(+Inf, NaN)` and `minimum(-Inf, NaN)` return the infinity, as
  the interpreter does.

### Added

- A cgo loader behind the `twill_dlopen` build tag, so the compiled path can be
  tested off Windows. The ordinary build does not change.

## [1.19.1] - 2026-11-23

### Fixed

- **`tensor()` takes an `Arr[I64]` whose elements came from typed variables.**
  A systems-mode `let i: I64` binds an integer value where a literal binds a
  plain number, and the conversion behind `tensor()` only knew the second, so
  `push(a, i)` followed by `tensor(a)` failed with "cannot convert value to a
  tensor" on both implementations. That included every `std/random`
  permutation. `docs/BUGS.md` entry 15;
  `testdata/conformance/cases/tensor_of_i64.tw` pins it.
- **The self-hosted evaluator no longer rounds list and tensor elements.**
  `src/buf.tw` stored each f64 element through `f64_bits`, whose pattern
  travels as a float64 on the bootstrap and loses every bit past 2^53, so
  `[0.1][0]` read back as `0x1.9999999999ap-04` and `gradcheck_test.tw` passed
  17 of 19 self-hosted. Elements now move as the two exact 32-bit halves, in
  the same eight bytes. `docs/BUGS.md` entry 14.

### Added

- **The `f64_*` scalar intrinsics run self-hosted.** All 21 `f64_*` names and
  `i64_of_f64` now dispatch in `src/eval.tw`, as calls to the host's own
  builtins, so the self-hosted evaluator implements 219 of 259 builtins, up
  from 197. `linalg_test.tw`, `stats_test.tw` and `gradcheck_test.tw` now agree
  byte for byte across both implementations and left the conformance
  allow-list, and `testdata/conformance/cases/f64_scalar.tw` pins both changes.

- **The generators run self-hosted.** The nine `rng_*` builtins dispatch in
  `src/eval.tw`, on the host's streams, so handles, seeds and every draw match
  the bootstrap, and a draw on a closed handle is reported at the program's
  line in the bootstrap's words. Self-hosted coverage is 228 of 259.
  `random_test.tw` and `sample_test.tw` no longer die on `rng_open`; they now
  run out of time self-hosted while agreeing on all they print, and the
  allow-list says so. `testdata/conformance/cases/rng.tw` pins the streams.

## [1.19.0] - 2026-10-03

### Added

- **Lazy iteration, `for` over an iterator.** `for x in it` now accepts an
  iterator, a zero-argument function returning Opt: it is called until the
  result is None, so a sequence is consumed one element at a time and never
  materialised as a whole list. A list or a tensor keeps the eager path
  unchanged. The new `std/iter` builds on it with `from_list`, `upto`, `map`,
  `filter` and `take`, each an ordinary closure that pulls from the one it
  wraps, so a pipeline over a dataset too large to hold at once is written the
  same way as one over a list. Both the Go bootstrap and the self-hosted
  implementation carry it, pinned by a conformance case, and it needs no
  coroutines. This closes roadmap entry 24.

- **Named and optional arguments on user functions.** A parameter can carry a
  default, `fn f(a, b = 10.0)`, and a call can name its arguments, `f(x, k: v)`.
  An omitted optional parameter takes its default, evaluated at the call in the
  function's definition scope; a named argument binds to the parameter it names,
  in any order after the positional ones. Builtins stay positional, since their
  arities are nameless word lists, and a named argument to one is a checker error
  rather than a silently dropped name. The ordinary positional call is unchanged,
  including its arity message. Both the Go bootstrap and the self-hosted
  implementation carry it, and a conformance case pins that the two agree. This
  closes the open half of roadmap entry 29.

- **`record()` and `without_field`, and the frame operations they unlock.**
  `record()` is an empty record, and `without_field(rec, name)` is a copy of a
  record with one field removed, the counterpart to `with_field`. Together they
  close roadmap entry 32: a record whose field names come from a list at run
  time can now be built from nothing and have fields dropped, not only added.
  Both are in the Go bootstrap and the self-hosted implementation, and a
  conformance case pins that the two agree. On the back of them `std/frame`
  gains `select`, `drop`, `rename` and `from_columns`, which the module had
  documented as impossible to write in Twill until these two primitives existed.

## [1.18.5] - 2026-09-23

### Changed

- `topk` selects the k largest along an axis in one O(L) pass into a k-length
  list when k is small, instead of a full O(L log L) sort of the whole axis. It
  keeps the stable tie-break and the gradient origin mapping, and the full sort
  remains for a large k. `top_p` (nucleus) in `std/sample` no longer sorts the
  whole vocabulary either: it takes a bounded top set with `topk` and reads the
  cutoff from it, falling back to the full sort only when that set does not hold
  p of the mass. On a 0.5B int8 model the token sampler dropped from about 55ms
  to about 4ms per step with the default top-k, and nucleus-only sampling from
  about 59ms to about 9ms, lifting end-to-end generation from roughly 6.5 to
  roughly 16 tokens per second. Bit-identical token choices.

## [1.18.4] - 2026-09-22

### Changed

- The int8 `linear` kernel (QLinear) has a matrix-vector path for a one-row
  input, parallelised over the weight rows. A one-row input is the whole of
  autoregressive decoding, and the general kernel parallelised over the input
  rows, so it ran on one core for a single row. The new path uses every core and
  is bit-identical to the general one. On a 0.5B int8 model each decode step went
  from about 119ms to about 40ms, roughly 3x.

## [1.18.3] - 2026-09-22

### Added

- `read_line()` reads standard input one line at a time as an Opt: Some(line)
  with the trailing newline removed, or None at end of input. It buffers input
  across calls, so a Twill program can drive an interactive read-eval loop, a
  REPL or a chat, rather than only reading a whole file.

## [1.18.2] - 2026-09-22

### Added

- `quantize_packed(codes, scale, rows, cols)` builds an int8 weight directly from
  a host's stored form: `codes` is one byte per element offset by 128, `scale` is
  one f64 per row, and the result is the same frozen weight `quantize` produces,
  for `linear`'s int8 kernel. It exists so loading a quantized model is cheap:
  rebuilding the f64 matrix and re-quantizing it is linear in the parameters and
  copy-heavy, while this reads the codes into the kernel's own form in one pass.
  Measured on a GPT-2 124M host, it cut int8 load-and-generate from about six
  times slower than f64 to on par, at a fraction of the memory.

## [1.18.1] - 2026-09-22

### Removed

- `twill_tr.exe`, a 5.6MB prebuilt Windows tracer binary committed at the repo
  root. It was already listed in `.gitignore`, nothing referenced it, and the
  real CLI is `cmd/twill`. Removed from tracking and deleted.

### Fixed

- The `tw` and `tw.cmd` wrapper scripts (the self-hosted "pretty" CLI) ran a
  `twill.exe` that does not exist in the repo, so `./tw` failed immediately for
  a newcomer. They now find a real binary robustly: `twill` on PATH, else a
  locally built `./twill`, else `go run ./cmd/twill`, then run
  `src/cli/main.tw`.
- Corrected the "What is not done yet" note that claimed no vectorized backend.
  Matmul has had an opt-in SIMD fast kernel (NEON, AVX2, AVX-512) since 1.16.0.

## [1.18.0] - 2026-09-20

### Added

- **Hand-written amd64 AVX-512 matrix-multiply microkernels on the fast path,
  for both f64 and f32.** This completes the three-phase kernel arc: phase 1
  (1.16.0) added the arm64 NEON kernels and the packing and dispatch framework,
  phase 2 (1.17.0) added the amd64 AVX2/FMA3 kernels, and this adds the amd64
  AVX-512 kernels into the same dispatch table. They compute the same shared
  register tiles the framework declares (4x8 for f64, 8x8 for f32), so the packing
  and edge handling are reused unchanged. The f64 tile's eight columns are exactly
  one ZMM, so the AVX-512 f64 kernel is four ZMM accumulators and halves the f64
  vector op count of AVX2 at double the width; the f32 tile is narrower than a ZMM
  and keeps AVX2's arithmetic width, since widening it would change the shared
  packing. Selection is a runtime fallback chain via `golang.org/x/sys/cpu`:
  AVX-512F installs the AVX-512 kernels, else AVX2 with FMA installs the AVX2
  kernels, else the pure-Go reference stays, so a machine without AVX-512 is
  unaffected. The strict default is unchanged and stays bit-identical across
  arches. This work was developed on arm64, which cannot execute AVX-512: the
  assembly is compiled and vetted (cross-build, `go vet` asmdecl, deadcode,
  staticcheck) and the tolerance and fuzz tests exercise it wherever AVX-512 is
  present, but it awaits AVX-512 hardware to validate and benchmark at runtime. A
  CI step records in the log which kernel the runner selected and its `HasAVX512F`
  flag. docs/BENCHMARKS.md section 13 has the details.

## [1.17.0] - 2026-09-20

### Added

- **Hand-written amd64 AVX2/FMA3 matrix-multiply microkernels on the fast path,
  for both f64 and f32.** Phase 1 added arm64 NEON kernels behind a packing and
  dispatch framework; this adds the amd64 half. The kernels compute the same
  register tiles the framework declares (4x8 for f64, 8x8 for f32) with AVX2
  loads and FMA3, so the packing and edge handling are reused unchanged and only
  the kernel pointers differ. They are selected at runtime by
  `golang.org/x/sys/cpu`, and fall back to the pure-Go reference microkernel when
  a CPU lacks AVX2 or FMA, so the binary still runs on old amd64. The strict
  default is unchanged and stays bit-identical across arches. The fast path is
  fused on both arm64 and amd64 but sums in a different order, so a fast result
  may differ from strict by a few ULPs and may now also differ between the two
  arches, within the tested tolerance. This work was developed on arm64 and the
  amd64 assembly is validated for correctness on the linux/amd64 CI job, not
  benchmarked locally. docs/BENCHMARKS.md section 12 has the details.

## [1.16.0] - 2026-09-20

### Added

- **A hand-written arm64 NEON matrix-multiply microkernel on the fast path, for
  both f64 and f32.** The opt-in fast kernel (`TWILL_MATMUL=fast`,
  `--matmul=fast`) computed one dot product at a time and re-streamed the weight
  for every input row, so on the large sizes it was memory-bound and only about
  1.1x on arm64. It now packs A and B into contiguous, cache-blocked panels and
  runs a register-blocked NEON microkernel a tile at a time (4x8 for f64, 8x8 for
  f32), the GotoBLAS/BLIS structure, keeping the accumulators in registers. At
  `GOMAXPROCS=1` that is about 6.8x on matmul_512 and 6.9x on matmul_1024 over the
  earlier fast kernel, with the workload checksums unchanged. f32 also gains a
  native compute path: it packs into float32 and computes in float32 registers
  rather than running the scalar per-step-rounded contraction it used before. The
  kernel fuses through FMLA and reorders the summation, so the fast path stays
  within tolerance of strict and is not bit-identical, exactly as before. The
  strict default is completely unchanged and its byte-exact test still passes. A
  packing and dispatch framework wraps a pure-Go reference microkernel that every
  non-arm64 build runs and that the assembly is tested against; amd64 (AVX2, then
  AVX-512) is the next phase and slots into the same framework. The microkernel is
  arm64-only in this release. docs/BENCHMARKS.md section 11 has the before/after
  tables and the exact commands.

## [1.15.0] - 2026-09-20

### Added

- **A strict, deterministic matrix-multiply kernel, now the default, and a fast
  opt-in one.** twill's matmul was tolerance-tested and never byte-pinned, and on
  arm64 the Go compiler contracts the inner product into a fused multiply-add
  while amd64 does not, so the same program answered a different low bit per
  architecture. The determinism claim covered reductions and gradients but never
  matmul. The default kernel now rounds every product before adding it, the same
  non-fused rule already used for gradient accumulation, so the pure-Go, arm64
  and amd64 paths agree bit-for-bit. It keeps the four-accumulator grouping, so
  it stays within tolerance of the general kernel. A new byte-exact test pins it
  to an architecture-independent reference and to core-count invariance. Set
  `TWILL_MATMUL=fast`, or pass `--matmul=fast`, to select a fused-FMA kernel that
  is faster single-thread but may differ by a low bit between architectures; the
  default is `strict`. On arm64 the fast kernel is about 1.1x on the larger
  matmul workloads, since arm64 already fused before this change; its larger gain
  is on amd64, where the fused instruction is new. docs/BENCHMARKS.md has the
  three-way table and the exact contract.

## [1.14.0] - 2026-09-19

### Changed

- **The elementwise and autodiff hot paths are faster, with no change to any
  computed value.** A cheap elementwise op (add, subtract, multiply, divide,
  negate, relu, square) ran its forward loop through a closure called once per
  element, an indirect call the Go compiler can neither inline nor vectorise. On
  a large buffer that call cost more than the arithmetic. Those ops now run a
  direct loop; every other op keeps the closure. The equal-shape backward pass
  did the same for the add, subtract and multiply gradients and now runs them
  directly, keeping the explicit non-fused multiply so the gradient stays
  bit-identical on arm64 and amd64. The general matmul gained the cache tiling
  the transposed kernel already had, for products larger than the last-level
  cache. Measured twill-against-twill on this machine, the forward Monte Carlo
  pricer is 1.69x, the elementwise workloads 1.17x to 1.29x and the autodiff
  workloads 1.25x to 1.28x at `GOMAXPROCS=1`; the matmul-bound workloads are
  unchanged, being floating-point-throughput bound in a kernel this release did
  not rewrite. docs/BENCHMARKS.md section 9 has the full before and after table.
  The tensor test suite, the gradient-check suites and the differential checker
  are unchanged and green.

## [1.13.0] - 2026-09-15

### Added

- **`const` reaches across a file boundary.** A `const` declared at the top
  level of one file is now refused a write from any file that imports it, on
  both implementations, with the same message. weft entry 9 (roadmap entry 28)
  was a theme file declaring a palette that an importer replaces; `const`
  landed in 1.10.0 and refused that write only inside the declaring file, which
  is the one place nobody was worried about. Now `HEX = ...`, `HEX[0] = ...`
  and `REC.f = ...` after a plain `import "theme.tw"` are refused, and so are
  `th.HEX = ...`, `th.HEX[0] = ...` and `th.REC.f = ...` after
  `import "theme.tw" as th`, which is how weft actually imports its theme. A
  top-level `let` of a plain-imported const's name, by a plain or a
  destructuring `let`, is refused too, because that binding is what every other
  importer then reads. The message names the file the const was declared in and
  the line, and says the decision is that file's.
- Plain imports are followed through plain imports, eight levels deep, so a
  const declared two modules down is seen. A namespaced import inside an
  imported file is not followed: its names would be spelled `mid.th.HEX` in the
  importer, which no rule reads. A nearer binding wins, so a parameter or a
  local `let` named after an imported const is still mutable, and an imported
  `let` stays writable, because `const` is the opt-in.
- The rule rides on a walk of its own, not on the enum walk. The first attempt
  changed how the enum walk bounded and guarded itself and stopped a file with
  nine or more siblings being followed to the end, so a non-exhaustive `match`
  was accepted depending on import order. `internal/checker/imports.go`'s enum
  walk is untouched; the const walk is `internal/checker/constimport.go`, and
  `src/check.tw` gains `check_file(prog, path)` with the same walk, run on
  demand so the compiler's own entry points, which import everything under an
  alias and assign through nothing, do not pay for a parse of the whole front
  end. `check(prog)` still reads one AST and no files.
- What `const` still does not do is unchanged: it is not a deep freeze, so
  `push(HEX, x)` and a function handed the handle are not refused.

### Fixed

- **`sort` orders an element read out of a tensor.** `t[i]` on a tensor is a
  rank-0 tensor at runtime. It prints as a number, adds as a number and checks
  as F64, and an `Arr[F64]` filled from it was refused by `sort` with the
  message for records, on both implementations. heddle's `diag.sorted_copy`
  passes `fn(a, b) = a < b` for no other reason. A rank-0 tensor now orders as
  the number it is.
- **A tuple type on a parameter is a type in numeric mode.** Without a
  `mode systems` line, `fn g(t: (F64, F64))` was refused as `unknown type
  "(F64, F64)" on parameter "t"` while the same annotation on a return or a
  `let` passed, so the language guide's `take` example only checked under
  systems mode. The parameter path admitted a bare type name and nothing else;
  it now admits a tuple and a function type too, on both implementations, and
  checks the argument against it.
- **A namespaced import is one instance per program.** `import "std/test" as
  t` in a helper module used to run std/test again into a fresh scope, so a
  failure the helper recorded went into counters nobody reported: the suite
  printed `passed 0 failed 0` and `OK` with a deliberate failure inside it.
  Every satellite that moved to std/test could layer nothing on it. Now the
  first `as` import of a module builds its record and every later one, from
  any file, binds that same record, on both implementations. A plain import
  is unchanged.

## [1.12.0] - 2026-09-05

### Added

- **Tuple returns, and destructuring `let`.** A function with two things to say
  and no name for either returns them both:

  ```rust
  fn span(xs: Arr[F64]) -> (F64, F64) { ... }

  let (lo, hi) = span(xs)
  ```

  That is `docs/roadmap.md` entry 1's third workaround, the one `Res` did not
  answer: the entry records loom's `Batch` and `StepResult`, and weft's four
  type names in a library with eleven concepts, as structs declared for a single
  call site because a function could return one value.

  **The comma is what decides.** `(x)` is `x` in parentheses and stays grouping;
  `(x, y)` is a tuple. `(x,)` is refused rather than invented:

  ```
  a tuple holds at least two values: (x,) is not a one-element tuple, and (x)
  is x in parentheses
  ```

  A tuple holds two to eight values. The ninth is refused, and says why:

  ```
  a tuple holds at most 8 values, but this one has 9; a value with that many
  parts wants a struct, whose fields have names
  ```

  **A tuple is destructured or passed on whole.** There is deliberately no `.0`
  and no named tuple type. Reading a part by name is an error, printing one
  gives `(1, 2)`, and equality is structural and starts with arity, so a 2-tuple
  is never equal to a 3-tuple and a tuple is never equal to a list holding the
  same values.

  `(F64, F64)` is a type wherever an annotation may appear -- a return, a
  parameter, a binding, a struct field, a type argument -- and tuple types nest.
  `substParams` descends into one, so `struct Pair[T] { span: (T, T) }` at
  `Pair[I64]` has an `(I64, I64)` field rather than a pair of unsubstituted
  parameters that judge nothing.

  All of it lands on both implementations: the parser, the checker, the
  evaluator and the formatter, in Go and in `src/*.tw`, with the diagnostics
  written the same on both sides. `TestSelfHostedCheckTuples` and
  `TestSelfHostedTupleSyntaxRefusals` compare the diagnostic text and not only
  the exit code, and `TestSelfHostedTupleEvaluationMatches` compares printed
  output byte for byte.

  A tuple is also not a pytree: `grad`, `map_leaves` and `zip_leaves` treat one
  as an opaque leaf rather than walking into it, and `save` refuses it by name
  (`save: cannot save a value of this kind ((1, 2))`). The tracer does walk
  one, which is not optional: a tensor returned inside a tuple escapes its
  statement exactly as a tensor in a list does, and a `liveTensors` that had
  not been taught about tuples crashed the traced run rather than slowing it.
  `TestTracingSeesTensorsInsideATuple` is that case.

  **A destructuring `let` is a binding, and both rules that govern one apply.**
  `const A = 1.0` followed by `let (A, b) = (2.0, 3.0)` is refused with the
  same message `let A = 2.0` gets, and `let (a, a) = (1.0, 2.0)` is refused by
  name. Both were holes in the first cut of this change: both were silent, both
  implementations agreed on the wrong answer -- `print(A)` gave 2 under each,
  and the repeated name let the last position win under each -- so the
  conformance gate could not see either, which is what agreement between two
  implementations is worth on its own. `_` is exempt from both, because `_`
  binds nothing.

  The parser's refusal of `const (a, b) = ...` is reworded as part of that. It
  used to give its reason as the const-rebinding rule being "checked over single
  names", which counting a destructuring `let` makes untrue; it now says that
  `const` declares a guarantee about a single name and nothing yet asks to
  declare several at once, and adds that a name a destructuring `let` binds is
  still refused when a `const` in the same scope already binds it. A refusal
  that explains itself with something the checker no longer does is worse than
  one that does not explain itself.

  **What is not delivered:** a tuple pattern in `match`, a tuple element
  coerced by its annotation (`-> (I64, I64)` does not turn a `Num` into an
  `Int` the way `-> I64` does), tuples as pytree containers, `save` of a
  tuple, and `const (a, b) = ...`, which is refused at the parser: a `const`
  declares a guarantee about one name, and the positions of a tuple are not
  that.

- **A recursion limit, so a missing base case is a twill error and not a Go
  crash.** Both evaluators refuse a call nested more than 10,000 deep:

  ```
  bad.tw:2: runtime error: call depth limit reached: "fact" is 10000 calls
  deep, which is as deep as twill goes. A recursion this deep is almost always
  a missing base case; if it is not, rewrite it as a loop
    2 |   n * fact(n - 1)
  ```

  What it replaced was 424 lines of Go runtime traceback on stderr, nothing on
  stdout, and exit code 2. Not one of those 424 lines named the user's function
  or the line the recursion was on, and 2 is the status `twill` uses for "you
  invoked it wrong" (`twill run` with no file exits 2), so the crash was not
  even distinguishable by status from a typo on the command line. A Go stack
  overflow is a *fatal* error: no recover catches it, so the only way to get a
  diagnostic at all is to refuse before the stack runs out. `fn fact(n) = n *
  fact(n - 1)` with the base case forgotten is the most likely first mistake
  anyone makes in a new language, and it was the most likely first thing they
  saw. It now exits 1, like any other program that failed.

  10,000 is far above what working code needs, measured rather than assumed:
  across all 66 `.tw` files in this repository that run as programs the deepest
  recursion any of them reaches is 14 nested calls, median 3, and the deeper
  recursion here is the self-hosted compiler, which peaks at 217 on the `src/`
  files measured, checking `src/parse.tw`.

  **The limit is a diagnostic, not a guarantee, and that is worth reading before
  relying on it.** What decides where the host's stack runs out is not what the
  twill frame holds, which costs nothing measurable, but how deeply the
  recursive call sits inside the expression around it: every enclosing operator
  is one more evaluator frame held open across the call. On this machine a
  runaway survives 233,013 nested calls when the call is bare, 147,815 with one
  `+ 1` around it, 12,739 with thirty layers and 1,340 with three hundred.
  Because expression nesting has no upper bound, **no fixed call limit is below
  the crash for every program**, and 10,000 is not an exception. What it does
  cover was bisected, and it depends on the shape as well as the count: a
  runaway nested inside up to 38 layers of flat arithmetic (`1 + 1 + ... + f(n)`),
  which survives 10,174 calls, or 24 layers of `[x][0]`, the most expensive
  layer measured, which survives 10,357. Deeper than that and the fatal overflow
  is back, which is no worse than before this change but is not what the limit
  promises. The remedy, for anyone who has such a shape, is to bind the call to
  a `let` and use the name: the same 39 layers then reach 232,993 again.
  `docs/needs.md` NEEDS-30 has the tables and the two ways to close the gap that
  were not taken here.

- **`TWILL_MAX_CALL_DEPTH`, so the two engines can refuse a program with the
  same words.** Running the self-hosted evaluator on the bootstrap puts two
  counters over one stack, and the outer depth is `8*inner + 9` exactly, so the
  host stops first and names a function inside `src/eval.tw`. No shared constant
  fixes that: reaching L inside costs 8L+9 outside, which is more than L for
  every L. The host has to be handed the larger number.

  ```
  TWILL_MAX_CALL_DEPTH=100000 twill run src/main.tw run prog.tw
  ```

  prints for `prog.tw` exactly the bytes `twill run prog.tw` prints. 100,000 is
  above the 80,013 the self-hosted evaluator needs, bisected on the shipped CLI
  rather than derived, and not so far above it that the host runs out of stack
  on the way.

### Changed

- **A fault inside the interpreter is reported as a twill error, not a Go
  traceback.** `argmax(zeros(0))` used to print a goroutine dump; it now prints
  the line the program had reached and says whose bug it is:

  ```
  bad.tw:1: runtime error: internal error: index out of range [0] with length 0.
  This is a bug in twill, not in the program that hit it: please report it, with
  this file, at https://github.com/twill-lang/twill/issues
    1 | print(argmax(zeros(0)))
  ```

  A top-level `break` under `--no-check` was the same thing in 15 lines
  (`panic: (interp.breakSignal)`) and now says ``  `break` outside a loop``.
  Both used to exit 2, twill's code for a bad invocation; both now exit 1.

  The person at the keyboard is running a twill program and cannot act on a Go
  stack. This is the second half of the recursion limit and not a replacement
  for it: the one fault most likely to be hit, a stack overflow, is the one
  fault a recover cannot catch.
- **`twill check` and `twill fmt` take several paths, and directories.** Both
  took exactly one path, which is not how anyone invokes a checker or a
  formatter: `twill fmt src std` and `twill check .` were usage errors. A named
  file is taken as given, a directory means every `.tw` file under it
  (dot-directories skipped, so `.` does not walk into `.git`), named files keep
  their order and a file named twice is visited once. Every file is visited even
  after one fails, because running a checker once per broken file to find out how
  many there are is not a report.

  `twill run` still takes one path, on purpose. Everything after it belongs to
  the program: `scriptArgs` hands the rest to the `args` builtin, which is how
  `twill run main.tw run io_test.tw` drives the self-hosted compiler in
  `tools/conformance`. A second path and a forwarded argument are the same word
  and no rule can separate them, so forwarding wins.

- **`twill fmt --check`.** Writes nothing, prints the path of every file that
  would change, and exits 1 if there is one. `--check` together with `--write` is
  refused rather than resolved by precedence, since they are opposite answers to
  the same question. A flag neither command recognises is now named and refused
  too: silently ignoring `--chekc` would have made the new gate un-runnable in
  precisely the case it matters.

  The CI step is **not** switched on in this change, and the reason is not the
  blank lines the same branch fixes. 391 of the repository's 517 `.tw` files are
  not in canonical form, and almost none of that is whitespace: the formatter
  normalises `3.0` to `3` and flattens a multi-line list literal onto one line,
  so `examples/hello.tw` changes on seven lines and `examples/mlp.tw` loses the
  aligned rows of its `X` matrix. Turning the gate on means reflowing the tree
  first, which is a separate change with a separate diff to read.

### Changed

- **`twill fmt` keeps the blank lines between paragraphs of statements.** The Go
  printer emitted one line per statement and dropped them, so one `twill fmt
  --write` turned a function's paragraphs into an undifferentiated run.
  `src/fmt.tw` has preserved them since `maybe_blank` landed, and the two
  formatters were recorded as diverging on the point (NEEDS-78). `maybe_blank` is
  now ported into `internal/format` rather than re-invented: the same gap of two
  or more source lines, measured from the previous statement's last line
  (`ast.StmtEndLine`, itself a port of `stmt_end_line`) to the next statement's
  leading edge, which is its first own-line comment when it has one. However many
  blank lines the author left, one comes out.

  Formatting every `.tw` file in the corpus under both implementations and
  comparing bytes went from **120 divergences of 469 files to none**, the same
  10 files being refused by both before and after.

- **An error with no position in it names its file.** `reportError`'s two
  positioned forms have always led with `path:line:` and its third did not: an
  error carrying no position printed `error: <msg>` and nothing else. That was
  survivable while one invocation meant one file, because the caller knew which
  file they had named. It is not survivable in the mode this change adds:
  `twill fmt --check .` in this repository refuses ten files whose comments the
  formatter will not move rather than drop, and wrote ten identical lines that
  named none of them. The form is now `path: error: <msg>`, and
  `src/main.tw`'s `report_format_error` is changed with it so the two CLIs still
  print the same bytes.

- **An unrecognised subcommand says so.** `twill chekc x.tw` reported `cannot
  read file "chekc"`, which reads as a missing file and sends the reader looking
  for one. A first word that is not a command, has no extension, has no separator
  in it and names nothing on disk is a typo, and the CLI now says
  `unknown command "chekc"` and points at `twill help`. A path still runs:
  `twill prog.tw`, `twill ./prog`, and `twill prog` where `prog` exists.
- **Rank-preserving reductions.** Every builtin that removes an axis takes a
  third argument that leaves it in at length 1 instead, which is what other
  array libraries spell `keepdims`:

  ```
  sum(t, 1)          # a [2, 3] becomes a [2]
  sum(t, 1, true)    # a [2, 3] becomes a [2, 1]
  ```

  The point is the shape. Broadcasting aligns from the right, so a `[2]` does
  not line back up against the `[2, 3]` it was reduced from and a `[2, 1]` does;
  `t - mean(t, 1, true)` centres each row, where `t - mean(t, 1)` was a shape
  error. `num.keep` and `nn.keepdim`, which wrapped the reshape and the
  `broadcast_to` by hand, still work and are still the way to expand against a
  shape that is not one of the operands.

  It applies to `sum`, `mean`, `max`, `min`, `prod`, `median`, `logsumexp`,
  `argmax` and `argmin`. `argmax` and `argmin` return positions rather than
  values, and that changes nothing about what the flag means, because it is a
  claim about the shape and not about the numbers in it: `argmax(t, 1, true)`
  is a `[2, 1]` of indices, which is the shape you need to compare against the
  input those indices point into. `softmax` and `flip` preserve the shape they
  were given and `diff` shortens an axis rather than removing one, so none of
  those three takes the flag. What they do with a third argument is not uniform
  and is unchanged here: `flip(t, 1, true)` and `diff(t, 1, true)` are refused,
  while `softmax(t, 1, true)` runs and ignores it, as `softmax` has always
  ignored a trailing argument on both implementations. That is documented in
  `docs/language-guide.md` and pinned by a test rather than tightened, because
  tightening it would turn calls the corpus has always accepted into failures.

  The flag is positional, because twill has no named arguments (roadmap entry
  29). Unlike `sort`'s `descending` and `topk`'s `smallest`, which are numbers,
  it may be written as a Bool or as a number: `sort(t, 0, true)` is still a
  runtime error and `sum(t, 0, true)` is not.

  Both implementations compose it the same way, as the reduction followed by a
  reshape, so no reduction's backward pass has to know the flag exists and the
  gradient is unchanged. Both checkers fold it into the static shape, so the
  broadcast error the flag exists to remove is gone at check time and the one it
  does not remove is still reported.

### Fixed

- **`sum()` with no arguments panicked the Go checker** instead of reaching the
  arity error the runtime already had for it. Every reduction did. The
  self-hosted checker did not, so it was also a divergence.
### Fixed

- **A type argument is a full type under both front ends.**
  `Arr[fn(I64) -> I64]` was a syntax error to the Go parser and clean to
  `src/parse.tw`: `parseTypeArgs` read a type *reference* where
  `parse_type_args` read a type *expression*. That is a divergence in the two
  parsers older than this change, and putting a tuple into type-argument
  position is what found it. Both read a type expression now, so a function
  type and a tuple both nest there.

## [1.11.0] - 2026-09-05

### Added

- **`std/test`, the assertions the test runner already assumed.** `twill test`
  shipped in 1.8 and solved discovery only: it finds every `*_test.tw` under a
  path, runs each on a fresh interpreter, and reads the file's verdict out of
  what the file printed. That last part is a contract, and until now the
  toolchain defined it and shipped nothing that satisfied it. Every repository
  in the ecosystem wrote its own satisfier by hand instead: eleven harness files
  and 914 lines by `wc -l`, nine of them the near-identical satellite copies
  (711 lines) and two more here.

  The module is `mode systems` and exports six names: `check(name, ok)`,
  `equal_str`, `equal_i64`, `near(name, got, want, tol)`, `fail(name, why)` and
  `report(suite) -> I64`. A suite is then

  ```
  mode systems

  import "std/test" as t

  fn main() -> I64 {
    t.equal_i64("two and two is four", 2 + 2, 4)
    t.report("arith")
  }
  ```

  **`near` takes the tolerance and never defaults it.** That is the one place
  the eleven copies could quietly disagree about what a float comparison means,
  and a default is always wrong for something: 1e-12 rejects a legitimate result
  from an erfc approximation good to 1e-7, and 1e-7 accepts a broken LU. The
  comparison is `<=`, so a tolerance of `0.0` asserts exact equality rather than
  asserting nothing that can hold.

  **`report` prints the two markers `cmd/twill/test.go` greps for** and nothing
  else: `<suite> passed <p> failed <f>`, then `OK` or `FAILED`. The word order
  is not cosmetic. The runner reads the field *after* each keyword, so
  `spool: 3 passed, 1 failed` -- the spelling all nine satellite copies settled
  on -- matches neither signal, and `twill test` reports such a suite with no
  counts beside it. The verdict still comes out right, because those copies end
  in `exit(1)`, but a suite whose summary the runner could read would not have
  needed the exit. `cmd/twill/test_test.go` pins both markers against a fixture
  suite with deliberate failures in it, which is the only place the negative
  path can be asserted: a suite cannot record a failing check and still report
  itself green.

  **`report` returns the exit status rather than raising it.** A suite ends
  `t.report(...)` as the last expression of `fn main() -> I64`, so the status is
  the file's own return value and the harness needs no `exit`.

### Changed

- **The six systems-mode standard-library suites now import `std/test`**, and
  `std/tests/systems_harness.tw` is gone with them. 351 assertions lost the
  leading `rp,` argument and nothing else moved: all six suites print
  byte-identical stdout and stderr before and after, and assert the same number
  of checks -- `io` 47, `json` 76, `linalg` 48, `random` 39, `stats` 58,
  `text` 80.
  `std/tests/harness.tw` stays where it is: it is the numeric-mode harness, and
  it needs untyped parameters and the tensor builtins `abs` and `max`, none of
  which exist in `mode systems`.

  **The conformance allow-list shrank by three.** `io_test.tw`, `json_test.tw`
  and `text_test.tw` now produce identical bytes under both implementations,
  exit code included, and their lines are gone from
  `testdata/conformance/suite-allow.txt`. The old harness wrote its summary with
  `write_out` and its failures with `write_err`, and `src/eval.tw` dispatches
  neither, so all three suites had been dying on the way out of a run that
  otherwise agreed line for line. `std/test` prints through `print`, which is
  dispatched. `make conformance-check` counted 5 suites agreeing before this
  change and 8 after, with 9 known divergences and none unexplained.

- **Record update: `S { ..base, field: value }`.** An expression whose value is
  a copy of `base` with the named fields replaced, so a record or a struct can
  be configured in one place instead of by a run of assignments after the
  constructor:

  ```rust
  let tuned = { ..base, lr: 0.1 }
  fn styled(d: Chart, t: Str) -> Chart = Chart { ..d, title: t, fix_y: true }
  ```

  This is `docs/roadmap.md` entry 29 (weft entry 10), which asked for optional
  and named arguments *or* record update. The entry is now half: the update is
  delivered, named arguments are not, and the reason the entry offered the
  choice is the reason this is the half that shipped -- an update is one
  expression form, while named arguments reach every arity check in both
  implementations and every builtin, whose arities are word lists with no
  parameter names in them.

  **The copy is shallow.** A field holding a container hands over the same
  container, so a `push` through the copy is visible from the base. That is not
  a rule invented for `..`: it is what `{ tags: base.tags, n: 2 }` written out
  by hand already does, and what the `with_field` builtin does, and
  `{ ..base, n: 2 } == with_field(base, "n", 2)` holds on both implementations.
  A deep copy here would have made one spelling of a record literal mean
  something the other does not. `docs/language-guide.md` says so under
  "Record update", with the program that shows it.

  The base is written first and only once; a `..` anywhere else in the literal
  is a syntax error, which is what keeps a literal from having two spellings of
  one field with a rule about which wins. A base that is definitely not a
  record is a checker error, and a base the checker cannot resolve is a runtime
  error rather than a refusal, which is the checker's standing contract about
  what it is certain of.

  A field an update names that the base does not have is added rather than
  refused. Records here are structural and the result is the record
  `{ a: base.a, b: 1.0 }` already builds, so refusing it would be a diagnostic
  on a program that runs. A *typed* update is still checked against its
  declaration, so `Chart { ..d, ttile: "x" }` is refused exactly as
  `Chart { ttile: "x" }` is.

  Nothing changes meaning: `..` was not legal in any position in a record
  literal before this, so every program that parsed still parses and still
  means what it did. The syntax is read by the parser rather than the lexer --
  `.` is punctuation and a number only starts with one when a digit follows --
  so no other position in the grammar sees a new token.

  All four halves are doubled and agree: the parser, the checker, the printer
  and the evaluator, in `internal/` and in `src/*.tw`. The two new diagnostics
  are byte-identical between them, and the differential tests in
  `internal/interp/selfhost_test.go` take the expected text from
  `parser.Parse` and `checker.Check` rather than writing it out, so a rewording
  on either side fails the build instead of splitting the implementations.

- **`ushr(x, k)`, the logical right shift.** `shr` is arithmetic, so a value
  with its sign bit set smears ones down from the top; `ushr` reads the pattern
  as unsigned and fills with zeros. `ushr(0 - 1, 1)` is `9223372036854775807`
  where `shr(0 - 1, 1)` is `-1`. The count is masked to 0..63 the way `shl` and
  `shr` mask theirs, so `ushr(x, 0)` is `x` and every count is defined. It is a
  call and not an operator: `ushr` is not a reserved word, and nothing in the
  lexer, the parser or the formatter changed.

  `std/float.tw` builds the shift by hand out of four operations and a sign
  test, and `docs/language-guide.md` carried that idiom as the answer. The
  helper stays where it is, so nothing importing it breaks; the guide now gives
  the builtin first. An earlier draft of this entry named `std/random.tw`
  alongside it, which is wrong: that file has no logical right shift, only a
  `shl` for a mask. The guide makes the same wrong claim at line 306, which is
  main's error and not this change's.

- **`sha256(s)` and `sha256_bytes(b)`, SHA-256 in lower-case hex.**
  `std/hash.tw` remains the specification and the vector suite -- it is the same
  digest written in twill over I64, and it is what says the answer is right --
  and these are the same digest at machine speed. The two are held together by
  a test that compares them over every message length from 0 to 70 bytes, which
  walks both padding boundaries. The digest is a format constant: spool's
  lockfiles, selvedge's archives and warp's cache keys each store one and read
  it back later, so a builtin that disagreed with `std/hash.tw` would stop those
  artefacts verifying.

  Two names rather than one polymorphic builtin, because the argument's type is
  the thing a caller gets wrong: `sha256` takes a `Str` and `sha256_bytes` a
  `Bytes`, and neither accepts the other.

- **`log1p` and `expm1`, differentiable elementwise, with `f64_log1p` and
  `f64_expm1` beside `f64_log` and `f64_exp`.** `log1p(x)` is `log(1 + x)` and
  `expm1(x)` is `exp(x) - 1` computed without forming the sum or the
  difference. At `x = 1e-16` the sum rounds to exactly 1, so `log(1 + x)` is 0
  and the input is gone; `log1p(x)` answers `1e-16`. The gradient rules are
  `1/(1 + x)` and `exp(x)`, with second derivatives `-1/(1 + x)^2` and `exp(x)`,
  so they differentiate to second order like the ops they sit beside.

  All three land in both implementations, except the two systems-mode scalars:
  `f64_log1p` and `f64_expm1` are dispatched by the Go bootstrap and not by
  `src/eval.tw`, which is exactly where `f64_log` and `f64_exp` already stand.
  `docs/conformance.md` records it.
- **The filesystem, the clock and the process, in the self-hosted evaluator.**
  40 more of the names in `src/builtins.tw` are dispatched by `src/eval.tw`,
  leaving 57 of 248 refused where 97 were before: the three output sinks, the
  file and path builtins, `temp_dir`, `cwd`, `mtime`, the two clocks, `env`,
  `args`, `exit`, `abort`, `window_size`, `is_tty_stdout` and `run`. A
  systems-mode program that did any I/O ran on the bootstrap and refused
  self-hosted until now; three standard-library suites left the conformance
  allow-list because of it, and nothing replaced them. `docs/conformance.md` is
  regenerated and has the list.

  **A relative path in a program now means the same file under both
  implementations.** The Go interpreter resolves one against the directory of
  the file doing the reading, which self-hosted was `src/eval.tw` rather than
  the program, so a delegation that stopped at the syscall would have closed 40
  refusals by opening a silent wrong answer. `src/main.tw` records the file it
  is running and the argument vector the bootstrap would have passed, and
  `src/eval.tw` resolves against those.

- **`make conformance-check` runs the cases under `testdata/conformance/cases/`
  as well as the standard-library suites.** Each case is a whole program run
  twice as two processes, with the exit code and both streams compared byte for
  byte and no allow-list, which is the only way to see `write_out`, `write_err`
  and `exit`: none of them goes through the interpreter's output sink, so an
  in-process comparison cannot observe them.


## [1.10.0] - 2026-09-05

### Added

- **`const`, a binding that cannot be assigned to.** It is written wherever a
  `let` can be, and both checkers refuse an assignment through the name: the
  binding itself, an element of it, a field of it, and any nesting of those
  (`REC.d[0] = ...`) alike:

  ```
  HEX is declared const on line 2, so nothing may be assigned through that
  name: not the binding, and not an element or field of it. Bind a new name
  for the changed value, or declare it with let if it is meant to change.
  ```

  **A `const` is also the only binding of its name in the scope that declares
  it.** A second `let` of that name there is refused rather than quietly taking
  the const's place:

  ```
  HEX is declared const on line 1, so the name cannot be bound a second time
  in the same scope: a second binding would take its place and everything
  after it would be assignable again. Rename one of them, or declare line 1
  with let if the name is meant to change.
  ```

  That case was a silent revocation and, worse, an order-dependent one:
  top-level consts are registered before the walk starts, so a `let` above the
  `const` was refused and a `let` below it was not. Two plain `let`s of one name
  stay legal, and an inner scope is still a different scope.

  The rule lives in the Go checker and in `src/check.tw`, word for word. The
  two refusal tests in `internal/interp/selfhost_test.go` take the expected text
  from `checker.Check` rather than writing it as a literal, so a reworded
  diagnostic on either side fails the build instead of splitting the two
  implementations.

  **What is not delivered: a caller in another file can still assign to an
  imported `const`.** That is `docs/roadmap.md` entry 28's actual complaint --
  weft's `HEX`, `QUADRANTS`, `DENSITY` and `LEVELS` are lookup tables an
  importer replaces -- and this change does not answer it. A plain `import`
  copies the name into the importing scope and the handle is shared, so a
  second file's `HEX = ...` or `HEX[0] = ...` is still accepted by both
  checkers and is still what every other importer then reads. What `const`
  refuses today is a write in the file the binding was declared in, which
  catches a library breaking its own promise rather than a caller breaking it.
  Entry 28 stays open.

  A cross-file rule was written and is withdrawn. It rode on the Go checker's
  import walk, the walk that exists for cross-module enum exhaustiveness, and
  changing that walk broke it: a file importing nine or more siblings where a
  later one declared an enum stopped being followed, so a non-exhaustive
  `match` that `main` refuses was accepted, and whether it was accepted
  depended on the order the imports were written in. The same change made an
  aliased-import walk exponential in fan-out. `internal/checker/imports.go` is
  therefore byte-identical to the file on `main`, and `check()` in
  `src/check.tw` reads one file as it always did.

  `let` was **not** made read-only at the top level instead, which is the other
  half of what weft asked for. A read-only `let` was implemented behind a flag
  and swept over the 545 `.tw` files under `src/`, `std/`, `testdata/` and
  `examples/` here plus the five satellite repositories entry 28 counts (spool,
  loom, bobbin, weft, warp): it refused 45 of them, including this repository's
  own `std/tests/harness.tw` and `src/eval.tw`, the test harness in every one
  of the five satellites, warp's `examples/train.tw`, fourteen `testdata/cases`
  fixtures, and twelve numeric-mode programs under `examples/` whose training
  loop is written at file level, ten of which are mirrored again under
  `testdata/examples/`. Making `let` read-only would have refused all of them,
  so the guarantee is asked for rather than imposed.

  One further limit is deliberate and is written down in
  `docs/language-guide.md` under **`const`**. It is not a deep freeze:
  `HEX[0] = ...` is refused but `push(HEX, x)` is not, and neither is a
  function handed the handle, because `Arr` has reference semantics and nothing
  tracks where a handle goes.
