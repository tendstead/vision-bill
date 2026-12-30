"""Run an ordered photo batch against the same local worker in each mode."""
import argparse
import hashlib
import json
import multiprocessing
import time
from pathlib import Path

from worker import MAX_BYTES, serve


class Client:
    def __init__(self, models, orientation, unwarping, timeout):
        self.config = models, orientation, unwarping
        self.timeout = timeout
        self.process = None
        self.idle = None

    def stop(self):
        if self.process is not None:
            self.process.kill()
            self.process.join()
            self.pipe.close()
            self.process = None

    def receive(self, seconds):
        if not self.pipe.poll(seconds):
            raise TimeoutError
        return self.pipe.recv()

    def run(self, data, rotate, rectify, deskew=False):
        try:
            if self.process is None:
                context = multiprocessing.get_context("spawn")
                self.pipe, remote = context.Pipe()
                self.process = context.Process(target=serve, args=(remote, *self.config))
                self.process.start()
                remote.close()
                status, self.idle = self.receive(30)
                if status != "ready":
                    self.stop()
                    return status, None, None, None
            self.pipe.send((data, rotate, rectify, deskew))
            return self.receive(self.timeout)
        except (TimeoutError, EOFError, OSError) as error:
            self.stop()
            return type(error).__name__, None, None, None


def benchmark(client, photos, folder, deskew=False):
    folder.mkdir(parents=True, exist_ok=False)
    _, orientation, unwarping = client.config
    modes = {"baseline": (False, False)}
    if orientation:
        modes["orientation"] = True, False
    if unwarping:
        modes["unwarping"] = False, True
    if orientation and unwarping:
        modes["both"] = True, True
    if deskew:
        for name, flags in list(modes.items()):
            label = {"baseline": "deskew", "orientation": "orientation-deskew",
                     "unwarping": "deskew-unwarping", "both": "all"}[name]
            modes[label] = (*flags, True)
    rows = []
    html = ['<meta charset="utf-8"><title>Receipt comparison</title>',
            '<style>img{max-width:22vw}td{vertical-align:top}</style><table><tr>',
            '<th>Photo</th>', *(f'<th>{name}</th>' for name in modes), '</tr>']
    try:
        for index, path in enumerate(photos, 1):
            with path.open("rb") as source:
                data = source.read(MAX_BYTES + 1)
            if len(data) > MAX_BYTES:
                raise ValueError(f"photo {index} exceeds 20 MiB")
            digest = hashlib.sha256(data).hexdigest()
            html.append(f"<tr><th>{index}</th>")
            for mode, flags in modes.items():
                start = time.monotonic()
                status, result, angle, peak = client.run(data, *flags)
                elapsed = round(1000 * (time.monotonic() - start), 1)
                fallback = status != "ok"
                coarse, fine = angle or (None, None)
                filename = f"{index:02}-{mode}.png"
                if fallback:
                    filename = f"{index:02}-{mode}.original"
                    result = data
                (folder / filename).write_bytes(result)
                rows.append(dict(photo=index, sha256=digest, mode=mode, file=filename,
                                 status=status, fallback=fallback, ccw=coarse, deskew_ccw=fine, ms=elapsed,
                                 idle_kib=client.idle, peak_kib=peak))
                html.append(f'<td>{status} · {elapsed} ms · {fine}° fine<br>')
                if not fallback:
                    html.append(f'<a href="{filename}"><img src="{filename}"></a>')
                html.append('</td>')
            html.append('</tr>')
    finally:
        client.stop()
    (folder / "report.json").write_text(json.dumps(rows, indent=2) + "\n")
    (folder / "index.html").write_text("\n".join(html) + "</table>")
    return rows


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--models", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("--orientation", action="store_true")
    parser.add_argument("--deskew", action="store_true")
    parser.add_argument("--unwarping", action="store_true")
    parser.add_argument("--timeout", type=int, default=15, choices=range(1, 61))
    parser.add_argument("photos", nargs="+", type=Path)
    args = parser.parse_args()
    client = Client(args.models, args.orientation, args.unwarping, args.timeout)
    rows = benchmark(client, args.photos, args.out, args.deskew)
    if any(row["fallback"] for row in rows):
        raise SystemExit("Fallbacks recorded in report.json")
