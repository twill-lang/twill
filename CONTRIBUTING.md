# Contributing

twill is an early-stage language. Bug reports, small fixes and design discussion
are all welcome.

## Where new code goes

There are two implementations in this repository and they are not equals.

`internal/` and `cmd/` are the **Go bootstrap**. It is the implementation that
runs today, and it is the reference for the semantics. It is maintained, but it
is not where the language is heading.

`src/` is **twill written in twill**: lexer, parser, checker, evaluator, tensor
kernels, formatter and CLI, all in `.tw` files opening with `mode systems`. It
runs on the Go bootstrap. The front end (`check` and `fmt`) agreed with the Go
reference on every tracked `.tw` file when last measured, as the README says. The
evaluator does not yet implement the whole builtin table;
[`docs/conformance.md`](docs/conformance.md) lists the names it is missing. It is
not yet a Go-free binary. That is the work.
[`docs/self-hosting.md`](docs/self-hosting.md) is the design and
[`docs/needs.md`](docs/needs.md) is the resulting list of what is missing.

**New implementation work is written in twill, in `src/`.** Go changes are for
three things: fixing a bug the port finds in the bootstrap, implementing a
`NEEDS-n` entry so that `src/` can eventually run, and keeping the existing
binary correct. A feature that exists only in Go, with no path into `src/`, is
going the wrong direction.

The most useful contribution right now is a correction to `docs/needs.md`: an
entry the language already satisfies, a workaround that is worse than described,
or a missing entry found by reading `src/`.

## Building and testing

You need Go 1.23 or newer for the bootstrap.

```bash
go build -o twill ./cmd/twill   # build the binary
go test ./...                   # run the tests
go vet ./...                    # static checks
gofmt -l .                      # should print nothing
```

**The gate is `make check`**, not the four commands above: it is
`build vet test race` plus `gofmt -l`, and the race pass is the part the four
leave out. The Makefile says why -- 1.6.5 shipped with a CI failure because the
local gate was `vet test` and gofmt while CI was that plus a race pass. Run
`make check` before you claim a change is green. `make ci` adds the two linters
CI runs, which need the network. `make bench` and `make examples` are the other
targets.

`src/` runs on the bootstrap. `./twill run src/main.tw run "$PWD/file.tw"` runs
a program through the self-hosted toolchain, and `check` and `fmt` work the same
way, so a change there can be executed rather than only read. Give the inner
path in full: the self-hosted CLI resolves a relative one against its own
directory rather than yours, so `run examples/hello.tw` answers
`twill: cannot read file "examples/hello.tw"`. The same bug makes
`examples/frames.tw` look for its CSV under `src/`.

Use `src/main.tw`, not `src/cli/main.tw`. `src/main.tw` is the plain CLI, the
one `internal/interp/selfhost_test.go` drives and the one its own header calls
byte-locked to the Go binary. `src/cli/main.tw` is the decorated front end and
it has a defect `src/main.tw` does not: it never calls a systems-mode program's
`main()`, so `mode systems / fn main() { print("from main") }` prints nothing
through it and exits zero.

**How far the two implementations actually agree.** The front end agrees and the
evaluator does not, so what a self-hosted run tells you depends on which stage
you exercised. Over every `.tw` file this repository tracks -- `git ls-files
'*.tw'`, the whole tree and not the four top-level directory names an earlier
draft of this paragraph counted -- `check` agrees on every one and `fmt` agrees
on every one apart from a by-design blank-line rule. Budget minutes, not
seconds: `src/eval.tw` alone takes minutes through the self-hosted checker
against well under a second on the bootstrap, so a harness with a per-file cap
in the tens of seconds reports the slow files as timeouts rather than as
agreement. The evaluator is a different story: a large minority of the names in
`src/builtins.tw` still reach an explicit "named in the builtin table but has no
implementation", and `src/` therefore cannot run `src/`. Do not read a clean
self-hosted `check` as evidence that a change is correct on both sides.
`docs/BUGS.md` entry 12 and its Open section carry the current state of the
evaluator and the probe that re-derives it; `docs/roadmap.md`, "What the second
implementation agrees on, and what it does not", carries the front-end half.

Three things check it, and they are not the same thing:

- `make conformance-check` is the corpus-scale comparison, and it runs in CI.
  See below for what it covers and what the allow-list does and does not excuse.
- `internal/interp/selfhost_test.go` runs `src/` on the Go interpreter and
  compares the two implementations, `runBothWays` on printed output and
  `runSelfHostedCheck` on diagnostics, and
  `internal/interp/selfhost_run_test.go` does the same over `run` for the
  fixtures in `internal/interp/testdata/selfhost/`. These are the bulk of
  `internal/interp`'s runtime and they are skipped under `-short`, which is why
  `make race` passes `-short` and `make test` does not. They are hand-written
  programs, not a corpus, so a divergence that only a real program reaches is
  not in their range.
