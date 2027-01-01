package roidauth

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestCancelDuringDevicePoll(t *testing.T) {
	x := newLocalFlow(t)
	start, err := x.c.StartDevice(x.key)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	x.answer(func(w http.ResponseWriter, r *http.Request) bool {
		cancel()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("the poll did not cancel the request")
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		return true
	})
	if _, err := x.c.PollDevice(ctx, start, x.key, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("poll returned %v", err)
	}
}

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
