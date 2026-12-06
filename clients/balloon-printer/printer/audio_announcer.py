"""Zero-dependency asynchronous voice/chime announcer for XCPC Balloon Print Station."""

from __future__ import annotations

import platform
import queue
import shutil
import subprocess
import threading
from dataclasses import dataclass
from typing import Any, Dict, List


@dataclass
class AnnouncementEvent:
    kind: str  # "normal" | "first_blood"
    text: str
    seat_code: str
    problem_label: str


class AudioAnnouncer:
    """Asynchronous audio/TTS announcer for balloon delivery stations.

    - Supports normal balloon chime + First Blood distinct fanfare/voice announcement.
    - Supports mute toggle (`set_muted(True/False)`), configurable via UI or WSS `SET_AUDIO_MUTE`.
    - In `dry_run=True` mode (unit tests / headless), records announcements without invoking OS audio.
    """

    def __init__(self, muted: bool = False, dry_run: bool = False) -> None:
        self._muted = bool(muted)
        self._dry_run = bool(dry_run)
        self._lock = threading.Lock()
        self._history: List[AnnouncementEvent] = []
        self._q: "queue.Queue[AnnouncementEvent]" = queue.Queue()
        self._stop = False
        self._worker = threading.Thread(target=self._run_loop, daemon=True)
        if not self._dry_run:
            self._worker.start()

    @property
    def muted(self) -> bool:
        with self._lock:
            return self._muted

    def set_muted(self, muted: bool) -> None:
        with self._lock:
            self._muted = bool(muted)

    @property
    def history(self) -> List[AnnouncementEvent]:
        with self._lock:
            return list(self._history)

    def announce_balloon(self, task: Dict[str, Any]) -> bool:
        """Queues a voice/audio announcement for a printed balloon ticket. Returns True if announced."""
        with self._lock:
            if self._muted:
                return False

        is_fb = bool(task.get("is_first_blood"))
        seat = str(task.get("seat_code") or "")
        prob = str(task.get("problem_label") or "")
        color = str(task.get("color_name") or "")
        if is_fb:
            text = f"全场首杀！{seat} 座位，{prob} 题，{color}气球！"
            kind = "first_blood"
        else:
            text = f"{seat} 座位，{prob} 题，{color}气球。"
            kind = "normal"

        ev = AnnouncementEvent(kind=kind, text=text, seat_code=seat, problem_label=prob)
        with self._lock:
            self._history.append(ev)
        if not self._dry_run:
            self._q.put(ev)
        return True

    def stop(self) -> None:
        self._stop = True

    def _run_loop(self) -> None:
        while not self._stop:
            try:
                ev = self._q.get(timeout=0.5)
            except queue.Empty:
                continue
            self._play_os_audio(ev)

    @staticmethod
    def _play_os_audio(ev: AnnouncementEvent) -> None:
        sys_name = platform.system().lower()
        try:
            if sys_name == "windows":
                try:
                    import winsound  # type: ignore

                    if ev.kind == "first_blood":
                        winsound.Beep(880, 140)
                        winsound.Beep(1175, 140)
                        winsound.Beep(1568, 220)
                    else:
                        winsound.Beep(1046, 150)
                except Exception:
                    pass
            elif sys_name == "darwin":
                if shutil.which("say"):
                    subprocess.run(["say", ev.text], timeout=5, check=False)
            else:
                if shutil.which("spd-say"):
                    subprocess.run(["spd-say", ev.text], timeout=5, check=False)
                elif shutil.which("espeak"):
                    subprocess.run(["espeak", ev.text], timeout=5, check=False)
        except Exception:
            pass
