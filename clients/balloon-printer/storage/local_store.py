"""Offline-first SQLite store (`storage/local_store.py`).

Responsibilities:
1. Persist synced `ReceiptTemplate` & server settings (`signoff_mode`, `paused`, backend config)
   so a central server crash never wipes templates or local state.
2. Enforce strict anti-duplicate idempotency (`printed_tasks` table): a `task_id` that has already
   printed is NEVER printed again unless `is_reprint=True`!
3. Persist local `pending_queue`: when the client is in Paused (【暂停打印】) or Paper-Out state,
   incoming tasks are safely queued on disk and flushed strictly in FIFO order upon 【开始打印】!
4. Maintain `ticket_history` and `pending_callbacks` (for offline `POST /api/v1/balloons/{id}/printed` retry).
"""

from __future__ import annotations

import json
import sqlite3
import threading
import time
from pathlib import Path
from typing import Any, Callable, Dict, List, Optional, Tuple

from printer.template_renderer import ReceiptTemplate


class LocalStore:
    """Thread-safe SQLite store backing offline-first receipt & print queue operations."""

    def __init__(self, db_path: str | Path = "./balloon_printer_state.db") -> None:
        self.db_path = str(db_path)
        if self.db_path != ":memory:":
            Path(self.db_path).parent.mkdir(parents=True, exist_ok=True)
        self._lock = threading.RLock()
        self._conn = sqlite3.connect(self.db_path, check_same_thread=False)
        self._conn.row_factory = sqlite3.Row
        self._init_schema()

    def _init_schema(self) -> None:
        with self._lock:
            cur = self._conn.cursor()
            cur.execute("PRAGMA journal_mode=WAL;")
            cur.execute("PRAGMA synchronous=NORMAL;")
            cur.executescript(
                """
                CREATE TABLE IF NOT EXISTS kv_config (
                    key TEXT PRIMARY KEY,
                    value_json TEXT NOT NULL,
                    updated_at TEXT NOT NULL
                );

                CREATE TABLE IF NOT EXISTS receipt_templates (
                    contest_id TEXT PRIMARY KEY,
                    template_json TEXT NOT NULL,
                    updated_at TEXT NOT NULL
                );

                CREATE TABLE IF NOT EXISTS printed_tasks (
                    task_id TEXT PRIMARY KEY,
                    job_kind TEXT NOT NULL DEFAULT 'balloon',
                    scan_code TEXT NOT NULL DEFAULT '',
                    print_count INTEGER NOT NULL DEFAULT 1,
                    first_printed_at TEXT NOT NULL,
                    last_printed_at TEXT NOT NULL,
                    payload_json TEXT NOT NULL
                );

                CREATE TABLE IF NOT EXISTS pending_queue (
                    seq INTEGER PRIMARY KEY AUTOINCREMENT,
                    job_kind TEXT NOT NULL DEFAULT 'balloon',
                    task_id TEXT NOT NULL,
                    is_reprint INTEGER NOT NULL DEFAULT 0,
                    payload_json TEXT NOT NULL,
                    enqueued_at TEXT NOT NULL
                );

                CREATE TABLE IF NOT EXISTS ticket_history (
                    task_id TEXT PRIMARY KEY,
                    job_kind TEXT NOT NULL DEFAULT 'balloon',
                    seat_code TEXT NOT NULL DEFAULT '',
                    room_name TEXT NOT NULL DEFAULT '',
                    problem_label TEXT NOT NULL DEFAULT '',
                    color_name TEXT NOT NULL DEFAULT '',
                    rgb TEXT NOT NULL DEFAULT '',
                    team_name TEXT NOT NULL DEFAULT '',
                    organization TEXT NOT NULL DEFAULT '',
                    is_first_blood INTEGER NOT NULL DEFAULT 0,
                    local_status TEXT NOT NULL DEFAULT 'QUEUED',
                    reprint_count INTEGER NOT NULL DEFAULT 0,
                    payload_json TEXT NOT NULL,
                    updated_at TEXT NOT NULL
                );

                CREATE TABLE IF NOT EXISTS pending_callbacks (
                    task_id TEXT PRIMARY KEY,
                    created_at TEXT NOT NULL
                );
                """
            )
            self._conn.commit()

    def close(self) -> None:
        with self._lock:
            self._conn.close()

    @staticmethod
    def _now_iso() -> str:
        return time.strftime("%Y-%m-%dT%H:%M:%S")

    # ------------------------------------------------------------------
    # Configuration & Template Persistence (Offline-First)
    # ------------------------------------------------------------------

    def set_config(self, key: str, value: Any) -> None:
        raw = json.dumps(value, ensure_ascii=False)
        with self._lock:
            self._conn.execute(
                """
                INSERT INTO kv_config (key, value_json, updated_at)
                VALUES (?, ?, ?)
                ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json, updated_at=excluded.updated_at
                """,
                (key, raw, self._now_iso()),
            )
            self._conn.commit()

    def get_config(self, key: str, default: Any = None) -> Any:
        with self._lock:
            row = self._conn.execute(
                "SELECT value_json FROM kv_config WHERE key=?", (key,)
            ).fetchone()
            if not row:
                return default
            try:
                return json.loads(row["value_json"])
            except Exception:
                return default

    def save_template(self, contest_id: str, template: ReceiptTemplate | Dict[str, Any]) -> ReceiptTemplate:
        tpl = template if isinstance(template, ReceiptTemplate) else ReceiptTemplate.from_dict(template)
        cid = contest_id or "default"
        with self._lock:
            self._conn.execute(
                """
                INSERT INTO receipt_templates (contest_id, template_json, updated_at)
                VALUES (?, ?, ?)
                ON CONFLICT(contest_id) DO UPDATE SET
                    template_json=excluded.template_json,
                    updated_at=excluded.updated_at
                """,
                (cid, tpl.to_json(), self._now_iso()),
            )
            self._conn.commit()
        return tpl

    def load_template(self, contest_id: str = "default") -> ReceiptTemplate:
        cid = contest_id or "default"
        with self._lock:
            row = self._conn.execute(
                "SELECT template_json FROM receipt_templates WHERE contest_id=?", (cid,)
            ).fetchone()
            if not row and cid != "default":
                row = self._conn.execute(
                    "SELECT template_json FROM receipt_templates LIMIT 1"
                ).fetchone()
            if row:
                return ReceiptTemplate.from_json(row["template_json"])
        return ReceiptTemplate()

    def is_paused(self) -> bool:
        return bool(self.get_config("print_paused", False))

    def set_paused(self, paused: bool) -> None:
        self.set_config("print_paused", bool(paused))

    # ------------------------------------------------------------------
    # Idempotency (`printed_tasks`) & History
    # ------------------------------------------------------------------

    def has_printed(self, task_id: str) -> bool:
        with self._lock:
            row = self._conn.execute(
                "SELECT 1 FROM printed_tasks WHERE task_id=?", (task_id,)
            ).fetchone()
            return row is not None

    def get_print_count(self, task_id: str) -> int:
        with self._lock:
            row = self._conn.execute(
                "SELECT print_count FROM printed_tasks WHERE task_id=?", (task_id,)
            ).fetchone()
            return int(row["print_count"]) if row else 0

    def should_allow_print(self, task_id: str, is_reprint: bool = False) -> bool:
        """Core anti-duplicate invariant:
        - If `is_reprint` is True -> ALWAYS allow printing.
        - Otherwise -> allow ONLY if `task_id` has NOT already been printed AND is not already queued."""
        if not task_id:
            return False
        if is_reprint:
            return True
        with self._lock:
            already_printed = self._conn.execute(
                "SELECT 1 FROM printed_tasks WHERE task_id=?", (task_id,)
            ).fetchone()
            if already_printed:
                return False
            already_queued = self._conn.execute(
                "SELECT 1 FROM pending_queue WHERE task_id=? AND is_reprint=0", (task_id,)
            ).fetchone()
            return already_queued is None

    def record_printed(self, task: Dict[str, Any], job_kind: str = "balloon", is_reprint: bool = False) -> int:
        """Marks `task_id` as physically printed and updates `ticket_history`. Returns new `print_count`."""
        task_id = str(task.get("id") or "")
        if not task_id:
            raise ValueError("task missing 'id'")
        now = self._now_iso()
        raw = json.dumps(task, ensure_ascii=False)
        scan_code = str(task.get("scan_code") or "")

        with self._lock:
            existing = self._conn.execute(
                "SELECT print_count FROM printed_tasks WHERE task_id=?", (task_id,)
            ).fetchone()
            if existing:
                new_count = int(existing["print_count"]) + 1
                self._conn.execute(
                    """
                    UPDATE printed_tasks
                    SET print_count=?, last_printed_at=?, payload_json=?
                    WHERE task_id=?
                    """,
                    (new_count, now, raw, task_id),
                )
            else:
                new_count = 1
                self._conn.execute(
                    """
                    INSERT INTO printed_tasks (task_id, job_kind, scan_code, print_count, first_printed_at, last_printed_at, payload_json)
                    VALUES (?, ?, ?, 1, ?, ?, ?)
                    """,
                    (task_id, job_kind, scan_code, now, now, raw),
                )

            reprint_cnt = max(int(task.get("reprint_count") or 0), new_count - 1)
            if is_reprint and reprint_cnt < 1:
                reprint_cnt = 1
            self._upsert_history_locked(task, job_kind, "PRINTED", reprint_cnt)
            self._conn.commit()
            return new_count

    def _upsert_history_locked(
        self,
        task: Dict[str, Any],
        job_kind: str,
        local_status: str,
        reprint_count: Optional[int] = None,
    ) -> None:
        task_id = str(task.get("id") or "")
        if not task_id:
            return
        rep = int(task.get("reprint_count") or 0) if reprint_count is None else int(reprint_count)
        raw = json.dumps(task, ensure_ascii=False)
        self._conn.execute(
            """
            INSERT INTO ticket_history
            (task_id, job_kind, seat_code, room_name, problem_label, color_name, rgb,
             team_name, organization, is_first_blood, local_status, reprint_count, payload_json, updated_at)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            ON CONFLICT(task_id) DO UPDATE SET
                seat_code=excluded.seat_code,
                room_name=excluded.room_name,
                problem_label=excluded.problem_label,
                color_name=excluded.color_name,
                rgb=excluded.rgb,
                team_name=excluded.team_name,
                organization=excluded.organization,
                is_first_blood=excluded.is_first_blood,
                local_status=excluded.local_status,
                reprint_count=MAX(ticket_history.reprint_count, excluded.reprint_count),
                payload_json=excluded.payload_json,
                updated_at=excluded.updated_at
            """,
            (
                task_id,
                job_kind,
                str(task.get("seat_code") or ""),
                str(task.get("room_name") or task.get("room_id") or ""),
                str(task.get("problem_label") or task.get("filename") or ""),
                str(task.get("color_name") or task.get("language") or ""),
                str(task.get("rgb") or ""),
                str(task.get("team_name") or task.get("team_id") or ""),
                str(task.get("organization") or ""),
                1 if task.get("is_first_blood") else 0,
                local_status,
                rep,
                raw,
                self._now_iso(),
            ),
        )

    def upsert_history_from_server(self, task: Dict[str, Any], job_kind: str = "balloon") -> None:
        status = str(task.get("status") or "PENDING")
        with self._lock:
            self._upsert_history_locked(task, job_kind, status)
            self._conn.commit()

    def list_history(self, limit: int = 200) -> List[Dict[str, Any]]:
        with self._lock:
            rows = self._conn.execute(
                """
                SELECT task_id, job_kind, local_status, reprint_count, payload_json, updated_at
                FROM ticket_history
                ORDER BY updated_at DESC, rowid DESC
                LIMIT ?
                """,
                (limit,),
            ).fetchall()
            out: List[Dict[str, Any]] = []
            for r in rows:
                try:
                    payload = json.loads(r["payload_json"])
                except Exception:
                    payload = {"id": r["task_id"]}
                payload["_local_status"] = r["local_status"]
                payload["_job_kind"] = r["job_kind"]
                payload["reprint_count"] = max(
                    int(payload.get("reprint_count") or 0), int(r["reprint_count"] or 0)
                )
                out.append(payload)
            return out

    def get_task_payload(self, task_id: str) -> Optional[Dict[str, Any]]:
        with self._lock:
            row = self._conn.execute(
                "SELECT local_status, reprint_count, payload_json FROM ticket_history WHERE task_id=?",
                (task_id,),
            ).fetchone()
            if not row:
                return None
            payload = json.loads(row["payload_json"])
            payload["_local_status"] = row["local_status"]
            payload["reprint_count"] = max(
                int(payload.get("reprint_count") or 0), int(row["reprint_count"] or 0)
            )
            return payload

    # ------------------------------------------------------------------
    # Local Pending Queue (Pause Accumulation & Ordered Resume Flush)
    # ------------------------------------------------------------------

    def enqueue_pending(self, task: Dict[str, Any], job_kind: str = "balloon", is_reprint: bool = False) -> bool:
        """Queues a task locally while paused/paper-out. Respects anti-duplicate idempotency."""
        task_id = str(task.get("id") or "")
        if not self.should_allow_print(task_id, is_reprint=is_reprint):
            return False
        raw = json.dumps(task, ensure_ascii=False)
        with self._lock:
            self._conn.execute(
                """
                INSERT INTO pending_queue (job_kind, task_id, is_reprint, payload_json, enqueued_at)
                VALUES (?, ?, ?, ?, ?)
                """,
                (job_kind, task_id, 1 if is_reprint else 0, raw, self._now_iso()),
            )
            self._upsert_history_locked(task, job_kind, "PAUSED_QUEUED")
            self._conn.commit()
        return True

    def pending_count(self) -> int:
        with self._lock:
            row = self._conn.execute("SELECT COUNT(*) AS cnt FROM pending_queue").fetchone()
            return int(row["cnt"]) if row else 0

    def list_pending_queue(self) -> List[Tuple[int, str, bool, Dict[str, Any]]]:
        """Returns `(seq, job_kind, is_reprint, payload_dict)` ordered strictly by arrival (`seq ASC`)."""
        with self._lock:
            rows = self._conn.execute(
                "SELECT seq, job_kind, is_reprint, payload_json FROM pending_queue ORDER BY seq ASC"
            ).fetchall()
            out = []
            for r in rows:
                out.append(
                    (
                        int(r["seq"]),
                        str(r["job_kind"]),
                        bool(r["is_reprint"]),
                        json.loads(r["payload_json"]),
                    )
                )
            return out

    def remove_pending_seq(self, seq: int) -> None:
        with self._lock:
            self._conn.execute("DELETE FROM pending_queue WHERE seq=?", (seq,))
            self._conn.commit()

    # ------------------------------------------------------------------
    # Offline Server Print Callback Retry Queue
    # ------------------------------------------------------------------

    def add_pending_callback(self, task_id: str) -> None:
        with self._lock:
            self._conn.execute(
                "INSERT OR IGNORE INTO pending_callbacks (task_id, created_at) VALUES (?, ?)",
                (task_id, self._now_iso()),
            )
            self._conn.commit()

    def remove_pending_callback(self, task_id: str) -> None:
        with self._lock:
            self._conn.execute("DELETE FROM pending_callbacks WHERE task_id=?", (task_id,))
            self._conn.commit()

    def list_pending_callbacks(self) -> List[str]:
        with self._lock:
            rows = self._conn.execute(
                "SELECT task_id FROM pending_callbacks ORDER BY created_at ASC"
            ).fetchall()
            return [str(r["task_id"]) for r in rows]


