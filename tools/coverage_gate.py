#!/usr/bin/env python3
"""coverage_gate.py —— 覆盖率不回归门（0.6.616 C3）。

跑 `go test -coverprofile` 取 internal/api 与 internal/pipeline 的语句覆盖率，
与基线比较；低于「基线 - 容差」即退出 1 并把当前值打出来（CI 直接红）。

基线来源：0.6.615 实测（api 66.x% / pipeline 28.x%），取整到 0.5pp 网格后
再留 0.5pp 抖动容差 —— 只拦「真回落」，不拦用例增删导致的微小噪声。
基线需要因「新增大量用例」而上调时，改 BASELINES 并在提交说明里写清当前值。

用法：
    python3 tools/coverage_gate.py            # 跑并比较（CI 用这个）
    python3 tools/coverage_gate.py --print    # 只打印当前覆盖率，不做判定

退出码：0 达标；1 有包低于下限（或测试本身失败）。
"""
import argparse
import os
import re
import subprocess
import sys
import tempfile

# 包简称 → (go 包路径, 基线百分比)
TARGETS = {
    "api": ("./internal/api", 66.0),
    "pipeline": ("./internal/pipeline", 28.5),
}
# 允许的抖动（百分点）：基线 - TOLERANCE 才是真正的下限。
TOLERANCE = 0.5
TIMEOUT = os.environ.get("MOO_TEST_TIMEOUT", "300s")

TOTAL_RE = re.compile(r"^total:\s+\(statements\)\s+([0-9.]+)%", re.MULTILINE)


def repo_root() -> str:
    try:
        out = subprocess.run(
            ["git", "rev-parse", "--show-toplevel"],
            capture_output=True, text=True, check=True,
        )
        if out.stdout.strip():
            return out.stdout.strip()
    except Exception:
        pass
    return os.getcwd()


def measure(root: str, pkg: str) -> float:
    """跑一个包的覆盖率，返回语句覆盖率百分比；失败抛 RuntimeError。"""
    env = dict(os.environ)
    env.setdefault("TMPDIR", "/tmp")
    fd, prof = tempfile.mkstemp(prefix="moo-cover-", suffix=".out")
    os.close(fd)
    try:
        run = subprocess.run(
            ["go", "test", "-timeout", TIMEOUT, "-count=1",
             "-coverprofile", prof, pkg],
            cwd=root, env=env, capture_output=True, text=True,
        )
        if run.returncode != 0:
            tail = (run.stdout + run.stderr).strip().splitlines()[-16:]
            raise RuntimeError("go test 失败（%s）：\n%s" % (pkg, "\n".join(tail)))
        func = subprocess.run(
            ["go", "tool", "cover", "-func", prof],
            cwd=root, env=env, capture_output=True, text=True,
        )
        if func.returncode != 0:
            raise RuntimeError("go tool cover 失败（%s）：%s" % (pkg, func.stderr.strip()))
        m = TOTAL_RE.search(func.stdout)
        if not m:
            raise RuntimeError("没解析到 total 覆盖率（%s）" % pkg)
        return float(m.group(1))
    finally:
        try:
            os.unlink(prof)
        except OSError:
            pass


def main() -> int:
    ap = argparse.ArgumentParser(description="覆盖率不回归门")
    ap.add_argument("--print", dest="print_only", action="store_true",
                    help="只打印当前覆盖率，不做判定")
    args = ap.parse_args()

    root = repo_root()
    failed = []
    print("[coverage-gate] repo=%s tolerance=%.1fpp" % (root, TOLERANCE))
    for name, (pkg, baseline) in TARGETS.items():
        try:
            cur = measure(root, pkg)
        except RuntimeError as e:
            print("[coverage-gate] %-8s ERROR %s" % (name, e))
            failed.append(name)
            continue
        floor = round(baseline - TOLERANCE, 2)
        verdict = "OK" if cur >= floor else "LOW"
        print("[coverage-gate] %-8s current=%5.1f%%  baseline=%5.1f%%  floor=%5.1f%%  %s"
              % (name, cur, baseline, floor, verdict))
        if not args.print_only and cur < floor:
            failed.append(name)

    if args.print_only:
        return 0
    if failed:
        print("[coverage-gate] FAIL: %s" % ", ".join(failed))
        return 1
    print("[coverage-gate] PASS")
    return 0


if __name__ == "__main__":
    sys.exit(main())
