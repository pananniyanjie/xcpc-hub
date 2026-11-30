"""58mm / 80mm Editable Receipt Template Model, Text Formatter, and Visual Matrix Generator."""

from __future__ import annotations

import hashlib
import json
from dataclasses import asdict, dataclass
from typing import Any, Dict, List


@dataclass
class ReceiptTemplate:
    header_title: str = "XCPC 气球派发单"
    sub_title: str = "请核对机房与座位号准确派送"
    paper_width_mm: int = 58
    seat_font_scale: int = 2
    show_org_and_team: bool = True
    show_first_blood: bool = True
    show_qrcode: bool = True
    show_barcode: bool = True
    footer_text: str = "扫码即可核销送达 / 卡纸重打 / 寻座导航"

    @classmethod
    def from_dict(cls, data: Dict[str, Any]) -> "ReceiptTemplate":
        if not isinstance(data, dict):
            return cls()
        pw = int(data.get("paper_width_mm", 58) or 58)
        pw = 80 if pw >= 72 else 58
        scale = max(1, min(4, int(data.get("seat_font_scale", 2) or 2)))
        return cls(
            header_title=str(data.get("header_title", cls.header_title)),
            sub_title=str(data.get("sub_title", cls.sub_title)),
            paper_width_mm=pw,
            seat_font_scale=scale,
            show_org_and_team=bool(data.get("show_org_and_team", True)),
            show_first_blood=bool(data.get("show_first_blood", True)),
            show_qrcode=bool(data.get("show_qrcode", True)),
            show_barcode=bool(data.get("show_barcode", True)),
            footer_text=str(data.get("footer_text", cls.footer_text)),
        )

    @classmethod
    def from_json(cls, raw_json: str) -> "ReceiptTemplate":
        try:
            return cls.from_dict(json.loads(raw_json))
        except Exception:
            return cls()

    def to_dict(self) -> Dict[str, Any]:
        return asdict(self)

    def to_json(self) -> str:
        return json.dumps(self.to_dict(), ensure_ascii=False, indent=2)


def sample_preview_task() -> Dict[str, Any]:
    """Default sample ticket shown in the live preview editor before any real order is selected."""
    return {
        "id": "bal_9f8a21c0",
        "contest_id": "demo2026",
        "submission_id": "sub_1024",
        "team_id": "T018",
        "team_name": "AC自动机不自动",
        "organization": "浙江育英职业技术学院",
        "problem_id": "prob_A",
        "problem_label": "A",
        "rgb": "#EF4444",
        "color_name": "正红",
        "room_id": "room_302",
        "room_name": "实训楼 302 机房",
        "seat_code": "B-12",
        "is_first_blood": True,
        "status": "PRINTED",
        "reprint_count": 0,
        "is_reprint": False,
        "scan_code": "XCPC1:BAL:demo2026:bal_9f8a21c0:1764500000:8f3c91b2a4d0e712",
        "created_at": "2026-11-30 14:23:08",
    }


def render_ticket_plain_text(task: Dict[str, Any], tpl: ReceiptTemplate | Dict[str, Any]) -> str:
    """Renders a human-readable structured plain-text representation of the thermal ticket."""
    t = tpl if isinstance(tpl, ReceiptTemplate) else ReceiptTemplate.from_dict(tpl)
    cols = 48 if t.paper_width_mm >= 80 else 32
    lines: List[str] = []

    is_reprint = bool(task.get("is_reprint")) or int(task.get("reprint_count") or 0) > 0
    is_fb = bool(task.get("is_first_blood"))

    if is_reprint:
        cnt = int(task.get("reprint_count") or 1)
        lines.append(f"【重打票 #{cnt}】".center(cols))
    if t.show_first_blood and is_fb:
        lines.append("★ 全场首杀 ★".center(cols))

    if t.header_title:
        lines.append(t.header_title.center(cols))
    if t.sub_title:
        lines.append(t.sub_title.center(cols))
    lines.append("=" * cols)

    room_name = str(task.get("room_name") or task.get("room_id") or "主赛场")
    seat_code = str(task.get("seat_code") or "UNASSIGNED")
    lines.append(f"[x{t.seat_font_scale}] {room_name}  {seat_code}".center(cols))
    lines.append("-" * cols)

    prob = str(task.get("problem_label") or task.get("problem_id") or "?")
    color = str(task.get("color_name") or "标准色")
    rgb = str(task.get("rgb") or "")
    lines.append(f"题号: {prob}  [{color}] {rgb}".rstrip())

    if t.show_org_and_team:
        org = str(task.get("organization") or "")
        team = f"{task.get('team_id', '')} {task.get('team_name', '')}".strip()
        if org:
            lines.append(f"学校/单位: {org}")
        if team:
            lines.append(f"参赛队伍: {team}")

    task_id = str(task.get("id") or "bal_demo")
    created_at = str(task.get("created_at") or "")
    lines.append(f"单据编号: {task_id}")
    if created_at:
        lines.append(f"出单时间: {created_at}")
    lines.append("-" * cols)

    scan_code = str(task.get("scan_code") or "")
    if t.show_qrcode and scan_code:
        lines.append(f"[QR] {scan_code}")
    if t.show_barcode and task_id:
        lines.append(f"[BARCODE-128] {task_id}")
    if t.footer_text:
        lines.append(t.footer_text.center(cols))

    return "\n".join(lines)


