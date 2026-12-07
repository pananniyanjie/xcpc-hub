"""Zero-dependency asynchronous PCM WAV chime & voice announcer for XCPC Balloon & Code Print Clients."""

from __future__ import annotations

import io
import math
import platform
import queue
import shutil
import struct
import subprocess
import threading
import wave
from dataclasses import dataclass
from typing import Any, Dict, List, Sequence, Tuple


@dataclass
class AnnouncementEvent:
    kind: str  # "normal" | "first_blood" | "code_print" | "test"
    text: str
    seat_code: str
    problem_label: str


def synthesize_chime_wav(tones: Sequence[Tuple[float, float, float]], sample_rate: int = 44100) -> bytes:
    """Synthesizes a pleasant 16-bit mono PCM WAV chime in memory with smooth attack/decay envelopes.
    Each tuple in `tones` is `(freq_hz, duration_sec, amplitude_0_to_1)`."""
    samples = bytearray()
    fade_in = int(sample_rate * 0.012)
    for freq, dur, amp in tones:
        total = max(1, int(sample_rate * dur))
        for i in range(total):
            t = i / sample_rate
            if freq <= 0.0:
                val = 0.0
            else:
                # Fundamental + soft octave harmonic for a warm bell-like timbre
                raw = math.sin(2.0 * math.pi * freq * t) + 0.28 * math.sin(4.0 * math.pi * freq * t)
                attack = min(1.0, i / max(1, fade_in))
                decay = math.exp(-3.6 * (i / total))
                val = raw * amp * attack * decay / 1.28
            pcm = max(-32767, min(32767, int(val * 32767)))
            samples.extend(struct.pack("<h", pcm))

    buf = io.BytesIO()
    with wave.open(buf, "wb") as wf:
        wf.setnchannels(1)
        wf.setsampwidth(2)
        wf.setframerate(sample_rate)
        wf.writeframes(bytes(samples))
    return buf.getvalue()


NORMAL_CHIME_WAV = synthesize_chime_wav([(783.99, 0.14, 0.55), (0.0, 0.03, 0.0), (1046.50, 0.26, 0.60)])
FIRST_BLOOD_WAV = synthesize_chime_wav(
    [
        (523.25, 0.11, 0.55),
        (659.25, 0.11, 0.58),
        (783.99, 0.12, 0.62),
        (1046.50, 0.34, 0.68),
    ]
)
CODE_PRINT_WAV = synthesize_chime_wav([(659.25, 0.13, 0.50), (880.00, 0.22, 0.55)])


class AudioAnnouncer:
    """Asynchronous PCM WAV chime & optional TTS announcer for balloon and code print workstations.

    - Uses synthesized in-memory PCM WAV via `winsound.PlaySound(..., SND_MEMORY)` on Windows so sound
      plays reliably on all modern speakers/headphones without needing external audio files or PC buzzer.
    - Supports mute toggle (`set_muted(True/False)`), persisted or controlled via UI / WSS `SET_AUDIO_MUTE`.
    - In `dry_run=True` mode (unit tests / headless), records announcements without invoking OS audio.
    """

    def __init__(self, muted: bool = False, dry_run: bool = False) -> None:
        self._muted = bool(muted)
        self._dry_run = bool(dry_run)
        self._lock = threading.Lock()
        self._history: List[AnnouncementEvent] = []
        self._q: "queue.Queue[AnnouncementEvent]" = queue.Queue()
        self._stop = False
        self._worker = threading.Thread(target=self._run_loop, daemon=True, name="xcpc-audio-chime")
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
        """Queues a chime announcement for a newly arrived balloon order. Returns True if announced."""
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

    def announce_code_print(self, job: Dict[str, Any]) -> bool:
        """Queues a chime announcement for a newly arrived code print job."""
        with self._lock:
            if self._muted:
                return False
        seat = str(job.get("seat_code") or "")
        fname = str(job.get("filename") or "code")
        ev = AnnouncementEvent(
            kind="code_print",
            text=f"新代码打印单：{seat} 机位，{fname}",
            seat_code=seat,
            problem_label=fname,
        )
        with self._lock:
            self._history.append(ev)
        if not self._dry_run:
            self._q.put(ev)
        return True

    def play_test_chime(self) -> None:
        """Plays an immediate test chime regardless of task state (for workstation audio check)."""
        ev = AnnouncementEvent(kind="normal", text="来单提示音测试", seat_code="", problem_label="")
        with self._lock:
            self._history.append(ev)
        if not self._dry_run:
            self._q.put(ev)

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
    def wav_for_kind(kind: str) -> bytes:
        if kind == "first_blood":
            return FIRST_BLOOD_WAV
        if kind == "code_print":
            return CODE_PRINT_WAV
        return NORMAL_CHIME_WAV

    @classmethod
    def _play_os_audio(cls, ev: AnnouncementEvent) -> None:
        sys_name = platform.system().lower()
        wav_data = cls.wav_for_kind(ev.kind)
        try:
            if sys_name == "windows":
                try:
                    import winsound  # type: ignore

                    flags = winsound.SND_MEMORY | getattr(winsound, "SND_NODEFAULT", 0x0002)
                    winsound.PlaySound(wav_data, flags)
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
