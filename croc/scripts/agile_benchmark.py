"""Compare local TCP file transfers. Each completed run emits one CSV row."""

import argparse
import contextlib
import ctypes
import csv
import hashlib
import os
from pathlib import Path
import secrets
import socket
import subprocess
import sys
import tempfile
import time


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def process_metrics(process):
    """Cumulative CPU seconds and peak working set (MiB) on Windows."""
    if os.name != "nt":
        return "", ""
    from ctypes import wintypes

    class Counters(ctypes.Structure):
        _fields_ = [("size", wintypes.DWORD), ("faults", wintypes.DWORD),
                    ("peak", ctypes.c_size_t), ("working", ctypes.c_size_t),
                    ("quotas", ctypes.c_size_t * 6)]

    handle = wintypes.HANDLE(int(process._handle))
    times = [ctypes.c_uint64() for _ in range(4)]
    if not ctypes.windll.kernel32.GetProcessTimes(handle, *(ctypes.byref(t) for t in times)):
        raise ctypes.WinError()
    memory = Counters()
    memory.size = ctypes.sizeof(memory)
    if not ctypes.windll.psapi.GetProcessMemoryInfo(handle, ctypes.byref(memory), memory.size):
        raise ctypes.WinError()
    return round((times[2].value + times[3].value) / 1e7, 4), round(memory.peak / 2**20, 2)


def transfer(exe, source, out, address, agile_flags):
    common = [str(exe), "--relay", address, "--relay6", "", "--yes",
              "--disable-clipboard", "--no-compress", "--ignore-stdin", *agile_flags]
    env = dict(os.environ, CROC_SECRET=secrets.token_hex(4) + "-" + secrets.token_hex(12))
    sender = subprocess.Popen([*common, "send", "--hash", "highway", "--no-local", "--no-multi", str(source)],
                              env=env, cwd=source.parent, stdin=subprocess.DEVNULL,
                              stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        with subprocess.Popen([*common, "--out", str(out)], env=env, cwd=out,
                       stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                       stderr=subprocess.PIPE) as receiver:
            try:
                stdout, stderr = receiver.communicate(timeout=600)
            except subprocess.TimeoutExpired:
                receiver.kill()
                receiver.communicate()
                raise
            if receiver.returncode:
                raise RuntimeError((stdout + stderr).decode(errors="replace").replace(env["CROC_SECRET"], "[redacted]")[-1000:])
            if sender.wait(timeout=30):
                raise RuntimeError("sender failed")
            return *process_metrics(sender), *process_metrics(receiver)
    finally:
        if sender.poll() is None:
            sender.kill()
            sender.wait()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--baseline", type=Path, required=True)
    parser.add_argument("--agile", type=Path, required=True)
    parser.add_argument("--sizes-mb", type=int, nargs="+", default=[100, 1000, 5000])
    parser.add_argument("--runs", type=int, default=3)
    parser.add_argument("--csv", type=Path, help="new CSV file, flushed after every transfer")
    args = parser.parse_args()
    if min(args.sizes_mb) < 1 or args.runs < 1:
        parser.error("sizes and runs must be positive")
    baseline, agile = args.baseline.resolve(strict=True), args.agile.resolve(strict=True)
    output = args.csv.open("x", newline="") if args.csv else contextlib.nullcontext(sys.stdout)
    with output as stream_out, tempfile.TemporaryDirectory() as tmp:
        rows = csv.writer(stream_out, lineterminator="\n")
        rows.writerow(["MB", "mode", "run", "seconds", "MB_per_s", "sha256",
                       "tx_cpu_s", "tx_peak_MiB", "rx_cpu_s", "rx_peak_MiB"])
        stream_out.flush()
        root = Path(tmp)
        port, data_port = free_port(), free_port()
        while data_port == port:
            data_port = free_port()
        address = f"127.0.0.1:{port}"
        relay = subprocess.Popen([str(baseline), "relay", "--host", "127.0.0.1",
                                  "--ports", f"{port},{data_port}", "--source-join-limit", "256"], cwd=root,
                                 stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            for _ in range(100):
                if relay.poll() is not None:
                    raise RuntimeError("local relay failed to start")
                try:
                    with socket.create_connection(("127.0.0.1", port), timeout=.1):
                        break
                except OSError:
                    time.sleep(.05)
            else:
                raise RuntimeError("local relay did not become ready")
            source = root / "fixture.bin"
            for size in args.sizes_mb:
                with source.open("wb") as stream:
                    for _ in range(size):
                        stream.write(os.urandom(1_000_000))
                expected = digest(source)
                for mode, exe, flags in [
                    ("baseline", baseline, []),
                    ("no_update", agile, ["--agile", "both", "--agile-chunks", "0"]),
                    ("rotate", agile, ["--agile", "both", "--agile-chunks", "3000"]),
                ]:
                    for run in range(1, args.runs + 1):
                        with tempfile.TemporaryDirectory(dir=root) as folder:
                            out = Path(folder)
                            start = time.perf_counter()
                            metrics = transfer(exe, source, out, address, flags)
                            seconds = time.perf_counter() - start
                            actual = digest(out / source.name)
                            if actual != expected:
                                raise RuntimeError("SHA-256 differs")
                            rows.writerow([size, mode, run, round(seconds, 4),
                                           round(size / seconds, 2), actual, *metrics])
                            stream_out.flush()
        finally:
            relay.terminate()
            relay.wait(timeout=10)


if __name__ == "__main__":
    main()
