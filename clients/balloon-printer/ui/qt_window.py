"""Standalone Balloon Workstation & Code Laser Print Workstation UI (`ui/qt_window.py`).

Supports two distinct client roles:
1. Balloon Client (`balloon_printer` / `balloon-client`):
   - Dedicated Balloon Delivery & Thermal Ticket Workstation with KPI summary cards,
     colored problem badges, barcode/QR scan or one-click delivery signoff (`POST /balloons/{id}/delivered`),
     synthesized PCM WAV incoming-order chimes, and live 58/80mm raster receipt preview.
2. Code Print Client (`code_printer` / `print-client`):
   - A4 Laser Code Print Spooler Workstation with incoming chime, fault/paper-out queue recovery,
     reprint controls, and cover preview.

Both clients synchronize the global maintenance password (`#2`) and implement bidirectional
launcher watchdog + graceful exit code `42` / `graceful_exit.flag` (`#22`).
"""

from __future__ import annotations

import os
import threading
from pathlib import Path
from typing import Any, Dict, List

from PySide6.QtCore import QObject, QTimer, Qt, Signal
from PySide6.QtGui import QAction, QCloseEvent, QColor, QFont, QKeySequence, QPixmap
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

GRACEFUL_EXIT_CODE = 42

STATUS_CN = {
    "PENDING": "待派送/待打",
    "PAUSED_QUEUED": "暂停排队中",
    "QUEUED": "排队中",
    "PRINTING": "打印中",
    "PRINTED": "已出票待送",
    "DELIVERED": "已送达",
    "FAILED": "打印异常",
}

