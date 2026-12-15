package playlist

import "testing"

func TestQueueNavigationAndRepeat(t *testing.T) {
	tracks := []Track{
		{Path: "/a.mp3", Title: "A"},
		{Path: "/b.mp3", Title: "B"},
		{Path: "/c.mp3", Title: "C"},
	}
	q := NewQueue(tracks)
	if cur, ok := q.Current(); !ok || cur.Title != "A" {
		t.Fatalf("expected A, got %+v", cur)
	}
	if nxt, ok := q.Next(false); !ok || nxt.Title != "B" {
		t.Fatalf("expected B, got %+v", nxt)
	}
	q.SetRepeat(RepeatOne)
	if nxt, ok := q.Next(true); !ok || nxt.Title != "B" {
		t.Fatalf("expected RepeatOne to stay on B, got %+v", nxt)
	}
	q.SetRepeat(RepeatAll)
	_, _ = q.Next(false) // C
	if nxt, ok := q.Next(false); !ok || nxt.Title != "A" {
		t.Fatalf("expected RepeatAll wrap to A, got %+v", nxt)
	}
}
