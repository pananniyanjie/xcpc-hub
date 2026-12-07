"""Comprehensive automated `unittest` suite for `xcpc-hub/clients/balloon-printer`."""

from __future__ import annotations

import base64
import hashlib
import http.server
import json
import socket
import struct
import tempfile
import threading
import time
import unittest
import urllib.error
from pathlib import Path
from unittest.mock import patch

from agent.control_ws import WS_GUID, ControlPlaneAgent, MaintenancePinUnavailableError, StdlibWebSocketClient
from printer.escpos_driver import (
    ESC_INIT,
    FS_CHINESE_ON,
    GS_CUT_PARTIAL,
    GS_INVERSE_OFF,
    GS_INVERSE_ON,
    EscPosDispatcher,
    SerialOrDeviceBackend,
    Tcp9100Backend,
    build_balloon_escpos_bytes,
)
from printer.audio_announcer import AudioAnnouncer
from printer.pdf_spooler import PdfLaserSpooler
from printer.template_renderer import (
    ReceiptTemplate,
    build_code128_bars,
    build_qr_visual_matrix,
    render_ticket_plain_text,
    sample_preview_task,
)
from storage.local_store import LocalStore, PrintCoordinator


class TestEscPosDriver(unittest.TestCase):
    def test_escpos_headers_footers_qrcode_barcode_and_badges(self) -> None:
        task = sample_preview_task()
        task["is_first_blood"] = True
        task["is_reprint"] = False
        task["scan_code"] = "XCPC1:BAL:demo2026:bal_9f8a21c0:1764500000:SIG123"
        tpl = ReceiptTemplate(paper_width_mm=80, seat_font_scale=3).to_dict()

        raw = build_balloon_escpos_bytes(task, tpl)

        # 1. Must start with ESC @ + FS & and end with GS V partial cut
        self.assertTrue(raw.startswith(ESC_INIT + FS_CHINESE_ON))
        self.assertTrue(raw.endswith(GS_CUT_PARTIAL))

        # 2. Must include 3x magnification `GS ! 0x22` for seat_font_scale=3
        self.assertIn(b"\x1d\x21\x22", raw)

        # 3. Must include inverse printing `GS B 1` ... `★ 全场首杀 ★` ... `GS B 0`
        self.assertIn(GS_INVERSE_ON, raw)
        self.assertIn("★ 全场首杀 ★".encode("gb18030"), raw)
        self.assertIn(GS_INVERSE_OFF, raw)
        self.assertNotIn("重打票".encode("gb18030"), raw)

        # 4. Must include hardware native QR Code `GS ( k` store & print commands + scan_code payload
        self.assertIn(b"\x1d\x28\x6b\x04\x00\x31\x41\x32\x00", raw)  # Model 2
        self.assertIn(b"\x1d\x28\x6b\x03\x00\x31\x45\x31", raw)      # ECC M
        self.assertIn(task["scan_code"].encode("utf-8"), raw)       # Stored BAL payload
        self.assertIn(b"\x1d\x28\x6b\x03\x00\x31\x51\x30", raw)      # Print QR

        # 5. Must include Code128 `GS k 73` barcode with `{B` + task ID
        expected_c128 = b"{B" + task["id"].encode("ascii")
        self.assertIn(b"\x1d\x6b\x49" + bytes([len(expected_c128)]) + expected_c128, raw)

        # 6. When is_reprint=True, must emit inverse `【重打票 #2】` banner
        task["is_reprint"] = True
        task["reprint_count"] = 2
        reprint_raw = build_balloon_escpos_bytes(task, tpl)
        self.assertIn("【重打票 #2】".encode("gb18030"), reprint_raw)

    def test_tcp9100_and_device_file_backends(self) -> None:
        received = bytearray()
        srv = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        srv.bind(("127.0.0.1", 0))
        srv.listen(1)
        port = srv.getsockname()[1]

        def _accept_once() -> None:
            conn, _ = srv.accept()
            with conn:
                while True:
                    chunk = conn.recv(4096)
                    if not chunk:
                        break
                    received.extend(chunk)
            srv.close()

        t = threading.Thread(target=_accept_once, daemon=True)
        t.start()

        payload = ESC_INIT + b"TEST_9100\n" + GS_CUT_PARTIAL
        tcp_backend = Tcp9100Backend(f"127.0.0.1:{port}", timeout=2.0)
        tcp_backend.send(payload)
        t.join(timeout=2.0)
        self.assertEqual(bytes(received), payload)

        with tempfile.TemporaryDirectory() as tmp:
            out_file = Path(tmp) / "usb_lp0.bin"
            dev_backend = SerialOrDeviceBackend(str(out_file))
            dev_backend.send(payload)
            self.assertEqual(out_file.read_bytes(), payload)


