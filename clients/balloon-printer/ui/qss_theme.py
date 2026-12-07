"""Qt Style Sheet (QSS) Design Tokens for XCPC Hub Dual-Mode Printer Client (Doc 15 §6)."""

from __future__ import annotations

PRINTER_WORKSTATION_QSS = """
QMainWindow, QDialog {
    background-color: #f4f6f9;
    color: #0f172a;
    font-family: "Microsoft YaHei UI", "Microsoft YaHei", sans-serif;
    font-size: 13px;
}

QFrame#TopBar {
    background-color: #ffffff;
    border-bottom: 1px solid #e2e8f0;
}

QFrame#Card {
    background-color: #ffffff;
    border: 1px solid #e2e8f0;
    border-radius: 10px;
}

QFrame#PaperAlertBanner {
    background-color: #fef2f2;
    border: 1px solid #fca5a5;
    border-radius: 10px;
}

QLabel#TitleLabel {
    font-size: 15px;
    font-weight: 700;
    color: #0f172a;
}

QLabel#SubLabel {
    font-size: 12px;
    color: #64748b;
}

QLabel#StatusOk {
    background-color: #ecfdf5;
    color: #047857;
    border: 1px solid #a7f3d0;
    border-radius: 12px;
    padding: 3px 10px;
    font-size: 12px;
    font-weight: 600;
}

QLabel#StatusWarn {
    background-color: #fffbeb;
    color: #b45309;
    border: 1px solid #fde68a;
    border-radius: 12px;
    padding: 3px 10px;
    font-size: 12px;
    font-weight: 600;
}

QLabel#StatusDanger {
    background-color: #fef2f2;
    color: #b91c1c;
    border: 1px solid #fecaca;
    border-radius: 12px;
    padding: 3px 10px;
    font-size: 12px;
    font-weight: 600;
}

QPushButton {
    background-color: #ffffff;
    color: #0f172a;
    border: 1px solid #cbd5e1;
    border-radius: 7px;
    padding: 6px 14px;
    font-weight: 600;
}

QPushButton:hover {
    background-color: #f8fafc;
    border-color: #94a3b8;
}

QPushButton#PrimaryBtn {
    background-color: #2563eb;
    color: #ffffff;
    border: 1px solid #2563eb;
}

QPushButton#PrimaryBtn:hover {
    background-color: #1d4ed8;
}

QPushButton#WarnBtn {
    background-color: #d97706;
    color: #ffffff;
    border: 1px solid #d97706;
}

QPushButton#DangerBtn {
    background-color: #dc2626;
    color: #ffffff;
    border: 1px solid #dc2626;
}

QLineEdit, QComboBox, QSpinBox, QPlainTextEdit {
    background-color: #ffffff;
    border: 1px solid #cbd5e1;
    border-radius: 7px;
    padding: 5px 9px;
    color: #0f172a;
}

QTableWidget {
    background-color: #ffffff;
    border: 1px solid #e2e8f0;
    border-radius: 8px;
    gridline-color: #f1f5f9;
    selection-background-color: #eff6ff;
    selection-color: #1d4ed8;
}

QHeaderView::section {
    background-color: #f8fafc;
    color: #475569;
    font-weight: 600;
    border: none;
    border-bottom: 1px solid #e2e8f0;
    padding: 7px 10px;
}
"""
