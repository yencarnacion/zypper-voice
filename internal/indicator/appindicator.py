#!/usr/bin/env python3
"""Zypper top bar indicator process.

Reads recording state from a file updated by the Go process.
"""

from __future__ import annotations

import argparse
from pathlib import Path

import gi

gi.require_version("Gtk", "3.0")
from gi.repository import GLib, Gtk

try:
    gi.require_version("AyatanaAppIndicator3", "0.1")
    from gi.repository import AyatanaAppIndicator3 as AppIndicator3
except (ImportError, ValueError):
    gi.require_version("AppIndicator3", "0.1")
    from gi.repository import AppIndicator3


def set_state(indicator: AppIndicator3.Indicator, menu_item: Gtk.MenuItem, state: str) -> None:
    if state == "recording":
        indicator.set_status(AppIndicator3.IndicatorStatus.ATTENTION)
        indicator.set_icon_full("media-record", "Zypper recording")
        indicator.set_label("🔴 REC", "Recording")
        menu_item.set_label("Zypper Voice: Recording")
        return

    indicator.set_status(AppIndicator3.IndicatorStatus.ACTIVE)
    indicator.set_icon_full("audio-input-microphone-symbolic", "Zypper idle")
    indicator.set_label("", "")
    menu_item.set_label("Zypper Voice: Idle")


def read_state(state_file: Path) -> str:
    try:
        state = state_file.read_text(encoding="utf-8").strip()
    except Exception:
        return "idle"
    if state == "recording":
        return "recording"
    return "idle"


def poll_state(
    indicator: AppIndicator3.Indicator,
    menu_item: Gtk.MenuItem,
    state_file: Path,
    state_holder: dict[str, str],
) -> bool:
    current_state = read_state(state_file)
    if current_state != state_holder["value"]:
        state_holder["value"] = current_state
        set_state(indicator, menu_item, current_state)
    return True


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--state-file", required=True)
    args = parser.parse_args()
    state_file = Path(args.state_file)

    indicator = AppIndicator3.Indicator.new(
        "zypper-voice-indicator",
        "audio-input-microphone-symbolic",
        AppIndicator3.IndicatorCategory.APPLICATION_STATUS,
    )
    indicator.set_status(AppIndicator3.IndicatorStatus.ACTIVE)
    indicator.set_attention_icon_full("media-record", "Zypper recording")
    indicator.set_title("Zypper Voice")

    menu = Gtk.Menu()

    status_item = Gtk.MenuItem(label="Zypper Voice: Idle")
    status_item.set_sensitive(False)
    menu.append(status_item)

    quit_item = Gtk.MenuItem(label="Close Indicator")
    quit_item.connect("activate", lambda *_: Gtk.main_quit())
    menu.append(quit_item)

    menu.show_all()
    indicator.set_menu(menu)
    initial_state = read_state(state_file)
    set_state(indicator, status_item, initial_state)
    state_holder = {"value": initial_state}
    GLib.timeout_add(120, poll_state, indicator, status_item, state_file, state_holder)

    Gtk.main()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
