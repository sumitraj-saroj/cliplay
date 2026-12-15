package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds user preferences stored in ~/.config/cliplay/config.toml.
type Config struct {
	MusicDir       string
	Theme          string
	Visualizer     string
	VolumeDB       float64
	Shuffle        bool
	Repeat         string // "off", "all", "one"
	LastStation    string
	DownloadFormat string // "mp3", "opus", "flac"

	EQEnabled  bool
	EQPreset   string
	EQBands    [10]float64
	Speed      float64
	ReplayGain string // "off", "track", "album"

	VisBarWidth int  // bar width in columns (default 2)
	VisBarGap   int  // gap between bars in columns (default 0)
	VisBraille  bool // use 2x4 braille dots for bar modes

	AlbumArt      string // "auto", "kitty", "blocks", "off"
	ArtEffects    bool   // auto-trim borders, rounded corners, subtle theme blend
	ArtAccent     bool   // tint progress bar & focused border with cover dominant color
	LyricsNetwork bool   // allow optional LRCLIB network lyric lookup (cached on disk)
	NerdFonts     bool   // use Nerd Font icons with plain-text fallback
	Animations    bool   // enable subtle UI animations (eq glyph, marquee, transitions)
}

// Default returns a Config populated with sensible defaults.
func Default() Config {
	home, _ := os.UserHomeDir()
	return Config{
		MusicDir:       filepath.Join(home, "Music"),
		Theme:          "omarchy",
		Visualizer:     "ClassicLED",
		VolumeDB:       0.0,
		Shuffle:        false,
		Repeat:         "off",
		LastStation:    "",
		DownloadFormat: "mp3",
		EQEnabled:      false,
		EQPreset:       "Flat",
		Speed:          1.0,
		ReplayGain:     "track",
		VisBarWidth:    2,
		VisBarGap:      0,
		VisBraille:     false,
		AlbumArt:       "auto",
		ArtEffects:     true,
		ArtAccent:      true,
		LyricsNetwork:  true,
		NerdFonts:      true,
		Animations:     true,
	}
}

// Dir returns the cliplay configuration directory.
func Dir() string {
	if d := os.Getenv("CLIPLAY_CONFIG_DIR"); d != "" {
		return d
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "cliplay")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "cliplay")
}

// Path returns the path to config.toml.
func Path() string {
	return filepath.Join(Dir(), "config.toml")
}

// ExpandPath expands a leading ~/ to the user's home directory.
func ExpandPath(p string) string {
	if p == "" {
		return p
	}
	if p == "~" {
		home, _ := os.UserHomeDir()
		return home
	}
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[2:])
	}
	return p
}

// Load reads config.toml, falling back to Default() if it does not exist.
func Load() (Config, error) {
	return LoadFrom(Path())
}