class TestPauseQueueAndIdempotency(unittest.TestCase):
    def test_pause_backlog_and_ordered_fifo_resume_flush(self) -> None:
        store = LocalStore(":memory:")
        escpos = EscPosDispatcher("memory")
        printed_callbacks: list[str] = []
        coord = PrintCoordinator(
            store=store,
            escpos_dispatcher=escpos,
            contest_id="demo2026",
            on_balloon_printed=lambda tid, _t: printed_callbacks.append(tid),
        )

        # Enter Paused state (【暂停打印】)
        coord.set_paused(True)
        self.assertTrue(coord.paused)

        for idx in (1, 2, 3):
            res = coord.handle_balloon_task(
                {
                    "id": f"bal_order_{idx}",
                    "room_name": "302",
                    "seat_code": f"A-0{idx}",
                    "problem_label": "B",
                    "color_name": "蓝色",
                }
            )
            self.assertEqual(res, "QUEUED")

        # Duplicate arrival while paused must also be ignored
        dup_while_paused = coord.handle_balloon_task({"id": "bal_order_2", "seat_code": "A-02"})
        self.assertEqual(dup_while_paused, "DUPLICATE_IGNORED")

        # Zero physical prints while paused; 3 orders safely persisted in pending_queue
        self.assertEqual(len(escpos.memory_tap.jobs), 0)
        self.assertEqual(store.pending_count(), 3)

        # Click 【开始打印】 (set_paused(False)) -> must flush all 3 strictly in FIFO order!
        flushed = coord.set_paused(False)
        self.assertEqual(flushed, 3)
        self.assertEqual(store.pending_count(), 0)
        self.assertEqual(len(escpos.memory_tap.jobs), 3)
        self.assertEqual(printed_callbacks, ["bal_order_1", "bal_order_2", "bal_order_3"])
        self.assertEqual(
            [j.meta["task_id"] for j in escpos.memory_tap.jobs],
            ["bal_order_1", "bal_order_2", "bal_order_3"],
        )
        store.close()

    def test_idempotency_blocks_duplicate_but_allows_is_reprint_across_restart(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            db_file = Path(tmp) / "offline_persist.db"

            # First session: save custom 80mm template & print bal_777 once
            store1 = LocalStore(db_file)
            escpos1 = EscPosDispatcher("memory")
            coord1 = PrintCoordinator(store=store1, escpos_dispatcher=escpos1, contest_id="c2026")
            coord1.update_template({"header_title": "浙江省赛气球单", "paper_width_mm": 80, "seat_font_scale": 4})

            task = {
                "id": "bal_777",
                "room_name": "体育馆主赛场",
                "seat_code": "S-88",
                "problem_label": "K",
                "color_name": "金色",
                "is_reprint": False,
            }
            self.assertEqual(coord1.handle_balloon_task(task), "PRINTED")
            self.assertEqual(coord1.handle_balloon_task(task), "DUPLICATE_IGNORED")
            self.assertEqual(len(escpos1.memory_tap.jobs), 1)
            store1.close()

            # Second session after restart / central server crash: template & idempotency persist!
            store2 = LocalStore(db_file)
            escpos2 = EscPosDispatcher("memory")
            coord2 = PrintCoordinator(store=store2, escpos_dispatcher=escpos2, contest_id="c2026")

            loaded_tpl = coord2.get_template()
            self.assertEqual(loaded_tpl.header_title, "浙江省赛气球单")
            self.assertEqual(loaded_tpl.paper_width_mm, 80)
            self.assertEqual(loaded_tpl.seat_font_scale, 4)

            # Duplicate replay without is_reprint MUST still be blocked!
            self.assertEqual(coord2.handle_balloon_task(task), "DUPLICATE_IGNORED")
            self.assertEqual(len(escpos2.memory_tap.jobs), 0)

            # Explicit `is_reprint=True` MUST be allowed and print `【重打票` badge!
            reprint_task = dict(task, is_reprint=True, reprint_count=1)
            self.assertEqual(coord2.handle_balloon_task(reprint_task), "PRINTED")
            self.assertEqual(len(escpos2.memory_tap.jobs), 1)
            self.assertIn("【重打票".encode("gb18030"), escpos2.memory_tap.last_bytes() or b"")
            self.assertEqual(store2.get_print_count("bal_777"), 2)
            store2.close()


class TestTemplateRendererAndControlAgent(unittest.TestCase):
    def test_template_plain_text_and_visual_qr_barcode(self) -> None:
        task = sample_preview_task()
        tpl_58 = ReceiptTemplate(
            header_title="校赛气球派送",
            paper_width_mm=58,
            seat_font_scale=2,
            show_org_and_team=True,
            show_first_blood=True,
            show_qrcode=True,
            show_barcode=True,
        )
        txt_58 = render_ticket_plain_text(task, tpl_58)
        self.assertIn("★ 全场首杀 ★", txt_58)
        self.assertIn("校赛气球派送", txt_58)
        self.assertIn("B-12", txt_58)
        self.assertIn("浙江育英职业技术学院", txt_58)
        self.assertIn("[QR] XCPC1:BAL:", txt_58)
        self.assertIn("[BARCODE-128] bal_9f8a21c0", txt_58)

        # Hide optional sections and switch to 80mm
        tpl_80 = ReceiptTemplate(
            paper_width_mm=80,
            show_org_and_team=False,
            show_first_blood=False,
            show_qrcode=False,
            show_barcode=False,
        )
        txt_80 = render_ticket_plain_text(task, tpl_80)
        self.assertNotIn("★ 全场首杀 ★", txt_80)
        self.assertNotIn("浙江育英职业技术学院", txt_80)
        self.assertNotIn("[QR]", txt_80)
        self.assertNotIn("[BARCODE-128]", txt_80)
        self.assertIn("=" * 48, txt_80)

        # Verify QR 25x25 finder patterns & deterministic output
        m1 = build_qr_visual_matrix(task["scan_code"], size=25)
        m2 = build_qr_visual_matrix(task["scan_code"], size=25)
        self.assertEqual(m1, m2)
        self.assertEqual(len(m1), 25)
        # Top-left finder outer top row must be 7 ones
        self.assertEqual(m1[0][:7], [1, 1, 1, 1, 1, 1, 1])
        self.assertEqual(m1[3][3], 1)

        bars = build_code128_bars("bal_9f8a21c0")
        self.assertGreater(len(bars), 20)

    def test_maintenance_pin_uses_live_value_or_same_contest_offline_cache(self) -> None:
        store = LocalStore(":memory:")
        self.addCleanup(store.close)
        coord = PrintCoordinator(store=store, escpos_dispatcher=EscPosDispatcher("memory"))
        agent = ControlPlaneAgent(coordinator=coord, server_url="https://fixture.invalid", contest_id="first")

        with patch.object(agent, "_http_json", return_value={"client_admin_pin": "fixture-one"}) as request:
            self.assertTrue(agent.verify_admin_pin("fixture-one"))
            request.assert_called_once_with("GET", "/api/v1/contests/first/client-admin-pin", timeout=2.0)
            request.return_value = {"client_admin_pin": "测试fixture-two"}
            self.assertFalse(agent.verify_admin_pin("fixture-one"))
            self.assertTrue(agent.verify_admin_pin(" 测试fixture-two "))

            request.side_effect = TimeoutError()
            self.assertTrue(agent.verify_admin_pin("测试fixture-two"))
            agent.apply_connection(agent.server_url, "second", "")
            with self.assertRaisesRegex(MaintenancePinUnavailableError, "还没有当前赛事"):
                agent.verify_admin_pin("测试fixture-two")

            agent.apply_connection("https://other-fixture.invalid", "first", "")
            with self.assertRaisesRegex(MaintenancePinUnavailableError, "还没有当前赛事"):
                agent.verify_admin_pin("测试fixture-two")

            agent.apply_connection("https://fixture.invalid", "first", "")
            request.side_effect = urllib.error.HTTPError(agent.server_url, 401, "unauthorized", {}, None)
            with self.assertRaisesRegex(MaintenancePinUnavailableError, "凭据"):
                agent.verify_admin_pin("测试fixture-two")

    def test_control_agent_commands_pdf_spooler_and_ws_handshake(self) -> None:
        printed_hits: list[str] = []
        fake_pdf = b"%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n%%EOF\n"

        class MockHubHandler(http.server.BaseHTTPRequestHandler):
            def log_message(self, format: str, *args: object) -> None:  # noqa: A002
                return

            def do_GET(self) -> None:  # noqa: N802
                if self.path == "/api/v1/time":
                    body = json.dumps({"server_time_ms": int(time.time() * 1000) + 500}).encode()
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)
                elif self.path == "/api/v1/prints/prt_001/pdf":
                    self.send_response(200)
                    self.send_header("Content-Type", "application/pdf")
                    self.send_header("Content-Length", str(len(fake_pdf)))
                    self.end_headers()
                    self.wfile.write(fake_pdf)
                else:
                    self.send_response(404)
                    self.end_headers()

            def do_POST(self) -> None:  # noqa: N802
                if self.path.startswith("/api/v1/balloons/") and self.path.endswith("/printed"):
                    tid = self.path.split("/")[4]
                    printed_hits.append(tid)
                    body = json.dumps({"id": tid, "status": "DELIVERED"}).encode()
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)
                else:
                    self.send_response(200)
                    self.wfile.write(b"{}")

        httpd = http.server.ThreadingHTTPServer(("127.0.0.1", 0), MockHubHandler)
        port = httpd.server_address[1]
        srv_thread = threading.Thread(target=httpd.serve_forever, daemon=True)
        srv_thread.start()

        with tempfile.TemporaryDirectory() as tmp:
            store = LocalStore(":memory:")
            escpos = EscPosDispatcher("memory")
            pdf_spooler = PdfLaserSpooler(
                server_url=f"http://127.0.0.1:{port}",
                spool_dir=Path(tmp) / "pdfs",
                dry_run=True,
            )
            coord = PrintCoordinator(store=store, escpos_dispatcher=escpos, pdf_spooler=pdf_spooler)
            agent = ControlPlaneAgent(
                coordinator=coord,
                server_url=f"http://127.0.0.1:{port}",
                contest_id="demo2026",
                room_id="room_302",
            )

            # 1. Time calibration via /api/v1/time
            offset = agent.sync_server_time()
            self.assertIsNotNone(offset)
            assert offset is not None
            self.assertAlmostEqual(offset, 500.0, delta=250.0)

            # 2. Command: UPDATE_RECEIPT_TEMPLATE -> ACK
            ack_tpl = agent.handle_command_frame(
                {
                    "kind": "CMD",
                    "msg_id": "cmd_1",
                    "action": "UPDATE_RECEIPT_TEMPLATE",
                    "payload": {"header_title": "远控热推新模板", "paper_width_mm": 80},
                }
            )
            self.assertIsNotNone(ack_tpl)
            assert ack_tpl is not None
            self.assertEqual(ack_tpl["kind"], "ACK")
            self.assertEqual(coord.get_template().header_title, "远控热推新模板")

            # 3. Command: PRINT_BALLOON_TICKET -> prints & calls POST /api/v1/balloons/{id}/printed
            ack_bal = agent.handle_command_frame(
                {
                    "kind": "CMD",
                    "msg_id": "cmd_2",
                    "action": "PRINT_BALLOON_TICKET",
                    "payload": {
                        "id": "bal_ws_01",
                        "seat_code": "C-09",
                        "problem_label": "D",
                        "color_name": "紫",
                    },
                }
            )
            assert ack_bal is not None
            self.assertEqual(ack_bal["payload"]["outcome"], "PRINTED")
            time.sleep(0.15)
            agent.flush_printed_callbacks()
            self.assertIn("bal_ws_01", printed_hits)
            self.assertEqual(agent.signoff_mode, "AUTO_SIGN_ON_PRINT")

            # 4. Command: PRINT_CODE_PDF -> downloads /api/v1/prints/prt_001/pdf and spools
            ack_pdf = agent.handle_command_frame(
                {
                    "kind": "CMD",
                    "msg_id": "cmd_3",
                    "action": "PRINT_CODE_PDF",
                    "payload": {"id": "prt_001", "pdf_url": "/api/v1/prints/prt_001/pdf"},
                }
            )
            assert ack_pdf is not None
            self.assertEqual(ack_pdf["payload"]["outcome"], "PRINTED")
            self.assertEqual(len(pdf_spooler.history), 1)
            self.assertTrue(Path(pdf_spooler.history[0].pdf_path).is_file())

            store.close()
        httpd.shutdown()
        httpd.server_close()

    def test_rfc6455_stdlib_websocket_roundtrip(self) -> None:
        srv = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        srv.bind(("127.0.0.1", 0))
        srv.listen(1)
        port = srv.getsockname()[1]
        received_client_msg: list[str] = []

        def _ws_server() -> None:
            conn, _ = srv.accept()
            with conn:
                req = conn.recv(4096).decode("latin1")
                key = ""
                for line in req.split("\r\n"):
                    if line.lower().startswith("sec-websocket-key:"):
                        key = line.split(":", 1)[1].strip()
                accept = base64.b64encode(
                    hashlib.sha1((key + WS_GUID).encode("ascii")).digest()
                ).decode("ascii")
                resp = (
                    "HTTP/1.1 101 Switching Protocols\r\n"
                    "Upgrade: websocket\r\n"
                    "Connection: Upgrade\r\n"
                    f"Sec-WebSocket-Accept: {accept}\r\n\r\n"
                )
                conn.sendall(resp.encode("ascii"))

                # Read masked client text frame
                hdr = conn.recv(2)
                masked = (hdr[1] & 0x80) != 0
                ln = hdr[1] & 0x7F
                mkey = conn.recv(4) if masked else b""
                data = bytearray(conn.recv(ln))
                for i in range(ln):
                    data[i] ^= mkey[i & 3]
                received_client_msg.append(data.decode("utf-8"))

                # Send server Ping followed by unmasked text frame
                conn.sendall(bytes([0x89, 0x02]) + b"hi")
                reply = json.dumps({"kind": "CMD", "action": "SET_PAUSE"}).encode("utf-8")
                conn.sendall(bytes([0x81, len(reply)]) + reply)

                # Drain client's automatic Pong reply before closing so Winsock sends FIN instead of RST
                conn.settimeout(1.0)
                try:
                    _ = conn.recv(64)
                except OSError:
                    pass
            srv.close()

        t = threading.Thread(target=_ws_server, daemon=True)
        t.start()

        ws = StdlibWebSocketClient(f"ws://127.0.0.1:{port}/api/v1/control/ws", timeout=3.0)
        ws.connect()
        ws.send_json({"kind": "HELLO", "client_id": "test_01"})
        msg = ws.recv_text()
        ws.close()
        t.join(timeout=2.0)

        self.assertEqual(json.loads(received_client_msg[0])["kind"], "HELLO")
        self.assertEqual(json.loads(msg)["action"], "SET_PAUSE")

    def test_audio_announcer_first_blood_and_remote_mute(self) -> None:
        store = LocalStore(":memory:")
        escpos = EscPosDispatcher("memory")
        audio = AudioAnnouncer(muted=False, dry_run=True)
        coord = PrintCoordinator(store=store, escpos_dispatcher=escpos, audio_announcer=audio)
        agent = ControlPlaneAgent(coordinator=coord, server_url="http://127.0.0.1:8080")

        coord.handle_balloon_task(
            {"id": "bal_a1", "seat_code": "A-01", "problem_label": "A", "color_name": "红", "is_first_blood": False}
        )
        coord.handle_balloon_task(
            {"id": "bal_b1", "seat_code": "B-02", "problem_label": "B", "color_name": "金", "is_first_blood": True}
        )
        self.assertEqual(len(audio.history), 2)
        self.assertEqual(audio.history[0].kind, "normal")
        self.assertEqual(audio.history[1].kind, "first_blood")
        self.assertIn("全场首杀", audio.history[1].text)

        ack = agent.handle_command_frame(
            {"kind": "CMD", "msg_id": "m1", "action": "SET_AUDIO_MUTE", "payload": {"muted": True}}
        )
        assert ack is not None
        self.assertTrue(audio.muted)
        coord.handle_balloon_task(
            {"id": "bal_c1", "seat_code": "C-03", "problem_label": "C", "color_name": "蓝", "is_first_blood": False}
        )
        self.assertEqual(len(audio.history), 2)
        store.close()


if __name__ == "__main__":
    unittest.main()
