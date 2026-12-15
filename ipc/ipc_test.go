package ipc

import (
	"path/filepath"
	"testing"
)

func TestServerAndClientRoundTrip(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "cliplay.sock")
	srv, err := Start(sock, func(req Request) Response {
		if req.Method == "status" {
			return Response{
				OK: true,
				Status: &Status{
					State:   "playing",
					Title:   "Midnight Rain",
					Artist:  "Nujabes",
					Station: "Lofi",
				},
			}
		}
		return Response{OK: true, Message: "ran " + req.Method}
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	defer srv.Close()

	resp, err := Call(sock, Request{Method: "status"})
	if err != nil {
		t.Fatalf("Call status failed: %v", err)
	}
	if resp.Status == nil || resp.Status.Title != "Midnight Rain" || resp.Status.Station != "Lofi" {
		t.Fatalf("unexpected status: %+v", resp.Status)
	}

	resp2, err := Call(sock, Request{Method: "next"})
	if err != nil || resp2.Message != "ran next" {
		t.Fatalf("unexpected next response: resp=%+v err=%v", resp2, err)
	}
}
