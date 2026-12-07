"""XCPC-Hub Balloon ESC/POS Receipt & Code Laser Print Client (`main.py`).

Supports both Qt (`PySide6`) GUI workstation mode (default, Doc 15 §6) and `--headless` daemon mode,
as well as `--mode balloon_printer` (ESC/POS 58/80mm thermal printer) and `--mode code_printer` (A4 laser PDF spooler).
"""

from __future__ import annotations

import argparse
import os
import signal
import sys
import time
from pathlib import Path

from agent.control_ws import ControlPlaneAgent
from printer.audio_announcer import AudioAnnouncer
from printer.escpos_driver import EscPosDispatcher
from printer.pdf_spooler import PdfLaserSpooler
from storage.local_store import LocalStore, PrintCoordinator


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    launcher_mode = "code_printer" if os.environ.get("XCPC_ROLE") == "print-client" else "balloon_printer"
    parser = argparse.ArgumentParser(
        description="XCPC Hub 气球热敏凭条与选手代码双模式打印工作站"
    )
    parser.add_argument(
        "--server",
        default=os.environ.get("XCPC_SERVER_URL", ""),
        help="XCPC Hub 服务端地址 (默认: http://127.0.0.1:8080)",
    )
    parser.add_argument(
        "--contest",
        default=os.environ.get("XCPC_CONTEST_ID", ""),
        help="赛事标识 (默认: 设置页保存的值)",
    )
    parser.add_argument(
        "--room",
        default=os.environ.get("XCPC_ROOM_ID"),
        help="所属考场标识，留空接收全场任务 (例如: room_302)",
    )
    parser.add_argument(
        "--client-id",
        default=os.environ.get("XCPC_CLIENT_ID", ""),
        help="指定客户端唯一设备标识",
    )
    parser.add_argument(
        "--mode",
        choices=["balloon_printer", "code_printer"],
        default=os.environ.get("XCPC_PRINTER_MODE") or launcher_mode,
        help="客户端工作模式: balloon_printer (气球凭条) 或 code_printer (代码打印)",
    )
    parser.add_argument(
        "--backend",
        choices=["memory", "tcp9100", "win32raw", "serial"],
        default="memory",
        help="热敏小票输出后端 (默认: memory 内存预览模式)",
    )
    parser.add_argument(
        "--printer-target",
        default="",
        help="打印机目标地址 (如 192.168.1.200:9100、Windows 打印机名或 COM3)",
    )
    parser.add_argument(
        "--db-path",
        default="./data/balloon_printer.db",
        help="本地离线持久化 SQLite 路径",
    )
    parser.add_argument(
        "--token",
        default=os.environ.get("XCPC_STAFF_TOKEN", ""),
        help="工作站访问凭据令牌",
    )
    parser.add_argument(
        "--mute",
        action="store_true",
        help="静音模式（关闭气球/首杀语音播报）",
    )
    parser.add_argument(
        "--headless",
        action="store_true",
        help="无界面守护模式运行",
    )
    return parser.parse_args(argv)


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv)
    base_dir = Path(args.db_path).resolve().parent
    base_dir.mkdir(parents=True, exist_ok=True)

    store = LocalStore(args.db_path)
    # 命令行 / 环境变量优先，其次为设置页保存的值
    args.server = (args.server or store.get_config("server_url", "") or "http://127.0.0.1:8080").rstrip("/")
    args.contest = args.contest or store.get_config("contest_id", "") or "demo2026"
    if args.room is None:
        args.room = store.get_config("room_id", "") or ""
    saved_backend = store.get_config("printer_backend", args.backend)
    saved_target = store.get_config("printer_target", args.printer_target)
    backend_kind = args.backend if args.backend != "memory" else saved_backend
    target = args.printer_target or saved_target

    escpos = EscPosDispatcher(backend_kind=backend_kind, target=target)
    pdf_spooler = PdfLaserSpooler(
        server_url=args.server,
        spool_dir=base_dir / "spool_pdfs",
        printer_name=target if args.mode == "code_printer" else "",
        dry_run=(backend_kind == "memory"),
        auth_token=args.token,
    )
    audio = AudioAnnouncer(muted=args.mute, dry_run=args.headless)
    coordinator = PrintCoordinator(
        store=store,
        escpos_dispatcher=escpos,
        pdf_spooler=pdf_spooler,
        contest_id=args.contest,
        audio_announcer=audio,
    )
    agent = ControlPlaneAgent(
        coordinator=coordinator,
        server_url=args.server,
        contest_id=args.contest,
        room_id=args.room,
        client_id=args.client_id,
        mode=args.mode,
        staff_token=args.token,
    )

    if args.headless:
        agent.start_background()
        print(
            f"[XCPC-Printer] Headless {args.mode} started (server={args.server}, contest={args.contest}, room={args.room})"
        )
        stop = False

        def _sig(_s: int, _f: object) -> None:
            nonlocal stop
            stop = True

        signal.signal(signal.SIGINT, _sig)
        signal.signal(signal.SIGTERM, _sig)
        while not stop:
            time.sleep(0.5)
        agent.stop()
        store.close()
        return 0

    from PySide6.QtWidgets import QApplication
    from ui.qt_window import PrinterWorkstationWindow

    qt_app = QApplication(sys.argv)
    win = PrinterWorkstationWindow(coordinator=coordinator, agent=agent)
    win.show()
    agent.start_background()

    exit_code = qt_app.exec()
    agent.stop()
    store.close()
    if getattr(win, "exit_code_override", 0) == 42:
        return 42
    return int(exit_code)


if __name__ == "__main__":
    sys.exit(main())
