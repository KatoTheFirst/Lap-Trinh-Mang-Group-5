"""Compare local TCP file transfers. Each completed run emits one CSV row."""

import argparse
import contextlib
import ctypes
import csv
import hashlib
import os
from pathlib import Path
import re
import secrets
import shutil
import socket
import statistics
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


def transfer(exe, source, out, address, agile_flags, env, log_dir, label):
    common = [str(exe), "--relay", address, "--relay6", "", "--yes",
              "--disable-clipboard", "--no-compress", "--ignore-stdin", "--no-update-check", *agile_flags]
    secret = secrets.token_hex(4) + "-" + secrets.token_hex(12)
    client_env = dict(env, CROC_SECRET=secret)
    with tempfile.TemporaryFile() as sender_out, tempfile.TemporaryFile() as receiver_out:
        started = time.perf_counter()
        sender = subprocess.Popen(
            [*common, "send", "--hash", "highway", "--no-local", "--transport", "relay", "--no-multi", str(source)],
            env=client_env, cwd=source.parent, stdin=subprocess.DEVNULL, stdout=sender_out, stderr=subprocess.STDOUT)
        try:
            receiver = subprocess.Popen([*common, "--ip", address, "--out", str(out)], env=client_env, cwd=out,
                                        stdin=subprocess.DEVNULL, stdout=receiver_out, stderr=subprocess.STDOUT)
            try:
                receiver.wait(timeout=600)
                sender.wait(timeout=30)
                seconds = time.perf_counter() - started
                metrics = (*process_metrics(sender), *process_metrics(receiver))
            finally:
                if receiver.poll() is None:
                    receiver.kill()
                    receiver.wait()
        finally:
            if sender.poll() is None:
                sender.kill()
                sender.wait()
            logs = []
            for role, stream in (("sender", sender_out), ("receiver", receiver_out)):
                stream.seek(0)
                content = stream.read().decode("utf-8", errors="replace").replace(secret, "[test-code]")
                logs.append(content)
                if log_dir:
                    (log_dir / f"{label}-{role}.log").write_text(content, encoding="utf-8")
        if sender.returncode or receiver.returncode:
            raise RuntimeError(f"sender={sender.returncode} receiver={receiver.returncode}\n" +
                               "\n".join(text[-1000:] for text in logs))
    pauses = [int(match) for match in re.findall(r"pause_us=(\d+)", logs[0])]
    reconnects = sum(text.count("detected a transfer interruption") for text in logs)
    timeouts = sum(text.count("timeout waiting for") for text in logs)
    epochs = len(re.findall(r"\[agile\].*?epoch=", logs[0]))
    return seconds, (*metrics, reconnects, timeouts, epochs, statistics.median(pauses) if pauses else "")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--baseline", type=Path, required=True)
    parser.add_argument("--agile", type=Path, required=True)
    parser.add_argument("--sizes-mb", type=int, nargs="+", default=[100, 1000, 5000])
    parser.add_argument("--runs", type=int, default=3)
    parser.add_argument("--csv", type=Path, help="new CSV file, flushed after every transfer")
    parser.add_argument("--log-dir", type=Path, help="keep sanitized stdout and stderr for each transfer")
    parser.add_argument("--warmup", action="store_true", help="run each mode once per size before measuring")
    args = parser.parse_args()
    if min(args.sizes_mb) < 1 or args.runs < 1:
        parser.error("sizes and runs must be positive")
    baseline, agile = args.baseline.resolve(strict=True), args.agile.resolve(strict=True)
    if args.log_dir:
        args.log_dir.mkdir(parents=True, exist_ok=True)
    output = args.csv.open("x", newline="") if args.csv else contextlib.nullcontext(sys.stdout)
    with output as stream_out, tempfile.TemporaryDirectory() as tmp:
        rows = csv.writer(stream_out, lineterminator="\n")
        rows.writerow(["MB", "mode", "run", "seconds", "MB_per_s", "sha256",
                       "tx_cpu_s", "tx_peak_MiB", "rx_cpu_s", "rx_peak_MiB",
                       "reconnects", "agile_timeouts", "epochs", "pause_us_median"])
        stream_out.flush()
        root = Path(tmp)
        config = root / "config"
        config.mkdir()
        env = {k: v for k, v in os.environ.items() if not k.upper().startswith(("CROC_", "UMAMI_"))
               and k.upper() not in {"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "SOCKS5_PROXY", "SITE_URL"}}
        env["CROC_CONFIG_DIR"] = str(config)
        port, data_port = free_port(), free_port()
        while data_port == port:
            data_port = free_port()
        address = f"127.0.0.1:{port}"
        relay = subprocess.Popen([str(agile), "relay", "--host", "127.0.0.1",
                                  "--ports", f"{port},{data_port}", "--source-join-limit", "256"], cwd=root, env=env,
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
                if shutil.disk_usage(root).free < 2 * size * 1_000_000 + 1_000_000_000:
                    raise RuntimeError(f"insufficient free disk space for the {size} MB source and destination")
                with source.open("wb") as stream:
                    for _ in range(size):
                        stream.write(os.urandom(1_000_000))
                expected = digest(source)
                modes = [
                    ("baseline", baseline, []),
                    ("no_update", agile, ["--agile", "both", "--agile-chunks", "0"]),
                    ("rotate", agile, ["--agile", "both", "--agile-chunks", "3000"]),
                ]
                for run in range(0 if args.warmup else 1, args.runs + 1):
                    for mode, exe, flags in modes:
                        with tempfile.TemporaryDirectory(dir=root) as folder:
                            out = Path(folder)
                            seconds, metrics = transfer(exe, source, out, address, flags, env,
                                                        args.log_dir, f"{size}-{mode}-{run}")
                            actual = digest(out / source.name)
                            if actual != expected:
                                raise RuntimeError("SHA-256 differs")
                            if run:
                                rows.writerow([size, mode, run, round(seconds, 4),
                                               round(size / seconds, 2), actual, *metrics])
                                stream_out.flush()
                source.unlink()
        finally:
            relay.terminate()
            relay.wait(timeout=10)


if __name__ == "__main__":
    main()