PRINTER_CONNECTIONS = {
    "memory": "纯电子看板 / 仅预览（不接打印机）",
    "win32raw": "Windows 本机打印机",
    "tcp9100": "网络热敏机 (TCP 9100)",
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
        is_balloon = agent.mode == "balloon_printer"
        self.setWindowTitle("气球客户端设置" if is_balloon else "代码打印端设置")
        self.setMinimumWidth(460)

        layout = QVBoxLayout(self)
        form = QFormLayout()

        self.inp_server = QLineEdit(agent.server_url)
        self.inp_contest = QLineEdit(agent.contest_id)
        self.inp_room = QLineEdit(agent.room_id or "")
        self.inp_room.setPlaceholderText("留空则接收全场任务")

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
        form.addRow("出票方式" if is_balloon else "打印机方式", self.cmb_backend)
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
        if server:
            self.coordinator.store.set_config("server_url", server)
        self.coordinator.store.set_config("contest_id", contest)
        self.coordinator.store.set_config("room_id", room)
        spooler = getattr(self.coordinator, "pdf_spooler", None)
        if server and spooler is not None and hasattr(spooler, "server_url"):
            spooler.server_url = server
        self.agent.apply_connection(server, contest, room)
        if changed:
            QMessageBox.information(self, "设置已保存", f"正在连接新服务器：{server}")
        self.accept()


class PrinterWorkstationWindow(QMainWindow):
    """Qt (`PySide6`) Standalone Balloon Client & Code Printer Workstation Window."""

    def __init__(self, coordinator: PrintCoordinator, agent: ControlPlaneAgent) -> None:
        super().__init__()
        self.coordinator = coordinator
        self.agent = agent
        self.exit_code_override: int = 0
        self._confirmed_quit: bool = False
        self.signals = _BridgeSignals()
        self.signals.state_updated.connect(self.refresh_ui)

        self._filter_mode = "all"
        self._selected_task: Dict[str, Any] = {}
        self._png_cache: Dict[str, Any] = {}
        self._png_inflight: set = set()
        self.signals.preview_ready.connect(self._on_preview_ready)
        is_balloon = agent.mode == "balloon_printer"
        mode_title = "气球派送客户端" if is_balloon else "代码打印客户端"
        self.setWindowTitle(f"XCPC Hub · {mode_title}")
        self.resize(1320, 810)
        self.setMinimumSize(1060, 660)
        self.setStyleSheet(PRINTER_WORKSTATION_QSS)

        # Restore persisted audio mute preference
        ann = getattr(self.coordinator, "audio_announcer", None)
        saved_mute = self.coordinator.store.get_config("audio_muted", None)
        if ann is not None and saved_mute is not None:
            ann.set_muted(bool(saved_mute))

        self._build_ui()
        self._bind_shortcuts()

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

        is_balloon = self.agent.mode == "balloon_printer"

        # 1. Top Operational Bar
        topbar = QFrame()
        topbar.setObjectName("TopBar")
        topbar.setFixedHeight(62)
        tb = QHBoxLayout(topbar)
        tb.setContentsMargins(18, 0, 18, 0)
        tb.setSpacing(10)

        logo_lbl = QLabel()
        logo_path = Path(__file__).resolve().parent.parent / "assets" / "xcpc-logo.png"
        if logo_path.exists():
            pix = QPixmap(str(logo_path)).scaled(
                32, 32, Qt.AspectRatioMode.KeepAspectRatio, Qt.TransformationMode.SmoothTransformation
            )
            logo_lbl.setPixmap(pix)
        tb.addWidget(logo_lbl)

        title_box = QVBoxLayout()
        title_box.setSpacing(1)
        lbl_title = QLabel("XCPC Hub · 气球派送客户端" if is_balloon else "XCPC Hub · 代码打印客户端")
        lbl_title.setObjectName("TitleLabel")
        self.lbl_scope = QLabel("")
        self.lbl_scope.setObjectName("SubLabel")
        title_box.addWidget(lbl_title)
        title_box.addWidget(self.lbl_scope)
        tb.addLayout(title_box)

        tb.addSpacing(10)
        self.lbl_conn = QLabel("正在连接服务器")
        self.lbl_conn.setObjectName("StatusWarn")
        tb.addWidget(self.lbl_conn)

        self.lbl_printer = QLabel("工作台就绪")
        self.lbl_printer.setObjectName("StatusOk")
        tb.addWidget(self.lbl_printer)

        tb.addStretch(1)

        if os.environ.get("XCPC_PRINTER_DEBUG") == "1":
            btn_paper_sim = QPushButton("切换缺纸模拟")
            btn_paper_sim.clicked.connect(self._toggle_paper_out)
            tb.addWidget(btn_paper_sim)

        self.btn_sound = QPushButton("提示音：开启")
        self.btn_sound.clicked.connect(self._toggle_audio_mute)
        tb.addWidget(self.btn_sound)

        btn_chime_test = QPushButton("试听铃声")
        btn_chime_test.clicked.connect(self._test_audio_chime)
        tb.addWidget(btn_chime_test)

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

        btn_quit = QPushButton("退出客户端")
        btn_quit.setObjectName("DangerBtn")
        btn_quit.clicked.connect(self.close)
        tb.addWidget(btn_quit)

        root.addWidget(topbar)

        # 2. Body Workspace
        body_wrap = QWidget()
        body = QVBoxLayout(body_wrap)
        body.setContentsMargins(16, 14, 16, 14)
        body.setSpacing(12)

        # Paper-Out / Jam Red Alert Banner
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

        # Dedicated Balloon Workstation KPI + Scan/Deliver Strip (#21)
        if is_balloon:
            kpi_bar = QFrame()
            kpi_bar.setObjectName("Card")
            kl = QHBoxLayout(kpi_bar)
            kl.setContentsMargins(16, 10, 16, 10)
            kl.setSpacing(18)

            self.lbl_kpi_todo = QLabel("待送气球：0")
            self.lbl_kpi_todo.setStyleSheet("font-size: 14px; font-weight: 700; color: #d97706;")
            self.lbl_kpi_done = QLabel("已送达：0")
            self.lbl_kpi_done.setStyleSheet("font-size: 14px; font-weight: 700; color: #059669;")
            self.lbl_kpi_fb = QLabel("全场一血：0")
            self.lbl_kpi_fb.setStyleSheet("font-size: 14px; font-weight: 700; color: #dc2626;")

            kl.addWidget(self.lbl_kpi_todo)
            kl.addWidget(self.lbl_kpi_done)
            kl.addWidget(self.lbl_kpi_fb)
            kl.addStretch(1)

            self.inp_scan = QLineEdit()
            self.inp_scan.setPlaceholderText("扫码枪扫描小票码或输入单号回车核销送达…")
            self.inp_scan.setMinimumWidth(290)
            self.inp_scan.returnPressed.connect(self._deliver_by_scan_input)
            kl.addWidget(self.inp_scan)

            btn_scan_ok = QPushButton("核销单号")
            btn_scan_ok.clicked.connect(self._deliver_by_scan_input)
            kl.addWidget(btn_scan_ok)

            body.addWidget(kpi_bar)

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
        tabs = (
            [("all", "全部气球"), ("pending", "待派送"), ("done", "已送达"), ("failed", "打印异常")]
            if is_balloon
            else [("all", "全部任务"), ("pending", "待打印"), ("done", "已打印"), ("failed", "异常")]
        )
        for key, text in tabs:
            b = QPushButton(text)
            b.clicked.connect(lambda _checked=False, k=key: self._set_filter(k))
            filter_row.addWidget(b)
            self.filter_btns[key] = b
        filter_row.addStretch(1)

        if is_balloon:
            btn_deliver = QPushButton("标记选中已送达")
            btn_deliver.setObjectName("PrimaryBtn")
            btn_deliver.clicked.connect(self._deliver_selected)
            filter_row.addWidget(btn_deliver)

        btn_reprint = QPushButton("补打小票" if is_balloon else "补打代码")
        if not is_balloon:
            btn_reprint.setObjectName("PrimaryBtn")
        btn_reprint.clicked.connect(self._reprint_selected)
        filter_row.addWidget(btn_reprint)
        lc.addLayout(filter_row)

        if is_balloon:
            self.table = QTableWidget(0, 7)
            self.table.setHorizontalHeaderLabels(["单号", "机位号", "参赛队伍", "题目与气球", "一血", "状态", "补打"])
        else:
            self.table = QTableWidget(0, 6)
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

        pv_head = QLabel("气球派送单 / 小票预览" if is_balloon else "代码打印封面预览")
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

    def _toggle_audio_mute(self) -> None:
        ann = getattr(self.coordinator, "audio_announcer", None)
        if ann is None:
            return
        new_muted = not ann.muted
        ann.set_muted(new_muted)
        self.coordinator.store.set_config("audio_muted", new_muted)
        self.refresh_ui()

    def _test_audio_chime(self) -> None:
        ann = getattr(self.coordinator, "audio_announcer", None)
        if ann is not None and hasattr(ann, "play_test_chime"):
            ann.play_test_chime()
        else:
            QMessageBox.information(self, "提示音测试", "当前处于静音或无声测试模式。")

    def _deliver_by_scan_input(self) -> None:
        if not hasattr(self, "inp_scan"):
            return
        code = self.inp_scan.text().strip()
        if not code:
            return
        try:
            self.agent.mark_balloon_delivered(code)
            self.inp_scan.clear()
            self.refresh_ui()
        except Exception as exc:
            QMessageBox.warning(self, "核销失败", f"无法标记已送达：{exc}")

    def _deliver_selected(self) -> None:
        tid = str(self._selected_task.get("id") or self._selected_task.get("task_id") or "")
        if not tid or tid.startswith("demo"):
            QMessageBox.information(self, "派送提示", "请先在左侧列表中选择要标记送达的气球任务。")
            return
        try:
            self.agent.mark_balloon_delivered(tid)
            self.refresh_ui()
        except Exception as exc:
            QMessageBox.warning(self, "标记送达失败", f"服务器核销未成功：{exc}")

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
            "维护密码验证",
            "请输入全局维护密码后打开工作站设置：",
            QLineEdit.EchoMode.Password,
        )
        if not ok:
            return
        if not pin.strip():
            QMessageBox.warning(self, "未输入密码", "请输入全局维护密码。")
            return
        try:
            verified = self.agent.verify_admin_pin(pin)
        except MaintenancePinUnavailableError as exc:
            QMessageBox.warning(self, "暂时无法验证密码", str(exc))
            return
        if not verified:
            QMessageBox.warning(self, "密码错误", "全局维护密码有误，请重新输入。")
            return
        dlg = PrinterSettingsDialog(self, self.coordinator, self.agent)
        if dlg.exec() == QDialog.DialogCode.Accepted:
            self.refresh_ui()

    def closeEvent(self, event: QCloseEvent) -> None:  # noqa: N802
        """Legitimate close confirmation: writes `graceful_exit.flag` and exits with code 42 so launcher stops (#22)."""
        if self._confirmed_quit or os.environ.get("QT_QPA_PLATFORM") == "offscreen":
            self.agent.mark_graceful_exit()
            self.exit_code_override = GRACEFUL_EXIT_CODE
            event.accept()
            return

        text, ok = QInputDialog.getText(
            self,
            "确认退出客户端",
            "退出客户端将同时结束后台启动器守护进程。\n请输入“退出”或全局维护密码确认关闭：",
            QLineEdit.EchoMode.Normal,
        )
        if not ok:
            event.ignore()
            return
        val = text.strip()
        allowed = val == "退出"
        if not allowed and val:
            try:
                allowed = self.agent.verify_admin_pin(val)
            except Exception:
                allowed = False
        if not allowed:
            QMessageBox.warning(self, "未确认退出", "请输入“退出”或正确的全局维护密码以关闭客户端。")
            event.ignore()
            return

        self._confirmed_quit = True
        self.agent.mark_graceful_exit()
        self.exit_code_override = GRACEFUL_EXIT_CODE
        event.accept()

    def _list_current_tasks(self) -> List[Dict[str, Any]]:
        rows = self.coordinator.store.list_history(limit=200)
        is_balloon = self.agent.mode == "balloon_printer"
        if self._filter_mode == "pending":
            if is_balloon:
                return [
                    r
                    for r in rows
                    if (r.get("status") != "DELIVERED")
                    and (r.get("_local_status") or r.get("status")) != "DELIVERED"
                ]
            return [
                r
                for r in rows
                if (r.get("_local_status") or r.get("status")) in ("PENDING", "PAUSED_QUEUED", "QUEUED", "PRINTING")
            ]
        if self._filter_mode == "done":
            if is_balloon:
                return [
                    r
                    for r in rows
                    if r.get("status") == "DELIVERED" or (r.get("_local_status") or r.get("status")) == "DELIVERED"
                ]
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
            room = t.get("room_name") or t.get("room_id") or ""
            prob = t.get("problem_label") or t.get("problem_index") or "—"
            color = t.get("color_name") or t.get("balloon_color") or ""
            team = t.get("team_name") or "—"
            fb = "【全场一血】\n" if t.get("is_first_blood") else ""
            header_txt = getattr(tpl, "header_text", "XCPC 气球派送单")
            footer_txt = getattr(tpl, "footer_text", "请核对机位号后悬挂气球")
            room_line = f"所属机房 {room}\n" if room else ""
            text = (
                f"{sample_note}"
                f"{header_txt}\n"
                "------------------------------\n"
                f"{room_line}"
                f"机位号 {seat}\n"
                f"题目 {prob} · {color}气球\n"
                f"{fb}"
                f"参赛名称 {team}\n"
                "------------------------------\n"
                "[派送核销二维码]\n"
                "------------------------------\n"
                f"{footer_txt}"
            )
        self.preview_paper.setText(text)

    def refresh_ui(self) -> None:
        connection = PRINTER_CONNECTIONS.get(self.coordinator.escpos.backend_kind, "自定义连接")
        self.lbl_scope.setText(
            f"赛事 {self.agent.contest_id} · 范围 {self.agent.room_id or '全场'} · {connection}"
        )

        ann = getattr(self.coordinator, "audio_announcer", None)
        if ann is not None and hasattr(self, "btn_sound"):
            self.btn_sound.setText("提示音：已静音" if ann.muted else "提示音：开启")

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
            self.lbl_printer.setText("工作台就绪")
            self.lbl_printer.setObjectName("StatusOk")
        self.lbl_printer.style().unpolish(self.lbl_printer)
        self.lbl_printer.style().polish(self.lbl_printer)

        self.btn_pause.setText("恢复出纸" if self.coordinator.paused else "暂停出纸")

        for k, btn in self.filter_btns.items():
            btn.setObjectName("PrimaryBtn" if k == self._filter_mode else "")
            btn.style().unpolish(btn)
            btn.style().polish(btn)

        all_rows = self.coordinator.store.list_history(limit=200)
        is_balloon = self.agent.mode == "balloon_printer"
        if is_balloon and hasattr(self, "lbl_kpi_todo"):
            done_cnt = sum(
                1
                for r in all_rows
                if r.get("status") == "DELIVERED" or (r.get("_local_status") or r.get("status")) == "DELIVERED"
            )
            todo_cnt = max(0, len(all_rows) - done_cnt)
            fb_cnt = sum(1 for r in all_rows if r.get("is_first_blood"))
            self.lbl_kpi_todo.setText(f"待送气球：{todo_cnt}")
            self.lbl_kpi_done.setText(f"已送达：{done_cnt}")
            self.lbl_kpi_fb.setText(f"全场一血：{fb_cnt}")

        tasks = self._list_current_tasks()
        self.table.setRowCount(len(tasks))
        for row_i, item in enumerate(tasks):
            tid = str(item.get("id") or item.get("task_id") or "")
            seat = str(item.get("seat_code") or item.get("seat_id") or "—")
            raw_st = (
                "DELIVERED"
                if item.get("status") == "DELIVERED"
                else str(item.get("_local_status") or item.get("status") or "PENDING")
            )
            st_cn = STATUS_CN.get(raw_st, "状态待确认")
            reprints = str(item.get("reprint_count") or 0)

            if is_balloon:
                team_nm = str(item.get("team_name") or item.get("team_id") or "—")
                prob = str(item.get("problem_label") or item.get("problem_index") or "A")
                color_nm = str(item.get("color_name") or "")
                prob_txt = f"{prob} · {color_nm}" if color_nm else prob
                fb_txt = "一血" if item.get("is_first_blood") else "—"
                vals = [tid[-8:], seat, team_nm, prob_txt, fb_txt, st_cn, reprints]
                for col_i, val in enumerate(vals):
                    cell = QTableWidgetItem(val)
                    cell.setTextAlignment(
                        Qt.AlignmentFlag.AlignCenter
                        if col_i in (3, 4, 5, 6)
                        else Qt.AlignmentFlag.AlignVCenter | Qt.AlignmentFlag.AlignLeft
                    )
                    if col_i == 3 and item.get("rgb"):
                        c = QColor(str(item.get("rgb")))
                        if c.isValid():
                            c.setAlpha(45)
                            cell.setBackground(c)
                    self.table.setItem(row_i, col_i, cell)
            else:
                fname = str(item.get("filename") or "code.cpp")
                pages_txt = f"{item.get('pages') or 1} 页"
                for col_i, val in enumerate([tid[-8:], seat, fname, pages_txt, st_cn, reprints]):
                    cell = QTableWidgetItem(val)
                    cell.setTextAlignment(
                        Qt.AlignmentFlag.AlignCenter
                        if col_i in (2, 3, 4, 5)
                        else Qt.AlignmentFlag.AlignVCenter | Qt.AlignmentFlag.AlignLeft
                    )
                    self.table.setItem(row_i, col_i, cell)

        self._render_preview()
