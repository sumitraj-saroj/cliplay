package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/urfave/cli/v3"

	"github.com/sumit/cliplay/config"
	"github.com/sumit/cliplay/downloader"
	"github.com/sumit/cliplay/ipc"
	"github.com/sumit/cliplay/library"
	"github.com/sumit/cliplay/mediactl"
	"github.com/sumit/cliplay/player"
	"github.com/sumit/cliplay/playlist"
	"github.com/sumit/cliplay/ui/model"
)

const version = "0.3.0"

func main() {
	cmd := &cli.Command{
		Name:    "cliplay",
		Usage:   "Offline-first Winamp-inspired terminal music player for Omarchy",
		Version: version,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "music-dir",
				Aliases: []string{"m"},
				Usage:   "Override music library directory",
			},
			&cli.StringFlag{
				Name:    "theme",
				Aliases: []string{"t"},
				Usage:   "Override theme (omarchy, Midnight, Winamp, Tokyo Night, Gruvbox, Catppuccin, Nord)",
			},
			&cli.StringFlag{
				Name:    "visualizer",
				Aliases: []string{"v"},
				Usage:   "Override visualizer (ClassicLED, Mirror, Reflect, Wave, Braille, Bars, ClassicPeak, Scope, Matrix, Omarchy)",
			},
			&cli.BoolFlag{
				Name:    "daemon",
				Aliases: []string{"d"},
				Usage:   "Run headless without a TUI (control via IPC or MPRIS)",
			},
		},
		Action: runPlayer,
		Commands: []*cli.Command{
			{
				Name:      "get",
				Usage:     "Download copyright-free audio from a URL/playlist into ~/Music/<station>",
				ArgsUsage: "<url>",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:    "station",
						Aliases: []string{"s"},
						Value:   "Downloads",
						Usage:   "Target station folder inside your music directory",
					},
					&cli.StringFlag{
						Name:    "format",
						Aliases: []string{"f"},
						Usage:   "Audio format: mp3 (default), opus, or flac",
					},
				},
				Action: func(ctx context.Context, c *cli.Command) error {
					if c.Args().Len() < 1 {
						return fmt.Errorf("usage: cliplay get <url> [--station <folder>] [--format mp3|opus|flac]")
					}
					cfg, err := config.Load()
					if err != nil {
						return err
					}
					format := c.String("format")
					if format == "" {
						format = cfg.DownloadFormat
					}
					return downloader.Run(ctx, downloader.Options{
						URL:      c.Args().First(),
						MusicDir: cfg.MusicDir,
						Station:  c.String("station"),
						Format:   format,
					})
				},
			},
			{
				Name:  "status",
				Usage: "Show status of the running cliplay instance",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "json", Usage: "Output raw JSON"},
					&cli.StringFlag{Name: "format", Aliases: []string{"f"}, Usage: "Format string using {state}, {artist}, {title}, {station}"},
				},
				Action: func(ctx context.Context, c *cli.Command) error {
					resp, err := ipc.Call(ipc.SocketPath(), ipc.Request{Method: "status"})
					if err != nil {
						return err
					}
					if c.Bool("json") {
						enc := json.NewEncoder(os.Stdout)
						enc.SetIndent("", "  ")
						return enc.Encode(resp.Status)
					}
					st := resp.Status
					if st == nil {
						fmt.Println("stopped")
						return nil
					}
					if tpl := c.String("format"); tpl != "" {
						out := strings.NewReplacer(
							"{state}", st.State,
							"{artist}", st.Artist,
							"{title}", st.Title,
							"{station}", st.Station,
							"{format}", st.Format,
						).Replace(tpl)
						fmt.Println(out)
						return nil
					}
					if st.Title == "" {
						fmt.Printf("%s\n", st.State)
						return nil
					}
					if st.Artist != "" {
						fmt.Printf("[%s] %s - %s (%s)\n", st.State, st.Artist, st.Title, st.Station)
					} else {
						fmt.Printf("[%s] %s (%s)\n", st.State, st.Title, st.Station)
					}
					return nil
				},
			},
			simpleIPCCommand("toggle", "Toggle play/pause on the running instance"),
			simpleIPCCommand("play", "Start or resume playback"),
			simpleIPCCommand("pause", "Pause playback"),
			simpleIPCCommand("stop", "Stop playback"),
			simpleIPCCommand("next", "Skip to next track"),
			simpleIPCCommand("prev", "Go to previous track"),
			simpleIPCCommand("mute", "Toggle mute"),
			simpleIPCCommand("shuffle", "Toggle shuffle"),
			simpleIPCCommand("repeat", "Cycle repeat mode (off/all/one)"),
			simpleIPCCommand("quit", "Quit the running cliplay instance"),
			{
				Name:            "vol",
				Usage:           "Adjust volume in dB (e.g. cliplay vol +3 or cliplay vol -3)",
				ArgsUsage:       "<delta_db>",
				SkipFlagParsing: true,
				Action: func(ctx context.Context, c *cli.Command) error {
					if c.Args().Len() < 1 {
						return fmt.Errorf("usage: cliplay vol <+3|-3>")
					}
					delta, err := strconv.ParseFloat(c.Args().First(), 64)
					if err != nil {
						return fmt.Errorf("invalid dB delta %q", c.Args().First())
					}
					resp, err := ipc.Call(ipc.SocketPath(), ipc.Request{Method: "volume", Delta: delta})
					if err != nil {
						return err
					}
					if resp.Status != nil {
						fmt.Printf("Volume: %+.1f dB\n", resp.Status.VolumeDB)
					}
					return nil
				},
			},
			{
				Name:            "seek",
				Usage:           "Seek relative in seconds (e.g. cliplay seek +10 or cliplay seek -10)",
				ArgsUsage:       "<delta_seconds>",
				SkipFlagParsing: true,
				Action: func(ctx context.Context, c *cli.Command) error {
					if c.Args().Len() < 1 {
						return fmt.Errorf("usage: cliplay seek <+10|-10>")
					}
					delta, err := strconv.ParseFloat(c.Args().First(), 64)
					if err != nil {
						return fmt.Errorf("invalid seconds delta %q", c.Args().First())
					}
					_, err = ipc.Call(ipc.SocketPath(), ipc.Request{Method: "seek", Delta: delta})
					return err
				},
			},
			{
				Name:      "station",
				Usage:     "Switch to a folder station by name and start playing",
				ArgsUsage: "<name>",
				Action: func(ctx context.Context, c *cli.Command) error {
					if c.Args().Len() < 1 {
						return fmt.Errorf("usage: cliplay station <name>")
					}
					name := strings.Join(c.Args().Slice(), " ")
					resp, err := ipc.Call(ipc.SocketPath(), ipc.Request{Method: "station", Arg: name})
					if err != nil {
						return err
					}
					if resp.Status != nil {
						fmt.Printf("Playing station %q: %s\n", resp.Status.Station, resp.Status.Title)
					}
					return nil
				},
			},
			{
				Name:  "install-desktop",
				Usage: "Install cliplay.desktop into ~/.local/share/applications for Omarchy's app launcher",
				Action: func(ctx context.Context, c *cli.Command) error {
					return installDesktopEntry()
				},
			},
		},
	}

	if err := cmd.Run(context.Background(), os.Args); err != nil {
		fmt.Fprintf(os.Stderr, "cliplay: %v\n", err)
		os.Exit(1)
	}
}

