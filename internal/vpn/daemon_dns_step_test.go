package vpn

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// The harness steps a watch that has not reached its first wait yet: a restart does not wait for the
// watch, so on a busy computer the test can be first. The step must still cover one whole look.
func TestStepCoversOneWholeLookWhenTheWatchStartsLate(t *testing.T) {
	h := newDNSHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	w := &dnsWatch{cancel: cancel, settled: make(chan struct{})}
	h.d.mu.Lock()
	h.d.dnsWatch = w
	h.d.mu.Unlock()

	var looks atomic.Int32
	h.d.wg.Add(1)
	go func() {
		defer h.d.wg.Done()
		defer close(w.settled)
		time.Sleep(50 * time.Millisecond) // the late start
		for h.clock.sleep(ctx, time.Second) {
			time.Sleep(50 * time.Millisecond) // the look takes a moment
			looks.Add(1)
		}
	}()

	for want := int32(1); want <= 3; want++ {
		h.step(t)
		if got := looks.Load(); got != want {
			t.Fatalf("looks = %d after step %d, want the step to return after its look", got, want)
		}
	}
}
