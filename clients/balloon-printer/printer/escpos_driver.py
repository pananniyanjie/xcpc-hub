"""Native ESC/POS byte-stream builder and multi-backend thermal receipt dispatcher.

Zero mandatory third-party dependencies (100% Python stdlib), with automatic dynamic
support for optional `pywin32` (`win32print`), `pyserial`, and `python-escpos`.
"""

from __future__ import annotations

import os
import socket
import threading
import time
from dataclasses import dataclass, field
from typing import Any, Dict, List, Optional, Tuple


# Standard ESC/POS Command Constants
ESC_INIT = b"\x1b\x40"              # ESC @ : Initialize printer
FS_CHINESE_ON = b"\x1c\x26"         # FS &  : Select Kanji/GB18030 character mode
ESC_ALIGN_LEFT = b"\x1b\x61\x00"    # ESC a 0
ESC_ALIGN_CENTER = b"\x1b\x61\x01"  # ESC a 1
ESC_ALIGN_RIGHT = b"\x1b\x61\x02"   # ESC a 2
ESC_BOLD_ON = b"\x1b\x45\x01"       # ESC E 1
ESC_BOLD_OFF = b"\x1b\x45\x00"      # ESC E 0
GS_INVERSE_ON = b"\x1d\x42\x01"     # GS B 1 : White-on-black reverse printing ON
GS_INVERSE_OFF = b"\x1d\x42\x00"    # GS B 0 : White-on-black reverse printing OFF
GS_CUT_PARTIAL = b"\x1d\x56\x42\x10"  # GS V 66 16 : Feed paper & partial cut


class PrinterBackendError(RuntimeError):
    """Raised when a physical or virtual printer backend fails to deliver bytes."""


class EscPosBuilder:
    """Fluent builder producing standard ESC/POS byte streams."""

    def __init__(self, encoding: str = "gb18030") -> None:
        self.encoding = encoding
        self._buf = bytearray()

    def init_printer(self) -> "EscPosBuilder":
        self._buf.extend(ESC_INIT)
        self._buf.extend(FS_CHINESE_ON)
        return self

    def align(self, mode: str = "left") -> "EscPosBuilder":
        m = mode.lower()
        if m == "center":
            self._buf.extend(ESC_ALIGN_CENTER)
        elif m == "right":
            self._buf.extend(ESC_ALIGN_RIGHT)
        else:
            self._buf.extend(ESC_ALIGN_LEFT)
        return self

    def bold(self, enabled: bool = True) -> "EscPosBuilder":
        self._buf.extend(ESC_BOLD_ON if enabled else ESC_BOLD_OFF)
        return self

    def scale(self, width_mul: int = 1, height_mul: int = 1) -> "EscPosBuilder":
        """Sets character magnification via `GS ! n` (1x..8x)."""
        w = max(1, min(8, int(width_mul))) - 1
        h = max(1, min(8, int(height_mul))) - 1
        n = (w << 4) | h
        self._buf.extend(b"\x1d\x21" + bytes([n]))
        return self

    def inverse(self, enabled: bool = True) -> "EscPosBuilder":
        """Toggles white-on-black reverse printing (`GS B n`)."""
        self._buf.extend(GS_INVERSE_ON if enabled else GS_INVERSE_OFF)
        return self

    def text(self, content: str) -> "EscPosBuilder":
        self._buf.extend(content.encode(self.encoding, errors="replace"))
        return self

    def line(self, content: str = "") -> "EscPosBuilder":
        if content:
            self.text(content)
        self._buf.extend(b"\n")
        return self

    def inverse_badge_line(self, label: str, scale_wh: int = 2) -> "EscPosBuilder":
        """Prints a centered, bold, white-on-black badge banner (e.g. First Blood or Reprint)."""
        self.align("center")
        self.bold(True)
        self.scale(scale_wh, scale_wh)
        self.inverse(True)
        self.text(f" {label} ")
        self.inverse(False)
        self.scale(1, 1)
        self.bold(False)
        self._buf.extend(b"\n")
        return self

    def divider(self, paper_width_mm: int = 58, char: str = "-") -> "EscPosBuilder":
        cols = 48 if int(paper_width_mm) >= 80 else 32
        self.align("left")
        self.scale(1, 1)
        self.line((char[0] if char else "-") * cols)
        return self

    def qrcode(self, data: str, module_size: int = 6, ecc: str = "M") -> "EscPosBuilder":
        """Emits native hardware QR Code commands (`GS ( k` functions 165, 167, 169, 180, 181)."""
        if not data:
            return self
        raw = data.encode("utf-8")
        size_byte = max(3, min(12, int(module_size)))
        ecc_map = {"L": 48, "M": 49, "Q": 50, "H": 51}
        ecc_byte = ecc_map.get(ecc.upper(), 49)

        self.align("center")
        # 1. Select QR model 2: GS ( k 04 00 31 41 32 00
        self._buf.extend(b"\x1d\x28\x6b\x04\x00\x31\x41\x32\x00")
        # 2. Set module size: GS ( k 03 00 31 43 <n>
        self._buf.extend(b"\x1d\x28\x6b\x03\x00\x31\x43" + bytes([size_byte]))
        # 3. Set error correction level: GS ( k 03 00 31 45 <ecc>
        self._buf.extend(b"\x1d\x28\x6b\x03\x00\x31\x45" + bytes([ecc_byte]))
        # 4. Store QR data into symbol storage: GS ( k pL pH 31 50 30 <data>
        store_len = len(raw) + 3
        p_l = store_len & 0xFF
        p_h = (store_len >> 8) & 0xFF
        self._buf.extend(b"\x1d\x28\x6b" + bytes([p_l, p_h, 0x31, 0x50, 0x30]) + raw)
        # 5. Print stored QR symbol: GS ( k 03 00 31 51 30
        self._buf.extend(b"\x1d\x28\x6b\x03\x00\x31\x51\x30")
        self._buf.extend(b"\n")
        return self

    def barcode_code128(self, code_text: str, height: int = 60, width: int = 2) -> "EscPosBuilder":
        """Emits native hardware Code128 barcode (`GS k 73 n {B<ascii>`)."""
        clean = "".join(ch for ch in code_text if 32 <= ord(ch) <= 126)[:32]
        if not clean:
            return self
        payload = b"{B" + clean.encode("ascii")
        self.align("center")
        # HRI character print position below barcode: GS H 2
        self._buf.extend(b"\x1d\x48\x02")
        # Barcode height: GS h <height>
        self._buf.extend(b"\x1d\x68" + bytes([max(24, min(160, int(height)))]))
        # Barcode module width: GS w <width>
        self._buf.extend(b"\x1d\x77" + bytes([max(2, min(4, int(width)))]))
        # Print Code128 (m=73): GS k 73 <len> <payload>
        self._buf.extend(b"\x1d\x6b\x49" + bytes([len(payload)]) + payload)
        self._buf.extend(b"\n")
        return self

    def feed_and_cut(self, extra_lines: int = 2) -> "EscPosBuilder":
        if extra_lines > 0:
            self._buf.extend(b"\n" * int(extra_lines))
        self._buf.extend(GS_CUT_PARTIAL)
        return self

    def build(self) -> bytes:
        return bytes(self._buf)


