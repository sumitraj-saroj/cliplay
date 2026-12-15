package library

import (
	"cmp"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dhowden/tag"
	"github.com/sumit/cliplay/config"
	"github.com/sumit/cliplay/playlist"
)

// StationKind identifies built-in vs folder-backed stations.
type StationKind int

const (
	StationAll StationKind = iota
	StationFavorites
	StationRecent
	StationFolder
)

// Station represents a playable collection (either a ~/Music subfolder or virtual list).
type Station struct {
	ID     string
	Name   string
	Kind   StationKind
	Dir    string
	Tracks []playlist.Track
}

// SupportedExt reports whether ext (with leading dot) is a supported audio format.
func SupportedExt(ext string) (string, bool) {
	switch strings.ToLower(ext) {
	case ".mp3":
		return "MP3", true
	case ".flac":
		return "FLAC", true
	case ".ogg":
		return "OGG", true
	case ".wav":
		return "WAV", true
	case ".m4a", ".aac":
		return "AAC", true
	case ".opus":
		return "OPUS", true
	case ".wma":
		return "WMA", true
	default:
		return "", false
	}
}

// Library holds the scanned local music folders, favorites, and play history.
type Library struct {
	RootDir   string
	AllTracks []playlist.Track
	ByPath    map[string]playlist.Track
	Folders   []Station
	Favorites *Favorites
	History   *History
}

// Scan walks rootDir, builds folder-based stations, and loads favorites & history.
func Scan(rootDir string) *Library {
	lib := &Library{
		RootDir:   rootDir,
		ByPath:    make(map[string]playlist.Track),
		Favorites: LoadFavorites(filepath.Join(config.Dir(), "favorites.json")),
		History:   LoadHistory(filepath.Join(config.Dir(), "history.json")),
	}
	lib.Rescan()
	return lib
}

// Rescan re-reads rootDir from disk without losing favorites or history.
func (l *Library) Rescan() {
	l.AllTracks = nil
	l.ByPath = make(map[string]playlist.Track)
	l.Folders = nil

	if l.RootDir == "" {
		return
	}
	info, err := os.Stat(l.RootDir)
	if err != nil || !info.IsDir() {
		return
	}

	entries, err := os.ReadDir(l.RootDir)
	if err != nil {
		return
	}

	var rootTracks []playlist.Track
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(l.RootDir, name)
		if entry.IsDir() {
			tracks := scanDir(full, name)
			if len(tracks) > 0 {
				l.Folders = append(l.Folders, Station{
					ID:     "folder:" + name,
					Name:   name,
					Kind:   StationFolder,
					Dir:    full,
					Tracks: tracks,
				})
				l.AllTracks = append(l.AllTracks, tracks...)
			}
			continue
		}
		if tr, ok := readTrack(full, "Library"); ok {
			rootTracks = append(rootTracks, tr)
			l.AllTracks = append(l.AllTracks, tr)
		}
	}

	if len(rootTracks) > 0 {
		sortTracks(rootTracks)
		l.Folders = append([]Station{{
			ID:     "folder:__root__",
			Name:   filepath.Base(l.RootDir),
			Kind:   StationFolder,
			Dir:    l.RootDir,
			Tracks: rootTracks,
		}}, l.Folders...)
	}

	slices.SortFunc(l.Folders, func(a, b Station) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	sortTracks(l.AllTracks)
	for _, tr := range l.AllTracks {
		l.ByPath[tr.Path] = tr
	}
}

// ScanArgs turns CLI file/directory arguments into an ad-hoc track list.
func ScanArgs(args []string) []playlist.Track {
	var out []playlist.Track
	for _, arg := range args {
		p := config.ExpandPath(arg)
		abs, err := filepath.Abs(p)
		if err == nil {
			p = abs
		}
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if st.IsDir() {
			out = append(out, scanDir(p, filepath.Base(p))...)
		} else if tr, ok := readTrack(p, filepath.Base(filepath.Dir(p))); ok {
			out = append(out, tr)
		}
	}
	return out
}

// Stations returns virtual stations (All Tracks, Favorites, Recently Played)
// followed by each folder station.
func (l *Library) Stations() []Station {
	stations := make([]Station, 0, 3+len(l.Folders))
	stations = append(stations,
		Station{
			ID:     "all",
			Name:   "All Tracks",
			Kind:   StationAll,
			Tracks: l.AllTracks,
		},
		Station{
			ID:     "favorites",
			Name:   "♥ Favorites",
			Kind:   StationFavorites,
			Tracks: l.Favorites.Resolve(l.ByPath),
		},
		Station{
			ID:     "recent",
			Name:   "Recently Played",
			Kind:   StationRecent,
			Tracks: l.History.Resolve(l.ByPath),
		},
	)
	stations = append(stations, l.Folders...)
	return stations
}

func scanDir(dir, stationName string) []playlist.Track {
	var tracks []playlist.Track
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && p != dir {
				return filepath.SkipDir
			}
			return nil
		}
		if tr, ok := readTrack(p, stationName); ok {
			tracks = append(tracks, tr)
		}
		return nil
	})
	sortTracks(tracks)
	return tracks
}

