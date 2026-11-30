"""Code Print Client Spooler (`--mode code_printer`).

Downloads `/api/v1/prints/{id}/pdf` (cover banner + line-numbered source code + PRT QR)
and dispatches to the room's local laser printer via Win32 ShellExecute / SumatraPDF / PowerShell / lpr,
or records into capture history when running in `dry_run` / `memory` test mode.
"""

from __future__ import annotations

import os
import subprocess
import threading
import time
import urllib.request
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Dict, List, Optional


class PdfSpoolError(RuntimeError):
    """Raised when downloading or spooling a code print PDF fails."""


@dataclass
class SpooledPdfRecord:
    job_id: str
    pdf_path: str
    printer_name: str
    byte_size: int
    spooled_at: float
    simulated: bool
    meta: Dict[str, Any] = field(default_factory=dict)


class PdfLaserSpooler:
    """Downloads code print PDFs from XCPC-Hub and routes them to a local laser printer."""

    def __init__(
        self,
        server_url: str = "http://127.0.0.1:8080",
        spool_dir: str | Path = "./spool_pdfs",
        printer_name: str = "",
        dry_run: bool = False,
        auth_token: str = "",
    ) -> None:
        self.server_url = server_url.rstrip("/")
        self.spool_dir = Path(spool_dir)
        self.spool_dir.mkdir(parents=True, exist_ok=True)
        self.printer_name = printer_name
        self.dry_run = dry_run
        self.auth_token = auth_token
        self._lock = threading.Lock()
        self.history: List[SpooledPdfRecord] = []

    def build_pdf_url(self, job_payload: Dict[str, Any]) -> str:
        job_id = str(job_payload.get("id") or "").strip()
        pdf_url = str(job_payload.get("pdf_url") or "").strip()
        if pdf_url.startswith("http://") or pdf_url.startswith("https://"):
            return pdf_url
        if pdf_url.startswith("/"):
            return f"{self.server_url}{pdf_url}"
        if not job_id:
            raise PdfSpoolError("PRINT_CODE_PDF payload missing job 'id'")
        return f"{self.server_url}/api/v1/prints/{job_id}/pdf"

    def download_pdf(self, job_payload: Dict[str, Any], timeout: float = 8.0) -> Path:
        job_id = str(job_payload.get("id") or f"prt_{int(time.time())}")
        safe_id = "".join(ch if (ch.isalnum() or ch in ("_", "-")) else "_" for ch in job_id)
        url = self.build_pdf_url(job_payload)

        headers = {"User-Agent": "xcpc-code-printer/2.0"}
        if self.auth_token:
            headers["Authorization"] = f"Bearer {self.auth_token}"

        req = urllib.request.Request(url, headers=headers, method="GET")
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                pdf_bytes = resp.read()
        except Exception as exc:
            raise PdfSpoolError(f"下载代码打印 PDF 失败 ({url}): {exc}") from exc

        if not pdf_bytes.startswith(b"%PDF"):
            raise PdfSpoolError(f"下载内容不是有效的 PDF 文件 ({url}, {len(pdf_bytes)} bytes)")

        dest = self.spool_dir / f"{safe_id}.pdf"
        dest.write_bytes(pdf_bytes)
        return dest

    def spool_pdf_file(self, pdf_path: str | Path, meta: Optional[Dict[str, Any]] = None) -> SpooledPdfRecord:
        path = Path(pdf_path).resolve()
        if not path.is_file():
            raise PdfSpoolError(f"PDF 文件不存在: {path}")

        size = path.stat().st_size
        job_id = str((meta or {}).get("id") or path.stem)

        if not self.dry_run:
            self._send_to_os_laser_printer(path)

        rec = SpooledPdfRecord(
            job_id=job_id,
            pdf_path=str(path),
            printer_name=self.printer_name or "DEFAULT_LASER",
            byte_size=size,
            spooled_at=time.time(),
            simulated=self.dry_run,
            meta=dict(meta or {}),
        )
        with self._lock:
            self.history.append(rec)
        return rec

    def process_print_job(self, job_payload: Dict[str, Any]) -> SpooledPdfRecord:
        pdf_path = self.download_pdf(job_payload)
        return self.spool_pdf_file(pdf_path, meta=job_payload)

    def _send_to_os_laser_printer(self, pdf_path: Path) -> None:
        if os.name == "nt":
            # 1. Prefer pywin32 ShellExecute printto / print if installed
            try:
                import win32api  # type: ignore

                if self.printer_name:
                    win32api.ShellExecute(0, "printto", str(pdf_path), f'"{self.printer_name}"', ".", 0)
                else:
                    win32api.ShellExecute(0, "print", str(pdf_path), None, ".", 0)
                return
            except ImportError:
                pass
            except Exception as exc:
                raise PdfSpoolError(f"Win32 ShellExecute 打印 PDF 失败: {exc}") from exc

            # 2. Check SumatraPDF silent CLI if bundled in PATH
            sumatra = os.environ.get("SUMATRAPDF_PATH", "SumatraPDF.exe")
            try:
                cmd = [sumatra, "-silent"]
                if self.printer_name:
                    cmd.extend(["-print-to", self.printer_name])
                else:
                    cmd.append("-print-to-default")
                cmd.append(str(pdf_path))
                subprocess.run(cmd, check=True, timeout=15)
                return
            except FileNotFoundError:
                pass
            except Exception as exc:
                raise PdfSpoolError(f"SumatraPDF 打印失败: {exc}") from exc

            # 3. Standard Windows PowerShell Start-Process -Verb Print fallback
            ps_cmd = f"Start-Process -FilePath '{str(pdf_path)}' -Verb Print -WindowStyle Hidden"
            res = subprocess.run(
                ["powershell", "-NoProfile", "-Command", ps_cmd],
                capture_output=True,
                text=True,
                timeout=15,
            )
            if res.returncode != 0:
                raise PdfSpoolError(f"Windows PDF 打印命令失败: {res.stderr.strip()}")
        else:
            cmd = ["lp"]
            if self.printer_name:
                cmd.extend(["-d", self.printer_name])
            cmd.append(str(pdf_path))
            res = subprocess.run(cmd, capture_output=True, text=True, timeout=15)
            if res.returncode != 0:
                raise PdfSpoolError(f"CUPS lp 打印失败: {res.stderr.strip()}")
