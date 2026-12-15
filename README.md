# CLIPLAY

An offline-first, Winamp-inspired terminal music player built in Go for [Omarchy](https://omarchy.org) and Linux desktops.

## Features

- **Offline-First Playback**: Pure-Go decoding for MP3, FLAC, OGG/Vorbis, and WAV (with optional `ffmpeg` fallback) and gapless playback.
- **Folder-as-Stations Library**: Subfolders in `~/Music` act as instant stations alongside **All Tracks**, **Favorites**, and **Recently Played**, with fuzzy search (`/`).
- **Omarchy Live Theme Sync**: Automatically watches `~/.config/omarchy/current/theme` (with built-in Midnight, Winamp, Tokyo Night, Gruvbox, Catppuccin, and Nord themes).
- **10 Real-Time Visualizers**: `ClassicLED`, `Mirror`, `Reflect`, `Wave`, `Braille`, `Bars`, `ClassicPeak`, `Scope`, `Matrix`, and `Omarchy`.
- **Audiophile DSP**: 10-band parametric EQ with presets (`e`), ReplayGain (`E`), and 0.5×–2.0× playback speed (`[` / `]` / `\`).
- **Karaoke Lyrics View & Strip**:
  - Reads embedded tags (ID3v2 SYLT, USLT/LYRICS), sidecar `.lrc` files, and optional disk-cached LRCLIB lookups.
  - Full lyrics pane (`L`) with distance-based brightness fading, ~40% vertical anchoring, eased scroll, enhanced `<mm:ss.xx>` word-by-word highlighting, animated `♪ ♪ ♪` instrumental gaps, and vertical song progress indicator.
  - Compact Now-Playing lyric strip that hides automatically when the full pane is open (reclaiming rows for a taller visualizer).
- **Album Art**: Embedded and folder cover art via Kitty graphics protocol (Kitty, Ghostty, WezTerm) with truecolor half-block (`▀`) fallback and dominant-color accent blending.
- **Desktop & Daemon Integration**: MPRIS D-Bus media controls, Unix socket IPC (`cliplay toggle|next|prev|status|vol|seek`), headless `--daemon` mode, optional `cliplay get <url>` downloader, and `.desktop` app launcher installation.

## Installation

### Prerequisites
- Go 1.25+
- ALSA development headers on Linux (`alsa-lib` / `libasound2-dev`)
- Optional: `ffmpeg` (extra codecs), `yt-dlp` (for `cliplay get`)

### Build & Install
```bash
git clone git@github.com:sumitraj-saroj/cliplay.git
cd cliplay
make install          # installs binary to ~/.local/bin/cliplay
make install-desktop  # also installs ~/.local/share/applications/cliplay.desktop
```

## Usage

```bash
cliplay                        # launch TUI using ~/Music
cliplay /path/to/song.flac     # play ad-hoc file(s)
cliplay --daemon               # run headless with IPC & MPRIS
cliplay status                 # query running instance
cliplay toggle                 # play/pause running instance
cliplay next | prev            # skip tracks
cliplay vol +3 | vol -3        # adjust volume in dB
cliplay seek +10 | seek -10    # seek in seconds
```

## Keybindings

| Key | Action |
| :--- | :--- |
| `Space` / `p` | Play / pause |
| `Enter` | Play selected track or open station |
| `n` / `b` | Next / previous track |
| `←` / `→` (`h` / `l`) | Seek -5s / +5s |
| `+` / `-` / `m` | Volume up / down / mute |
| `[` / `]` / `\` | Speed -0.05× / +0.05× / reset 1.0× |
| `z` / `r` | Toggle shuffle / cycle repeat |
| `e` / `E` | Open 10-band EQ / cycle ReplayGain |
| `L` | Toggle full lyrics pane (`j`/`k` scroll, `g` center) |
| `Tab` / `s` | Switch focus / toggle Stations sidebar |
| `/` | Fuzzy search tracks |
| `f` / `a` | Toggle Favorite / queue track next |
| `v` / `V` | Cycle visualizers |
| `t` | Cycle theme (Omarchy live sync + built-ins) |
| `?` / `q` | Help overlay / quit and save config |

## Configuration

Settings are saved automatically to `~/.config/cliplay/config.toml`.

## Development

```bash
make check   # runs go vet ./... and go test -race ./...
make build   # builds ./cliplay
```

See [PLAN.md](PLAN.md) for the package architecture overview.

## License

[MIT](LICENSE)
