package roidauth

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The poll waits between two requests. A cancel must not wait for that.
func TestACancelledPollEndsBeforeTheInterval(t *testing.T) {
	f := newFakeRoid(t)
	c := NewClient(f.srv.URL)
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	start, err := c.StartDevice(key)
	if err != nil {
		t.Fatal(err)
	}
	start.Interval = 600 // a wait that no slow host can explain
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	began := time.Now()
	_, err = c.PollDevice(ctx, start, key, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want a cancelled poll", err)
	}
	if waited := time.Since(began); waited >= time.Minute {
		t.Fatalf("the cancelled poll ended after %v", waited)
	}
	if polls := f.hitsAt(f.srv.URL, "/device/token"); len(polls) != 0 {
		t.Fatalf("a cancelled poll sent %d requests", len(polls))
	}
}
