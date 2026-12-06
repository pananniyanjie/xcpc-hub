"""Unified PySide6 Workstation UI for Balloon Receipt & Code Laser Print Client (`ui/qt_window.py`).

Strictly follows Doc 15 §3, §4, §6 and `prototype/client-balloon.html` + `prototype/client-print.html`:
- Shared Qt workstation chrome with XCPC Hub logo (`assets/xcpc-logo.png`), mode badge, connection & printer chips.
- Red Paper-Out / Jam alert banner with ordered resume (`继续打印`) and skip fault (`跳过卡单`).
- Filterable print queue table (`全部 / 待打印 / 已完成 / 异常`) with instant reprint & test page actions.
- Right-hand live 58mm/80mm thermal ticket preview (in `balloon_printer` mode) or A4 cover + code preview (`code_printer` mode).
- `Ctrl+Alt+S` PIN-protected printer/server configuration dialog & 4-step first-run setup wizard.
"""

from __future__ import annotations

import os
import threading
from pathlib import Path
from typing import Any, Dict, List

from PySide6.QtCore import QTimer, Qt, Signal, QObject
from PySide6.QtGui import QAction, QFont, QKeySequence, QPixmap
from PySide6.QtWidgets import (
    QComboBox,
    QDialog,
    QFormLayout,
    QFrame,
    QHBoxLayout,
    QHeaderView,
    QInputDialog,
    QLabel,
    QLineEdit,
    QMainWindow,
    QMessageBox,
    QPushButton,
    QTableWidget,
    QTableWidgetItem,
    QVBoxLayout,
    QWidget,
)

from agent.control_ws import ControlPlaneAgent, MaintenancePinUnavailableError
from printer.escpos_driver import build_self_test_escpos_bytes
from printer.template_renderer import sample_preview_task
from storage.local_store import PrintCoordinator
from ui.qss_theme import PRINTER_WORKSTATION_QSS


STATUS_CN = {
    "PENDING": "待打印",
    "QUEUED": "排队中",
    "PRINTING": "打印中",
    "PRINTED": "已打印",
    "DELIVERED": "已送达",
    "FAILED": "打印异常",
}


PRINTER_CONNECTIONS = {
    "memory": "仅预览",
    "win32raw": "Windows 打印机",
    "tcp9100": "网络打印机",
    "serial": "串口打印机",
}


class _BridgeSignals(QObject):
    state_updated = Signal()
    preview_ready = Signal(str)


class PrinterSettingsDialog(QDialog):
    """PIN-unlocked workstation & printer backend settings dialog."""

    def __init__(self, parent: QWidget, coordinator: PrintCoordinator, agent: ControlPlaneAgent) -> None:
        super().__init__(parent)
        self.coordinator = coordinator
        self.agent = agent
        self.setWindowTitle("打印站设置")
        self.setMinimumWidth(440)

        layout = QVBoxLayout(self)
        form = QFormLayout()

        self.inp_server = QLineEdit(agent.server_url)
        self.inp_contest = QLineEdit(agent.contest_id)
        self.inp_room = QLineEdit(agent.room_id or "")
        self.inp_room.setPlaceholderText("留空则接收全场打印任务")

        self.cmb_backend = QComboBox()
        for code, label in PRINTER_CONNECTIONS.items():
            self.cmb_backend.addItem(label, code)
        idx = self.cmb_backend.findData(coordinator.escpos.backend_kind)
        if idx >= 0:
            self.cmb_backend.setCurrentIndex(idx)

        self.inp_target = QLineEdit(coordinator.escpos.target or "")
        self.inp_target.setPlaceholderText("例如 192.168.1.200:9100 或 Windows 打印机名称")

        form.addRow("服务器地址", self.inp_server)
        form.addRow("赛事编号", self.inp_contest)
        form.addRow("机房范围", self.inp_room)
        form.addRow("连接方式", self.cmb_backend)
        form.addRow("打印机地址", self.inp_target)
        layout.addLayout(form)

        foot = QHBoxLayout()
        foot.addStretch(1)
        btn_cancel = QPushButton("取消")
        btn_save = QPushButton("保存设置")
        btn_save.setObjectName("PrimaryBtn")
        btn_cancel.clicked.connect(self.reject)
        btn_save.clicked.connect(self._save)
        foot.addWidget(btn_cancel)
        foot.addWidget(btn_save)
        layout.addLayout(foot)

    def _save(self) -> None:
        backend = str(self.cmb_backend.currentData())
        target = self.inp_target.text().strip()
        self.coordinator.escpos.configure(backend, target)
        self.coordinator.store.set_config("printer_backend", backend)
        self.coordinator.store.set_config("printer_target", target)
        server = self.inp_server.text().strip().rstrip("/")
        if server and not server.lower().startswith(("http://", "https://")):
            server = "http://" + server
        contest = self.inp_contest.text().strip() or self.agent.contest_id
        room = self.inp_room.text().strip()
        changed = server and server != self.agent.server_url
        # 持久化：下次不带 --server/--contest/--room 启动时沿用（由启动器启动时以启动器配置为准）
        if server:
            self.coordinator.store.set_config("server_url", server)
        self.coordinator.store.set_config("contest_id", contest)
        self.coordinator.store.set_config("room_id", room)
        spooler = getattr(self.coordinator, "pdf_spooler", None)
        if server and spooler is not None and hasattr(spooler, "server_url"):
            spooler.server_url = server
        self.agent.apply_connection(server, contest, room)
        if changed:
            QMessageBox.information(self, "打印站设置", f"已保存，正在连接新服务器：{server}")
        self.accept()


