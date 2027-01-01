from http.server import BaseHTTPRequestHandler, HTTPServer


class H(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path.startswith("/api/running"):
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b"true")
        elif (
            self.path.startswith("/api/input_config")
            or self.path.startswith("/api/output_link")
            or self.path.startswith("/api/meter_config")
        ):
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b"[]")
        else:
            self.send_response(404)
            self.end_headers()

    def do_POST(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"ok")

    def log_message(self, *args):
        pass


HTTPServer(("127.0.0.1", 8095), H).serve_forever()
