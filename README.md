# Zypper Voice (Linux)

Zypper Voice is an open source Linux voice dictation app written in Go.
It is designed as a personal voice interface for Ubuntu 22.04+:

- Press a hotkey to start dictation.
- Press the hotkey again to stop and transcribe.
- Your speech is transcribed and typed at the active cursor in any app.

This project is inspired by `./tambourine-voice`, but implemented as a Linux-first Go application.

## What It Does

- Global hotkey toggle dictation using Linux input devices (`/dev/input/event*`)
- Speech-to-text via provider interface (default: OpenAI Speech-to-Text API)
- Text injection at cursor using:
  - `wtype` for Wayland
  - `xdotool` for X11
  - `clipboard` mode (single paste) for large dictations
- Configurable STT model/base URL/API key and dictation behavior

## Requirements (Ubuntu 22.04+)

1. Go 1.22+
2. Audio capture tool:
   - `parecord` (from PulseAudio / PipeWire-Pulse)
3. Typing backend:
   - Wayland: `wtype`
   - X11: `xdotool`
   - Clipboard mode: `wl-copy` (Wayland) or `xclip` (X11)
4. Top bar indicator dependencies (Ubuntu AppIndicator):
   - `python3-gi`
   - `gir1.2-ayatanaappindicator3-0.1`
   - `gnome-shell-extension-appindicator` (GNOME Shell panel integration)
5. Access to `/dev/input/event*` for global hotkey mode

Install packages:

```bash
sudo apt update
sudo apt install -y pulseaudio-utils xdotool wtype xclip wl-clipboard python3-gi gir1.2-ayatanaappindicator3-0.1 gnome-shell-extension-appindicator
gnome-extensions enable ubuntu-appindicators@ubuntu.com || true
```

Add your user to `input` group for global hotkey capture, then re-login:

```bash
sudo usermod -aG input "$USER"
```

## Build

```bash
cd zypper
go build -o zypper ./cmd/zypper
```

Optional install to local bin:

```bash
install -m 0755 zypper "$HOME/.local/bin/zypper"
```

## Setup

Initialize config:

```bash
zypper init
```

Default config path:

```text
~/.config/zypper/config.json
```

Set OpenAI API key (default config reads `OPENAI_API_KEY`):

```bash
export OPENAI_API_KEY="your_key_here"
```

## Run (Ubuntu Quick Start)

1. Install dependencies:
```bash
sudo apt update
sudo apt install -y pulseaudio-utils xdotool wtype xclip wl-clipboard python3-gi gir1.2-ayatanaappindicator3-0.1 gnome-shell-extension-appindicator
gnome-extensions enable ubuntu-appindicators@ubuntu.com || true
```
2. Build:
```bash
cd zypper
go build -o zypper ./cmd/zypper
```
3. Initialize config:
```bash
./zypper init
```
4. Set API key:
```bash
export OPENAI_API_KEY="your_key_here"
```
5. Verify dependencies and permissions:
```bash
./zypper doctor
```
6. Run hotkey dictation:
```bash
./zypper watch
```

## Usage

Run diagnostics:

```bash
zypper doctor
```

One-shot dictation (terminal-driven start/stop):

```bash
zypper record
```

Global hotkey mode (default hotkey: `F8`):

```bash
zypper watch
```

Press `F8` to record, press `F8` again to transcribe and type at current cursor in any X app.
When running `zypper watch`, a top bar indicator shows `Idle` vs `REC` status.

## Configuration

Example `~/.config/zypper/config.json`:

```json
{
  "provider": {
    "kind": "openai",
    "base_url": "https://api.openai.com/v1",
    "api_key": "",
    "api_key_env": "OPENAI_API_KEY",
    "model": "gpt-4o-mini-transcribe",
    "language": "",
    "prompt": ""
  },
  "recording": {
    "sample_rate": 16000,
    "channels": 1,
    "device": "",
    "temp_dir": ""
  },
  "output": {
    "method": "clipboard",
    "append_space": false,
    "dry_run": false
  },
  "hotkey": {
    "key": "F8"
  },
  "debug": false
}
```

### STT provider configuration

`provider.kind` currently supports:

- `openai` (default)
- `openai_compatible` (OpenAI-compatible API at `provider.base_url`)

You can customize model, language, prompt, and endpoint without changing code.
If `provider.prompt` is empty, Zypper applies a default editor-style prompt (English, Spanish, or bilingual fallback) that cleans formatting and spoken punctuation.

### Output mode configuration

`output.method` supports:

- `clipboard` (default): copy transcript to clipboard and paste once (`Ctrl+V`)
- `auto`: choose `wtype` on Wayland or `xdotool` on X11, with clipboard paste fallback for very large transcripts when clipboard tools are available
- `wtype`: force direct key injection via `wtype`
- `xdotool`: force direct key injection via `xdotool`
- `none`: print transcript to stdout only

### Debug mode

- `debug: false` (default): do not print final dictated transcript to terminal.
- `debug: true`: print `Dictated: ...` in terminal after each successful turn.

## Notes

- Wayland injection usually works best with `wtype`.
- X11 injection usually works best with `xdotool`.
- For long dictations, `output.method = "clipboard"` avoids very large per-character typing bursts.
- Transcript post-processing converts common spoken punctuation commands in English/Spanish (for example `left parenthesis`, `comma`, `period`, `paréntesis izquierdo`, `coma`, `punto`) into symbols.
- If the top bar indicator dependencies are missing, `zypper watch` still runs and prints a warning.
- On GNOME, the panel icon requires the AppIndicator extension to be installed/enabled.
- Global hotkeys on Linux may require input permissions and can vary by desktop environment.