- `./twill test std/tests` is the twill-level suite: every `*_test.tw` under
  that directory, about half a second. The systems-mode suites assert through
  `std/test`; `harness.tw` is the numeric-mode harness, a helper rather than a
  suite, and is imported by the rest.

`tools/diff/` is a fourth thing and answers a different question: it compares
two Go binaries over the fixture corpus in `testdata/`, so it never looks at
`src/`. Its checked-in goldens have drifted behind the corpus, so `-verify`
reports mismatches on a clean checkout. Read a diff before re-recording: the
ones there today are library functions added since, and a real regression would
appear in the same list.

One test holds the two builtin tables to each other rather than to memory.
`internal/checker/builtintable_test.go` asserts that the Go checker's
`builtinNames` and `src/builtins.tw`'s `NAMES` are the same set, which is the
drift that `docs/roadmap.md`'s third bootstrap bug was, found by reading.

`src/` does run. The self-hosted CLI is a twill program, so the Go bootstrap can
execute it, and the path it is given is resolved relative to `src/`:

```bash
./twill run src/main.tw run "$PWD/examples/hello.tw"   # self-hosted
./twill run examples/hello.tw                          # bootstrap
```

That is what the conformance gate automates, and it is the only honest way to
review a change to `src/`:

```bash
make conformance         # regenerate docs/conformance.md, then commit it
make conformance-check   # the table is current, and the std suites still agree
```

`make conformance-check` runs every suite in `std/tests/` twice, once on each
implementation, and compares the bytes. The divergences that exist today are
listed in `testdata/conformance/suite-allow.txt`.

It also runs every program under `testdata/conformance/cases/` the same way,
and that half has no allow-list and is not getting one. The two are different
instruments on purpose. A suite is code written to test the standard library,
so most of what it finds is a port nobody has finished and the list is how that
is admitted. A case is written to pin one builtin's behaviour and is checked in
only once both implementations already agree, so a divergence there is a
regression in the change that caused it. A case is also two processes rather
than two evaluators in one, which is the only way to see `write_out`,
`write_err` and `exit`: none of those goes through the interpreter's output
sink, so an in-process comparison cannot observe them at all.

The list does not excuse a file. Each line names one divergence and carries a
signature of it, so an entry stops covering a suite the moment the suite starts
failing a different way:

```
io_test.tw               9786e999b01b   # the signature of the divergence
```

`conformance suites -list` prints the lines a run would accept, and the gate
prints the measured signature next to the recorded one when they disagree. The
list may only shrink. Four things fail: a divergence that is not on the list, a
divergence that is not the one its line records, a line that no longer diverges,
and a line that names nothing. Adding a line is a change that has to be argued
for in the pull request, not a way to get a build green.

## Layout

```
cmd/twill/           the command (run / check / fmt / repl)
internal/lexer/      source text -> tokens
internal/parser/     tokens -> AST
internal/ast/        AST node types
internal/tensor/     the differentiable tensor engine
internal/gbm/        native gradient-boosted trees
internal/value/      runtime values and environments
internal/interp/     the tree-walking interpreter and its builtins
internal/checker/    static shape and unit analysis
internal/format/     the source formatter (twill fmt)
src/                 the self-hosted implementation, in twill
std/                 the standard library, in twill, embedded in the binary
examples/            runnable .tw programs
testdata/            the fixture corpus the differential harness runs against
editors/vscode/      syntax highlighting
docs/                the guides, the design notes and the specification
```

## Conventions

- Run `gofmt` before committing. CI checks formatting and `go vet`.
- Every tensor operation that participates in autodiff needs a gradient-check
  test in `internal/tensor/gradcheck_test.go`, comparing the analytic gradient
  to a finite-difference estimate. A wrong gradient does not fail loudly; it
  trains slightly worse, which is why the check has to be mechanical.
- The shape checker stays conservative. Only report a diagnostic when a mismatch
  is certain, and return an unknown shape rather than guess. A false positive
  costs more trust than a missed error.
- Keep the language small. New builtins are cheap; new syntax has to earn its
  place.
- A `NEEDS-n` id is permanent once assigned. A new entry takes the next number
  above the highest one in `docs/needs.md` and never reuses one, so an id in a
  comment means the same thing a month later.

## Prose

Documentation and comments explain why, not what.

- No em dashes, anywhere, in any file.
- The language is twill and the extension is `.tw`. The old name appears only in
  a URL or in a historical CHANGELOG entry, and nowhere else.
- Short sentences. No marketing padding.

## Adding a builtin

1. Implement the operation in `internal/tensor`, with a backward pass if it is
   differentiable, and add a gradient-check test.
2. Register it in `internal/interp/builtins.go`.
3. Teach the shape checker its result shape in `internal/checker/checker.go` and
   add its name to `builtinNames`.
4. Mirror it in `src/tensor.tw` and `src/eval.tw`, or record in
   `docs/needs.md` why it cannot be mirrored yet.
5. Document it in `docs/language-guide.md`.