def build_balloon_escpos_bytes(task: Dict[str, Any], template: Dict[str, Any]) -> bytes:
    """Renders a balloon delivery task + template dictionary into a complete ESC/POS byte stream."""
    paper_width = int(template.get("paper_width_mm", 58) or 58)
    seat_scale = max(1, min(4, int(template.get("seat_font_scale", 2) or 2)))
    header_title = str(template.get("header_title") or "XCPC 气球派发单")
    sub_title = str(template.get("sub_title") or "")
    show_org_team = bool(template.get("show_org_and_team", True))
    show_fb = bool(template.get("show_first_blood", True))
    show_qr = bool(template.get("show_qrcode", True))
    show_bar = bool(template.get("show_barcode", True))
    footer_text = str(template.get("footer_text") or "")

    is_reprint = bool(task.get("is_reprint")) or int(task.get("reprint_count") or 0) > 0
    is_first_blood = bool(task.get("is_first_blood"))
    room_name = str(task.get("room_name") or task.get("room_id") or "主赛场")
    seat_code = str(task.get("seat_code") or "UNASSIGNED")
    prob_label = str(task.get("problem_label") or task.get("problem_id") or "?")
    color_name = str(task.get("color_name") or "标准色")
    rgb_hex = str(task.get("rgb") or "")
    team_id = str(task.get("team_id") or "")
    team_name = str(task.get("team_name") or "")
    org_name = str(task.get("organization") or "")
    task_id = str(task.get("id") or "bal_demo")
    scan_code = str(task.get("scan_code") or f"XCPC1:BAL:DEMO:{task_id}:0:NOSIG")
    created_at = str(task.get("created_at") or time.strftime("%Y-%m-%d %H:%M:%S"))

    b = EscPosBuilder()
    b.init_printer()

    # 1. Reprint & First-Blood high-visibility inverse badges
    if is_reprint:
        reprint_cnt = int(task.get("reprint_count") or 1)
        b.inverse_badge_line(f"【重打票 #{reprint_cnt}】", scale_wh=2)

    if show_fb and is_first_blood:
        b.inverse_badge_line("★ 全场首杀 ★", scale_wh=2)

    # 2. Header & Subtitle
    b.align("center").bold(True).scale(2, 2).line(header_title)
    b.scale(1, 1).bold(False)
    if sub_title:
        b.align("center").line(sub_title)
    b.divider(paper_width, "=")

    # 3. Prominent Room & Seat Number (GS ! double/triple height & width)
    b.align("center").bold(True).scale(seat_scale, seat_scale)
    b.line(f"{room_name}  {seat_code}")
    b.scale(1, 1).bold(False)
    b.divider(paper_width, "-")

    # 4. Problem & Balloon Color
    b.align("left").bold(True).scale(2, 2)
    b.line(f"题号: {prob_label}  [{color_name}]")
    b.scale(1, 1).bold(False)
    if rgb_hex:
        b.line(f"色值参考: {rgb_hex}")

    # 5. Organization & Team Details
    if show_org_team:
        if org_name:
            b.line(f"学校/单位: {org_name}")
        team_line = f"{team_id} {team_name}".strip()
        if team_line:
            b.line(f"参赛队伍: {team_line}")

    b.line(f"单据编号: {task_id}")
    b.line(f"出单时间: {created_at}")
    b.divider(paper_width, "-")

    # 6. Native Hardware QR Code (`BAL` anti-counterfeit / scan-to-deliver token)
    if show_qr and scan_code:
        qr_mod = 7 if paper_width >= 80 else 6
        b.qrcode(scan_code, module_size=qr_mod, ecc="M")

    # 7. Native Code128 1D Barcode (compact task ID for 1D laser gun)
    if show_bar and task_id:
        b.barcode_code128(task_id, height=56, width=2)

    # 8. Footer & Partial Cut
    if footer_text:
        b.align("center").line(footer_text)
    b.feed_and_cut(extra_lines=3)
    return b.build()


