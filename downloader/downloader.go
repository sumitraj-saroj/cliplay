package downloader

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Options configures a `cliplay get <url>` download into ~/Music/<station>.
type Options struct {
	URL      string
	MusicDir string
	Station  string // subfolder name (defaults to "Downloads")
	Format   string // "mp3", "opus", or "flac"
	Stdout   io.Writer
	Stderr   io.Writer
}

// BuildArgs constructs the yt-dlp argument list and target directory.
func BuildArgs(opts Options) (targetDir string, args []string, err error) {
	url := strings.TrimSpace(opts.URL)
	if url == "" {
		return "", nil, fmt.Errorf("url is required")
	}
	station := strings.TrimSpace(opts.Station)
	if station == "" {
		station = "Downloads"
	}
	// Sanitize station folder name so it stays inside MusicDir.
	station = filepath.Clean(station)
	parts := strings.Split(station, string(filepath.Separator))
	if station == "." || filepath.IsAbs(station) || slices.Contains(parts, "..") {
		return "", nil, fmt.Errorf("invalid station folder name: %q", opts.Station)
	}

	format := strings.ToLower(strings.TrimSpace(opts.Format))
	if format == "" {
		format = "mp3"
	}
	var quality string
	switch format {
	case "mp3":
		quality = "320K"
	case "opus":
		quality = "160K"
	case "flac":
		quality = "0"
	default:
		return "", nil, fmt.Errorf("unsupported format %q (choose mp3, opus, or flac)", format)
	}

	targetDir = filepath.Join(opts.MusicDir, station)
	outTemplate := filepath.Join(targetDir, "%(artist,uploader)s - %(title)s.%(ext)s")

	args = []string{
		"--extract-audio",
		"--audio-format", format,
		"--audio-quality", quality,
		"--embed-metadata",
		"--add-metadata",
		"--no-overwrites",
		"--ignore-errors",
		"--output", outTemplate,
		url,
	}
	return targetDir, args, nil
}

// Run executes yt-dlp to download audio into opts.MusicDir/opts.Station.
func Run(ctx context.Context, opts Options) error {
	if _, err := exec.LookPath("yt-dlp"); err != nil {
		return fmt.Errorf("yt-dlp not found on PATH — install yt-dlp to use `cliplay get`")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return fmt.Errorf("ffmpeg not found on PATH — install ffmpeg to convert audio")
	}

	targetDir, args, err := BuildArgs(opts)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return fmt.Errorf("create station directory %s: %w", targetDir, err)
	}

	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}

	format := opts.Format
	if format == "" {
		format = "mp3"
	}
	fmt.Fprintf(stdout, "Downloading to %s (format: %s)...\n", targetDir, format)
	cmd := exec.CommandContext(ctx, "yt-dlp", args...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("yt-dlp failed: %w", err)
	}
	stationLabel := opts.Station
	if strings.TrimSpace(stationLabel) == "" {
		stationLabel = "Downloads"
	}
	fmt.Fprintf(stdout, "Done! Open cliplay (or press R inside cliplay) to play station %q.\n", stationLabel)
	return nil
}
