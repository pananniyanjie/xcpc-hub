"""Standalone XCPC-Hub Balloon Delivery & Thermal Ticket Client (`balloon_client.py`)."""

from __future__ import annotations

import os
import sys

os.environ.setdefault("XCPC_PRINTER_MODE", "balloon_printer")
os.environ.setdefault("XCPC_ROLE", "balloon-client")

from main import main  # noqa: E402

if __name__ == "__main__":
    sys.exit(main(["--mode", "balloon_printer", *sys.argv[1:]]))