def build_self_test_escpos_bytes(paper_width_mm: int = 58, client_id: str = "printer_test") -> bytes:
    sample_task = {
        "id": "bal_selftest01",
        "room_name": "机房 302",
        "seat_code": "A-01",
        "problem_label": "A",
        "color_name": "正红 (测试页)",
        "rgb": "#EF4444",
        "organization": "XCPC 数字化赛务组",
        "team_id": "T001",
        "team_name": f"打印自检终端 ({client_id})",
        "is_first_blood": True,
        "is_reprint": False,
        "scan_code": f"XCPC1:BAL:SELFTEST:{client_id}:0:TEST",
        "created_at": time.strftime("%Y-%m-%d %H:%M:%S"),
    }
    tpl = {
        "header_title": "XCPC 热敏打印机自检页",
        "sub_title": f"纸宽规格: {paper_width_mm}mm | ESC/POS 指令集正常",
        "paper_width_mm": paper_width_mm,
        "seat_font_scale": 2,
        "show_org_and_team": True,
        "show_first_blood": True,
        "show_qrcode": True,
        "show_barcode": True,
        "footer_text": "中文编码 / 倍高倍宽 / 反白 / 二维码 / 条码 / 切刀 测试完成",
    }
    return build_balloon_escpos_bytes(sample_task, tpl)


# ============================================================================
# Output Backends (TCP 9100 / Win32 Raw Spooler / Serial & Device / Memory)
# ============================================================================


@dataclass
class CapturedPrintJob:
    timestamp: float
    backend: str
    target: str
    raw_bytes: bytes
    meta: Dict[str, Any] = field(default_factory=dict)


class BaseEscPosBackend:
    name: str = "base"

    def send(self, raw_bytes: bytes, meta: Optional[Dict[str, Any]] = None) -> None:
        raise NotImplementedError


class Tcp9100Backend(BaseEscPosBackend):
    """Direct raw socket output to network ESC/POS printers (default port 9100)."""

    name = "tcp9100"

    def __init__(self, target: str = "127.0.0.1:9100", timeout: float = 4.0) -> None:
        self.target = target
        self.timeout = timeout

    @staticmethod
    def parse_host_port(target: str) -> Tuple[str, int]:
        raw = (target or "127.0.0.1:9100").strip()
        if ":" in raw:
            host, port_s = raw.rsplit(":", 1)
            return host.strip() or "127.0.0.1", int(port_s)
        return raw, 9100

    def send(self, raw_bytes: bytes, meta: Optional[Dict[str, Any]] = None) -> None:
        host, port = self.parse_host_port(self.target)
        try:
            with socket.create_connection((host, port), timeout=self.timeout) as sock:
                sock.sendall(raw_bytes)
        except OSError as exc:
            raise PrinterBackendError(f"TCP 9100 连接/发送失败 ({host}:{port}): {exc}") from exc


