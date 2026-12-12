"""Malicious-relay simulator for crypto-agile tests.

The proxy forwards LISTEN:port to TARGET:port for every port in --ports. The
first port carries croc control messages and the remaining ports carry data.
After the relay starts piping, both directions contain croc comm frames:
b"croc", a little-endian uint32 length and the payload. Data payloads begin
with the plaintext 45-byte agile header (session, suite, epoch, sequence, file,
offset, length), so the proxy can read metadata but never the file content.

Each --rule is a JSON object or a key=value list such as
action=flip,channel=data,direction=c2s,epoch=2,seq=1 and fires once:
  action     flip | replay | drop | reset
  channel    data | control
  direction  c2s (client to relay) | s2c (relay to client)
  epoch, seq data frames only: match these agile header fields
  nth        control frames only: the nth frame in this channel and direction
             after the first agile data frame
  byte       payload index to flip (negative counts from the end, default -1)

Example:
  python tamper_proxy.py --listen 127.0.0.1 --target 127.0.0.2 --ports 19009,19010 \
      --rule "{\"action\":\"flip\",\"channel\":\"data\",\"direction\":\"c2s\",\"epoch\":2,\"seq\":1}"
"""

import argparse
import asyncio
import json
import socket
import struct
import sys
import time

MAGIC = b"croc"
HEADER = 45
TAG = 16
SUITES = {1: "AES-256-GCM", 2: "ChaCha20-Poly1305"}


def parse_rule(text):
    if text.lstrip().startswith("{"):
        return json.loads(text)
    rule = {}
    for item in filter(None, text.split(",")):
        key, value = item.split("=", 1)
        rule[key.strip()] = int(value) if value.strip().lstrip("-").isdigit() else value.strip()
    return rule


def agile_header(payload):
    if len(payload) < HEADER + TAG or payload[16] not in SUITES:
        return None
    epoch, seq, file_id, offset, length = struct.unpack(">IQIQI", payload[17:HEADER])
    return {"session": payload[:4].hex(), "suite": payload[16], "epoch": epoch, "seq": seq,
            "file": file_id, "offset": offset, "length": length}


