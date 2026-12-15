package lyrics

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Query holds metadata used for optional LRCLIB lookups and disk caching.
type Query struct {
	Artist   string
	Title    string
	Album    string
	Duration time.Duration
}

type lrclibResponse struct {
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	SyncedLyrics string  `json:"syncedLyrics"`
	PlainLyrics  string  `json:"plainLyrics"`
	Instrumental bool    `json:"instrumental"`
}

type cachedLRCLib struct {
	Found  bool   `json:"found"`
	Synced string `json:"synced,omitempty"`
	Plain  string `json:"plain,omitempty"`
}

const (
	lrclibBaseURL   = "https://lrclib.net/api/get"
	lrclibSearchURL = "https://lrclib.net/api/search"
)

func lyricsCacheDir() string {
	if xdg := os.Getenv("XDG_CACHE_HOME"); xdg != "" {
		return filepath.Join(xdg, "cliplay", "lyrics")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".cache", "cliplay", "lyrics")
}

func queryCachePath(q Query) string {
	dir := lyricsCacheDir()
	if dir == "" {
		return ""
	}
	durSec := int(math.Round(q.Duration.Seconds()))
	raw := fmt.Sprintf("v2|%s|%s|%s|%d",
		strings.ToLower(strings.TrimSpace(q.Artist)),
		strings.ToLower(strings.TrimSpace(q.Title)),
		strings.ToLower(strings.TrimSpace(q.Album)),
		durSec,
	)
	sum := sha256.Sum256([]byte(raw))
	return filepath.Join(dir, hex.EncodeToString(sum[:12])+".json")
}

// FetchLRCLIB looks up lyrics from the local disk cache and, if not cached,
// queries LRCLIB (/api/get, falling back to /api/search for synced lyrics).
// Results (including misses) are cached on disk.
func FetchLRCLIB(ctx context.Context, q Query) (Sheet, bool) {
	return fetchLRCLIBWithEndpoints(ctx, lrclibBaseURL, lrclibSearchURL, q)
}

func fetchLRCLIBWithEndpoint(ctx context.Context, endpoint string, q Query) (Sheet, bool) {
	return fetchLRCLIBWithEndpoints(ctx, endpoint, "", q)
}

func fetchLRCLIBWithEndpoints(ctx context.Context, getEndpoint, searchEndpoint string, q Query) (Sheet, bool) {
	title := strings.TrimSpace(q.Title)
	artist := strings.TrimSpace(q.Artist)
	if title == "" || artist == "" {
		return Sheet{}, false
	}

	cachePath := queryCachePath(q)
	if cachePath != "" {
		if data, err := os.ReadFile(cachePath); err == nil {
			var cached cachedLRCLib
			if json.Unmarshal(data, &cached) == nil {
				return sheetFromCached(cached)
			}
		}
	}

	var best lrclibResponse
	gotExact := false

	// 1. Try exact /api/get first.
	if payload, status := queryLRCLIBGet(ctx, getEndpoint, artist, title, q.Album, q.Duration); status == http.StatusOK {
		best = payload
		gotExact = true
	}

	// 2. If exact lookup missed or returned no synced lyrics, try /api/search to find synced LRC
	// (handles deluxe/remaster album suffixes or slight duration differences).
	if strings.TrimSpace(best.SyncedLyrics) == "" && searchEndpoint != "" {
		if match, ok := queryLRCLIBSearch(ctx, searchEndpoint, artist, title, q.Duration); ok {
			if strings.TrimSpace(match.SyncedLyrics) != "" || !gotExact {
				best = match
			}
		}
	}

	entry := cachedLRCLib{
		Found:  !best.Instrumental && (strings.TrimSpace(best.SyncedLyrics) != "" || strings.TrimSpace(best.PlainLyrics) != ""),
		Synced: best.SyncedLyrics,
		Plain:  best.PlainLyrics,
	}
	writeLyricsCache(cachePath, entry)
	return sheetFromCached(entry)
}

func queryLRCLIBGet(ctx context.Context, endpoint, artist, title, album string, dur time.Duration) (lrclibResponse, int) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return lrclibResponse{}, 0
	}
	params := u.Query()
	params.Set("artist_name", artist)
	params.Set("track_name", title)
	if a := strings.TrimSpace(album); a != "" {
		params.Set("album_name", a)
	}
	if secs := int(math.Round(dur.Seconds())); secs > 0 {
		params.Set("duration", fmt.Sprintf("%d", secs))
	}
	u.RawQuery = params.Encode()

	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return lrclibResponse{}, 0
	}
	req.Header.Set("User-Agent", "cliplay/0.3 (https://github.com/sumit/cliplay)")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return lrclibResponse{}, 0
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return lrclibResponse{}, resp.StatusCode
	}
	var payload lrclibResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return lrclibResponse{}, 0
	}
	return payload, http.StatusOK
}

func queryLRCLIBSearch(ctx context.Context, endpoint, artist, title string, dur time.Duration) (lrclibResponse, bool) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return lrclibResponse{}, false
	}
	params := u.Query()
	params.Set("artist_name", artist)
	params.Set("track_name", title)
	u.RawQuery = params.Encode()

	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return lrclibResponse{}, false
	}
	req.Header.Set("User-Agent", "cliplay/0.3 (https://github.com/sumit/cliplay)")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return lrclibResponse{}, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return lrclibResponse{}, false
	}
	var results []lrclibResponse
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil || len(results) == 0 {
		return lrclibResponse{}, false
	}

	targetSecs := dur.Seconds()
	var bestSynced lrclibResponse
	bestSyncedDelta := math.MaxFloat64
	hasSynced := false
	var bestPlain lrclibResponse
	hasPlain := false

	for _, r := range results {
		if r.Instrumental {
			continue
		}
		delta := 0.0
		if targetSecs > 0 && r.Duration > 0 {
			delta = math.Abs(r.Duration - targetSecs)
		}
		if strings.TrimSpace(r.SyncedLyrics) != "" {
			if !hasSynced || delta < bestSyncedDelta {
				bestSynced = r
				bestSyncedDelta = delta
				hasSynced = true
			}
		} else if strings.TrimSpace(r.PlainLyrics) != "" && !hasPlain {
			bestPlain = r
			hasPlain = true
		}
	}
	if hasSynced {
		return bestSynced, true
	}
	if hasPlain {
		return bestPlain, true
	}
	return lrclibResponse{}, false
}

func sheetFromCached(c cachedLRCLib) (Sheet, bool) {
	if !c.Found {
		return Sheet{}, false
	}
	if strings.TrimSpace(c.Synced) != "" {
		if sheet := Parse(c.Synced, "LRCLIB"); len(sheet.Lines) > 0 {
			return sheet, true
		}
	}
	if strings.TrimSpace(c.Plain) != "" {
		if sheet := Parse(c.Plain, "LRCLIB"); len(sheet.Lines) > 0 {
			return sheet, true
		}
	}
	return Sheet{}, false
}

func writeLyricsCache(path string, entry cachedLRCLib) {
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if data, err := json.Marshal(entry); err == nil {
		_ = os.WriteFile(path, data, 0o644)
	}
}
