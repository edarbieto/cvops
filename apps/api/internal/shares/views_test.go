package shares

import (
	"testing"
	"time"
)

func TestViewsCountOncePerVisitorAndWindow(t *testing.T) {
	now := time.Unix(0, 0)
	v := newViews()
	v.now = func() time.Time { return now }

	if !v.first("l1", "a") || v.first("l1", "a") {
		t.Fatal("repeat visit counted")
	}
	if !v.first("l1", "b") || !v.first("l2", "a") {
		t.Fatal("other visitor or link not counted")
	}
	now = now.Add(viewWindow + time.Second)
	if !v.first("l1", "a") {
		t.Fatal("visit after the window not counted")
	}
	if len(v.seen) != 1 {
		t.Fatalf("expired entries kept: %d", len(v.seen))
	}
}