class PrinterWorkstationWindow(QMainWindow):
    """Qt (`PySide6`) Dual-Mode Printer Workstation Window."""

    def __init__(self, coordinator: PrintCoordinator, agent: ControlPlaneAgent) -> None:
        super().__init__()
        self.coordinator = coordinator
        self.agent = agent
        self.signals = _BridgeSignals()
        self.signals.state_updated.connect(self.refresh_ui)

        self._filter_mode = "all"
        self._selected_task: Dict[str, Any] = {}
        # 服务器位图预览缓存：task_id -> PNG 字节（None 表示获取失败，退回文本预览）
        self._png_cache: Dict[str, Any] = {}
        self._png_inflight: set = set()
        self.signals.preview_ready.connect(self._on_preview_ready)
        is_balloon = agent.mode == "balloon_printer"
        mode_title = "气球打印站" if is_balloon else "代码打印站"
        self.setWindowTitle(f"XCPC Hub · {mode_title}")
        self.resize(1260, 780)
        self.setMinimumSize(1040, 640)
        self.setStyleSheet(PRINTER_WORKSTATION_QSS)

        self._build_ui()
        self._bind_shortcuts()

        # Thread-safe callbacks from background WebSocket & spooler threads
        self.coordinator.on_state_changed = lambda: self.signals.state_updated.emit()
        self.agent.on_status_change = lambda: self.signals.state_updated.emit()

        self._poll_timer = QTimer(self)
        self._poll_timer.timeout.connect(self.refresh_ui)
        self._poll_timer.start(2500)

        self.refresh_ui()

    def _bind_shortcuts(self) -> None:
        act_settings = QAction("本机设置", self)
        act_settings.setShortcut(QKeySequence("Ctrl+Alt+S"))
        act_settings.triggered.connect(self._prompt_pin_and_open_settings)
        self.addAction(act_settings)

    def _build_ui(self) -> None:
        central = QWidget(self)
        self.setCentralWidget(central)
        root = QVBoxLayout(central)
        root.setContentsMargins(0, 0, 0, 0)
        root.setSpacing(0)

        # 1. Top Operational Bar
        topbar = QFrame()
        topbar.setObjectName("TopBar")
        topbar.setFixedHeight(60)
        tb = QHBoxLayout(topbar)
        tb.setContentsMargins(18, 0, 18, 0)
        tb.setSpacing(12)

        logo_lbl = QLabel()
        logo_path = Path(__file__).resolve().parent.parent / "assets" / "xcpc-logo.png"
        if logo_path.exists():
            pix = QPixmap(str(logo_path)).scaled(32, 32, Qt.AspectRatioMode.KeepAspectRatio, Qt.TransformationMode.SmoothTransformation)
            logo_lbl.setPixmap(pix)
        tb.addWidget(logo_lbl)

        is_balloon = self.agent.mode == "balloon_printer"
        title_box = QVBoxLayout()
        title_box.setSpacing(1)
        lbl_title = QLabel("XCPC Hub · 气球打印站" if is_balloon else "XCPC Hub · 代码打印站")
        lbl_title.setObjectName("TitleLabel")
        self.lbl_scope = QLabel("")
        self.lbl_scope.setObjectName("SubLabel")
        title_box.addWidget(lbl_title)
        title_box.addWidget(self.lbl_scope)
        tb.addLayout(title_box)

        tb.addSpacing(12)
        self.lbl_conn = QLabel("正在连接服务器")
        self.lbl_conn.setObjectName("StatusWarn")
        tb.addWidget(self.lbl_conn)

        self.lbl_printer = QLabel("打印机就绪")
        self.lbl_printer.setObjectName("StatusOk")
        tb.addWidget(self.lbl_printer)

        tb.addStretch(1)

        # 缺纸模拟仅用于调试（XCPC_PRINTER_DEBUG=1）；正式运行时由打印失败自动触发
        if os.environ.get("XCPC_PRINTER_DEBUG") == "1":
            btn_paper_sim = QPushButton("切换缺纸模拟")
            btn_paper_sim.clicked.connect(self._toggle_paper_out)
            tb.addWidget(btn_paper_sim)

        btn_test = QPushButton("打印测试页")
        btn_test.clicked.connect(self._print_test_page)
        tb.addWidget(btn_test)

        self.btn_pause = QPushButton("暂停出纸")
        self.btn_pause.setObjectName("WarnBtn")
        self.btn_pause.clicked.connect(self._toggle_pause)
        tb.addWidget(self.btn_pause)

        btn_cfg = QPushButton("设置")
        btn_cfg.clicked.connect(self._prompt_pin_and_open_settings)
        tb.addWidget(btn_cfg)

        root.addWidget(topbar)

        # 2. Body Workspace
        body_wrap = QWidget()
        body = QVBoxLayout(body_wrap)
        body.setContentsMargins(16, 14, 16, 14)
        body.setSpacing(12)

        # Paper-Out / Jam Red Alert Banner (Doc 15 §3.3 & §4.3)
        self.paper_banner = QFrame()
        self.paper_banner.setObjectName("PaperAlertBanner")
        pb = QHBoxLayout(self.paper_banner)
        pb.setContentsMargins(16, 10, 16, 10)
        lbl_err = QLabel("打印已暂停，待打印任务已排队。请检查纸张后继续打印。")
        lbl_err.setWordWrap(True)
        self.lbl_paper_err = lbl_err
        lbl_err.setStyleSheet("color: #991b1b; font-weight: 600;")
        pb.addWidget(lbl_err, 1)
        btn_resume_paper = QPushButton("继续打印")
        btn_resume_paper.setObjectName("DangerBtn")
        btn_resume_paper.clicked.connect(self._resume_after_paper)
        pb.addWidget(btn_resume_paper)
        self.paper_banner.setVisible(False)
        body.addWidget(self.paper_banner)

        # Main Two-Column Split (Queue Table + Live Ticket/Cover Preview)
        cols = QHBoxLayout()
        cols.setSpacing(14)

        # Left Queue Card
        left_card = QFrame()
        left_card.setObjectName("Card")
        lc = QVBoxLayout(left_card)
        lc.setContentsMargins(14, 14, 14, 14)
        lc.setSpacing(10)

        filter_row = QHBoxLayout()
        self.filter_btns: Dict[str, QPushButton] = {}
        for key, text in [("all", "全部任务"), ("pending", "待打印"), ("done", "已打印"), ("failed", "异常")]:
            b = QPushButton(text)
            b.clicked.connect(lambda _checked=False, k=key: self._set_filter(k))
            filter_row.addWidget(b)
            self.filter_btns[key] = b
        filter_row.addStretch(1)

        btn_reprint = QPushButton("补打小票" if is_balloon else "补打代码")
        btn_reprint.setObjectName("PrimaryBtn")
        btn_reprint.clicked.connect(self._reprint_selected)
        filter_row.addWidget(btn_reprint)
        lc.addLayout(filter_row)

        self.table = QTableWidget(0, 6)
        if is_balloon:
            self.table.setHorizontalHeaderLabels(["单号", "机位号", "题目", "一血", "状态", "补打次数"])
        else:
            self.table.setHorizontalHeaderLabels(["单号", "机位号", "文件名", "页数", "状态", "补打次数"])
        self.table.horizontalHeader().setSectionResizeMode(QHeaderView.ResizeMode.Stretch)
        self.table.verticalHeader().setVisible(False)
        self.table.setSelectionBehavior(QTableWidget.SelectionBehavior.SelectRows)
        self.table.setEditTriggers(QTableWidget.EditTrigger.NoEditTriggers)
        self.table.itemSelectionChanged.connect(self._on_row_selected)
        lc.addWidget(self.table, 1)

        cols.addWidget(left_card, 7)

        # Right Preview Card
        right_card = QFrame()
        right_card.setObjectName("Card")
        rc = QVBoxLayout(right_card)
        rc.setContentsMargins(16, 16, 16, 16)
        rc.setSpacing(10)

        pv_head = QLabel("小票预览" if is_balloon else "代码预览")
        pv_head.setObjectName("TitleLabel")
        rc.addWidget(pv_head)

        self.preview_paper = QLabel()
        self.preview_paper.setAlignment(Qt.AlignmentFlag.AlignTop | Qt.AlignmentFlag.AlignHCenter)
        self.preview_paper.setWordWrap(True)
        self.preview_paper.setFont(QFont("Consolas", 10))
        self.preview_paper.setStyleSheet(
            "background-color: #fffef9; border: 1px dashed #94a3b8; border-radius: 8px; padding: 18px; color: #0f172a;"
        )
        rc.addWidget(self.preview_paper, 1)

        cols.addWidget(right_card, 4)
        body.addLayout(cols, 1)

        root.addWidget(body_wrap, 1)

    def _set_filter(self, key: str) -> None:
        self._filter_mode = key
        self.refresh_ui()

    def _toggle_pause(self) -> None:
        new_paused = not self.coordinator.paused
        self.agent.push_pause_to_server(new_paused)
        self.refresh_ui()

    def _toggle_paper_out(self) -> None:
        self.coordinator.set_paper_out(not self.coordinator.paper_out)
        self.refresh_ui()

    def _resume_after_paper(self) -> None:
        self.coordinator.set_paper_out(False)
        self.agent.push_pause_to_server(False)
        self.refresh_ui()

    def _print_test_page(self) -> None:
        try:
            tpl = self.coordinator.get_template()
            raw = build_self_test_escpos_bytes(tpl.paper_width_mm, self.agent.client_id or "WORKSTATION")
            self.coordinator.escpos.dispatch_bytes(raw, meta={"doc_name": "XCPC Self-Test"})
            message = "已生成测试页。"
            if self.coordinator.escpos.backend_kind != "memory":
                message = "已发送测试页，请检查出纸。"
            QMessageBox.information(self, "打印测试页", message)
        except Exception:
            QMessageBox.warning(self, "打印失败", "无法打印测试页，请检查打印机连接后重试。")

    def _prompt_pin_and_open_settings(self) -> None:
        pin, ok = QInputDialog.getText(
            self,
            "管理员口令验证",
            "输入管理口令后打开打印站设置。",
            QLineEdit.EchoMode.Password,
        )
        if not ok:
            return
        if not pin.strip():
            QMessageBox.warning(self, "未输入口令", "请输入当前赛事的维护口令。")
            return
        try:
            verified = self.agent.verify_admin_pin(pin)
        except MaintenancePinUnavailableError as exc:
            QMessageBox.warning(self, "暂时无法验证口令", str(exc))
            return
        if not verified:
            QMessageBox.warning(self, "口令错误", "管理口令有误，请重新输入。")
            return
        dlg = PrinterSettingsDialog(self, self.coordinator, self.agent)
        if dlg.exec() == QDialog.DialogCode.Accepted:
            self.refresh_ui()

    def _list_current_tasks(self) -> List[Dict[str, Any]]:
        rows = self.coordinator.store.list_history(limit=200)
        if self._filter_mode == "pending":
            return [r for r in rows if (r.get("_local_status") or r.get("status")) in ("PENDING", "QUEUED", "PRINTING")]
        if self._filter_mode == "done":
            return [r for r in rows if (r.get("_local_status") or r.get("status")) in ("PRINTED", "DELIVERED")]
        if self._filter_mode == "failed":
            return [r for r in rows if (r.get("_local_status") or r.get("status")) == "FAILED"]
        return rows

    def _on_row_selected(self) -> None:
        items = self.table.selectedItems()
        if not items:
            return
        row_idx = items[0].row()
        tasks = self._list_current_tasks()
        if 0 <= row_idx < len(tasks):
            self._selected_task = tasks[row_idx]
            self._render_preview()

    def _reprint_selected(self) -> None:
        tid = str(self._selected_task.get("id") or self._selected_task.get("task_id") or "")
        if not tid or tid.startswith("demo"):
            QMessageBox.information(self, "补打提示", "请先选择要补打的任务。")
            return
        try:
            self.agent.request_reprint(tid)
            self.refresh_ui()
        except Exception:
            QMessageBox.warning(self, "补打失败", "无法补打，请检查打印机连接和纸张后重试。")

    def _start_png_fetch(self, tid: str) -> None:
        if tid in self._png_inflight:
            return
        self._png_inflight.add(tid)

        def work() -> None:
            data = self.agent.fetch_receipt_png(tid)
            self._png_cache[tid] = data
            self._png_inflight.discard(tid)
            self.signals.preview_ready.emit(tid)

        threading.Thread(target=work, daemon=True).start()

    def _on_preview_ready(self, tid: str) -> None:
        cur = str(self._selected_task.get("id") or self._selected_task.get("task_id") or "")
        if cur == tid:
            self._render_preview()

    def _render_preview(self) -> None:
        real = bool(self._selected_task)
        t = self._selected_task or sample_preview_task()
        tpl = self.coordinator.get_template()
        tid = str(t.get("id") or t.get("task_id") or "") if real else ""
        # 气球模式：优先显示服务器按位图模板渲染的真实小票（与出纸一致）
        if self.agent.mode != "code_printer" and tid and not tid.startswith("demo"):
            if tid in self._png_cache:
                data = self._png_cache[tid]
                if data:
                    pm = QPixmap()
                    if pm.loadFromData(data):
                        width = max(200, self.preview_paper.width() - 40)
                        if pm.width() > width:
                            pm = pm.scaledToWidth(width, Qt.TransformationMode.SmoothTransformation)
                        self.preview_paper.setPixmap(pm)
                        return
            else:
                self._start_png_fetch(tid)
        sample_note = "" if real else "（暂无选中任务，以下为示例）\n\n"
        if self.agent.mode == "code_printer":
            seat = t.get("seat_code") or t.get("seat_id") or "—"
            team = t.get("team_name") or "—"
            fname = t.get("filename") or "—"
            pages = t.get("pages") or "—"
            text = (
                f"{sample_note}"
                "==============================\n"
                "     XCPC 赛场代码打印封面\n"
                "==============================\n\n"
                f"  机位号 {seat}\n"
                f"  参赛名称 {team}\n"
                f"  文件名 {fname}\n"
                f"  页数 {pages} 页\n\n"
                "------------------------------\n"
                "  代码正文见打印件\n"
                "------------------------------\n"
                "请核对机位号后送到机位"
            )
        else:
            seat = t.get("seat_code") or t.get("seat_id") or "—"
            prob = t.get("problem_label") or t.get("problem_index") or "—"
            color = t.get("color_name") or t.get("balloon_color") or ""
            team = t.get("team_name") or "—"
            fb = "全场一血\n" if t.get("is_first_blood") else ""
            header_txt = getattr(tpl, "header_text", "XCPC 气球小票")
            footer_txt = getattr(tpl, "footer_text", "请核对机位号后悬挂气球")
            text = (
                f"{sample_note}"
                f"{header_txt}\n"
                "------------------------------\n"
                f"机位号 {seat}\n"
                f"题目 {prob} · {color}气球\n"
                f"{fb}"
                f"参赛名称 {team}\n"
                "------------------------------\n"
                "[派送二维码]\n"
                "------------------------------\n"
                f"{footer_txt}"
            )
        self.preview_paper.setText(text)

    def refresh_ui(self) -> None:
        connection = PRINTER_CONNECTIONS.get(self.coordinator.escpos.backend_kind, "自定义连接")
        self.lbl_scope.setText(
            f"赛事 {self.agent.contest_id} · 范围 {self.agent.room_id or '全场'} · {connection}"
        )

        if getattr(self.agent, "ws_connected", False):
            self.lbl_conn.setText("已连接服务器")
            self.lbl_conn.setObjectName("StatusOk")
        else:
            self.lbl_conn.setText("正在重连")
            self.lbl_conn.setObjectName("StatusWarn")
        self.lbl_conn.style().unpolish(self.lbl_conn)
        self.lbl_conn.style().polish(self.lbl_conn)

        self.paper_banner.setVisible(bool(self.coordinator.paper_out))
        fault = str(getattr(self.coordinator, "last_fault", "") or "")
        pending_n = len(self.coordinator.store.list_pending_queue())
        if fault:
            self.lbl_paper_err.setText(
                f"打印机异常，已暂停出纸，{pending_n} 个任务在本地排队。"
                f"请检查纸张、卡纸和打印机连接后点“继续打印”。（{fault[:80]}）"
            )
        else:
            self.lbl_paper_err.setText(f"打印已暂停，{pending_n} 个任务在本地排队。请检查纸张后继续打印。")

        if self.coordinator.paper_out:
            self.lbl_printer.setText("打印机异常" if fault else "打印机缺纸")
            self.lbl_printer.setObjectName("StatusDanger")
        elif self.coordinator.paused:
            self.lbl_printer.setText("已暂停出纸")
            self.lbl_printer.setObjectName("StatusWarn")
        else:
            self.lbl_printer.setText("打印机就绪")
            self.lbl_printer.setObjectName("StatusOk")
        self.lbl_printer.style().unpolish(self.lbl_printer)
        self.lbl_printer.style().polish(self.lbl_printer)

        self.btn_pause.setText("恢复出纸" if self.coordinator.paused else "暂停出纸")

        for k, btn in self.filter_btns.items():
            btn.setObjectName("PrimaryBtn" if k == self._filter_mode else "")
            btn.style().unpolish(btn)
            btn.style().polish(btn)

        tasks = self._list_current_tasks()
        self.table.setRowCount(len(tasks))
        is_balloon = self.agent.mode == "balloon_printer"
        for row_i, item in enumerate(tasks):
            tid = str(item.get("id") or item.get("task_id") or "")
            seat = str(item.get("seat_code") or item.get("seat_id") or "—")
            col2 = str(item.get("problem_label") or item.get("problem_index") or "A") if is_balloon else str(item.get("filename") or "code.cpp")
            col3 = ("一血" if item.get("is_first_blood") else "—") if is_balloon else f"{item.get('pages') or 1} 页"
            raw_st = str(item.get("_local_status") or item.get("status") or "PENDING")
            st_cn = STATUS_CN.get(raw_st, "状态待确认")
            reprints = str(item.get("reprint_count") or 0)

            for col_i, val in enumerate([tid[-8:], seat, col2, col3, st_cn, reprints]):
                cell = QTableWidgetItem(val)
                cell.setTextAlignment(Qt.AlignmentFlag.AlignCenter if col_i in (2, 3, 4, 5) else Qt.AlignmentFlag.AlignVCenter | Qt.AlignmentFlag.AlignLeft)
                self.table.setItem(row_i, col_i, cell)

        self._render_preview()
