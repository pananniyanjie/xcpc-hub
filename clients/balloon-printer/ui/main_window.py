"""Modern Dark-Theme Main Operational GUI (`ui/main_window.py`).

Layout:
- Top Operational Bar: Server WSS status, calibrated NTP offset, Signoff Mode badge,
  Paper-Out sensor toggle, Printer Backend selector, prominent 【开始打印 / 暂停打印】 button,
  and 【打印测试页】 button.
- Left Panel: Pending & Historical Balloon / Code Print Queue (`ttk.Treeview`) +
  【一键重打票据】 & 【模拟新气球单】 buttons.
- Center Panel: Live 58mm / 80mm Receipt Template Editor with instant preview binding
  and ESC/POS raw byte summary.
- Right Panel: 1:1 Thermal Receipt Simulation Canvas (`ThermalReceiptPreview`).
"""

from __future__ import annotations

import random
import time
import tkinter as tk
from tkinter import messagebox, ttk
from typing import Any, Dict, Optional

from agent.control_ws import ControlPlaneAgent
from printer.escpos_driver import build_balloon_escpos_bytes, build_self_test_escpos_bytes
from printer.template_renderer import ReceiptTemplate, sample_preview_task
from storage.local_store import PrintCoordinator
from ui.preview_widget import ThermalReceiptPreview


