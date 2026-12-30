from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from worker import correct, load, MAX_BYTES

orient = load(Path('/models'), 'PP-LCNet_x1_0_doc_ori_onnx')
unwarp = load(Path('/models'), 'UVDoc_onnx')

class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        self.send_response(200)
        self.end_headers()

    def do_POST(self):
        try:
            self.connection.settimeout(20)
            size = int(self.headers['Content-Length'])
            if not 0 < size <= MAX_BYTES:
                raise ValueError()
            flags = self.path[1:]
            if flags not in ("r", "d", "u", "rd", "ru", "du", "rdu"):
                raise ValueError()
            data = self.rfile.read(size)
            output, (turn, fine) = correct(data, orient if 'r' in flags else None,
                                            unwarp if 'u' in flags else None, 'd' in flags)
            if not turn and not fine and 'u' not in flags:
                self.send_response(204)
                self.end_headers()
                return
            if len(output) > MAX_BYTES:
                raise ValueError()
        except Exception:
            self.send_error(422)
            return
        self.send_response(200)
        self.send_header('Content-Type', 'image/png')
        self.send_header('Content-Length', str(len(output)))
        self.send_header('X-Rotation', str(turn))
        self.send_header('X-Deskew', str(fine))
        self.end_headers()
        self.wfile.write(output)

HTTPServer(('0.0.0.0', 8090), Handler).serve_forever()
