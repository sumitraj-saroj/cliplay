package theme

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var hexRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// OmarchyPaths returns candidate paths for the active Omarchy theme directory.
func OmarchyPaths() []string {
	home, _ := os.UserHomeDir()
	var paths []string
	if cfgHome := os.Getenv("XDG_CONFIG_HOME"); cfgHome != "" {
		paths = append(paths, filepath.Join(cfgHome, "omarchy", "current"))
	}
	paths = append(paths, filepath.Join(home, ".config", "omarchy", "current"))
	if stateHome := os.Getenv("XDG_STATE_HOME"); stateHome != "" {
		paths = append(paths, filepath.Join(stateHome, "omarchy", "current"))
	}
	paths = append(paths, filepath.Join(home, ".local", "state", "omarchy", "current"))
	return paths
}

// omarchyThemeFiles lists supported theme files in priority order inside <base>/theme/.
var omarchyThemeFiles = []string{
	"colors.toml",
	"kitty.conf",
	"alacritty.toml",
	"btop.theme",
}

// LoadOmarchy reads the active Omarchy theme from colors.toml, kitty.conf,
// alacritty.toml, or btop.theme inside the active Omarchy theme directory.
func LoadOmarchy() (Theme, bool) {
	for _, base := range OmarchyPaths() {
		name := readOmarchyThemeName(base)
		themeDir := filepath.Join(base, "theme")
		for _, filename := range omarchyThemeFiles {
			p := filepath.Join(themeDir, filename)
			f, err := os.Open(p)
			if err != nil {
				continue
			}
			var (
				t  Theme
				ok bool
			)
			switch filename {
			case "colors.toml":
				t, ok = ParseOmarchyColors(name, f)
			case "kitty.conf":
				t, ok = ParseKittyTheme(name, f)
			case "alacritty.toml":
				t, ok = ParseAlacrittyTheme(name, f)
			case "btop.theme":
				t, ok = ParseBtopTheme(name, f)
			}
			_ = f.Close()
			if ok {
				return t, true
			}
		}
	}
	return Theme{}, false
}

func readOmarchyThemeName(base string) string {
	if raw, err := os.ReadFile(filepath.Join(base, "theme.name")); err == nil {
		if trimmed := strings.TrimSpace(string(raw)); trimmed != "" {
			return "Omarchy (" + trimmed + ")"
		}
	}
	if target, err := os.Readlink(filepath.Join(base, "theme")); err == nil {
		if b := filepath.Base(target); b != "" && b != "." && b != "theme" {
			return "Omarchy (" + b + ")"
		}
	}
	return "Omarchy"
}

// ParseOmarchyColors parses an Omarchy colors.toml file into a Theme.
func ParseOmarchyColors(name string, r io.Reader) (Theme, bool) {
	kv := make(map[string]string)
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = unquoteColorVal(strings.TrimSpace(v))
		kv[k] = v
	}

	// Require at least accent or foreground to consider the file valid.
	if !hexRe.MatchString(kv["accent"]) && !hexRe.MatchString(kv["foreground"]) {
		return Theme{}, false
	}
	return buildThemeFromMap(name, kv), true
}