class BalloonPrinterWindow:
    """Main Tkinter controller window for XCPC-Hub Balloon & Code Printer Client."""

    def __init__(
        self,
        root: tk.Tk,
        coordinator: PrintCoordinator,
        agent: ControlPlaneAgent,
    ) -> None:
        self.root = root
        self.coordinator = coordinator
        self.agent = agent
        self._selected_task: Dict[str, Any] = sample_preview_task()
        self._refresh_scheduled = False

        role_title = "气球热敏小票客户端" if agent.mode == "balloon_printer" else "代码激光打印客户端"
        self.root.title(f"XCPC-Hub {role_title} — 赛事: {agent.contest_id} | 机房: {agent.room_id or '全场'}")
        self.root.geometry("1340x820")
        self.root.minsize(1120, 680)
        self.root.configure(bg="#0F172A")

        self._configure_ttk_styles()
        self._build_top_bar()
        self._build_main_columns()

        # Wire live callbacks from background threads safely via root.after
        self.coordinator.on_state_changed = self.schedule_ui_refresh
        self.agent.on_status_change = self.schedule_ui_refresh

        self._load_template_into_form(self.coordinator.get_template())
        self.refresh_all_ui()

    def _configure_ttk_styles(self) -> None:
        style = ttk.Style(self.root)
        try:
            style.theme_use("clam")
        except Exception:
            pass
        style.configure(
            "Xcpc.Treeview",
            background="#0F172A",
            foreground="#E2E8F0",
            fieldbackground="#0F172A",
            rowheight=28,
            borderwidth=0,
            font=("Microsoft YaHei UI", 9),
        )
        style.configure(
            "Xcpc.Treeview.Heading",
            background="#1E293B",
            foreground="#94A3B8",
            font=("Microsoft YaHei UI", 9, "bold"),
            borderwidth=0,
        )
        style.map(
            "Xcpc.Treeview",
            background=[("selected", "#2563EB")],
            foreground=[("selected", "#FFFFFF")],
        )

    # ------------------------------------------------------------------
    # Top Status & Action Bar
    # ------------------------------------------------------------------

    def _build_top_bar(self) -> None:
        bar = tk.Frame(self.root, bg="#1E293B", padx=14, pady=10)
        bar.pack(side=tk.TOP, fill=tk.X)

        left_info = tk.Frame(bar, bg="#1E293B")
        left_info.pack(side=tk.LEFT, fill=tk.Y)

        self.lbl_conn = tk.Label(
            left_info,
            text="● 连接检测中...",
            bg="#1E293B",
            fg="#F59E0B",
            font=("Microsoft YaHei UI", 10, "bold"),
        )
        self.lbl_conn.pack(side=tk.LEFT, padx=(0, 14))

        self.lbl_ntp = tk.Label(
            left_info,
            text="NTP 偏移: Δ 0.0 ms",
            bg="#0F172A",
            fg="#38BDF8",
            padx=8,
            pady=4,
            font=("Consolas", 9, "bold"),
        )
        self.lbl_ntp.pack(side=tk.LEFT, padx=(0, 10))

        self.lbl_signoff = tk.Label(
            left_info,
            text="签收模式: 骑手扫码签收 (MANUAL_SIGN)",
            bg="#0F172A",
            fg="#A78BFA",
            padx=8,
            pady=4,
            font=("Microsoft YaHei UI", 9, "bold"),
        )
        self.lbl_signoff.pack(side=tk.LEFT, padx=(0, 10))

        # Backend quick config
        backend_box = tk.Frame(left_info, bg="#1E293B")
        backend_box.pack(side=tk.LEFT, padx=(4, 8))
        tk.Label(
            backend_box,
            text="输出后端:",
            bg="#1E293B",
            fg="#94A3B8",
            font=("Microsoft YaHei UI", 9),
        ).pack(side=tk.LEFT)

        self.var_backend = tk.StringVar(value=self.coordinator.escpos.backend_kind)
        backend_menu = ttk.Combobox(
            backend_box,
            textvariable=self.var_backend,
            values=["memory", "tcp9100", "win32raw", "serial"],
            width=9,
            state="readonly",
        )
        backend_menu.pack(side=tk.LEFT, padx=4)
        backend_menu.bind("<<ComboboxSelected>>", self._on_backend_changed)

        self.var_target = tk.StringVar(value=self.coordinator.escpos.target or "192.168.1.200:9100")
        ent_target = tk.Entry(
            backend_box,
            textvariable=self.var_target,
            bg="#0F172A",
            fg="#F8FAFC",
            insertbackground="#F8FAFC",
            relief=tk.FLAT,
            width=17,
            font=("Consolas", 9),
        )
        ent_target.pack(side=tk.LEFT, padx=2, ipady=3)
        ent_target.bind("<FocusOut>", self._on_backend_changed)

        # Right operational buttons
        right_btns = tk.Frame(bar, bg="#1E293B")
        right_btns.pack(side=tk.RIGHT)

        self.var_paper_out = tk.BooleanVar(value=self.coordinator.paper_out)
        chk_paper = tk.Checkbutton(
            right_btns,
            text="缺纸保护状态",
            variable=self.var_paper_out,
            command=self._on_toggle_paper_out,
            bg="#1E293B",
            fg="#FCA5A5",
            selectcolor="#0F172A",
            activebackground="#1E293B",
            activeforeground="#FCA5A5",
            font=("Microsoft YaHei UI", 9, "bold"),
        )
        chk_paper.pack(side=tk.LEFT, padx=(0, 10))

        btn_test = tk.Button(
            right_btns,
            text="🖨 打印自检测试页",
            command=self._on_print_test_page,
            bg="#334155",
            fg="#F8FAFC",
            activebackground="#475569",
            activeforeground="#FFFFFF",
            relief=tk.FLAT,
            padx=12,
            pady=6,
            cursor="hand2",
            font=("Microsoft YaHei UI", 9, "bold"),
        )
        btn_test.pack(side=tk.LEFT, padx=(0, 10))

        self.btn_pause_toggle = tk.Button(
            right_btns,
            text="⏸ 暂停打印",
            command=self._on_toggle_pause,
            bg="#F59E0B",
            fg="#09090B",
            activebackground="#D97706",
            relief=tk.FLAT,
            padx=18,
            pady=6,
            cursor="hand2",
            font=("Microsoft YaHei UI", 11, "bold"),
        )
        self.btn_pause_toggle.pack(side=tk.LEFT)

    # ------------------------------------------------------------------
    # Three-Column Workspace
    # ------------------------------------------------------------------

    def _build_main_columns(self) -> None:
        body = tk.Frame(self.root, bg="#0F172A", padx=12, pady=10)
        body.pack(side=tk.TOP, fill=tk.BOTH, expand=True)
        body.columnconfigure(0, weight=4)
        body.columnconfigure(1, weight=3)
        body.columnconfigure(2, weight=4)
        body.rowconfigure(0, weight=1)

        # ---- Column 0: Pending & Historical Ticket Queue ----
        col_left = tk.Frame(body, bg="#1E293B", padx=10, pady=10)
        col_left.grid(row=0, column=0, sticky="nsew", padx=(0, 8))

        hdr_left = tk.Frame(col_left, bg="#1E293B")
        hdr_left.pack(side=tk.TOP, fill=tk.X, pady=(0, 8))
        tk.Label(
            hdr_left,
            text="待打队列与历史票据列表",
            bg="#1E293B",
            fg="#F8FAFC",
            font=("Microsoft YaHei UI", 11, "bold"),
        ).pack(side=tk.LEFT)
        self.lbl_queue_badge = tk.Label(
            hdr_left,
            text="待打积压: 0",
            bg="#0F172A",
            fg="#38BDF8",
            padx=8,
            pady=2,
            font=("Microsoft YaHei UI", 9, "bold"),
        )
        self.lbl_queue_badge.pack(side=tk.RIGHT)

        tree_wrap = tk.Frame(col_left, bg="#0F172A")
        tree_wrap.pack(side=tk.TOP, fill=tk.BOTH, expand=True)

        cols = ("id", "seat", "prob", "fb", "status", "reprint")
        self.tree = ttk.Treeview(
            tree_wrap,
            columns=cols,
            show="headings",
            style="Xcpc.Treeview",
            selectmode="browse",
        )
        self.tree.heading("id", text="单据号")
        self.tree.heading("seat", text="机房 / 座位")
        self.tree.heading("prob", text="题号/颜色")
        self.tree.heading("fb", text="首杀")
        self.tree.heading("status", text="状态")
        self.tree.heading("reprint", text="重打")

        self.tree.column("id", width=92, anchor=tk.W)
        self.tree.column("seat", width=116, anchor=tk.W)
        self.tree.column("prob", width=86, anchor=tk.CENTER)
        self.tree.column("fb", width=46, anchor=tk.CENTER)
        self.tree.column("status", width=92, anchor=tk.CENTER)
        self.tree.column("reprint", width=46, anchor=tk.CENTER)

        t_scroll = ttk.Scrollbar(tree_wrap, orient=tk.VERTICAL, command=self.tree.yview)
        self.tree.configure(yscrollcommand=t_scroll.set)
        t_scroll.pack(side=tk.RIGHT, fill=tk.Y)
        self.tree.pack(side=tk.LEFT, fill=tk.BOTH, expand=True)
        self.tree.bind("<<TreeviewSelect>>", self._on_ticket_selected)

        left_actions = tk.Frame(col_left, bg="#1E293B", pady=8)
        left_actions.pack(side=tk.BOTTOM, fill=tk.X)

        tk.Button(
            left_actions,
            text="🔁 一键重打选中票据",
            command=self._on_reprint_selected,
            bg="#2563EB",
            fg="#FFFFFF",
            activebackground="#1D4ED8",
            activeforeground="#FFFFFF",
            relief=tk.FLAT,
            padx=14,
            pady=7,
            cursor="hand2",
            font=("Microsoft YaHei UI", 10, "bold"),
        ).pack(side=tk.LEFT, fill=tk.X, expand=True, padx=(0, 6))

        tk.Button(
            left_actions,
            text="➕ 模拟收到气球单",
            command=self._on_simulate_incoming_ticket,
            bg="#334155",
            fg="#E2E8F0",
            activebackground="#475569",
            relief=tk.FLAT,
            padx=10,
            pady=7,
            cursor="hand2",
            font=("Microsoft YaHei UI", 9),
        ).pack(side=tk.RIGHT)

        # ---- Column 1: Live Receipt Template Editor ----
        col_mid = tk.Frame(body, bg="#1E293B", padx=12, pady=10)
        col_mid.grid(row=0, column=1, sticky="nsew", padx=(0, 8))

        tk.Label(
            col_mid,
            text="热敏小票模板实时编辑器 (58/80mm)",
            bg="#1E293B",
            fg="#F8FAFC",
            font=("Microsoft YaHei UI", 11, "bold"),
        ).pack(side=tk.TOP, anchor="w", pady=(0, 10))

        self.var_header = tk.StringVar()
        self.var_subtitle = tk.StringVar()
        self.var_paper_mm = tk.IntVar(value=58)
        self.var_seat_scale = tk.IntVar(value=2)
        self.var_show_org = tk.BooleanVar(value=True)
        self.var_show_fb = tk.BooleanVar(value=True)
        self.var_show_qr = tk.BooleanVar(value=True)
        self.var_show_bar = tk.BooleanVar(value=True)
        self.var_footer = tk.StringVar()

        self._make_labeled_entry(col_mid, "票头主标题 (header_title):", self.var_header)
        self._make_labeled_entry(col_mid, "副标题说明 (sub_title):", self.var_subtitle)

        # Paper width radio
        pw_frame = tk.Frame(col_mid, bg="#1E293B", pady=4)
        pw_frame.pack(side=tk.TOP, fill=tk.X)
        tk.Label(
            pw_frame,
            text="热敏纸宽规格:",
            bg="#1E293B",
            fg="#CBD5E1",
            font=("Microsoft YaHei UI", 9),
        ).pack(side=tk.LEFT)
        for mm in (58, 80):
            tk.Radiobutton(
                pw_frame,
                text=f"{mm} mm",
                variable=self.var_paper_mm,
                value=mm,
                command=self._on_template_edited,
                bg="#1E293B",
                fg="#38BDF8",
                selectcolor="#0F172A",
                activebackground="#1E293B",
                font=("Consolas", 10, "bold"),
            ).pack(side=tk.LEFT, padx=10)

        # Seat font scale radio
        sc_frame = tk.Frame(col_mid, bg="#1E293B", pady=4)
        sc_frame.pack(side=tk.TOP, fill=tk.X)
        tk.Label(
            sc_frame,
            text="机房座位放大倍率 (GS !):",
            bg="#1E293B",
            fg="#CBD5E1",
            font=("Microsoft YaHei UI", 9),
        ).pack(side=tk.LEFT)
        for sc in (1, 2, 3, 4):
            tk.Radiobutton(
                sc_frame,
                text=f"{sc}x",
                variable=self.var_seat_scale,
                value=sc,
                command=self._on_template_edited,
                bg="#1E293B",
                fg="#FBBF24",
                selectcolor="#0F172A",
                activebackground="#1E293B",
                font=("Consolas", 10, "bold"),
            ).pack(side=tk.LEFT, padx=6)

        # Toggle switches
        toggles = [
            ("显示所属学校与参赛队名 (show_org_and_team)", self.var_show_org),
            ("反白突出显示 ★ 全场首杀 ★ (show_first_blood)", self.var_show_fb),
            ("硬件原生打印 BAL 防伪二维码 (show_qrcode)", self.var_show_qr),
            ("硬件原生打印 Code128 一维条码 (show_barcode)", self.var_show_bar),
        ]
        for label_txt, var in toggles:
            tk.Checkbutton(
                col_mid,
                text=label_txt,
                variable=var,
                command=self._on_template_edited,
                bg="#1E293B",
                fg="#E2E8F0",
                selectcolor="#0F172A",
                activebackground="#1E293B",
                activeforeground="#FFFFFF",
                anchor="w",
                font=("Microsoft YaHei UI", 9),
            ).pack(side=tk.TOP, fill=tk.X, pady=2)

        self._make_labeled_entry(col_mid, "页脚引导文案 (footer_text):", self.var_footer)

        btn_tpl_row = tk.Frame(col_mid, bg="#1E293B", pady=10)
        btn_tpl_row.pack(side=tk.TOP, fill=tk.X)
        tk.Button(
            btn_tpl_row,
            text="💾 保存模板并同步服务端",
            command=self._on_save_template,
            bg="#059669",
            fg="#FFFFFF",
            activebackground="#047857",
            relief=tk.FLAT,
            padx=12,
            pady=7,
            cursor="hand2",
            font=("Microsoft YaHei UI", 9, "bold"),
        ).pack(side=tk.LEFT, fill=tk.X, expand=True, padx=(0, 6))

        tk.Button(
            btn_tpl_row,
            text="↺ 默认模板",
            command=self._on_reset_default_template,
            bg="#334155",
            fg="#E2E8F0",
            relief=tk.FLAT,
            padx=10,
            pady=7,
            cursor="hand2",
            font=("Microsoft YaHei UI", 9),
        ).pack(side=tk.RIGHT)

        # ESC/POS live byte stream diagnostic box
        tk.Label(
            col_mid,
            text="ESC/POS 原生指令流实时摘要:",
            bg="#1E293B",
            fg="#94A3B8",
            font=("Microsoft YaHei UI", 8, "bold"),
        ).pack(side=tk.TOP, anchor="w", pady=(6, 2))
        self.lbl_escpos_summary = tk.Label(
            col_mid,
            text="",
            bg="#0F172A",
            fg="#38BDF8",
            justify=tk.LEFT,
            anchor="nw",
            padx=8,
            pady=8,
            wraplength=310,
            font=("Consolas", 8),
        )
        self.lbl_escpos_summary.pack(side=tk.TOP, fill=tk.X)

        # ---- Column 2: 1:1 Thermal Receipt Preview Canvas ----
        col_right = tk.Frame(body, bg="#1E293B", padx=6, pady=6)
        col_right.grid(row=0, column=2, sticky="nsew")
        self.preview = ThermalReceiptPreview(col_right)
        self.preview.pack(side=tk.TOP, fill=tk.BOTH, expand=True)

    def _make_labeled_entry(self, parent: tk.Widget, label: str, var: tk.StringVar) -> None:
        tk.Label(
            parent,
            text=label,
            bg="#1E293B",
            fg="#CBD5E1",
            font=("Microsoft YaHei UI", 9),
        ).pack(side=tk.TOP, anchor="w", pady=(4, 2))
        ent = tk.Entry(
            parent,
            textvariable=var,
            bg="#0F172A",
            fg="#F8FAFC",
            insertbackground="#F8FAFC",
            relief=tk.FLAT,
            font=("Microsoft YaHei UI", 9),
        )
        ent.pack(side=tk.TOP, fill=tk.X, ipady=5, pady=(0, 4))
        ent.bind("<KeyRelease>", lambda _e: self._on_template_edited())

    # ------------------------------------------------------------------
    # Event Handlers & Live Synchronization
    # ------------------------------------------------------------------

    def _collect_form_template(self) -> ReceiptTemplate:
        return ReceiptTemplate(
            header_title=self.var_header.get(),
            sub_title=self.var_subtitle.get(),
            paper_width_mm=int(self.var_paper_mm.get() or 58),
            seat_font_scale=int(self.var_seat_scale.get() or 2),
            show_org_and_team=bool(self.var_show_org.get()),
            show_first_blood=bool(self.var_show_fb.get()),
            show_qrcode=bool(self.var_show_qr.get()),
            show_barcode=bool(self.var_show_bar.get()),
            footer_text=self.var_footer.get(),
        )

    def _load_template_into_form(self, tpl: ReceiptTemplate) -> None:
        self.var_header.set(tpl.header_title)
        self.var_subtitle.set(tpl.sub_title)
        self.var_paper_mm.set(tpl.paper_width_mm)
        self.var_seat_scale.set(tpl.seat_font_scale)
        self.var_show_org.set(tpl.show_org_and_team)
        self.var_show_fb.set(tpl.show_first_blood)
        self.var_show_qr.set(tpl.show_qrcode)
        self.var_show_bar.set(tpl.show_barcode)
        self.var_footer.set(tpl.footer_text)

    def _on_template_edited(self) -> None:
        tpl = self._collect_form_template()
        self.coordinator.store.save_template(self.agent.contest_id, tpl)
        self._refresh_preview_and_hex(tpl)

    def _refresh_preview_and_hex(self, tpl: Optional[ReceiptTemplate] = None) -> None:
        active_tpl = tpl or self._collect_form_template()
        self.preview.set_data(self._selected_task, active_tpl)
        raw = build_balloon_escpos_bytes(self._selected_task, active_tpl.to_dict())
        head_hex = " ".join(f"{b:02X}" for b in raw[:12])
        tail_hex = " ".join(f"{b:02X}" for b in raw[-8:])
        has_qr = b"\x1d\x28\x6b" in raw
        has_cut = b"\x1d\x56" in raw
        self.lbl_escpos_summary.configure(
            text=(
                f"总字节数: {len(raw)} B  |  QR(GS(k): {'YES' if has_qr else 'NO'}  |  切刀(GS V): {'YES' if has_cut else 'NO'}\n"
                f"HEAD: {head_hex} ...\n"
                f"TAIL: ... {tail_hex}"
            )
        )

    def _on_save_template(self) -> None:
        tpl = self._collect_form_template()
        synced = self.agent.push_template_to_server(tpl.to_dict())
        if synced:
            messagebox.showinfo("模板已同步", "小票模板已保存至本地 SQLite 并热推至服务端！")
        else:
            messagebox.showinfo("已离线保存", "小票模板已安全保存至本地 SQLite（当前服务端离线，重连后继续生效）。")

    def _on_reset_default_template(self) -> None:
        default_tpl = ReceiptTemplate()
        self._load_template_into_form(default_tpl)
        self._on_template_edited()

    def _on_backend_changed(self, _event: Any = None) -> None:
        kind = self.var_backend.get()
        target = self.var_target.get().strip()
        self.coordinator.escpos.configure(kind, target)
        self.coordinator.store.set_config("printer_backend", kind)
        self.coordinator.store.set_config("printer_target", target)
        self.agent.send_telemetry_now()

    def _on_toggle_pause(self) -> None:
        new_paused = not self.coordinator.paused
        flushed = self.agent.push_pause_to_server(new_paused)
        self.refresh_all_ui()
        if not new_paused and flushed > 0:
            messagebox.showinfo("恢复补打完成", f"已按序自动补打暂停期间积压的 {flushed} 张票据！")

    def _on_toggle_paper_out(self) -> None:
        self.coordinator.set_paper_out(bool(self.var_paper_out.get()))
        self.agent.send_telemetry_now()
        self.refresh_all_ui()

    def _on_print_test_page(self) -> None:
        try:
            tpl = self._collect_form_template()
            raw = build_self_test_escpos_bytes(tpl.paper_width_mm, self.agent.client_id)
            self.coordinator.escpos.dispatch_bytes(raw, meta={"doc_name": "XCPC Self-Test"})
            messagebox.showinfo("测试页已发送", f"已向 [{self.coordinator.escpos.backend_kind}] 发送 {len(raw)} 字节自检小票！")
        except Exception as exc:
            messagebox.showerror("打印测试页失败", str(exc))

    def _on_ticket_selected(self, _event: Any = None) -> None:
        sel = self.tree.selection()
        if not sel:
            return
        task_id = sel[0]
        payload = self.coordinator.store.get_task_payload(task_id)
        if payload:
            self._selected_task = payload
            self._refresh_preview_and_hex()

    def _on_reprint_selected(self) -> None:
        sel = self.tree.selection()
        if not sel:
            messagebox.showwarning("请选择票据", "请先在左侧列表选中需要重打的票据！")
            return
        task_id = sel[0]
        try:
            outcome = self.agent.request_reprint(task_id)
            payload = self.coordinator.store.get_task_payload(task_id)
            if payload:
                payload["is_reprint"] = True
                self._selected_task = payload
            self.refresh_all_ui()
            if outcome == "QUEUED":
                messagebox.showinfo("重打已入队", f"当前处于暂停/缺纸状态，单据 {task_id} 重打任务已加入待打队列。")
        except Exception as exc:
            messagebox.showerror("重打失败", str(exc))

    def _on_simulate_incoming_ticket(self) -> None:
        palette = [
            ("A", "正红", "#EF4444"),
            ("B", "明黄", "#F59E0B"),
            ("C", "翠绿", "#10B981"),
            ("D", "天蓝", "#3B82F6"),
            ("E", "紫罗兰", "#8B5CF6"),
        ]
        prob, cname, rgb = random.choice(palette)
        idx = random.randint(100, 999)
        tid = f"bal_sim{int(time.time()) % 100000}_{idx}"
        fake_task = {
            "id": tid,
            "contest_id": self.agent.contest_id,
            "team_id": f"T{random.randint(1, 88):03d}",
            "team_name": random.choice(["星河滚烫", "重生之我在机房切水题", "图论大师", "线段树之神"]),
            "organization": random.choice(["浙江育英职业技术学院", "杭州电子科技大学", "浙江工业大学"]),
            "problem_label": prob,
            "color_name": cname,
            "rgb": rgb,
            "room_id": self.agent.room_id or "room_302",
            "room_name": self.agent.room_id or "实训楼 302",
            "seat_code": f"{random.choice(['A', 'B', 'C'])}-{random.randint(1, 24):02d}",
            "is_first_blood": random.random() < 0.35,
            "is_reprint": False,
            "reprint_count": 0,
            "scan_code": f"XCPC1:BAL:{self.agent.contest_id}:{tid}:{int(time.time())}:SIM8899",
            "created_at": time.strftime("%Y-%m-%d %H:%M:%S"),
        }
        try:
            self.coordinator.handle_balloon_task(fake_task)
            self._selected_task = fake_task
            self.refresh_all_ui()
        except Exception as exc:
            messagebox.showerror("模拟打印异常", str(exc))

    # ------------------------------------------------------------------
    # Thread-Safe UI Refresh
    # ------------------------------------------------------------------

    def schedule_ui_refresh(self) -> None:
        if self._refresh_scheduled:
            return
        self._refresh_scheduled = True
        try:
            self.root.after(60, self._run_scheduled_refresh)
        except Exception:
            self._refresh_scheduled = False

    def _run_scheduled_refresh(self) -> None:
        self._refresh_scheduled = False
        self.refresh_all_ui()

    def refresh_all_ui(self) -> None:
        # 1. Connection & NTP & Signoff pills
        if self.agent.ws_connected:
            self.lbl_conn.configure(text=f"● 在线远控已连接 ({self.agent.client_id})", fg="#22C55E")
        elif self.agent.http_online:
            self.lbl_conn.configure(text="● HTTP在线 / WSS重连中...", fg="#38BDF8")
        else:
            self.lbl_conn.configure(text="● 离线本地续打保护模式", fg="#F59E0B")

        self.lbl_ntp.configure(text=f"NTP 偏移: Δ {self.agent.ntp_offset_ms:+.1f} ms")
        if self.agent.signoff_mode == "AUTO_SIGN_ON_PRINT":
            self.lbl_signoff.configure(text="签收模式: 打印即自动签收 (AUTO)", fg="#34D399")
        else:
            self.lbl_signoff.configure(text="签收模式: 骑手扫码签收 (MANUAL)", fg="#A78BFA")

        # 2. Pause button & Pending queue counter
        q_cnt = self.coordinator.store.pending_count()
        self.lbl_queue_badge.configure(
            text=f"待打积压: {q_cnt} 单",
            fg="#F59E0B" if q_cnt > 0 else "#38BDF8",
        )
        if self.coordinator.paused:
            self.btn_pause_toggle.configure(
                text=f"▶ 开始打印 (补打积压 {q_cnt} 单)" if q_cnt > 0 else "▶ 开始打印 (当前已暂停)",
                bg="#22C55E",
                fg="#052E16",
            )
        else:
            self.btn_pause_toggle.configure(
                text="⏸ 暂停打印",
                bg="#F59E0B",
                fg="#09090B",
            )

        # 3. Sync template form if updated remotely
        stored_tpl = self.coordinator.get_template()
        if stored_tpl.to_dict() != self._collect_form_template().to_dict():
            self._load_template_into_form(stored_tpl)

        # 4. Populate ticket history Treeview
        prev_sel = self.tree.selection()
        for item in self.tree.get_children():
            self.tree.delete(item)

        history = self.coordinator.store.list_history(limit=150)
        for row in history:
            tid = str(row.get("id") or "")
            if not tid:
                continue
            seat_txt = f"{row.get('room_name') or row.get('room_id') or ''} {row.get('seat_code') or ''}".strip()
            prob_txt = f"{row.get('problem_label') or row.get('filename') or '?'} [{row.get('color_name') or row.get('language') or ''}]"
            fb_txt = "★首杀" if row.get("is_first_blood") else "-"
            st_txt = str(row.get("_local_status") or row.get("status") or "")
            rep_cnt = int(row.get("reprint_count") or 0)
            self.tree.insert(
                "",
                tk.END,
                iid=tid,
                values=(tid, seat_txt, prob_txt, fb_txt, st_txt, f"{rep_cnt}次" if rep_cnt else "-"),
            )

        if prev_sel and self.tree.exists(prev_sel[0]):
            self.tree.selection_set(prev_sel[0])

        self._refresh_preview_and_hex(stored_tpl)
