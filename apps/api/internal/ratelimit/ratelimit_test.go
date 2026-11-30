package ratelimit

import (
	"testing"
	"time"
)

func TestBurstThenRefill(t *testing.T) {
	now := time.Unix(1000, 0)
	l := New(2, 3)
	l.now = func() time.Time { return now }

	for i := range 3 {
		if !l.Allow("u") {
			t.Fatalf("event %d within burst rejected", i)
		}
	}
	if l.Allow("u") {
		t.Fatal("event beyond burst allowed")
	}
	if !l.Allow("other") {
		t.Fatal("keys must not share buckets")
	}
	now = now.Add(500 * time.Millisecond) // 2/s refills one token
	if !l.Allow("u") {
		t.Fatal("token not refilled")
	}
}

func TestIdleKeysAreForgotten(t *testing.T) {
	now := time.Unix(1000, 0)
	l := New(1, 1)
	l.now = func() time.Time { return now }
	l.Allow("a")
	now = now.Add(11 * time.Minute)
	l.Allow("b")
	if _, ok := l.buckets["a"]; ok {
		t.Fatal("idle key was not swept")
	}
}