// ParseKittyTheme parses a kitty.conf color file into a Theme.
func ParseKittyTheme(name string, r io.Reader) (Theme, bool) {
	kv := make(map[string]string)
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		k, v := strings.ToLower(fields[0]), fields[1]
		if !hexRe.MatchString(v) {
			continue
		}
		switch k {
		case "background":
			kv["background"] = v
		case "foreground":
			kv["foreground"] = v
		case "selection_background":
			kv["selection"] = v
		case "active_border_color", "url_color", "cursor":
			if kv["accent"] == "" {
				kv["accent"] = v
			}
		case "color0":
			kv["dark_background"] = v
		case "color1":
			kv["red"] = v
		case "color2":
			kv["green"] = v
		case "color3":
			kv["yellow"] = v
		case "color4":
			kv["blue"] = v
		case "color5":
			kv["magenta"] = v
		case "color6":
			kv["cyan"] = v
		case "color7":
			kv["light_foreground"] = v
		case "color8":
			kv["muted"] = v
		case "color9":
			kv["bright_red"] = v
		case "color10":
			kv["bright_green"] = v
		case "color11":
			kv["bright_yellow"] = v
		case "color12":
			kv["bright_blue"] = v
		case "color13":
			kv["bright_magenta"] = v
		case "color14":
			kv["bright_cyan"] = v
		case "color15":
			kv["bright_foreground"] = v
		}
	}
	if !hexRe.MatchString(kv["foreground"]) && !hexRe.MatchString(kv["background"]) {
		return Theme{}, false
	}
	if kv["accent"] == "" {
		kv["accent"] = firstHex(kv["blue"], kv["cyan"], kv["magenta"])
	}
	return buildThemeFromMap(name, kv), true
}

// ParseAlacrittyTheme parses an alacritty.toml color file into a Theme.
func ParseAlacrittyTheme(name string, r io.Reader) (Theme, bool) {
	kv := make(map[string]string)
	section := ""
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		k, rawV, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v := normalizeHex(unquoteColorVal(strings.TrimSpace(rawV)))
		if !hexRe.MatchString(v) {
			continue
		}
		switch section {
		case "colors.primary":
			if k == "background" || k == "foreground" {
				kv[k] = v
			}
		case "colors.selection":
			if k == "background" {
				kv["selection"] = v
			}
		case "colors.normal":
			switch k {
			case "black":
				kv["dark_background"] = v
			case "red", "green", "yellow", "blue", "magenta", "cyan":
				kv[k] = v
			case "white":
				kv["light_foreground"] = v
			}
		case "colors.bright":
			switch k {
			case "black":
				kv["muted"] = v
			case "red", "green", "yellow", "blue", "magenta", "cyan":
				kv["bright_"+k] = v
			case "white":
				kv["bright_foreground"] = v
			}
		}
	}
	if !hexRe.MatchString(kv["foreground"]) && !hexRe.MatchString(kv["background"]) {
		return Theme{}, false
	}
	if kv["accent"] == "" {
		kv["accent"] = firstHex(kv["blue"], kv["magenta"], kv["cyan"])
	}
	return buildThemeFromMap(name, kv), true
}

// ParseBtopTheme parses a btop.theme file into a Theme.
func ParseBtopTheme(name string, r io.Reader) (Theme, bool) {
	kv := make(map[string]string)
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, rawV, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v := unquoteColorVal(strings.TrimSpace(rawV))
		if !hexRe.MatchString(v) {
			continue
		}
		switch k {
		case "theme[main_bg]":
			kv["background"] = v
		case "theme[main_fg]":
			kv["foreground"] = v
		case "theme[title]":
			kv["bright_foreground"] = v
		case "theme[hi_fg]":
			kv["accent"] = v
		case "theme[selected_bg]":
			kv["selection"] = v
		case "theme[inactive_fg]":
			kv["muted"] = v
		case "theme[div_line]":
			kv["lighter_background"] = v
		case "theme[temp_end]", "theme[cpu_end]":
			kv["orange"] = v
		case "theme[temp_mid]", "theme[cpu_mid]":
			kv["yellow"] = v
		case "theme[temp_start]", "theme[cpu_start]":
			kv["green"] = v
		case "theme[download_start]":
			kv["cyan"] = v
		case "theme[upload_start]":
			kv["magenta"] = v
		}
	}
	if !hexRe.MatchString(kv["foreground"]) && !hexRe.MatchString(kv["accent"]) {
		return Theme{}, false
	}
	return buildThemeFromMap(name, kv), true
}