def build_qr_visual_matrix(payload: str, size: int = 25) -> List[List[int]]:
    """Generates a realistic Version-2 (25x25) QR visual matrix with standard finder, alignment,
    and timing patterns plus deterministic SHA-256 bit modules for 1:1 Canvas preview."""
    n = max(21, int(size))
    grid = [[0 for _ in range(n)] for _ in range(n)]
    reserved = [[False for _ in range(n)] for _ in range(n)]

    def place_finder(r0: int, c0: int) -> None:
        for dr in range(-1, 8):
            for dc in range(-1, 8):
                rr, cc = r0 + dr, c0 + dc
                if 0 <= rr < n and 0 <= cc < n:
                    reserved[rr][cc] = True
                    if 0 <= dr <= 6 and 0 <= dc <= 6:
                        on_border = dr in (0, 6) or dc in (0, 6)
                        in_core = 2 <= dr <= 4 and 2 <= dc <= 4
                        grid[rr][cc] = 1 if (on_border or in_core) else 0
                    else:
                        grid[rr][cc] = 0

    place_finder(0, 0)
    place_finder(0, n - 7)
    place_finder(n - 7, 0)

    # Timing patterns (row 6 & col 6)
    for i in range(8, n - 8):
        reserved[6][i] = True
        reserved[i][6] = True
        grid[6][i] = 1 if i % 2 == 0 else 0
        grid[i][6] = 1 if i % 2 == 0 else 0

    # Alignment pattern (5x5 at bottom-right-ish for V2 25x25)
    if n >= 25:
        ar, ac = n - 9, n - 9
        for dr in range(-2, 3):
            for dc in range(-2, 3):
                rr, cc = ar + dr, ac + dc
                reserved[rr][cc] = True
                if abs(dr) == 2 or abs(dc) == 2 or (dr == 0 and dc == 0):
                    grid[rr][cc] = 1
                else:
                    grid[rr][cc] = 0

    # Fill remaining data cells deterministically from SHA-256 stream of payload
    seed = (payload or "XCPC1:BAL").encode("utf-8")
    digest_stream = bytearray()
    counter = 0
    while len(digest_stream) * 8 < n * n:
        digest_stream.extend(hashlib.sha256(seed + counter.to_bytes(2, "big")).digest())
        counter += 1

    bit_idx = 0
    for r in range(n):
        for c in range(n):
            if not reserved[r][c]:
                byte_val = digest_stream[bit_idx >> 3]
                bit = (byte_val >> (7 - (bit_idx & 7))) & 1
                grid[r][c] = bit
                bit_idx += 1

    return grid


def build_code128_bars(text: str) -> List[int]:
    """Generates a deterministic 1D bar/space width sequence (in narrow module units)
    starting and ending with Code128 quiet/start/stop patterns for realistic Canvas drawing."""
    clean = "".join(ch for ch in (text or "bal_000") if 32 <= ord(ch) <= 126)[:24]
    # Code128 Start-B pattern: [2, 1, 1, 2, 1, 4]
    widths: List[int] = [2, 1, 1, 2, 1, 4]
    for idx, ch in enumerate(clean):
        v = (ord(ch) * 31 + idx * 17) & 0xFF
        # Each Code128 symbol has 3 bars and 3 spaces totaling 11 modules
        b1 = 1 + (v & 0x03)
        s1 = 1 + ((v >> 2) & 0x01)
        b2 = 1 + ((v >> 3) & 0x01)
        s2 = 1 + ((v >> 4) & 0x01)
        b3 = 1 + ((v >> 5) & 0x01)
        used = b1 + s1 + b2 + s2 + b3
        s3 = max(1, 11 - used)
        widths.extend([b1, s1, b2, s2, b3, s3])
    # Code128 Stop pattern (7 elements: 4 bars, 3 spaces = 13 modules)
    widths.extend([2, 3, 3, 1, 1, 1, 2])
    return widths