// LoadFrom reads a config file from path. Missing files return Default() with nil error.
func LoadFrom(path string) (Config, error) {
	cfg := Default()
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("open config: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		key, rawVal, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val := unquote(strings.TrimSpace(rawVal))
		switch key {
		case "music_dir":
			if val != "" {
				cfg.MusicDir = ExpandPath(val)
			}
		case "theme":
			if val != "" {
				cfg.Theme = val
			}
		case "visualizer":
			if val != "" {
				cfg.Visualizer = val
			}
		case "volume_db":
			if v, err := strconv.ParseFloat(val, 64); err == nil {
				if v < -30 {
					v = -30
				} else if v > 6 {
					v = 6
				}
				cfg.VolumeDB = v
			}
		case "shuffle":
			if b, err := strconv.ParseBool(val); err == nil {
				cfg.Shuffle = b
			}
		case "repeat":
			switch val {
			case "off", "all", "one":
				cfg.Repeat = val
			}
		case "last_station":
			cfg.LastStation = val
		case "download_format":
			switch val {
			case "mp3", "opus", "flac":
				cfg.DownloadFormat = val
			}
		case "eq_enabled":
			if b, err := strconv.ParseBool(val); err == nil {
				cfg.EQEnabled = b
			}
		case "eq_preset":
			if val != "" {
				cfg.EQPreset = val
			}
		case "eq_bands":
			parts := strings.Split(val, ",")
			if len(parts) == 10 {
				for i, p := range parts {
					if v, err := strconv.ParseFloat(strings.TrimSpace(p), 64); err == nil {
						cfg.EQBands[i] = v
					}
				}
			}
		case "speed":
			if v, err := strconv.ParseFloat(val, 64); err == nil && v >= 0.5 && v <= 2.0 {
				cfg.Speed = v
			}
		case "replaygain":
			switch val {
			case "off", "track", "album":
				cfg.ReplayGain = val
			}
		case "vis_bar_width":
			if v, err := strconv.Atoi(val); err == nil && v >= 1 && v <= 6 {
				cfg.VisBarWidth = v
			}
		case "vis_bar_gap":
			if v, err := strconv.Atoi(val); err == nil && v >= 0 && v <= 4 {
				cfg.VisBarGap = v
			}
		case "vis_braille":
			if b, err := strconv.ParseBool(val); err == nil {
				cfg.VisBraille = b
			}
		case "album_art":
			switch strings.ToLower(val) {
			case "auto", "kitty", "blocks", "off":
				cfg.AlbumArt = strings.ToLower(val)
			}
		case "art_effects":
			if b, err := strconv.ParseBool(val); err == nil {
				cfg.ArtEffects = b
			}
		case "art_accent":
			if b, err := strconv.ParseBool(val); err == nil {
				cfg.ArtAccent = b
			}
		case "lyrics_network":
			if b, err := strconv.ParseBool(val); err == nil {
				cfg.LyricsNetwork = b
			}
		case "nerd_fonts":
			if b, err := strconv.ParseBool(val); err == nil {
				cfg.NerdFonts = b
			}
		case "animations":
			if b, err := strconv.ParseBool(val); err == nil {
				cfg.Animations = b
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return cfg, fmt.Errorf("read config: %w", err)
	}
	return cfg, nil
}

// Save writes cfg atomically to Path().
func Save(cfg Config) error {
	return SaveTo(Path(), cfg)
}

// SaveTo writes cfg atomically to path.
func SaveTo(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("mkdir config dir: %w", err)
	}
	var b strings.Builder
	b.WriteString("# cliplay configuration\n\n")
	fmt.Fprintf(&b, "music_dir = %q\n", cfg.MusicDir)
	fmt.Fprintf(&b, "theme = %q\n", cfg.Theme)
	fmt.Fprintf(&b, "visualizer = %q\n", cfg.Visualizer)
	fmt.Fprintf(&b, "volume_db = %.1f\n", cfg.VolumeDB)
	fmt.Fprintf(&b, "shuffle = %t\n", cfg.Shuffle)
	fmt.Fprintf(&b, "repeat = %q\n", cfg.Repeat)
	fmt.Fprintf(&b, "last_station = %q\n", cfg.LastStation)
	fmt.Fprintf(&b, "download_format = %q\n", cfg.DownloadFormat)
	fmt.Fprintf(&b, "eq_enabled = %t\n", cfg.EQEnabled)
	fmt.Fprintf(&b, "eq_preset = %q\n", cfg.EQPreset)
	bandStrs := make([]string, 10)
	for i, v := range cfg.EQBands {
		bandStrs[i] = fmt.Sprintf("%.1f", v)
	}
	fmt.Fprintf(&b, "eq_bands = %q\n", strings.Join(bandStrs, ","))
	fmt.Fprintf(&b, "speed = %.2f\n", cfg.Speed)
	fmt.Fprintf(&b, "replaygain = %q\n", cfg.ReplayGain)
	fmt.Fprintf(&b, "vis_bar_width = %d\n", cfg.VisBarWidth)
	fmt.Fprintf(&b, "vis_bar_gap = %d\n", cfg.VisBarGap)
	fmt.Fprintf(&b, "vis_braille = %t\n", cfg.VisBraille)
	fmt.Fprintf(&b, "album_art = %q\n", cfg.AlbumArt)
	fmt.Fprintf(&b, "art_effects = %t\n", cfg.ArtEffects)
	fmt.Fprintf(&b, "art_accent = %t\n", cfg.ArtAccent)
	fmt.Fprintf(&b, "lyrics_network = %t\n", cfg.LyricsNetwork)
	fmt.Fprintf(&b, "nerd_fonts = %t\n", cfg.NerdFonts)
	fmt.Fprintf(&b, "animations = %t\n", cfg.Animations)

	tmpFile, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create config temp: %w", err)
	}
	tmp := tmpFile.Name()
	if _, err := tmpFile.WriteString(b.String()); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("write config temp: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("close config temp: %w", err)
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("chmod config temp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename config: %w", err)
	}
	return nil
}

func unquote(s string) string {
	// Strip inline comment if outside quotes.
	if len(s) >= 2 && s[0] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
		// Handle trailing inline comment after closing quote.
		if idx := strings.LastIndex(s[1:], "\""); idx >= 0 {
			if u, err := strconv.Unquote(s[:idx+2]); err == nil {
				return u
			}
		}
	}
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1]
	}
	if idx := strings.Index(s, " #"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}
