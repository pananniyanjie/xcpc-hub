"""Standalone XCPC-Hub Code Laser Print Client (`print_client.py`)."""

from __future__ import annotations

import os
import sys

os.environ.setdefault("XCPC_PRINTER_MODE", "code_printer")
os.environ.setdefault("XCPC_ROLE", "print-client")

from main import main  # noqa: E402

if __name__ == "__main__":
    sys.exit(main(["--mode", "code_printer", *sys.argv[1:]]))
