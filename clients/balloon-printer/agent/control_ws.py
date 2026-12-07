"""Pure-stdlib RFC 6455 WebSocket Client & XCPC-Hub Control Plane Agent (`agent/control_ws.py`).

Zero third-party dependencies (`socket`, `ssl`, `urllib`, `hashlib`, `base64`, `struct`).
Connects to `/api/v1/control/ws`, calibrates clock via `/api/v1/time`, reports printer telemetry
(online / paper_out / paused), handles `PRINT_BALLOON_TICKET`, `UPDATE_RECEIPT_TEMPLATE`,
`SET_PAUSE`, and `PRINT_CODE_PDF` with `ACK` replies, and invokes `POST /api/v1/balloons/{id}/printed`.
"""

from __future__ import annotations

import base64
import hashlib
import hmac
import json
import os
import platform
import random
import socket
import ssl
import struct
import subprocess
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from typing import Any, Callable, Dict, Optional, Tuple

from storage.local_store import PrintCoordinator

WS_GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"


class WebSocketClosedError(ConnectionError):
    """Raised when the RFC 6455 WebSocket connection closes or fails handshake."""


class MaintenancePinUnavailableError(RuntimeError):
    """The current contest's maintenance PIN could not be checked."""


class StdlibWebSocketClient:
    """Minimal, RFC 6455-compliant WebSocket client built purely on Python `socket` & `ssl`."""

    def __init__(self, url: str, timeout: float = 15.0) -> None:
        self.url = url
        self.timeout = timeout
        self._sock: Optional[socket.socket] = None
        self._write_lock = threading.Lock()
        self._closed = False

    def connect(self) -> None:
        parsed = urllib.parse.urlparse(self.url)
        is_tls = parsed.scheme.lower() in ("wss", "https")
        host = parsed.hostname or "127.0.0.1"
        port = parsed.port or (443 if is_tls else 80)
        path = parsed.path or "/"
        if parsed.query:
            path = f"{path}?{parsed.query}"

        raw_sock = socket.create_connection((host, port), timeout=self.timeout)
        try:
            raw_sock.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
        except Exception:
            pass
        try:
            raw_sock.setsockopt(socket.SOL_SOCKET, socket.SO_KEEPALIVE, 1)
        except Exception:
            pass
        if is_tls:
            ctx = ssl.create_default_context()
            raw_sock = ctx.wrap_socket(raw_sock, server_hostname=host)
        raw_sock.settimeout(self.timeout)
        self._sock = raw_sock

        ws_key = base64.b64encode(os.urandom(16)).decode("ascii")
        handshake = (
            f"GET {path} HTTP/1.1\r\n"
            f"Host: {host}:{port}\r\n"
            f"Upgrade: websocket\r\n"
            f"Connection: Upgrade\r\n"
            f"Sec-WebSocket-Key: {ws_key}\r\n"
            f"Sec-WebSocket-Version: 13\r\n"
            f"User-Agent: xcpc-balloon-printer/2.0\r\n\r\n"
        )
        self._sock.sendall(handshake.encode("ascii"))

        resp_buf = bytearray()
        while b"\r\n\r\n" not in resp_buf:
            chunk = self._sock.recv(1024)
            if not chunk:
                raise WebSocketClosedError("EOF during WebSocket HTTP Upgrade handshake")
            resp_buf.extend(chunk)
            if len(resp_buf) > 16384:
                raise WebSocketClosedError("HTTP Upgrade header too large")

        header_bytes, leftover = bytes(resp_buf).split(b"\r\n\r\n", 1)
        header_lines = header_bytes.decode("latin1").split("\r\n")
        status_line = header_lines[0]
        if " 101 " not in status_line:
            raise WebSocketClosedError(f"WebSocket Upgrade rejected: {status_line}")

        headers: Dict[str, str] = {}
        for line in header_lines[1:]:
            if ":" in line:
                k, v = line.split(":", 1)
                headers[k.strip().lower()] = v.strip()

        expected_accept = base64.b64encode(
            hashlib.sha1((ws_key + WS_GUID).encode("ascii")).digest()
        ).decode("ascii")
        if headers.get("sec-websocket-accept") != expected_accept:
            raise WebSocketClosedError("Invalid Sec-WebSocket-Accept from server")

        self._leftover = bytearray(leftover)
        # Steady-state read window; on timeout we send an active WS Ping probe before giving up.
        self._sock.settimeout(35.0)

    def _recv_exact(self, n: int) -> bytes:
        out = bytearray()
        if hasattr(self, "_leftover") and self._leftover:
            take = min(n, len(self._leftover))
            out.extend(self._leftover[:take])
            del self._leftover[:take]
        while len(out) < n:
            if self._sock is None:
                raise WebSocketClosedError("Socket is closed")
            chunk = self._sock.recv(n - len(out))
            if not chunk:
                raise WebSocketClosedError("Remote peer closed WebSocket")
            out.extend(chunk)
        return bytes(out)

    def recv_text(self) -> str:
        fragments: bytearray = bytearray()
        probed_after_timeout = False
        while True:
            try:
                hdr = self._recv_exact(2)
                probed_after_timeout = False
            except socket.timeout:
                if probed_after_timeout or self._closed or self._sock is None:
                    raise WebSocketClosedError("WebSocket liveness ping timed out")
                # Probe once with WS Ping to survive transient packet loss without dropping connection
                probed_after_timeout = True
                self.send_ping()
                self._sock.settimeout(12.0)
                continue
            if self._sock is not None:
                self._sock.settimeout(35.0)
            b0, b1 = hdr[0], hdr[1]
            fin = (b0 & 0x80) != 0
            opcode = b0 & 0x0F
            masked = (b1 & 0x80) != 0
            length = b1 & 0x7F

            if length == 126:
                length = struct.unpack("!H", self._recv_exact(2))[0]
            elif length == 127:
                length = struct.unpack("!Q", self._recv_exact(8))[0]

            mask_key = self._recv_exact(4) if masked else b""
            payload = bytearray(self._recv_exact(length)) if length > 0 else bytearray()
            if masked:
                for i in range(length):
                    payload[i] ^= mask_key[i & 3]

            if opcode == 0x8:  # Close
                self.close()
                raise WebSocketClosedError("Received WebSocket CLOSE frame")
            if opcode == 0x9:  # Ping -> immediately send masked Pong
                self._send_frame(0xA, bytes(payload))
                continue
            if opcode == 0xA:  # Pong
                continue
            if opcode in (0x0, 0x1, 0x2):
                fragments.extend(payload)
                if fin:
                    return fragments.decode("utf-8", errors="replace")

    def send_json(self, obj: Dict[str, Any]) -> None:
        raw = json.dumps(obj, ensure_ascii=False).encode("utf-8")
        self._send_frame(0x1, raw)

    def send_ping(self) -> None:
        self._send_frame(0x9, b"xcpc")

    def _send_frame(self, opcode: int, payload: bytes) -> None:
        with self._write_lock:
            if self._closed or self._sock is None:
                raise WebSocketClosedError("Cannot send on closed WebSocket")
            frame = bytearray()
            frame.append(0x80 | (opcode & 0x0F))  # FIN=1
            n = len(payload)
            if n < 126:
                frame.append(0x80 | n)  # MASK=1
            elif n < 65536:
                frame.append(0x80 | 126)
                frame.extend(struct.pack("!H", n))
            else:
                frame.append(0x80 | 127)
                frame.extend(struct.pack("!Q", n))

            mask_key = os.urandom(4)
            frame.extend(mask_key)
            masked_payload = bytearray(payload)
            for i in range(n):
                masked_payload[i] ^= mask_key[i & 3]
            frame.extend(masked_payload)
            self._sock.sendall(bytes(frame))

    def close(self, graceful: bool = False) -> None:
        if graceful and not self._closed and self._sock is not None:
            try:
                self._send_frame(0x8, struct.pack("!H", 1000))
            except Exception:
                pass
        self._closed = True
        sock = self._sock
        self._sock = None
        if sock is not None:
            try:
                sock.close()
            except Exception:
                pass


