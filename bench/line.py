#!/usr/bin/env python3
"""How long does a small packet take over this line, 100 times a second, as in a call?

A phone gives the Mac its mobile line over USB: plug it in, turn on its hotspot, turn off the Mac's Wi-Fi, then

    ./run.sh line <server near Seoul> <server near Tokyo>

Any two public servers that answer ping will do. Each gets 10 s of 100 small pings a second, about 80 kbps. Please do not
raise the rate: servers then stop answering, and what is measured is their limit and not the line.

What comes out is round trips. One person's way up plus the other's way down is one round trip to Seoul, so its spread is
the spread of one way through a call. Half of what Tokyo takes longer is the line between the two cities.

The list in out/line-<interface>.json has the form of lab/lines/. A second in which the Mac itself sent much is named:
the line was shared then, and a measurement for a quiet line has to be repeated.
"""
import json, os, re, socket, struct, subprocess, sys, threading, time

PER_SECOND, SECONDS, SIZE = 100, 10, 100  # SIZE: a packet with 2.5 ms of Opus, with SRTP around it


def phone():
    """The interface macOS made for a phone on USB, else the one that leads to the internet."""
    ports = subprocess.run(["networksetup", "-listallhardwareports"], capture_output=True, text=True).stdout
    for name in re.findall(r"Hardware Port: .*(?:iPhone|iPad|Android|RNDIS).*\nDevice: (\w+)", ports):
        if "status: active" in subprocess.run(["ifconfig", name], capture_output=True, text=True).stdout:
            return name
    return re.search(r"interface: (\w+)", subprocess.run(["route", "-n", "get", "default"], capture_output=True, text=True).stdout)[1]


def checksum(b):
    s = sum(struct.unpack("!%dH" % (len(b) // 2), b))
    s = (s >> 16) + (s & 0xFFFF)
    return ~(s + (s >> 16)) & 0xFFFF


def sent_bytes(interface):
    row = subprocess.run(["netstat", "-I", interface, "-b"], capture_output=True, text=True).stdout.splitlines()
    return int(row[1].split()[-2]) if len(row) > 1 else 0


def measure(interface, host, seconds=SECONDS):
    """Round trips in ms in the order they were sent, None for no answer. And how much the Mac sent in each second."""
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM, socket.IPPROTO_ICMP)
    s.setsockopt(socket.IPPROTO_IP, getattr(socket, "IP_BOUND_IF", 25), struct.pack("I", socket.if_nametoindex(interface)))
    s.settimeout(1.5)
    to = (socket.gethostbyname(host), 0)
    n, tag = seconds * PER_SECOND, int(time.time() * 1000) & 0xFFFFFFFF
    out, sent, load, done = [None] * n, [0.0] * n, [], threading.Event()

    def listen():
        while True:
            try:
                d = s.recv(2048)
            except socket.timeout:
                if done.is_set():
                    return
                continue
            now = time.perf_counter()
            at = (d[0] & 15) * 4 if d[0] >> 4 == 4 else 0
            if len(d) >= at + 16 and d[at] == 0:
                t, i = struct.unpack("!II", d[at + 8 : at + 16])
                if t == tag and i < n and out[i] is None:
                    out[i] = round((now - sent[i]) * 1000, 1)

    listener = threading.Thread(target=listen)
    listener.start()
    start, before = time.perf_counter(), sent_bytes(interface)
    for i in range(n):
        if i and i % PER_SECOND == 0:
            now = sent_bytes(interface)
            load.append(now - before)
            before = now
        wait = start + i / PER_SECOND - time.perf_counter()
        if wait > 0:
            time.sleep(wait)
        b = struct.pack("!BBHHHII", 8, 0, 0, 1, i & 0xFFFF, tag, i) + bytes(SIZE - 16)
        sent[i] = time.perf_counter()
        try:
            s.sendto(b[:2] + struct.pack("!H", checksum(b)) + b[4:], to)
        except OSError:
            pass  # counts as lost
    done.set()
    listener.join()
    s.close()
    return out, load


def describe(name, trips):
    got = sorted(t for t in trips if t is not None)
    if not got:
        sys.exit(f"{name}: no answer. Try another server")
    q = lambda p: got[min(len(got) - 1, int(p * len(got)))]
    print(f"{name}: least {got[0]:.1f}  half {q(.5):.1f}  mean {sum(got) / len(got):.1f}  95% {q(.95):.1f}  99% {q(.99):.1f}"
          f"  most {got[-1]:.0f} ms, lost {100 * (1 - len(got) / len(trips)):.1f}%")
    return got


def main():
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    interface = phone()
    print(f"over {interface}, {2 * SECONDS} s")
    near, load = measure(interface, sys.argv[1])
    far, more = measure(interface, sys.argv[2])
    a, b = describe("Seoul", near), describe("Tokyo", far)
    print(f"line between the cities: {(b[len(b) // 10] - a[len(a) // 10]) / 2:.1f} ms one way")  # fast packets: no radio in it
    busy = [i for i, x in enumerate(load + more) if x > 4 * PER_SECOND * (SIZE + 20)]
    if busy:
        print(f"the Mac sent something else too in {len(busy)} of {len(load + more)} s. Close it and measure again")
    os.makedirs("out", exist_ok=True)
    path = f"out/line-{interface}.json"
    with open(path, "w") as f:
        json.dump(near, f)
    print(f"{path} can go to lab/lines/, with a profile in lab/plans.go")


if __name__ == "__main__":
    main()