class Win32RawSpoolerBackend(BaseEscPosBackend):
    """Windows Raw Print Spooler backend (`win32print` dynamic probe with ctypes fallback)."""

    name = "win32raw"

    def __init__(self, printer_name: str = "") -> None:
        self.printer_name = printer_name

    @staticmethod
    def list_printers() -> List[str]:
        try:
            import win32print  # type: ignore

            flags = win32print.PRINTER_ENUM_LOCAL | win32print.PRINTER_ENUM_CONNECTIONS
            return [p[2] for p in win32print.EnumPrinters(flags)]
        except Exception:
            return []

    def send(self, raw_bytes: bytes, meta: Optional[Dict[str, Any]] = None) -> None:
        doc_name = (meta or {}).get("doc_name") or "XCPC Balloon Receipt"
        # 1. Prefer pywin32 `win32print` if installed
        try:
            import win32print  # type: ignore

            target_name = self.printer_name or win32print.GetDefaultPrinter()
            h_printer = win32print.OpenPrinter(target_name)
            try:
                win32print.StartDocPrinter(h_printer, 1, (str(doc_name), None, "RAW"))
                try:
                    win32print.StartPagePrinter(h_printer)
                    win32print.WritePrinter(h_printer, raw_bytes)
                    win32print.EndPagePrinter(h_printer)
                finally:
                    win32print.EndDocPrinter(h_printer)
            finally:
                win32print.ClosePrinter(h_printer)
            return
        except ImportError:
            pass
        except Exception as exc:
            raise PrinterBackendError(f"Win32 Raw Spooler 打印失败: {exc}") from exc

        # 2. Pure-stdlib ctypes `winspool.drv` fallback on Windows when pywin32 is absent
        if os.name != "nt":
            raise PrinterBackendError("当前非 Windows 系统且未安装 win32print，无法使用 Win32 Raw 后端")

        self._send_via_ctypes_winspool(raw_bytes, str(doc_name))

    def _send_via_ctypes_winspool(self, raw_bytes: bytes, doc_name: str) -> None:
        import ctypes
        from ctypes import wintypes

        winspool = ctypes.WinDLL("winspool.drv", use_last_error=True)

        class DOC_INFO_1W(ctypes.Structure):
            _fields_ = [
                ("pDocName", wintypes.LPWSTR),
                ("pOutputFile", wintypes.LPWSTR),
                ("pDatatype", wintypes.LPWSTR),
            ]

        printer_name = self.printer_name
        if not printer_name:
            buf_len = wintypes.DWORD(260)
            buf = ctypes.create_unicode_buffer(260)
            if winspool.GetDefaultPrinterW(buf, ctypes.byref(buf_len)):
                printer_name = buf.value
            else:
                raise PrinterBackendError("未指定打印机名称且未找到系统默认打印机")

        h_printer = wintypes.HANDLE()
        if not winspool.OpenPrinterW(printer_name, ctypes.byref(h_printer), None):
            raise PrinterBackendError(f"无法打开 Windows 打印机 '{printer_name}' (err={ctypes.get_last_error()})")

        try:
            doc_info = DOC_INFO_1W(doc_name, None, "RAW")
            job_id = winspool.StartDocPrinterW(h_printer, 1, ctypes.byref(doc_info))
            if job_id == 0:
                raise PrinterBackendError(f"StartDocPrinterW 失败 (err={ctypes.get_last_error()})")
            try:
                winspool.StartPagePrinter(h_printer)
                written = wintypes.DWORD(0)
                ok = winspool.WritePrinter(
                    h_printer,
                    ctypes.c_char_p(raw_bytes),
                    wintypes.DWORD(len(raw_bytes)),
                    ctypes.byref(written),
                )
                winspool.EndPagePrinter(h_printer)
                if not ok:
                    raise PrinterBackendError(f"WritePrinter 失败 (err={ctypes.get_last_error()})")
            finally:
                winspool.EndDocPrinter(h_printer)
        finally:
            winspool.ClosePrinter(h_printer)


