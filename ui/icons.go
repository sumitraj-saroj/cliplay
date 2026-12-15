package ui

import (
	"os"
	"strings"
)

// IconSet provides glyphs for transport, volume, mode badges, lyrics, and stations,
// with Nerd Font icons when enabled and clean plain-text fallbacks otherwise.
type IconSet struct {
	Nerd           bool
	Shuffle        string
	Repeat         string
	RepeatOne      string
	VolHigh        string
	VolLow         string
	VolMute        string
	Vis            string
	Lyric          string
	Pause          string
	StationAll     string
	StationFav     string
	StationRecent  string
	StationFolder  string
	StationArgs    string
}

// Icons returns an IconSet respecting user preference and terminal capabilities.
func Icons(useNerd bool) IconSet {
	term := strings.ToLower(os.Getenv("TERM"))
	if !useNerd || term == "dumb" || term == "linux" {
		return IconSet{
			Nerd:          false,
			Shuffle:       "SHUF",
			Repeat:        "RPT",
			RepeatOne:     "RPT:1",
			VolHigh:       "VOL",
			VolLow:        "VOL",
			VolMute:       "MUTE",
			Vis:           "VIS",
			Lyric:         "♪",
			Pause:         "‖",
			StationAll:    "*",
			StationFav:    "♥",
			StationRecent: "↺",
			StationFolder: "▸",
			StationArgs:   "»",
		}
	}
	return IconSet{
		Nerd:          true,
		Shuffle:       "\uf074 SHUF", // nf-fa-random
		Repeat:        "\uf01e RPT",  // nf-fa-repeat
		RepeatOne:     "\uf01e RPT:1",
		VolHigh:       "\uf028",     // nf-fa-volume_up
		VolLow:        "\uf027",     // nf-fa-volume_down
		VolMute:       "\uf026",     // nf-fa-volume_off
		Vis:           "\uf080 VIS", // nf-fa-bar_chart
		Lyric:         "\uf001",     // nf-fa-music
		Pause:         "\uf04c",     // nf-fa-pause
		StationAll:    "\uf001",     // nf-fa-music
		StationFav:    "\uf004",     // nf-fa-heart
		StationRecent: "\uf017",     // nf-fa-clock_o
		StationFolder: "\uf07b",     // nf-fa-folder
		StationArgs:   "\uf120",     // nf-fa-terminal
	}
}