func readTrack(path, station string) (playlist.Track, bool) {
	format, ok := SupportedExt(filepath.Ext(path))
	if !ok {
		return playlist.Track{}, false
	}
	abs, err := filepath.Abs(path)
	if err == nil {
		path = abs
	}
	tr := playlist.Track{
		Path:    path,
		Station: station,
		Format:  format,
	}

	if f, err := os.Open(path); err == nil {
		if m, err := tag.ReadFrom(f); err == nil {
			tr.Title = strings.TrimSpace(m.Title())
			tr.Artist = strings.TrimSpace(m.Artist())
			tr.Album = strings.TrimSpace(m.Album())
			tr.TrackNum, _ = m.Track()
		}
		_ = f.Close()
	}

	if tr.Title == "" {
		stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if artist, title, found := strings.Cut(stem, " - "); found {
			if tr.Artist == "" {
				tr.Artist = strings.TrimSpace(artist)
			}
			tr.Title = strings.TrimSpace(title)
		} else {
			tr.Title = stem
		}
	}
	tr.Duration = probeTrackDuration(path, format)
	return tr, true
}

func sortTracks(tracks []playlist.Track) {
	slices.SortFunc(tracks, func(a, b playlist.Track) int {
		if c := cmp.Compare(strings.ToLower(a.Station), strings.ToLower(b.Station)); c != 0 {
			return c
		}
		if c := cmp.Compare(strings.ToLower(a.Album), strings.ToLower(b.Album)); c != 0 {
			return c
		}
		if a.TrackNum != b.TrackNum && (a.TrackNum > 0 || b.TrackNum > 0) {
			return cmp.Compare(a.TrackNum, b.TrackNum)
		}
		return cmp.Compare(strings.ToLower(a.DisplayTitle()), strings.ToLower(b.DisplayTitle()))
	})
}

// FuzzyMatch returns a positive score and true when query matches track metadata.
func FuzzyMatch(query string, tr playlist.Track) (int, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return 1, true
	}
	hay := strings.ToLower(tr.Title + " " + tr.Artist + " " + tr.Album + " " + tr.Station + " " + filepath.Base(tr.Path))
	if idx := strings.Index(hay, q); idx >= 0 {
		// Exact substring match ranks highest; earlier matches rank higher.
		return 1000 - min(idx, 500), true
	}
	// Subsequence match.
	qr := []rune(q)
	qi := 0
	score := 0
	prev := -2
	for i, r := range hay {
		if r == qr[qi] {
			if i == prev+1 {
				score += 10
			} else {
				score += 3
			}
			prev = i
			qi++
			if qi == len(qr) {
				return score, true
			}
		}
	}
	return 0, false
}

// Favorites persists favorited track paths in a JSON file.
type Favorites struct {
	path  string
	order []string
	set   map[string]bool
}

// LoadFavorites loads favorites from path.
func LoadFavorites(path string) *Favorites {
	f := &Favorites{path: path, set: make(map[string]bool)}
	data, err := os.ReadFile(path)
	if err != nil {
		return f
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return f
	}
	for _, p := range list {
		if !f.set[p] {
			f.set[p] = true
			f.order = append(f.order, p)
		}
	}
	return f
}

// Has reports whether trackPath is favorited.
func (f *Favorites) Has(trackPath string) bool {
	return f.set[trackPath]
}

// Toggle adds or removes trackPath and saves to disk.
func (f *Favorites) Toggle(trackPath string) bool {
	if f.set[trackPath] {
		delete(f.set, trackPath)
		f.order = slices.DeleteFunc(f.order, func(s string) bool { return s == trackPath })
		f.save()
		return false
	}
	f.set[trackPath] = true
	f.order = append([]string{trackPath}, f.order...)
	f.save()
	return true
}

// Resolve maps favorited paths to Tracks present in byPath.
func (f *Favorites) Resolve(byPath map[string]playlist.Track) []playlist.Track {
	out := make([]playlist.Track, 0, len(f.order))
	for _, p := range f.order {
		if tr, ok := byPath[p]; ok {
			out = append(out, tr)
		}
	}
	return out
}

func (f *Favorites) save() {
	if f.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(f.path), 0o755)
	if data, err := json.MarshalIndent(f.order, "", "  "); err == nil {
		_ = os.WriteFile(f.path, data, 0o644)
	}
}

// History tracks recently played track paths (most recent first).
type History struct {
	path  string
	items []string
	limit int
}

// LoadHistory loads recently played paths from path.
func LoadHistory(path string) *History {
	h := &History{path: path, limit: 100}
	data, err := os.ReadFile(path)
	if err != nil {
		return h
	}
	_ = json.Unmarshal(data, &h.items)
	return h
}

// Record inserts trackPath at the front of history and persists to disk.
func (h *History) Record(trackPath string) {
	if trackPath == "" {
		return
	}
	h.items = slices.DeleteFunc(h.items, func(s string) bool { return s == trackPath })
	h.items = append([]string{trackPath}, h.items...)
	if len(h.items) > h.limit {
		h.items = h.items[:h.limit]
	}
	if h.path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(h.path), 0o755)
	if data, err := json.MarshalIndent(h.items, "", "  "); err == nil {
		_ = os.WriteFile(h.path, data, 0o644)
	}
}

// Resolve maps history paths to Tracks present in byPath.
func (h *History) Resolve(byPath map[string]playlist.Track) []playlist.Track {
	out := make([]playlist.Track, 0, len(h.items))
	for _, p := range h.items {
		if tr, ok := byPath[p]; ok {
			out = append(out, tr)
		}
	}
	return out
}
