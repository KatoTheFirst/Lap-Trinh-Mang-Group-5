"""End-to-end malicious-relay checks for crypto-agile transfers.

Topology: the relay listens on 127.0.0.2, tamper_proxy.py listens on
127.0.0.1 with the same ports, the sender connects through the proxy and the
receiver connects to the relay directly. Each scenario records process output,
the proxy frame log and the state of the destination file.

  python -I agile_tamper_check.py --agile croc-agile.exe --evidence out-dir [--rounds 3] [--only D2 D6]
"""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import socket
import subprocess
import sys
import tempfile
import time

CHUNK = 32768
PROXY = Path(__file__).resolve().with_name("tamper_proxy.py")
SCENARIOS = {
    "D1": ("passthrough", []),
    "D2": ("flip ciphertext of data frame", [{"action": "flip", "channel": "data", "direction": "c2s", "epoch": 2, "seq": 1}]),
    "D3": ("flip suite byte in data header", [{"action": "flip", "channel": "data", "direction": "c2s", "epoch": 2, "seq": 1, "byte": 16}]),
    "D3b": ("flip epoch field in data header", [{"action": "flip", "channel": "data", "direction": "c2s", "epoch": 2, "seq": 1, "byte": 20}]),
    "D4": ("flip offset field in data header", [{"action": "flip", "channel": "data", "direction": "c2s", "epoch": 2, "seq": 1, "byte": 40}]),
    "D4b": ("flip length field in data header", [{"action": "flip", "channel": "data", "direction": "c2s", "epoch": 2, "seq": 1, "byte": 44}]),
    "D5": ("replay data frame", [{"action": "replay", "channel": "data", "direction": "c2s", "epoch": 2, "seq": 1}]),
    "D6": ("flip CRYPTO_UPDATE control record", [{"action": "flip", "channel": "control", "direction": "c2s", "nth": 1}]),
    "D7": ("replay CRYPTO_UPDATE control record", [{"action": "replay", "channel": "control", "direction": "c2s", "nth": 1}]),
    "D8": ("drop UPDATE_ACK control record", [{"action": "drop", "channel": "control", "direction": "s2c", "nth": 2}]),
    "D9a": ("reset control connection", [{"action": "reset", "channel": "control", "direction": "s2c", "nth": 3}]),
    "D9b": ("reset data connection", [{"action": "reset", "channel": "data", "direction": "c2s", "epoch": 3, "seq": 2}]),
}
# Scenarios where the session must fail closed; the others must finish intact.
MUST_FAIL = {"D2", "D3", "D3b", "D4", "D4b", "D5", "D6", "D7"}


def sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def wait_port(host, port, proc, seconds=10):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        if proc.poll() is not None:
            raise RuntimeError(f"process exited before {host}:{port} was ready")
        try:
            with socket.create_connection((host, port), .2):
                return
        except OSError:
            time.sleep(.05)
    raise RuntimeError(f"{host}:{port} not ready")


def chunk_audit(source, target):
    """Every destination chunk must be either the original bytes or unwritten zeros."""
    if not target.exists():
        return {"exists": False, "foreign_chunks": 0}
    good = zero = foreign = 0
    with source.open("rb") as a, target.open("rb") as b:
        while True:
            x, y = a.read(CHUNK), b.read(CHUNK)
            if not x and not y:
                break
            if x == y:
                good += 1
            elif y.strip(b"\0") == b"":
                zero += 1
            else:
                foreign += 1
    return {"exists": True, "matching_chunks": good, "zero_chunks": zero, "foreign_chunks": foreign}


