package ipc

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/sumit/cliplay/config"
)

// SocketPath returns the default Unix domain socket path for cliplay.
func SocketPath() string {
	return filepath.Join(config.Dir(), "cliplay.sock")
}

// Request is a single line-delimited JSON IPC command.
type Request struct {
	Method string  `json:"method"`
	Arg    string  `json:"arg,omitempty"`
	Delta  float64 `json:"delta,omitempty"`
}

// Status holds a snapshot of the running player's state.
type Status struct {
	State      string  `json:"state"` // "playing", "paused", "stopped"
	Title      string  `json:"title"`
	Artist     string  `json:"artist"`
	Album      string  `json:"album"`
	Station    string  `json:"station"`
	Format     string  `json:"format"`
	Path       string  `json:"path"`
	ElapsedSec int     `json:"elapsed_sec"`
	TotalSec   int     `json:"total_sec"`
	VolumeDB   float64 `json:"volume_db"`
	Muted      bool    `json:"muted"`
	Shuffle    bool    `json:"shuffle"`
	Repeat     string  `json:"repeat"`
	Speed      float64 `json:"speed"`
	EQEnabled  bool    `json:"eq_enabled"`
	Visualizer string  `json:"visualizer"`
}

// Response is returned for every IPC Request.
type Response struct {
	OK      bool    `json:"ok"`
	Error   string  `json:"error,omitempty"`
	Message string  `json:"message,omitempty"`
	Status  *Status `json:"status,omitempty"`
}

// Handler executes an IPC request and returns a Response.
type Handler func(req Request) Response

// Server listens on a Unix domain socket and dispatches line-delimited JSON requests.
type Server struct {
	path    string
	ln      net.Listener
	handler Handler
	wg      sync.WaitGroup
	closed  chan struct{}
	once    sync.Once
}

// Start binds a Unix socket at path and begins serving requests.
// If a stale socket file exists (no listener responds), it is removed first.
func Start(path string, handler Handler) (*Server, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("mkdir socket dir: %w", err)
	}

	// Check if another instance is actively listening.
	if conn, err := net.DialTimeout("unix", path, 150*time.Millisecond); err == nil {
		_ = conn.Close()
		return nil, fmt.Errorf("another cliplay instance is already listening on %s", path)
	}
	_ = os.Remove(path)

	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("listen unix %s: %w", path, err)
	}
	_ = os.Chmod(path, 0o600)

	s := &Server{
		path:    path,
		ln:      ln,
		handler: handler,
		closed:  make(chan struct{}),
	}
	s.wg.Add(1)
	go s.acceptLoop()
	return s, nil
}

func (s *Server) acceptLoop() {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			select {
			case <-s.closed:
				return
			default:
				if errors.Is(err, net.ErrClosed) {
					return
				}
				continue
			}
		}
		s.wg.Add(1)
		go s.handleConn(conn)
	}
}

func (s *Server) handleConn(conn net.Conn) {
	defer s.wg.Done()
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
	if !scanner.Scan() {
		return
	}

	var req Request
	var resp Response
	if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
		resp = Response{OK: false, Error: "invalid json: " + err.Error()}
	} else if s.handler != nil {
		resp = s.handler(req)
	} else {
		resp = Response{OK: false, Error: "no handler"}
	}

	out, _ := json.Marshal(resp)
	out = append(out, '\n')
	_, _ = conn.Write(out)
}

// Close stops the server and removes the socket file.
func (s *Server) Close() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		close(s.closed)
		_ = s.ln.Close()
		s.wg.Wait()
		_ = os.Remove(s.path)
	})
}

// Call sends a single Request to the running cliplay instance at path.
func Call(path string, req Request) (Response, error) {
	conn, err := net.DialTimeout("unix", path, 1*time.Second)
	if err != nil {
		return Response{}, fmt.Errorf("cliplay is not running (could not connect to %s): %w", path, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	payload, err := json.Marshal(req)
	if err != nil {
		return Response{}, err
	}
	payload = append(payload, '\n')
	if _, err := conn.Write(payload); err != nil {
		return Response{}, fmt.Errorf("write ipc request: %w", err)
	}

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return Response{}, fmt.Errorf("read ipc response: %w", err)
		}
		return Response{}, errors.New("empty ipc response")
	}

	var resp Response
	if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
		return Response{}, fmt.Errorf("decode ipc response: %w", err)
	}
	if !resp.OK && resp.Error != "" {
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}