class Proxy:
    def __init__(self, args):
        self.args = args
        self.ports = [int(p) for p in args.ports.split(",")]
        self.rules = [dict(rule, fired=False) for rule in map(parse_rule, args.rule)]
        self.data_started = False
        self.control_counts = {"c2s": 0, "s2c": 0}
        self.last_epoch = None
        self.connections = 0
        self.log = open(args.log, "a", encoding="utf-8") if args.log else None

    def record(self, **event):
        event["t"] = round(time.time(), 6)
        if self.log:
            self.log.write(json.dumps(event) + "\n")
            self.log.flush()

    def say(self, text):
        if not self.args.quiet:
            print(f"[relay-mitm] {text}", flush=True)

    def match(self, channel, direction, header):
        for rule in self.rules:
            if rule["fired"] or rule["channel"] != channel or rule["direction"] != direction:
                continue
            if channel == "data":
                if header is None:
                    continue
                if "epoch" in rule and rule["epoch"] != header["epoch"]:
                    continue
                if "seq" in rule and rule["seq"] != header["seq"]:
                    continue
            elif not self.data_started or rule.get("nth", 1) != self.control_counts[direction]:
                continue
            rule["fired"] = True
            return rule
        return None

    async def pump(self, conn, channel, direction, reader, writer, peers):
        raw = False
        while True:
            if raw:
                chunk = await reader.read(65536)
                if not chunk:
                    return
                writer.write(chunk)
                await writer.drain()
                continue
            try:
                head = await reader.readexactly(8)
            except asyncio.IncompleteReadError as e:
                if e.partial:
                    writer.write(e.partial)
                return
            if head[:4] != MAGIC:
                # Not a croc frame stream; forward the rest unchanged.
                raw = True
                writer.write(head)
                self.record(conn=conn, channel=channel, dir=direction, event="raw")
                continue
            size = struct.unpack("<I", head[4:])[0]
            payload = await reader.readexactly(size)
            header = agile_header(payload) if channel == "data" else None
            if header and not self.data_started and header["epoch"] == 1 and header["seq"] == 0:
                self.data_started = True
            if header and header["epoch"] != self.last_epoch:
                self.last_epoch = header["epoch"]
                self.say(f"data header in clear: session={header['session']}.. epoch={header['epoch']} "
                         f"suite={SUITES[header['suite']]} seq={header['seq']} offset={header['offset']} "
                         f"(payload {size - HEADER} bytes ciphertext+tag)")
            if channel == "control" and self.data_started:
                self.control_counts[direction] += 1
            event = {"conn": conn, "channel": channel, "dir": direction, "len": size}
            if header:
                event.update(header)
            elif channel == "control" and self.data_started:
                event["nth"] = self.control_counts[direction]
            rule = self.match(channel, direction, header)
            if rule:
                action = rule["action"]
                event["action"] = action
                where = (f"epoch={header['epoch']} seq={header['seq']}" if header
                         else f"control #{self.control_counts[direction]}")
                if action == "flip":
                    index = rule.get("byte", -1) % size
                    payload = bytearray(payload)
                    payload[index] ^= 0x01
                    payload = bytes(payload)
                    event["byte"] = index
                    self.say(f"FLIP byte {index} of {channel} frame {direction} {where}")
                elif action == "drop":
                    self.say(f"DROP {channel} frame {direction} {where}")
                    self.record(**event)
                    continue
                elif action == "reset":
                    self.say(f"RESET connection on {channel} channel {where}")
                    self.record(**event)
                    for w in peers:
                        sock = w.get_extra_info("socket")
                        try:
                            linger = struct.pack("HH" if sys.platform == "win32" else "ii", 1, 0)
                            sock.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, linger)
                        except OSError:
                            pass
                        w.transport.abort()
                    return
                elif action == "replay":
                    self.say(f"REPLAY {channel} frame {direction} {where}")
            self.record(**event)
            writer.write(head[:4] + struct.pack("<I", len(payload)) + payload)
            if rule and rule["action"] == "replay":
                writer.write(head[:4] + struct.pack("<I", len(payload)) + payload)
            await writer.drain()

    async def handle(self, client_reader, client_writer, port):
        self.connections += 1
        conn = self.connections
        channel = "control" if port == self.ports[0] else "data"
        try:
            relay_reader, relay_writer = await asyncio.open_connection(self.args.target, port)
        except OSError as e:
            self.record(conn=conn, channel=channel, event="connect-failed", error=str(e))
            client_writer.close()
            return
        # The relay logs peers by address, so record the proxy's upstream port.
        self.record(conn=conn, channel=channel, event="open", port=port,
                    client=client_writer.get_extra_info("peername")[1],
                    upstream=relay_writer.get_extra_info("sockname")[1])
        peers = (client_writer, relay_writer)
        tasks = [
            asyncio.create_task(self.pump(conn, channel, "c2s", client_reader, relay_writer, peers)),
            asyncio.create_task(self.pump(conn, channel, "s2c", relay_reader, client_writer, peers)),
        ]
        try:
            await asyncio.wait(tasks, return_when=asyncio.FIRST_COMPLETED)
        finally:
            for task in tasks:
                task.cancel()
            for w in peers:
                w.close()
            self.record(conn=conn, channel=channel, event="close")

    async def serve(self):
        servers = []
        for port in self.ports:
            servers.append(await asyncio.start_server(
                lambda r, w, p=port: self.handle(r, w, p), self.args.listen, port))
        self.say(f"listening on {self.args.listen}:{','.join(map(str, self.ports))} -> {self.args.target}")
        print("READY", flush=True)
        await asyncio.gather(*(s.serve_forever() for s in servers))


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--listen", default="127.0.0.1")
    parser.add_argument("--target", default="127.0.0.2")
    parser.add_argument("--ports", required=True, help="control port first, then data ports")
    parser.add_argument("--rule", action="append", default=[])
    parser.add_argument("--log", help="JSON Lines file with one event per frame")
    parser.add_argument("--quiet", action="store_true")
    args = parser.parse_args()
    try:
        asyncio.run(Proxy(args).serve())
    except KeyboardInterrupt:
        pass


if __name__ == "__main__":
    main()