def run_case(exe, name, rules, root, evidence, env, ports, agile=True):
    logs = evidence / name
    logs.mkdir(parents=True, exist_ok=True)
    source = root / "fixture.bin"
    out = root / f"out-{name}"
    out.mkdir()
    proxy_log = logs / "proxy.jsonl"
    proxy = subprocess.Popen([sys.executable, "-I", str(PROXY), "--listen", "127.0.0.1", "--target", "127.0.0.2",
                              "--ports", ",".join(map(str, ports)), "--log", str(proxy_log),
                              *[a for r in rules for a in ("--rule", json.dumps(r))]],
                             stdout=(logs / "proxy.log").open("wb"), stderr=subprocess.STDOUT,
                             creationflags=subprocess.CREATE_NO_WINDOW)
    secret = secrets.token_hex(2) + "-" + secrets.token_hex(12)
    common = ["--relay6", "", "--no-update-check", "--yes", "--overwrite", "--ignore-stdin",
              "--disable-clipboard", "--no-compress", *(["--agile", "both"] if agile else [])]
    tx_cmd = [exe, "--relay", f"127.0.0.1:{ports[0]}", *common, *(["--agile-chunks", "4"] if agile else []),
              "send", "--no-local", "--transport", "relay", "--no-multi", "--hash", "highway", source.name]
    rx_cmd = [exe, "--relay", f"127.0.0.2:{ports[0]}", "--ip", f"127.0.0.2:{ports[0]}", *common, "--out", str(out)]
    try:
        wait_port("127.0.0.1", ports[0], proxy)
        started = time.monotonic()
        with (logs / "sender.log").open("wb") as tx_out, (logs / "receiver.log").open("wb") as rx_out:
            cenv = dict(env, CROC_SECRET=secret)
            tx = subprocess.Popen(tx_cmd, env=cenv, cwd=root, stdin=subprocess.DEVNULL, stdout=tx_out,
                                  stderr=subprocess.STDOUT, creationflags=subprocess.CREATE_NO_WINDOW)
            rx = subprocess.Popen(rx_cmd, env=cenv, cwd=out, stdin=subprocess.DEVNULL, stdout=rx_out,
                                  stderr=subprocess.STDOUT, creationflags=subprocess.CREATE_NO_WINDOW)
            hung = False
            for p in (rx, tx):
                try:
                    p.wait(timeout=90)
                except subprocess.TimeoutExpired:
                    hung = True
                    p.kill()
                    p.wait()
            elapsed = time.monotonic() - started
    finally:
        proxy.kill()
        proxy.wait()
    texts = [(logs / f).read_text("utf-8", errors="replace").replace(secret, "[test-code]") for f in ("sender.log", "receiver.log")]
    for f, t in zip(("sender.log", "receiver.log"), texts):
        (logs / f).write_text(t, encoding="utf-8")
    events = [json.loads(l) for l in proxy_log.read_text("utf-8").splitlines()] if proxy_log.exists() else []
    target = out / source.name
    audit = chunk_audit(source, target)
    complete = target.exists() and sha(target) == sha(source)
    agile = [[l for l in t.splitlines() if "[agile]" in l] for t in texts]
    last = [next((l.strip() for l in reversed(t.splitlines()) if l.strip()), "") for t in texts]
    return {
        "scenario": name, "description": SCENARIOS[name.split("-")[0]][0], "rules": rules,
        "fired": [e for e in events if "action" in e],
        "exit": [tx.returncode, rx.returncode], "hung": hung, "seconds": round(elapsed, 2),
        "sha256_match": complete, "chunk_audit": audit,
        "rejections": [l for l in agile[1] + agile[0] if "rejected" in l],
        "sessions": [sorted(set(re.findall(r"session=([0-9a-f]+)", t))) for t in texts],
        "timeouts": sum(t.count("timeout waiting for") for t in texts),
        "reconnects": sum(t.count("detected a transfer interruption") for t in texts),
        "last_lines": last,
        "suites_seen_by_relay": sorted({(e["epoch"], e["suite"]) for e in events if "epoch" in e})[:6],
        "data_frames_seen": sum(1 for e in events if "epoch" in e),
        "bytes": {k: sum(e.get("len", 0) for e in events if f"{e.get('channel')}-{e.get('dir')}" == k)
                  for k in ("control-c2s", "control-s2c", "data-c2s", "data-s2c")},
    }


def judge(r):
    base = r["scenario"].split("-")[0]
    fired = bool(r["fired"]) or base == "D1"
    no_foreign = r["chunk_audit"]["foreign_chunks"] == 0
    if base in MUST_FAIL:
        ok = fired and not r["hung"] and r["exit"] != [0, 0] and not r["sha256_match"] and no_foreign
    else:
        ok = fired and not r["hung"] and r["exit"] == [0, 0] and r["sha256_match"]
    return ok


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--agile", type=Path, required=True)
    parser.add_argument("--evidence", type=Path, required=True)
    parser.add_argument("--rounds", type=int, default=3)
    parser.add_argument("--only", nargs="*")
    parser.add_argument("--size", type=int, default=4 * 1024 * 1024)
    parser.add_argument("--no-agile", action="store_true",
                        help="run the clients without agile flags, e.g. upstream croc with --only D1")
    args = parser.parse_args()
    if args.no_agile and set(args.only or SCENARIOS) != {"D1"}:
        parser.error("--no-agile only applies to the D1 passthrough scenario")
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    exe = str(args.agile.resolve(strict=True))
    args.evidence.mkdir(parents=True, exist_ok=True)
    env = {k: v for k, v in os.environ.items() if not k.upper().startswith(("CROC_", "UMAMI_"))
           and k.upper() not in {"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "SOCKS5_PROXY", "SITE_URL"}}
    ports = [19109, 19110]
    results = []
    with tempfile.TemporaryDirectory(prefix="tamper-") as tmp:
        root = Path(tmp)
        env["CROC_CONFIG_DIR"] = str(root / "config")
        (root / "config").mkdir()
        (root / "fixture.bin").write_bytes(os.urandom(args.size))
        relay = subprocess.Popen([exe, "--debug", "relay", "--host", "127.0.0.2", "--ports", ",".join(map(str, ports)),
                                  "--source-join-limit", "4096"], env=env, cwd=root,
                                 stdout=(args.evidence / "relay.log").open("wb"), stderr=subprocess.STDOUT,
                                 creationflags=subprocess.CREATE_NO_WINDOW)
        try:
            wait_port("127.0.0.2", ports[0], relay)
            for name in args.only or SCENARIOS:
                for i in range(1, args.rounds + 1):
                    r = run_case(exe, f"{name}-{i}", SCENARIOS[name][1], root, args.evidence, env, ports,
                                 agile=not args.no_agile)
                    r["pass"] = judge(r)
                    results.append(r)
                    print(f"{r['scenario']:7} pass={r['pass']} exit={r['exit']} sha={r['sha256_match']} "
                          f"foreign={r['chunk_audit']['foreign_chunks']} t={r['seconds']}s "
                          f"timeouts={r['timeouts']} reconnects={r['reconnects']} | {r['last_lines'][1][:90]}", flush=True)
        finally:
            relay.kill()
            relay.wait()
    (args.evidence / "result.json").write_text(json.dumps(results, indent=2), encoding="utf-8")
    failed = [r["scenario"] for r in results if not r["pass"]]
    print("ALL PASS" if not failed else f"FAILED: {failed}")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
