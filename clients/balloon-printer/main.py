"""XCPC-Hub Balloon ESC/POS Receipt & Code Laser Print Client (`main.py`).

Supports both GUI workstation mode (default) and `--headless` daemon mode, as well as
`--mode balloon_printer` (ESC/POS 58/80mm thermal printer) and `--mode code_printer` (A4 laser PDF spooler).
"""

from __future__ import annotations

import argparse
import os
import signal
import sys
import time
from pathlib import Path

from agent.control_ws import ControlPlaneAgent
from printer.escpos_driver import EscPosDispatcher
from printer.pdf_spooler import PdfLaserSpooler
from storage.local_store import LocalStore, PrintCoordinator


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="XCPC-Hub 气球热敏小票 & 代码激光打印客户端 (零必装第三方依赖)"
    )
    parser.add_argument(
        "--server",
        default=os.environ.get("XCPC_SERVER_URL", "http://127.0.0.1:8080"),
        help="XCPC-Hub 服务端地址 (默认: http://127.0.0.1:8080)",
    )
    parser.add_argument(
        "--contest",
        default=os.environ.get("XCPC_CONTEST_ID", "demo2026"),
        help="赛事 ID (默认: demo2026)",
    )
    parser.add_argument(
        "--room",
        default=os.environ.get("XCPC_ROOM_ID", ""),
        help="所属机房 ID，留空接收全场任务 (例如: room_302)",
    )
    parser.add_argument(
        "--client-id",
        default=os.environ.get("XCPC_CLIENT_ID", ""),
        help="指定客户端唯一设备 ID",
    )
    parser.add_argument(
        "--mode",
        choices=["balloon_printer", "code_printer"],
        default=os.environ.get("XCPC_PRINTER_MODE", "balloon_printer"),
        help="客户端工作模式: balloon_printer (气球小票) 或 code_printer (代码打印)",
    )
    parser.add_argument(
        "--backend",
        choices=["memory", "tcp9100", "win32raw", "serial"],
        default="memory",
        help="热敏小票输出后端 (默认: memory 内存调试捕获模式)",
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
        default=os.environ.get("XCPC_STAFF_TOKEN", "tok_admin_default_2026"),
        help="Staff API Bearer Token",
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
    coordinator = PrintCoordinator(
        store=store,
        escpos_dispatcher=escpos,
        pdf_spooler=pdf_spooler,
        contest_id=args.contest,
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

    import tkinter as tk
    from ui.main_window import BalloonPrinterWindow

    root = tk.Tk()
    _win = BalloonPrinterWindow(root, coordinator=coordinator, agent=agent)
    agent.start_background()

    def _on_close() -> None:
        agent.stop()
        store.close()
        root.destroy()

    root.protocol("WM_DELETE_WINDOW", _on_close)
    root.mainloop()
    return 0


if __name__ == "__main__":
    sys.exit(main())