class SerialOrDeviceBackend(BaseEscPosBackend):
    """Outputs ESC/POS bytes to a serial COM port (`pyserial` optional) or device/file path."""

    name = "serial"

    def __init__(self, device_path: str = "COM3", baudrate: int = 9600) -> None:
        self.device_path = device_path
        self.baudrate = baudrate

    def send(self, raw_bytes: bytes, meta: Optional[Dict[str, Any]] = None) -> None:
        # Try pyserial if target looks like COMx / ttyUSBx and pyserial is installed
        upper = self.device_path.upper()
        if upper.startswith("COM") or "/dev/tty" in self.device_path:
            try:
                import serial  # type: ignore

                with serial.Serial(self.device_path, self.baudrate, timeout=3) as ser:
                    ser.write(raw_bytes)
                    ser.flush()
                return
            except ImportError:
                pass
            except Exception as exc:
                raise PrinterBackendError(f"串口输出失败 ({self.device_path}): {exc}") from exc

        # Direct binary write to device node (e.g. \\.\USB001, /dev/usb/lp0, or capture file)
        try:
            with open(self.device_path, "wb") as fp:
                fp.write(raw_bytes)
                fp.flush()
        except OSError as exc:
            raise PrinterBackendError(f"设备/文件输出失败 ({self.device_path}): {exc}") from exc


class MemoryCaptureBackend(BaseEscPosBackend):
    """In-memory capture backend for unit testing, dry-run debugging, and live byte inspection."""

    name = "memory"

    def __init__(self, max_history: int = 200) -> None:
        self.max_history = max_history
        self._lock = threading.Lock()
        self.jobs: List[CapturedPrintJob] = []

    def send(self, raw_bytes: bytes, meta: Optional[Dict[str, Any]] = None) -> None:
        with self._lock:
            self.jobs.append(
                CapturedPrintJob(
                    timestamp=time.time(),
                    backend=self.name,
                    target="memory://buffer",
                    raw_bytes=bytes(raw_bytes),
                    meta=dict(meta or {}),
                )
            )
            if len(self.jobs) > self.max_history:
                self.jobs = self.jobs[-self.max_history :]

    def clear(self) -> None:
        with self._lock:
            self.jobs.clear()

    def last_bytes(self) -> Optional[bytes]:
        with self._lock:
            return self.jobs[-1].raw_bytes if self.jobs else None


class EscPosDispatcher:
    """Unified dispatcher managing active ESC/POS backend + always-on debug ring buffer."""

    def __init__(self, backend_kind: str = "memory", target: str = "") -> None:
        self.memory_tap = MemoryCaptureBackend()
        self.backend_kind = backend_kind
        self.target = target
        self._backend = self._create_backend(backend_kind, target)

    def configure(self, backend_kind: str, target: str = "") -> None:
        self.backend_kind = backend_kind
        self.target = target
        self._backend = self._create_backend(backend_kind, target)

    @staticmethod
    def _create_backend(kind: str, target: str) -> BaseEscPosBackend:
        k = (kind or "memory").strip().lower()
        if k in ("tcp", "tcp9100", "9100", "network"):
            return Tcp9100Backend(target or "127.0.0.1:9100")
        if k in ("win32", "win32raw", "spooler"):
            return Win32RawSpoolerBackend(target)
        if k in ("serial", "com", "device", "file"):
            return SerialOrDeviceBackend(target or "COM3")
        return MemoryCaptureBackend()

    def dispatch_bytes(self, raw_bytes: bytes, meta: Optional[Dict[str, Any]] = None) -> None:
        # Always mirror into memory_tap so GUI & diagnostics can inspect the exact bytes emitted
        self.memory_tap.send(raw_bytes, meta=meta)
        if not isinstance(self._backend, MemoryCaptureBackend):
            self._backend.send(raw_bytes, meta=meta)

    def print_balloon_ticket(
        self, task: Dict[str, Any], template: Dict[str, Any], raster: Optional[bytes] = None
    ) -> bytes:
        """打印气球小票。raster 为服务器按位图模板渲染好的 ESC/POS 光栅指令（GS v 0），
        有则原样输出（所见即所得）；没有（离线或服务器旧版本）时退回本地文本排版。"""
        raw = raster if raster else build_balloon_escpos_bytes(task, template)
        self.dispatch_bytes(
            raw,
            meta={
                "doc_name": f"XCPC Balloon {task.get('id', '')}",
                "task_id": task.get("id", ""),
                "seat_code": task.get("seat_code", ""),
                "mode": "raster" if raster else "text",
            },
        )
        return raw