func simpleIPCCommand(method, usage string) *cli.Command {
	return &cli.Command{
		Name:  method,
		Usage: usage,
		Action: func(ctx context.Context, c *cli.Command) error {
			_, err := ipc.Call(ipc.SocketPath(), ipc.Request{Method: method})
			return err
		},
	}
}

func runPlayer(ctx context.Context, c *cli.Command) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if dir := c.String("music-dir"); dir != "" {
		cfg.MusicDir = config.ExpandPath(dir)
	}
	if th := c.String("theme"); th != "" {
		cfg.Theme = th
	}
	if vis := c.String("visualizer"); vis != "" {
		cfg.Visualizer = vis
	}
	headless := c.Bool("daemon")

	lib := library.Scan(cfg.MusicDir)
	var adHoc []playlist.Track
	if c.Args().Len() > 0 {
		adHoc = library.ScanArgs(c.Args().Slice())
	}

	p := player.New(cfg.VolumeDB)
	defer p.Close()

	m := model.New(cfg, lib, adHoc, p)
	m.SetHeadless(headless)

	var opts []tea.ProgramOption
	if headless {
		opts = append(opts, tea.WithoutRenderer(), tea.WithInput(nil))
	}

	var progPtr atomic.Pointer[tea.Program]
	dispatchIPC := func(req ipc.Request) ipc.Response {
		prog := progPtr.Load()
		if prog == nil {
			return ipc.Response{OK: false, Error: "player starting"}
		}
		reply := make(chan ipc.Response, 1)
		prog.Send(model.IPCCallMsg{Req: req, Reply: reply})
		select {
		case r := <-reply:
			return r
		case <-time.After(3 * time.Second):
			return ipc.Response{OK: false, Error: "timeout"}
		}
	}

	// Wire MPRIS D-Bus media controls.
	mediaSvc, _ := mediactl.Start(mediactl.Actions{
		Play:      func() { _ = dispatchIPC(ipc.Request{Method: "play"}) },
		Pause:     func() { _ = dispatchIPC(ipc.Request{Method: "pause"}) },
		PlayPause: func() { _ = dispatchIPC(ipc.Request{Method: "toggle"}) },
		Stop:      func() { _ = dispatchIPC(ipc.Request{Method: "stop"}) },
		Next:      func() { _ = dispatchIPC(ipc.Request{Method: "next"}) },
		Previous:  func() { _ = dispatchIPC(ipc.Request{Method: "prev"}) },
		Seek:      func(d time.Duration) { _ = dispatchIPC(ipc.Request{Method: "seek", Delta: d.Seconds()}) },
		Quit:      func() { _ = dispatchIPC(ipc.Request{Method: "quit"}) },
	})
	defer mediaSvc.Close()
	m.SetMediaCtl(mediaSvc)

	prog := tea.NewProgram(m, opts...)
	progPtr.Store(prog)

	// Start Unix socket IPC server.
	ipcSrv, err := ipc.Start(ipc.SocketPath(), dispatchIPC)
	if err != nil {
		if headless {
			return err
		}
		// In TUI mode, allow a second TUI window to open even if IPC socket is already claimed.
	} else {
		defer ipcSrv.Close()
	}

	// Forward OS termination signals cleanly so config & socket clean up.
	sigCh := make(chan os.Signal, 2)
	doneCh := make(chan struct{})
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer func() {
		signal.Stop(sigCh)
		close(doneCh)
	}()
	go func() {
		select {
		case <-sigCh:
			prog.Send(model.IPCCallMsg{Req: ipc.Request{Method: "quit"}})
		case <-doneCh:
		}
	}()

	if headless {
		fmt.Fprintf(os.Stderr, "cliplay daemon running (socket: %s)\n", ipc.SocketPath())
		if len(adHoc) > 0 {
			go func() {
				prog.Send(model.IPCCallMsg{Req: ipc.Request{Method: "play"}})
			}()
		}
	}

	if _, err := prog.Run(); err != nil {
		return fmt.Errorf("run cliplay: %w", err)
	}
	return nil
}

func installDesktopEntry() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	execPath, err := os.Executable()
	if err != nil {
		execPath = "cliplay"
	}
	appDir := filepath.Join(home, ".local", "share", "applications")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		return fmt.Errorf("mkdir applications: %w", err)
	}
	desktopPath := filepath.Join(appDir, "cliplay.desktop")
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=cliplay
GenericName=Offline Music Player
Comment=Offline-first Winamp-inspired terminal music player for Omarchy
Exec=%s
Terminal=true
Categories=AudioVideo;Audio;Player;
Keywords=music;audio;player;offline;omarchy;
`, execPath)

	if err := os.WriteFile(desktopPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write desktop entry: %w", err)
	}
	fmt.Printf("Installed %s (Exec=%s)\n", desktopPath, execPath)
	return nil
}