class PrintCoordinator:
    """High-level coordinator uniting `LocalStore`, `EscPosDispatcher`, and `PdfLaserSpooler`.

    Guarantees:
    - Non-`is_reprint` tasks are strictly idempotent (never printed twice).
    - `is_reprint=True` tasks print immediately with incremented reprint badge (`【重打票】`).
    - When `paused` or `paper_out` is active, new tasks accumulate in SQLite `pending_queue`.
    - Calling `resume_and_flush()` prints all accumulated tasks strictly in FIFO arrival order!
    """

    def __init__(
        self,
        store: LocalStore,
        escpos_dispatcher: Any,
        pdf_spooler: Optional[Any] = None,
        contest_id: str = "demo2026",
        on_balloon_printed: Optional[Callable[[str, Dict[str, Any]], None]] = None,
        on_state_changed: Optional[Callable[[], None]] = None,
        audio_announcer: Optional[Any] = None,
    ) -> None:
        self.store = store
        self.escpos = escpos_dispatcher
        self.pdf_spooler = pdf_spooler
        self.contest_id = contest_id
        self.on_balloon_printed = on_balloon_printed
        self.on_state_changed = on_state_changed
        self.audio_announcer = audio_announcer
        self.paper_out: bool = False
        # 最近一次打印失败原因（缺纸 / 卡纸 / 连接断开等）；为空表示正常
        self.last_fault: str = ""
        self._op_lock = threading.RLock()
        # 服务器位图回执获取函数（由控制通道代理注入）：返回 ESC/POS 光栅字节；None 表示离线，退回文本排版
        self.receipt_fetcher: Optional[Callable[[Dict[str, Any], bool], Optional[bytes]]] = None
        self.last_print_mode: str = ""

    @property
    def paused(self) -> bool:
        return self.store.is_paused()

    def get_template(self) -> ReceiptTemplate:
        return self.store.load_template(self.contest_id)

    def update_template(self, tpl_data: ReceiptTemplate | Dict[str, Any]) -> ReceiptTemplate:
        tpl = self.store.save_template(self.contest_id, tpl_data)
        self._notify_ui()
        return tpl

    def set_paused(self, paused: bool) -> int:
        """Sets pause state. If transitioning to unpaused (`paused=False`), flushes pending queue in order!"""
        with self._op_lock:
            self.store.set_paused(paused)
            flushed = 0
            if not paused and not self.paper_out:
                flushed = self.flush_pending_queue()
            self._notify_ui()
            return flushed

    def set_paper_out(self, paper_out: bool) -> int:
        with self._op_lock:
            self.paper_out = bool(paper_out)
            if not self.paper_out:
                self.last_fault = ""
            flushed = 0
            if not self.paper_out and not self.paused:
                flushed = self.flush_pending_queue()
            self._notify_ui()
            return flushed

    def handle_balloon_task(self, task: Dict[str, Any], force_reprint: bool = False) -> str:
        """Processes an incoming balloon print order.
        Returns `'PRINTED'`, `'QUEUED'`, or `'DUPLICATE_IGNORED'`."""
        with self._op_lock:
            task_copy = dict(task)
            task_id = str(task_copy.get("id") or "")
            if not task_id:
                raise ValueError("balloon task missing 'id'")

            is_reprint = bool(force_reprint or task_copy.get("is_reprint"))
            if is_reprint:
                task_copy["is_reprint"] = True
                prev_cnt = self.store.get_print_count(task_id)
                cur_rep = int(task_copy.get("reprint_count") or 0)
                task_copy["reprint_count"] = max(cur_rep, prev_cnt if prev_cnt > 0 else 1)

            if not self.store.should_allow_print(task_id, is_reprint=is_reprint):
                return "DUPLICATE_IGNORED"

            if self.paused or self.paper_out:
                enq = self.store.enqueue_pending(task_copy, job_kind="balloon", is_reprint=is_reprint)
                if enq and self.audio_announcer is not None and not is_reprint:
                    self.audio_announcer.announce_balloon(task_copy)
                self._notify_ui()
                return "QUEUED" if enq else "DUPLICATE_IGNORED"

            try:
                self._execute_balloon_print_locked(task_copy, is_reprint=is_reprint)
            except Exception as exc:
                # 打印机异常：任务留在本地队列，暂停出纸并提示，处理后点“继续打印”补出
                self._mark_fault(exc)
                enq = self.store.enqueue_pending(task_copy, job_kind="balloon", is_reprint=is_reprint)
                if enq and self.audio_announcer is not None and not is_reprint:
                    self.audio_announcer.announce_balloon(task_copy)
                self._notify_ui()
                return "QUEUED"
            if self.audio_announcer is not None:
                self.audio_announcer.announce_balloon(task_copy)
            self._notify_ui()
            return "PRINTED"

    def reprint_by_task_id(self, task_id: str) -> str:
        task = self.store.get_task_payload(task_id)
        if not task:
            raise KeyError(f"未找到单据 {task_id}")
        task["is_reprint"] = True
        task["reprint_count"] = int(task.get("reprint_count") or 0) + 1
        return self.handle_balloon_task(task, force_reprint=True)

    def handle_code_pdf_task(self, job: Dict[str, Any], force_reprint: bool = False) -> str:
        with self._op_lock:
            job_copy = dict(job)
            job_id = str(job_copy.get("id") or "")
            is_reprint = bool(force_reprint or job_copy.get("is_reprint"))
            if not self.store.should_allow_print(job_id, is_reprint=is_reprint):
                return "DUPLICATE_IGNORED"

            if self.paused or self.paper_out:
                enq = self.store.enqueue_pending(job_copy, job_kind="code_pdf", is_reprint=is_reprint)
                if enq and self.audio_announcer is not None and hasattr(self.audio_announcer, "announce_code_print") and not is_reprint:
                    self.audio_announcer.announce_code_print(job_copy)
                self._notify_ui()
                return "QUEUED" if enq else "DUPLICATE_IGNORED"

            if self.pdf_spooler is None:
                raise RuntimeError("PdfLaserSpooler is not configured")
            try:
                self.pdf_spooler.process_print_job(job_copy)
            except Exception as exc:
                self._mark_fault(exc)
                enq = self.store.enqueue_pending(job_copy, job_kind="code_pdf", is_reprint=is_reprint)
                if enq and self.audio_announcer is not None and hasattr(self.audio_announcer, "announce_code_print") and not is_reprint:
                    self.audio_announcer.announce_code_print(job_copy)
                self._notify_ui()
                return "QUEUED"
            self.store.record_printed(job_copy, job_kind="code_pdf", is_reprint=is_reprint)
            if self.audio_announcer is not None and hasattr(self.audio_announcer, "announce_code_print"):
                self.audio_announcer.announce_code_print(job_copy)
            self._notify_ui()
            return "PRINTED"

    def flush_pending_queue(self) -> int:
        """Prints queued jobs strictly in FIFO arrival order as long as printer is unpaused and has paper."""
        with self._op_lock:
            flushed = 0
            for seq, job_kind, is_reprint, payload in self.store.list_pending_queue():
                if self.paused or self.paper_out:
                    break
                task_id = str(payload.get("id") or "")
                if not is_reprint and self.store.has_printed(task_id):
                    self.store.remove_pending_seq(seq)
                    continue

                try:
                    if job_kind == "code_pdf":
                        if self.pdf_spooler is not None:
                            self.pdf_spooler.process_print_job(payload)
                            self.store.record_printed(payload, job_kind="code_pdf", is_reprint=is_reprint)
                    else:
                        self._execute_balloon_print_locked(payload, is_reprint=is_reprint)
                except Exception as exc:
                    # 留在队列中，等待处理后再次“继续打印”
                    self._mark_fault(exc)
                    break

                self.store.remove_pending_seq(seq)
                flushed += 1
            return flushed

    def _execute_balloon_print_locked(self, task: Dict[str, Any], is_reprint: bool) -> None:
        tpl = self.get_template().to_dict()
        raster: Optional[bytes] = None
        if self.receipt_fetcher is not None:
            try:
                raster = self.receipt_fetcher(task, is_reprint)
            except Exception:
                raster = None
        self.escpos.print_balloon_ticket(task, tpl, raster=raster)
        self.last_print_mode = "raster" if raster else "text"
        self.store.record_printed(task, job_kind="balloon", is_reprint=is_reprint)
        task_id = str(task.get("id") or "")
        if self.on_balloon_printed and task_id:
            self.on_balloon_printed(task_id, task)

    def _mark_fault(self, exc: Exception) -> None:
        self.paper_out = True
        self.last_fault = str(exc) or exc.__class__.__name__

    def _notify_ui(self) -> None:
        if self.on_state_changed:
            try:
                self.on_state_changed()
            except Exception:
                pass
