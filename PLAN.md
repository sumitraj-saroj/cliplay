# cliplay — Architecture Plan

An offline-first, Winamp-inspired terminal music player built specifically for Omarchy.

## Core Principles
- **100% Offline TUI:** The player never opens a network socket or blocks on DNS/firewalls.
- **Folder-as-Stations:** Subfolders inside `~/Music` (e.g. `Lofi`, `Focus`, `Synthwave`) act like instant stations/playlists, alongside `All Tracks`, `♥ Favorites`, and `Recently Played`.
- **Omarchy Native:** Live theme sync from `~/.local/state/omarchy/current/theme/colors.toml` (with `~/.config/omarchy/current/theme/colors.toml` fallback and built-in themes), MPRIS D-Bus controls, Unix socket IPC, headless `--daemon` mode, and `.desktop` launcher support.
- **Optional CLI Downloader:** `cliplay get <url> [--station <folder>] [--format mp3|opus|flac]` wraps `yt-dlp` + `ffmpeg` to download copyright-free tracks when on open Wi-Fi.

## Package Layout

| Package | Responsibility |
| :--- | :--- |
| `main.go` | CLI entry (`urfave/cli/v3`), TUI & daemon bootstrap |
| `config/` | `~/.config/cliplay/config.toml` loader/saver and defaults |
| `theme/` | Omarchy live theme sync (`colors.toml` + `theme.generation` watcher) and built-in themes |
| `library/` | Local folder-station scanner, audio metadata tags (`dhowden/tag`), Favorites, Recently Played, fuzzy search |
| `playlist/` | Queue state, shuffle, repeat modes (Off/All/One), play-next queue |
| `player/` | Beep v2 + Oto v3 audio engine: pure-Go MP3/FLAC/OGG/WAV + `ffmpeg` fallback, real-time stereo ring-buffer tap, DSP chain (M2: 10-band EQ, ReplayGain, Speed, Gapless) |
| `ui/` | FFT spectrum analyzer + 8 curated visualizers (`ClassicLED`, `Bars`, `ClassicPeak`, `Wave`, `Scope`, `Mirror`, `Matrix`, `Omarchy`) + Lip Gloss v2 styles |
| `ui/model/` | Bubbletea v2 `Model`, Winamp-style layout, station drawer, search overlay, keybindings |
| `lyrics/` | (M2) Offline synced lyrics from embedded tags and sibling `.lrc` files |
| `ipc/` | (M3) Unix socket JSON protocol (`cliplay.sock`) and CLI remote commands |
| `mediactl/` | (M3) MPRIS D-Bus media controls |
| `downloader/` | (M3) `cliplay get <url>` wrapper around `yt-dlp` + `ffmpeg` |

## Milestones
1. **Milestone 1 (Playable Core):** Go module, `config/`, Omarchy live `theme/`, `library/` (folder stations, tags, favorites, history, fuzzy search), `playlist/`, `player/` (MP3/FLAC/OGG/WAV + `ffmpeg` fallback + audio tap), `ui/` (FFT + 8 visualizers), `ui/model/` (Winamp-style TUI).
2. **Milestone 2 (Audiophile DSP & Lyrics):** 10-band parametric EQ + presets, gapless playback, ReplayGain, 0.5x–2.0x speed control, offline synced lyrics.
3. **Milestone 3 (Omarchy Ecosystem & Downloader):** Unix socket IPC + CLI controls, `--daemon` headless mode, MPRIS D-Bus, `cliplay get <url>`, and `.desktop` launcher installer.
