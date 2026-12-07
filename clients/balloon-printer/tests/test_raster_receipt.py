"""位图小票：在线时原样输出服务器渲染的 ESC/POS 光栅，离线时退回本地文本排版。"""

from __future__ import annotations

import http.server
import threading
import unittest

from agent.control_ws import ControlPlaneAgent
from printer.escpos_driver import EscPosDispatcher
from printer.template_renderer import sample_preview_task
from storage.local_store import LocalStore, PrintCoordinator

RASTER = b"\x1b@\x1dv0\x00\x30\x00\x02\x00" + b"\xff" * 96 + b"\n\n\x1dVB\x10"


class _Handler(http.server.BaseHTTPRequestHandler):
    seen: list[str] = []

    def do_GET(self) -> None:  # noqa: N802
        _Handler.seen.append(self.path)
        if self.path.startswith("/api/v1/balloons/") and "/receipt?format=escpos" in self.path:
            self.send_response(200)
            self.send_header("Content-Type", "application/octet-stream")
            self.send_header("Content-Length", str(len(RASTER)))
            self.end_headers()
            self.wfile.write(RASTER)
            return
        self.send_response(404)
        self.end_headers()

    def log_message(self, *args) -> None:  # noqa: D401
        pass


class TestRasterReceipt(unittest.TestCase):
    def _coord(self) -> tuple[PrintCoordinator, EscPosDispatcher]:
        escpos = EscPosDispatcher("memory")
        coord = PrintCoordinator(store=LocalStore(":memory:"), escpos_dispatcher=escpos, contest_id="demo2026")
        return coord, escpos

    def test_online_prints_server_raster_verbatim(self) -> None:
        srv = http.server.HTTPServer(("127.0.0.1", 0), _Handler)
        threading.Thread(target=srv.serve_forever, daemon=True).start()
        try:
            coord, escpos = self._coord()
            agent = ControlPlaneAgent(coord, server_url=f"http://127.0.0.1:{srv.server_address[1]}", contest_id="demo2026")
            task = sample_preview_task()
            task["id"] = "bt_raster_1"
            self.assertEqual(coord.handle_balloon_task(task), "PRINTED")
            self.assertEqual(escpos.memory_tap.last_bytes(), RASTER)
            self.assertEqual(coord.last_print_mode, "raster")
            # 重打时带 reprint=1，服务器据此印出重打横幅
            coord.reprint_by_task_id("bt_raster_1")
            self.assertTrue(any("reprint=1" in p for p in _Handler.seen))
            self.assertIsNotNone(agent)
        finally:
            srv.shutdown()

    def test_offline_falls_back_to_text_layout(self) -> None:
        coord, escpos = self._coord()
        ControlPlaneAgent(coord, server_url="http://127.0.0.1:9", contest_id="demo2026")
        task = sample_preview_task()
        task["id"] = "bt_text_1"
        self.assertEqual(coord.handle_balloon_task(task), "PRINTED")
        raw = escpos.memory_tap.last_bytes() or b""
        self.assertNotEqual(raw, RASTER)
        self.assertNotIn(b"\x1dv0", raw[:16])
        self.assertEqual(coord.last_print_mode, "text")


if __name__ == "__main__":
    unittest.main()
