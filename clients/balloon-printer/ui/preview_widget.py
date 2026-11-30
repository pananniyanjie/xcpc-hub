"""1:1 Live Thermal Receipt Canvas Preview Widget (`ui/preview_widget.py`).

Renders a realistic 58mm or 80mm white thermal paper ticket on a Tkinter `Canvas`:
- Top & bottom serrated tear-off paper edges + subtle drop shadow
- Black-background white-text inverse badges for `★ 全场首杀 ★` and `【重打票】`
- Scaled giant bold Room + Seat number (`seat_font_scale` 1x..4x)
- Balloon RGB color swatch + Problem label
- Realistic 25x25 QR Code matrix (`XCPC1:BAL:...`) and Code128 vertical barcode lines
"""

from __future__ import annotations

import tkinter as tk
from typing import Any, Dict, List

from printer.template_renderer import (
    ReceiptTemplate,
    build_code128_bars,
    build_qr_visual_matrix,
    sample_preview_task,
)


class ThermalReceiptPreview(tk.Frame):
    """Scrollable 1:1 thermal receipt simulation canvas."""

    def __init__(self, master: tk.Widget, **kwargs: Any) -> None:
        super().__init__(master, bg="#0B1120", **kwargs)
        self.canvas = tk.Canvas(
            self,
            bg="#0B1120",
            highlightthickness=0,
            bd=0,
            width=440,
        )
        self.vscroll = tk.Scrollbar(self, orient=tk.VERTICAL, command=self.canvas.yview)
        self.canvas.configure(yscrollcommand=self.vscroll.set)

        self.vscroll.pack(side=tk.RIGHT, fill=tk.Y)
        self.canvas.pack(side=tk.LEFT, fill=tk.BOTH, expand=True)

        self._current_task: Dict[str, Any] = sample_preview_task()
        self._current_tpl: ReceiptTemplate = ReceiptTemplate()
        self.canvas.bind("<Configure>", lambda _e: self.redraw())

    def set_data(
        self,
        task: Dict[str, Any] | None = None,
        template: ReceiptTemplate | Dict[str, Any] | None = None,
    ) -> None:
        if task is not None:
            self._current_task = dict(task)
        if template is not None:
            self._current_tpl = (
                template
                if isinstance(template, ReceiptTemplate)
                else ReceiptTemplate.from_dict(template)
            )
        self.redraw()

    def redraw(self) -> None:
        c = self.canvas
        c.delete("all")

        tpl = self._current_tpl
        task = self._current_task

        paper_w = 390 if tpl.paper_width_mm >= 80 else 290
        canvas_w = max(c.winfo_width(), paper_w + 36)
        x0 = (canvas_w - paper_w) // 2
        x1 = x0 + paper_w
        cx = (x0 + x1) // 2
        pad_x = 16
        inner_w = paper_w - pad_x * 2

        # Pre-compute content items on virtual y cursor starting below top tear edge
        y = 36
        ops: List[Any] = []

        is_reprint = bool(task.get("is_reprint")) or int(task.get("reprint_count") or 0) > 0
        is_fb = bool(task.get("is_first_blood"))

        # 1. Reprint inverse badge
        if is_reprint:
            cnt = max(1, int(task.get("reprint_count") or 1))
            ops.append(("badge", y, f"【 重打票 #{cnt} 】", "#1E293B"))
            y += 34

        # 2. First Blood inverse badge
        if tpl.show_first_blood and is_fb:
            ops.append(("badge", y, "★ 全场首杀 FIRST BLOOD ★", "#09090B"))
            y += 36

        # 3. Header & Subtitle
        if tpl.header_title:
            ops.append(("center_text", y, tpl.header_title, ("Microsoft YaHei UI", 14, "bold"), "#09090B"))
            y += 28
        if tpl.sub_title:
            ops.append(("center_text", y, tpl.sub_title, ("Microsoft YaHei UI", 9), "#334155"))
            y += 20

        ops.append(("double_rule", y))
        y += 14

        # 4. Giant Scaled Seat & Room Box
        room_name = str(task.get("room_name") or task.get("room_id") or "主赛场")
        seat_code = str(task.get("seat_code") or "UNASSIGNED")
        scale = max(1, min(4, int(tpl.seat_font_scale or 2)))
        seat_pt = {1: 13, 2: 19, 3: 24, 4: 29}.get(scale, 19)
        room_pt = max(10, seat_pt - 6)

        box_h = 26 + room_pt + seat_pt + 14
        ops.append(("seat_box", y, box_h, room_name, room_pt, seat_code, seat_pt))
        y += box_h + 10

        ops.append(("dashed_rule", y))
        y += 12

        # 5. Problem & Balloon Color Swatch
        prob = str(task.get("problem_label") or task.get("problem_id") or "?")
        color_name = str(task.get("color_name") or "标准色")
        rgb_hex = self._safe_hex_color(str(task.get("rgb") or "#3B82F6"))
        ops.append(("problem_row", y, prob, color_name, rgb_hex))
        y += 32

        # 6. Organization & Team
        if tpl.show_org_and_team:
            org = str(task.get("organization") or "")
            team_str = f"{task.get('team_id', '')}  {task.get('team_name', '')}".strip()
            if org:
                ops.append(("kv_row", y, "学校/单位:", org))
                y += 21
            if team_str:
                ops.append(("kv_row", y, "参赛队伍:", team_str))
                y += 21

        task_id = str(task.get("id") or "bal_demo")
        created_at = str(task.get("created_at") or "")
        ops.append(("kv_row", y, "单据编号:", task_id))
        y += 20
        if created_at:
            ops.append(("kv_row", y, "出单时间:", created_at))
            y += 20

        ops.append(("dashed_rule", y))
        y += 14

        # 7. Simulated 2D QR Code (`XCPC1:BAL:...`)
        scan_code = str(task.get("scan_code") or f"XCPC1:BAL:DEMO:{task_id}:0:PREVIEW")
        if tpl.show_qrcode and scan_code:
            qr_mod_px = 6 if tpl.paper_width_mm >= 80 else 5
            qr_matrix = build_qr_visual_matrix(scan_code, size=25)
            qr_px = len(qr_matrix) * qr_mod_px
            ops.append(("qr", y, qr_matrix, qr_mod_px))
            y += qr_px + 8
            short_code = scan_code if len(scan_code) <= 34 else scan_code[:31] + "..."
            ops.append(("center_text", y, short_code, ("Consolas", 8), "#475569"))
            y += 18

        # 8. Simulated 1D Code128 Barcode
        if tpl.show_barcode and task_id:
            bars = build_code128_bars(task_id)
            ops.append(("barcode", y, bars, task_id))
            y += 66

        # 9. Footer
        if tpl.footer_text:
            ops.append(("center_text", y + 4, tpl.footer_text, ("Microsoft YaHei UI", 8), "#334155"))
            y += 26

        paper_bottom = y + 18

        # Draw paper drop shadow & white thermal paper body with serrated tear edges
        self._draw_serrated_paper(c, x0 + 5, 22 + 5, x1 + 5, paper_bottom + 5, fill="#020617")
        self._draw_serrated_paper(c, x0, 22, x1, paper_bottom, fill="#FFFFFF")

        # Spec indicator label above paper
        c.create_text(
            cx,
            10,
            text=f"热敏小票 1:1 实时仿真预览 ({tpl.paper_width_mm}mm 纸宽 · 倍率 x{scale})",
            fill="#94A3B8",
            font=("Microsoft YaHei UI", 9, "bold"),
        )

        # Execute recorded layout operations on top of the white paper
        for op in ops:
            kind = op[0]
            if kind == "badge":
                _, oy, text, bg_col = op
                c.create_rectangle(x0 + pad_x, oy, x1 - pad_x, oy + 28, fill=bg_col, outline=bg_col)
                c.create_text(
                    cx,
                    oy + 14,
                    text=text,
                    fill="#FFFFFF",
                    font=("Microsoft YaHei UI", 11, "bold"),
                )
            elif kind == "center_text":
                _, oy, text, font_spec, fg_col = op
                c.create_text(
                    cx,
                    oy,
                    text=text,
                    fill=fg_col,
                    font=font_spec,
                    width=inner_w,
                    anchor="n",
                    justify=tk.CENTER,
                )
            elif kind == "double_rule":
                _, oy = op
                c.create_line(x0 + pad_x, oy, x1 - pad_x, oy, fill="#09090B", width=2)
                c.create_line(x0 + pad_x, oy + 4, x1 - pad_x, oy + 4, fill="#09090B", width=1)
            elif kind == "dashed_rule":
                _, oy = op
                c.create_line(x0 + pad_x, oy, x1 - pad_x, oy, fill="#64748B", dash=(4, 3))
            elif kind == "seat_box":
                _, oy, bh, rname, rpt, scode, spt = op
                c.create_rectangle(
                    x0 + pad_x,
                    oy,
                    x1 - pad_x,
                    oy + bh,
                    fill="#F8FAFC",
                    outline="#09090B",
                    width=2,
                )
                c.create_text(
                    cx,
                    oy + 8,
                    text=rname,
                    fill="#1E293B",
                    font=("Microsoft YaHei UI", rpt, "bold"),
                    anchor="n",
                )
                c.create_text(
                    cx,
                    oy + 14 + rpt + 4,
                    text=scode,
                    fill="#09090B",
                    font=("Consolas", spt, "bold"),
                    anchor="n",
                )
            elif kind == "problem_row":
                _, oy, prob_lbl, cname, hex_col = op
                c.create_oval(
                    x0 + pad_x,
                    oy + 3,
                    x0 + pad_x + 20,
                    oy + 23,
                    fill=hex_col,
                    outline="#09090B",
                    width=1.5,
                )
                c.create_text(
                    x0 + pad_x + 28,
                    oy + 13,
                    text=f"题号 {prob_lbl}  ·  {cname}气球",
                    fill="#09090B",
                    font=("Microsoft YaHei UI", 12, "bold"),
                    anchor="w",
                )
            elif kind == "kv_row":
                _, oy, k_txt, v_txt = op
                c.create_text(
                    x0 + pad_x,
                    oy,
                    text=k_txt,
                    fill="#475569",
                    font=("Microsoft YaHei UI", 9),
                    anchor="nw",
                )
                c.create_text(
                    x0 + pad_x + 64,
                    oy,
                    text=v_txt,
                    fill="#09090B",
                    font=("Microsoft YaHei UI", 9, "bold"),
                    width=inner_w - 64,
                    anchor="nw",
                )
            elif kind == "qr":
                _, oy, matrix, mod_px = op
                n = len(matrix)
                qr_w = n * mod_px
                qx0 = cx - qr_w // 2
                for r_idx, row in enumerate(matrix):
                    ry = oy + r_idx * mod_px
                    for c_idx, cell in enumerate(row):
                        if cell:
                            rx = qx0 + c_idx * mod_px
                            c.create_rectangle(
                                rx,
                                ry,
                                rx + mod_px,
                                ry + mod_px,
                                fill="#09090B",
                                outline="",
                            )
            elif kind == "barcode":
                _, oy, bars, label_txt = op
                total_units = sum(bars)
                unit_px = max(1.2, min(2.2, (inner_w - 20) / max(1, total_units)))
                bar_w_total = total_units * unit_px
                bx = cx - bar_w_total / 2.0
                for idx, units in enumerate(bars):
                    w_px = units * unit_px
                    if idx % 2 == 0:  # Even indices are black bars
                        c.create_rectangle(
                            bx,
                            oy,
                            bx + w_px,
                            oy + 44,
                            fill="#09090B",
                            outline="",
                        )
                    bx += w_px
                c.create_text(
                    cx,
                    oy + 47,
                    text=label_txt,
                    fill="#09090B",
                    font=("Consolas", 9, "bold"),
                    anchor="n",
                )

        c.configure(scrollregion=(0, 0, canvas_w, paper_bottom + 28))

    @staticmethod
    def _draw_serrated_paper(
        canvas: tk.Canvas,
        x0: int,
        y0: int,
        x1: int,
        y1: int,
        fill: str = "#FFFFFF",
    ) -> None:
        tooth_w = 10
        tooth_h = 6
        pts: List[int] = []

        # Top serrated edge (left -> right)
        x = x0
        up = True
        while x < x1:
            pts.extend([x, y0 if up else y0 + tooth_h])
            x = min(x1, x + tooth_w // 2)
            up = not up
        pts.extend([x1, y0])

        # Bottom serrated edge (right -> left)
        x = x1
        up = True
        while x > x0:
            pts.extend([x, y1 if up else y1 - tooth_h])
            x = max(x0, x - tooth_w // 2)
            up = not up
        pts.extend([x0, y1])

        canvas.create_polygon(pts, fill=fill, outline="#CBD5E1" if fill == "#FFFFFF" else "")

    @staticmethod
    def _safe_hex_color(raw: str) -> str:
        s = raw.strip()
        if len(s) == 7 and s.startswith("#"):
            try:
                int(s[1:], 16)
                return s
            except ValueError:
                pass
        return "#3B82F6"