func buildThemeFromMap(name string, kv map[string]string) Theme {
	pick := func(fallback string, keys ...string) string {
		for _, k := range keys {
			if c := kv[k]; hexRe.MatchString(c) {
				return c
			}
		}
		return fallback
	}
	base := builtins[0]
	mode := kv["mode"]
	if mode != "light" {
		mode = "dark"
	}
	return Theme{
		Name:      name,
		Mode:      mode,
		BG:        pick(base.BG, "background", "dark_background"),
		Surface:   pick(base.Surface, "lighter_background", "dark_background", "background"),
		Selection: pick(base.Selection, "selection", "lighter_background"),
		Accent:    pick(base.Accent, "accent", "blue", "magenta"),
		Peak:      pick(base.Peak, "orange", "bright_yellow", "yellow", "red"),
		FG:        pick(base.FG, "foreground", "light_foreground"),
		BrightFG:  pick(base.BrightFG, "bright_foreground", "light_foreground", "foreground"),
		Muted:     pick(base.Muted, "muted", "dark_foreground"),
		Green:     pick(base.Green, "green", "bright_green"),
		Yellow:    pick(base.Yellow, "yellow", "bright_yellow"),
		Red:       pick(base.Red, "red", "bright_red"),
		Blue:      pick(base.Blue, "blue", "bright_blue", "accent"),
		Magenta:   pick(base.Magenta, "magenta", "bright_magenta", "accent"),
		Cyan:      pick(base.Cyan, "cyan", "bright_cyan", "accent"),
	}
}

func unquoteColorVal(v string) string {
	if len(v) >= 2 && v[0] == '"' {
		if end := strings.IndexByte(v[1:], '"'); end >= 0 {
			if u, err := strconv.Unquote(v[:end+2]); err == nil {
				return u
			}
		}
	} else if len(v) >= 2 && v[0] == '\'' {
		if end := strings.IndexByte(v[1:], '\''); end >= 0 {
			return v[1 : end+1]
		}
	}
	return v
}

func normalizeHex(v string) string {
	if strings.HasPrefix(v, "0x") || strings.HasPrefix(v, "0X") {
		return "#" + v[2:]
	}
	return v
}

func firstHex(candidates ...string) string {
	for _, c := range candidates {
		if hexRe.MatchString(c) {
			return c
		}
	}
	return ""
}

// OmarchyWatcher polls Omarchy's active theme generation, symlink target, and color
// file mtime to detect live theme switches without external filesystem watchers.
type OmarchyWatcher struct {
	lastGen    string
	lastTarget string
	lastMtime  time.Time
}

// NewOmarchyWatcher initializes a watcher seeded with the current Omarchy state.
func NewOmarchyWatcher() *OmarchyWatcher {
	w := &OmarchyWatcher{}
	w.lastGen, w.lastTarget, w.lastMtime = w.snapshot()
	return w
}

// CheckReload returns the updated Theme and true when Omarchy's active theme changed.
func (w *OmarchyWatcher) CheckReload() (Theme, bool) {
	gen, target, mtime := w.snapshot()
	if gen == w.lastGen && target == w.lastTarget && mtime.Equal(w.lastMtime) {
		return Theme{}, false
	}
	w.lastGen = gen
	w.lastTarget = target
	w.lastMtime = mtime
	return LoadOmarchy()
}

func (w *OmarchyWatcher) snapshot() (string, string, time.Time) {
	for _, base := range OmarchyPaths() {
		themeDir := filepath.Join(base, "theme")
		target, _ := os.Readlink(themeDir)
		for _, filename := range omarchyThemeFiles {
			p := filepath.Join(themeDir, filename)
			st, err := os.Stat(p)
			if err != nil {
				continue
			}
			gen := ""
			if raw, err := os.ReadFile(filepath.Join(base, "theme.generation")); err == nil {
				gen = strings.TrimSpace(string(raw))
			}
			return gen, target, st.ModTime()
		}
	}
	return "", "", time.Time{}
}
