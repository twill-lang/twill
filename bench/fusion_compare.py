#!/usr/bin/env python3
"""Time the compiled path of this checkout against another commit's.

    python3 bench/fusion_compare.py --base origin/main

Both sides are built from source and run bench/cmd/twillbench on the same
workloads with TWILL_TRACE=1, in alternating processes, so a change in clock
speed or in what else the machine is doing lands on both. The time is one call
of the workload as twill runs it: tracing, copying the inputs in, the kernels,
and copying the results out. The interpreter's time is there for scale.

Off Windows the compiled path needs the cgo loader. A base commit from before
that loader existed gets this checkout's copy of it, and nothing else.
"""
import argparse
import json
import os
import shutil
import statistics
import subprocess
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
WORKLOADS = ["gauss_nll_grad", "relu_grad", "mc_option_grad", "mc_option_fwd",
             "elementwise_grad_100000", "mlp_tanh_grad", "matmul_512_grad"]
LOADER = ["internal/codegen/load_dlopen.go", "internal/codegen/load_other.go"]


def build(src, out):
    subprocess.run(["go", "build", "-tags", "twill_dlopen", "-o", str(out), "./bench/cmd/twillbench"],
                   cwd=src, check=True)


def run(binary, workload, traced, runs, tmp):
    env = dict(os.environ, TWILL_TRACE="1" if traced else "0", XDG_CACHE_HOME=str(tmp / "cache"))
    out = tmp / "out.json"
    # twillbench selects by substring, so a folder with one file in it.
    one = tmp / "one"
    shutil.rmtree(one, ignore_errors=True)
    one.mkdir()
    shutil.copy(ROOT / "bench/workloads" / f"{workload}.tw", one)
    subprocess.run([str(binary), "-dir", str(one), "-procs", "4", "-runs", str(runs), "-out", str(out)],
                   env=env, check=True, stdout=subprocess.DEVNULL)
    row = json.loads(out.read_text())[0]
    return row["median_ms"], row["result"]


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--base", default="origin/main", help="commit to compare against")
    ap.add_argument("--rounds", type=int, default=9, help="processes per side per workload")
    ap.add_argument("--runs", type=int, default=15, help="timed calls per process")
    ap.add_argument("--out", help="write the results as JSON")
    args = ap.parse_args()

    rows = []
    with tempfile.TemporaryDirectory() as d:
        tmp = Path(d)
        tree = tmp / "base"
        subprocess.run(["git", "worktree", "add", "-q", "--detach", str(tree), args.base], cwd=ROOT, check=True)
        try:
            if not (tree / LOADER[0]).exists():
                for f in LOADER:
                    shutil.copy(ROOT / f, tree / f)
            build(tree, tmp / "before")
            build(ROOT, tmp / "after")
        finally:
            subprocess.run(["git", "worktree", "remove", "--force", str(tree)], cwd=ROOT, check=True)

        print(f"{'workload':26}{'interp ms':>11}{'before ms':>11}{'after ms':>11}{'before/after':>14}")
        for w in WORKLOADS:
            t = {"interp": [], "before": [], "after": []}
            answers = set()
            for r in range(args.rounds):
                sides = ["before", "after", "interp"]
                for side in sides[r % 3:] + sides[:r % 3]:
                    binary = tmp / ("before" if side == "before" else "after")
                    ms, answer = run(binary, w, side != "interp", args.runs, tmp)
                    t[side].append(ms)
                    if side != "interp":
                        answers.add(answer)
            if len(answers) != 1:
                raise SystemExit(f"{w}: before and after print different results: {answers}")
            med = {k: statistics.median(v) for k, v in t.items()}
            print(f"{w:26}{med['interp']:11.3f}{med['before']:11.3f}{med['after']:11.3f}"
                  f"{med['before'] / med['after']:13.2f}x")
            rows.append({"workload": w, **{f"{k}_ms": round(v, 4) for k, v in med.items()},
                         "samples": t})
    if args.out:
        Path(args.out).write_text(json.dumps(rows, indent=1) + "\n")


if __name__ == "__main__":
    main()