def detect_local_ip_and_subnet(server_url: str) -> Tuple[str, str]:
    parsed = urllib.parse.urlparse(server_url)
    host = parsed.hostname or "127.0.0.1"
    port = parsed.port or 80
    try:
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
            s.connect((host, port))
            ip = s.getsockname()[0]
            parts = ip.split(".")
            if len(parts) == 4:
                return ip, f"{parts[0]}.{parts[1]}.{parts[2]}.0/24"
    except Exception:
        pass
    return "127.0.0.1", "127.0.0.0/24"


class ControlPlaneAgent:
    """Manages NTP HTTP time calibration, `/api/v1/control/ws` command loop,
    and `/api/v1/balloons/{id}/printed` confirmation callbacks."""

    def __init__(
        self,
        coordinator: PrintCoordinator,
        server_url: str = "http://127.0.0.1:8080",
        contest_id: str = "demo2026",
        room_id: str = "",
        client_id: str = "",
        mode: str = "balloon_printer",
        staff_token: str = "",
        on_status_change: Optional[Callable[[], None]] = None,
    ) -> None:
        self.coordinator = coordinator
        self.server_url = server_url.rstrip("/")
        self.contest_id = contest_id
        self.room_id = room_id
        self.mode = mode if mode in ("balloon_printer", "code_printer") else "balloon_printer"
        self.staff_token = staff_token
        self.on_status_change = on_status_change

        hostname = platform.node() or "host"
        fp = hashlib.sha256(f"{hostname}:{self.mode}:{self.room_id}".encode("utf-8")).hexdigest()[:12]
        self.machine_fp = fp
        self.client_id = client_id or f"{self.mode}_{hostname.lower()}_{fp[:6]}"

        self.ws_connected: bool = False
        self.http_online: bool = False
        self.ntp_offset_ms: float = float(self.coordinator.store.get_config("ntp_offset_ms", 0.0))
        self.signoff_mode: str = str(self.coordinator.store.get_config("signoff_mode", "MANUAL_SIGN"))
        self.last_error: str = ""

        self._ws: Optional[StdlibWebSocketClient] = None
        self._stop_event = threading.Event()
        self._bg_threads: list[threading.Thread] = []
        self._graceful_exit: bool = False
        self._launcher_pid: int = int(os.environ.get("XCPC_LAUNCHER_PID") or 0)
        self._launcher_exe: str = os.environ.get("XCPC_LAUNCHER_EXE", "").strip()
        self._launcher_args_raw: str = os.environ.get("XCPC_LAUNCHER_ARGS_JSON", "[]")
        self._exit_marker_path: str = os.environ.get("XCPC_EXIT_MARKER_PATH", "").strip()

        # Hook balloon print completion callback so every printed ticket triggers POST /printed
        self.coordinator.on_balloon_printed = self._on_local_balloon_printed
        # 小票改为服务器渲染的位图（与控制台位图模板一致）；离线时退回本地文本排版
        self.coordinator.receipt_fetcher = self.fetch_receipt_raster

    def fetch_receipt_raster(self, task: Dict[str, Any], is_reprint: bool = False) -> Optional[bytes]:
        """GET /api/v1/balloons/{id}/receipt?format=escpos —— 返回 ESC/POS 光栅字节；失败返回 None。"""
        task_id = str(task.get("id") or "")
        if not task_id or not self.server_url:
            return None
        q = "format=escpos"
        if is_reprint:
            q += "&reprint=1"
        url = f"{self.server_url}/api/v1/balloons/{urllib.parse.quote(task_id, safe='')}/receipt?{q}"
        headers = {"User-Agent": f"xcpc-{self.mode}/2.0"}
        if self.staff_token:
            headers["Authorization"] = f"Bearer {self.staff_token}"
        try:
            req = urllib.request.Request(url, headers=headers, method="GET")
            with urllib.request.urlopen(req, timeout=3.0) as resp:
                ctype = resp.headers.get("Content-Type", "")
                raw = resp.read()
            # 只接受以 ESC @ 开头的光栅数据，防止把错误页当作打印数据
            if "octet-stream" not in ctype or not raw.startswith(b"\x1b@"):
                return None
            return raw
        except Exception as exc:
            self.last_error = f"位图小票获取失败，改用文本排版: {exc}"
            return None

    def fetch_receipt_png(self, task_id: str) -> Optional[bytes]:
        """GET /api/v1/balloons/{id}/receipt?format=png —— 与实际出纸相同模板的位图预览；失败返回 None。"""
        if not task_id or not self.server_url:
            return None
        url = f"{self.server_url}/api/v1/balloons/{urllib.parse.quote(task_id, safe='')}/receipt?format=png"
        headers = {"User-Agent": f"xcpc-{self.mode}/2.0"}
        if self.staff_token:
            headers["Authorization"] = f"Bearer {self.staff_token}"
        try:
            req = urllib.request.Request(url, headers=headers, method="GET")
            with urllib.request.urlopen(req, timeout=3.0) as resp:
                ctype = resp.headers.get("Content-Type", "")
                raw = resp.read()
            if "image/png" not in ctype or not raw.startswith(b"\x89PNG"):
                return None
            return raw
        except Exception:
            return None

    @staticmethod
    def _hash_maintenance_pin(pin: str) -> str:
        return hashlib.sha256(f"xcpc-maint-pin-v1:{pin.strip()}".encode("utf-8")).hexdigest()

    def _cache_maintenance_pin(self, plain_pin: str = "", pin_sha256: str = "", from_ws_push: bool = False) -> None:
        cache_key = "admin_pin:" + json.dumps([self.server_url, self.contest_id])
        ws_sha_key = f"ws_global_pin_sha256:{self.server_url}"
        if plain_pin.strip():
            clean = plain_pin.strip()
            self.coordinator.store.set_config(cache_key, clean)
            if from_ws_push:
                self.coordinator.store.set_config(ws_sha_key, self._hash_maintenance_pin(clean))
        elif len(pin_sha256.strip()) == 64 and from_ws_push:
            self.coordinator.store.set_config(ws_sha_key, pin_sha256.strip().lower())

    def sync_maintenance_pin_meta(self) -> None:
        """Pulls the latest global maintenance password SHA-256 digest from server when connected via WS."""
        if not self.server_url:
            return
        q = f"?contest_id={urllib.parse.quote(self.contest_id, safe='')}" if self.contest_id else ""
        try:
            meta = self._http_json("GET", f"/api/v1/proctor/maintenance-pin-meta{q}", timeout=2.5)
            if isinstance(meta, dict) and isinstance(meta.get("pin_sha256"), str):
                self._cache_maintenance_pin(pin_sha256=meta["pin_sha256"], from_ws_push=True)
        except Exception:
            pass

    def verify_admin_pin(self, entered_pin: str) -> bool:
        """验证全局统一维护口令（服务端已将 /client-admin-pin 统一映射到全局维护密码，并支持 WS 实时推送更新）。"""
        if not self.server_url or not self.contest_id:
            raise MaintenancePinUnavailableError("请先使用对应赛事的打印站启动包连接服务器。")

        candidate = entered_pin.strip()
        cache_key = "admin_pin:" + json.dumps([self.server_url, self.contest_id])
        ws_sha_key = f"ws_global_pin_sha256:{self.server_url}"
        pin = ""
        try:
            data = self._http_json(
                "GET",
                f"/api/v1/contests/{urllib.parse.quote(self.contest_id, safe='')}/client-admin-pin",
                timeout=2.0,
            )
        except urllib.error.HTTPError as exc:
            exc.close()
            if exc.code in (401, 403):
                raise MaintenancePinUnavailableError("打印站凭据缺失、失效或无权访问本赛事，请通过对应赛事的启动包重新启动。") from exc
            if exc.code == 404:
                raise MaintenancePinUnavailableError("服务器未找到当前赛事的维护口令，请核对打印站的服务器和赛事。") from exc
            if exc.code < 500:
                raise MaintenancePinUnavailableError("服务器暂时无法验证维护口令，请稍后重试。") from exc
            pin = self.coordinator.store.get_config(cache_key, "")
        except (urllib.error.URLError, TimeoutError, ConnectionError):
            pin = self.coordinator.store.get_config(cache_key, "")
        except (ValueError, OSError) as exc:
            raise MaintenancePinUnavailableError("读取维护口令失败，请检查打印站与服务器的连接。") from exc
        else:
            pin = data.get("client_admin_pin", "") if isinstance(data, dict) else ""
            pin = pin.strip() if isinstance(pin, str) else ""
            self.coordinator.store.set_config(cache_key, pin)
            if not pin:
                raise MaintenancePinUnavailableError("当前赛事尚未提供维护口令，请核对后台维护密码设置。")
            return hmac.compare_digest(candidate.encode("utf-8"), pin.encode("utf-8"))

        if isinstance(pin, str) and pin:
            return hmac.compare_digest(candidate.encode("utf-8"), pin.encode("utf-8"))

        ws_sha = str(self.coordinator.store.get_config(ws_sha_key, "") or "").strip()
        if len(ws_sha) == 64:
            return hmac.compare_digest(self._hash_maintenance_pin(candidate).encode("ascii"), ws_sha.lower().encode("ascii"))

        raise MaintenancePinUnavailableError("服务器暂时不可用，本机还没有当前赛事的维护口令缓存。")

    def calibrated_now_ms(self) -> int:
        return int(time.time() * 1000 + self.ntp_offset_ms)

    # ------------------------------------------------------------------
    # HTTP Helpers & Time / Bootstrap Sync
    # ------------------------------------------------------------------

    def _http_json(
        self,
        method: str,
        path: str,
        body: Optional[Any] = None,
        timeout: float = 4.0,
    ) -> Any:
        url = f"{self.server_url}{path}" if path.startswith("/") else path
        headers = {
            "Accept": "application/json",
            "User-Agent": f"xcpc-{self.mode}/2.0",
        }
        if self.staff_token:
            headers["Authorization"] = f"Bearer {self.staff_token}"

        raw_data = None
        if body is not None:
            raw_data = json.dumps(body, ensure_ascii=False).encode("utf-8")
            headers["Content-Type"] = "application/json; charset=utf-8"

        req = urllib.request.Request(url, data=raw_data, headers=headers, method=method)
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            txt = resp.read().decode("utf-8", errors="replace")
            return json.loads(txt) if txt.strip() else {}

    def sync_server_time(self) -> Optional[float]:
        """Calls `GET /api/v1/time` to calibrate local clock offset (`ntp_offset_ms`)."""
        try:
            t1_ms = time.time() * 1000.0
            data = self._http_json("GET", "/api/v1/time", timeout=3.0)
            t4_ms = time.time() * 1000.0
            srv_ms = float(data["server_time_ms"])
            midpoint = (t1_ms + t4_ms) / 2.0
            self.ntp_offset_ms = round(srv_ms - midpoint, 2)
            self.http_online = True
            self.coordinator.store.set_config("ntp_offset_ms", self.ntp_offset_ms)
            self._emit_status()
            return self.ntp_offset_ms
        except Exception as exc:
            self.http_online = False
            self.last_error = f"校时离线: {exc}"
            self._emit_status()
            return None

    def bootstrap_from_server(self) -> None:
        """Pulls contest signoff_mode, receipt template, global maintenance PIN hash, and existing tasks."""
        self.sync_server_time()
        self.sync_maintenance_pin_meta()

        # 1. Contest metadata (signoff_mode & pause state)
        try:
            contests = self._http_json("GET", "/api/v1/contests", timeout=3.5)
            if isinstance(contests, list):
                for c in contests:
                    if c.get("id") == self.contest_id:
                        smode = str(c.get("balloon_signoff_mode") or "MANUAL_SIGN")
                        self.signoff_mode = smode
                        self.coordinator.store.set_config("signoff_mode", smode)
                        break
        except Exception:
            pass

        # 2. Receipt Template
        try:
            tpl_dict = self._http_json(
                "GET", f"/api/v1/contests/{self.contest_id}/receipt-template", timeout=3.5
            )
            if isinstance(tpl_dict, dict) and tpl_dict:
                self.coordinator.update_template(tpl_dict)
        except Exception:
            pass

        # 3. Existing balloon tasks or code print jobs
        if self.mode == "balloon_printer":
            try:
                q = f"?room_id={urllib.parse.quote(self.room_id)}" if self.room_id else ""
                tasks = self._http_json(
                    "GET", f"/api/v1/contests/{self.contest_id}/balloons{q}", timeout=4.0
                )
                if isinstance(tasks, list):
                    for t in reversed(tasks):
                        self.coordinator.store.upsert_history_from_server(t, job_kind="balloon")
                        if t.get("status") == "PENDING":
                            self.coordinator.handle_balloon_task(t)
                    self._emit_status()
            except Exception:
                pass
        else:
            try:
                jobs = self._http_json(
                    "GET", f"/api/v1/contests/{self.contest_id}/prints", timeout=4.0
                )
                if isinstance(jobs, list):
                    for j in reversed(jobs):
                        if self.room_id and j.get("room_id") and j.get("room_id") != self.room_id:
                            continue
                        self.coordinator.store.upsert_history_from_server(j, job_kind="code_pdf")
                        if j.get("status") == "QUEUED":
                            self.coordinator.handle_code_pdf_task(j)
                    self._emit_status()
            except Exception:
                pass

    # ------------------------------------------------------------------
    # Server Action Callbacks (`/printed`, `/pause`, `/receipt-template`, `/reprint`)
    # ------------------------------------------------------------------

    def _on_local_balloon_printed(self, task_id: str, _task: Dict[str, Any]) -> None:
        self.coordinator.store.add_pending_callback(task_id)
        threading.Thread(
            target=self.flush_printed_callbacks, daemon=True, name="xcpc-printed-cb"
        ).start()

    def flush_printed_callbacks(self) -> int:
        """Calls `POST /api/v1/balloons/{id}/printed` for every locally printed ticket."""
        confirmed = 0
        for tid in self.coordinator.store.list_pending_callbacks():
            try:
                updated = self._http_json("POST", f"/api/v1/balloons/{tid}/printed", body={}, timeout=3.5)
                self.coordinator.store.remove_pending_callback(tid)
                if isinstance(updated, dict) and updated.get("id"):
                    self.coordinator.store.upsert_history_from_server(updated, job_kind="balloon")
                    if updated.get("status") == "DELIVERED":
                        self.signoff_mode = "AUTO_SIGN_ON_PRINT"
                confirmed += 1
            except urllib.error.HTTPError as he:
                if he.code in (400, 404):
                    # Task doesn't exist on server (e.g. local offline demo ticket) -> drop from retry queue
                    self.coordinator.store.remove_pending_callback(tid)
            except Exception:
                break
        if confirmed > 0:
            self._emit_status()
        return confirmed

    def push_template_to_server(self, tpl_dict: Dict[str, Any]) -> bool:
        self.coordinator.update_template(tpl_dict)
        try:
            self._http_json(
                "PUT",
                f"/api/v1/contests/{self.contest_id}/receipt-template",
                body=tpl_dict,
                timeout=4.0,
            )
            return True
        except Exception as exc:
            self.last_error = f"模板已存本地 (服务端未同步: {exc})"
            self._emit_status()
            return False

    def push_pause_to_server(self, paused: bool) -> int:
        flushed = self.coordinator.set_paused(paused)
        try:
            self._http_json(
                "POST",
                f"/api/v1/contests/{self.contest_id}/balloons/pause",
                body={"room_id": self.room_id, "paused": paused},
                timeout=3.5,
            )
        except Exception:
            pass
        self.send_telemetry_now()
        return flushed

    def mark_balloon_delivered(self, task_id_or_scan: str) -> Dict[str, Any]:
        """Marks a balloon task as delivered (`POST /api/v1/balloons/{id}/delivered`), updating local history."""
        key = task_id_or_scan.strip()
        if not key:
            raise ValueError("请输入或扫描气球单号")
        # Support scanning QR payload `XCPC1:BAL:<task_id>:...` or short suffix
        if ":BAL:" in key:
            parts = key.split(":")
            if len(parts) >= 3:
                key = parts[2]
        rows = self.coordinator.store.list_history(limit=500)
        matched_id = key
        matched_row: Optional[Dict[str, Any]] = None
        for r in rows:
            rid = str(r.get("id") or r.get("task_id") or "")
            scode = str(r.get("scan_code") or "")
            if rid == key or (len(key) >= 6 and rid.endswith(key)) or (scode and scode == key):
                matched_id = rid
                matched_row = r
                break

        updated = self._http_json(
            "POST",
            f"/api/v1/balloons/{urllib.parse.quote(matched_id, safe='')}/delivered",
            body={},
            timeout=4.0,
        )
        if isinstance(updated, dict) and updated.get("id"):
            self.coordinator.store.upsert_history_from_server(updated, job_kind="balloon")
        elif matched_row is not None:
            matched_row["status"] = "DELIVERED"
            self.coordinator.store.upsert_history_from_server(matched_row, job_kind="balloon")
        self._emit_status()
        return updated if isinstance(updated, dict) else {"id": matched_id, "status": "DELIVERED"}

    def mark_graceful_exit(self) -> None:
        """Writes `graceful_exit.flag` so `xcpc-launcher.exe` terminates synchronously (#22)."""
        self._graceful_exit = True
        if self._exit_marker_path:
            try:
                os.makedirs(os.path.dirname(self._exit_marker_path), exist_ok=True)
                with open(self._exit_marker_path, "w", encoding="utf-8") as fp:
                    fp.write(f"graceful_exit:{int(time.time())}\n")
            except Exception:
                pass
        self.stop()

    @staticmethod
    def _is_pid_alive(pid: int) -> bool:
        if pid <= 0:
            return False
        if os.name == "nt":
            try:
                import ctypes

                PROCESS_QUERY_LIMITED_INFORMATION = 0x1000
                STILL_ACTIVE = 259
                kernel32 = ctypes.windll.kernel32  # type: ignore[attr-defined]
                handle = kernel32.OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, 0, int(pid))
                if not handle:
                    return False
                code = ctypes.c_ulong(0)
                ok = kernel32.GetExitCodeProcess(handle, ctypes.byref(code))
                kernel32.CloseHandle(handle)
                return bool(ok) and code.value == STILL_ACTIVE
            except Exception:
                return False
        try:
            os.kill(pid, 0)
            return True
        except OSError:
            return False

    def _reverse_watchdog_loop(self) -> None:
        """Monitors `XCPC_LAUNCHER_PID`; if launcher is killed while client is running normally, revives it (#22)."""
        if self._launcher_pid <= 0 or not self._launcher_exe or not os.path.exists(self._launcher_exe):
            return
        while not self._stop_event.wait(2.0):
            if self._graceful_exit:
                return
            if not self._is_pid_alive(self._launcher_pid):
                if self._graceful_exit:
                    return
                try:
                    base_args = json.loads(self._launcher_args_raw)
                    if not isinstance(base_args, list):
                        base_args = []
                except Exception:
                    base_args = []
                cmd = [str(self._launcher_exe)] + [str(a) for a in base_args] + ["--attach-child-pid", str(os.getpid())]
                creationflags = 0x08000000 if os.name == "nt" else 0
                try:
                    proc = subprocess.Popen(cmd, creationflags=creationflags)
                    self._launcher_pid = proc.pid
                except Exception:
                    pass

    def request_reprint(self, task_id: str) -> str:
        """Triggers server `/api/v1/balloons/{id}/reprint` if online; always guarantees immediate local reprint!"""
        res = self.coordinator.reprint_by_task_id(task_id)
        try:
            self._http_json("POST", f"/api/v1/balloons/{task_id}/reprint", body={}, timeout=3.0)
        except Exception:
            pass
        return res

    # ------------------------------------------------------------------
    # WebSocket Control Plane (`/api/v1/control/ws`)
    # ------------------------------------------------------------------

    def build_ws_url(self) -> str:
        parsed = urllib.parse.urlparse(self.server_url)
        ws_scheme = "wss" if parsed.scheme.lower() == "https" else "ws"
        qs = urllib.parse.urlencode(
            {
                "client_id": self.client_id,
                "client_type": self.mode,
                "room_id": self.room_id,
                "contest_id": self.contest_id,
            }
        )
        return f"{ws_scheme}://{parsed.netloc}/api/v1/control/ws?{qs}"

    def build_telemetry_payload(self) -> Dict[str, Any]:
        ip_addr, subnet = detect_local_ip_and_subnet(self.server_url)
        tele_inner = {
            "online": True,
            "mode": self.mode,
            "paused": self.coordinator.paused,
            "paper_out": self.coordinator.paper_out,
            "pending_queue_count": self.coordinator.store.pending_count(),
            "backend": self.coordinator.escpos.backend_kind,
            "ntp_offset_ms": self.ntp_offset_ms,
            "signoff_mode": self.signoff_mode,
        }
        return {
            "client_id": self.client_id,
            "client_type": self.mode,
            "name": f"{'气球小票机' if self.mode == 'balloon_printer' else '代码激光打印端'} ({self.room_id or '全场'})",
            "machine_fp": self.machine_fp,
            "subnet_cidr": subnet,
            "ip_addr": ip_addr,
            "room_id": self.room_id,
            "contest_id": self.contest_id,
            "version": "2.0.0",
            "telemetry": tele_inner,
        }

    def send_telemetry_now(self) -> None:
        ws = self._ws
        if ws is None or not self.ws_connected:
            return
        try:
            ws.send_json(
                {
                    "ver": 1,
                    "msg_id": f"tele_{int(time.time() * 1000)}",
                    "kind": "TELEMETRY",
                    "payload": self.build_telemetry_payload(),
                    "ts": self.calibrated_now_ms(),
                }
            )
        except Exception:
            pass

    def handle_command_frame(self, frame: Dict[str, Any]) -> Optional[Dict[str, Any]]:
        """Processes a single `CMD` frame from `/api/v1/control/ws` and returns the `ACK` frame dict."""
        if frame.get("kind") != "CMD":
            return None

        msg_id = str(frame.get("msg_id") or "")
        action = str(frame.get("action") or "").upper()
        payload = frame.get("payload")
        if isinstance(payload, str):
            try:
                payload = json.loads(payload)
            except Exception:
                payload = {}
        if not isinstance(payload, dict):
            payload = {}

        ack_payload: Dict[str, Any] = {"ok": True, "action": action, "client_id": self.client_id}
        try:
            if action == "PRINT_BALLOON_TICKET":
                outcome = self.coordinator.handle_balloon_task(payload)
                ack_payload["outcome"] = outcome
                ack_payload["task_id"] = payload.get("id", "")
            elif action == "UPDATE_RECEIPT_TEMPLATE":
                tpl = self.coordinator.update_template(payload)
                ack_payload["paper_width_mm"] = tpl.paper_width_mm
            elif action == "SET_AUDIO_MUTE":
                muted = bool(payload.get("muted", False))
                if getattr(self.coordinator, "audio_announcer", None) is not None:
                    self.coordinator.audio_announcer.set_muted(muted)
                ack_payload["muted"] = muted
            elif action in ("SET_PAUSE", "PAUSE_BALLOON_PRINT"):
                paused_val = bool(payload.get("paused", True))
                flushed = self.coordinator.set_paused(paused_val)
                ack_payload["paused"] = paused_val
                ack_payload["flushed"] = flushed
            elif action == "PRINT_CODE_PDF":
                outcome = self.coordinator.handle_code_pdf_task(payload)
                ack_payload["outcome"] = outcome
                ack_payload["job_id"] = payload.get("id", "")
            elif action == "UPDATE_MAINTENANCE_PIN":
                plain_pin = str(payload.get("client_admin_pin") or "")
                pin_sha = str(payload.get("pin_sha256") or "")
                self._cache_maintenance_pin(plain_pin=plain_pin, pin_sha256=pin_sha, from_ws_push=True)
                ack_payload["pin_synced"] = True
            else:
                ack_payload["ignored"] = True
        except Exception as exc:
            ack_payload["ok"] = False
            ack_payload["error"] = str(exc)
            self.last_error = f"指令 {action} 执行异常: {exc}"

        self._emit_status()
        return {
            "ver": 1,
            "msg_id": msg_id,
            "kind": "ACK",
            "action": action,
            "payload": ack_payload,
            "ts": self.calibrated_now_ms(),
        }

    def start_background(self) -> None:
        self._stop_event.clear()
        t_ws = threading.Thread(target=self._ws_loop, daemon=True, name="xcpc-control-ws")
        t_hb = threading.Thread(target=self._telemetry_loop, daemon=True, name="xcpc-telemetry")
        self._bg_threads = [t_ws, t_hb]
        t_ws.start()
        t_hb.start()
        if self._launcher_pid > 0 and self._launcher_exe:
            t_wd = threading.Thread(target=self._reverse_watchdog_loop, daemon=True, name="xcpc-rev-watchdog")
            self._bg_threads.append(t_wd)
            t_wd.start()

    def stop(self) -> None:
        self._stop_event.set()
        if self._ws is not None:
            self._ws.close(graceful=True)

    def apply_connection(self, server_url: str, contest_id: str, room_id: str) -> None:
        """设置页修改服务器 / 赛事 / 机房后调用：更新参数并断开当前连接，由重连循环用新地址重连。"""
        self.server_url = (server_url or self.server_url).rstrip("/")
        self.contest_id = contest_id or self.contest_id
        self.room_id = room_id
        ws = self._ws
        if ws is not None:
            try:
                ws.close()
            except Exception:
                pass

    def _ws_loop(self) -> None:
        self.bootstrap_from_server()
        backoff = 0.5
        last_connected_drop_at = 0.0
        while not self._stop_event.is_set():
            ws = StdlibWebSocketClient(self.build_ws_url(), timeout=8.0)
            try:
                ws.connect()
                self._ws = ws
                self.ws_connected = True
                self.http_online = True
                self.last_error = ""
                backoff = 0.5
                last_connected_drop_at = 0.0
                self._emit_status()

                # Send initial HELLO frame required by `server/internal/control/control_hub.go`
                ws.send_json(
                    {
                        "ver": 1,
                        "msg_id": f"hello_{int(time.time() * 1000)}",
                        "kind": "HELLO",
                        "payload": self.build_telemetry_payload(),
                        "ts": self.calibrated_now_ms(),
                    }
                )
                self.flush_printed_callbacks()

                while not self._stop_event.is_set():
                    raw_msg = ws.recv_text()
                    frame = json.loads(raw_msg)
                    ack = self.handle_command_frame(frame)
                    if ack is not None:
                        ws.send_json(ack)
            except Exception as exc:
                now_ts = time.monotonic()
                if self.ws_connected and last_connected_drop_at == 0.0:
                    last_connected_drop_at = now_ts
                self._ws = None
                self.last_error = str(exc)
                ws.close()
                # Debounce brief packet-loss reconnects (< 3.5s) before flipping UI badge offline
                if last_connected_drop_at == 0.0 or (now_ts - last_connected_drop_at) >= 3.5 or self._stop_event.is_set():
                    self.ws_connected = False
                    self._emit_status()
                wait_sec = max(0.3, backoff * (0.82 + random.random() * 0.36))
                if self._stop_event.wait(wait_sec):
                    self.ws_connected = False
                    break
                if last_connected_drop_at > 0.0 and (time.monotonic() - last_connected_drop_at) >= 3.5 and self.ws_connected:
                    self.ws_connected = False
                    self._emit_status()
                backoff = min(backoff * 1.7, 10.0)

    def _telemetry_loop(self) -> None:
        ticks = 0
        while not self._stop_event.wait(12.0):
            ticks += 1
            if self.ws_connected:
                self.send_telemetry_now()
                self.flush_printed_callbacks()
            if ticks % 5 == 0:
                self.sync_server_time()
                self.sync_maintenance_pin_meta()

    def _emit_status(self) -> None:
        if self.on_status_change:
            try:
                self.on_status_change()
            except Exception:
                pass
