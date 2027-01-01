package cmd

import (
	"sync"
	"time"
)

// browserWatch serializes a late exit with the pending dots on a terminal.
type browserWatch struct {
	mu            sync.Mutex
	done, stopped chan struct{}
}

func watchBrowser(report signInReporter, address string, way signInWay) *browserWatch {
	w := &browserWatch{}
	exit, err := launchBrowser(address)
	if err != nil {
		report.BrowserOpened(false, way)
		return w
	}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case err := <-exit:
		report.BrowserOpened(err == nil, way)
	case <-timer.C:
		report.BrowserOpened(true, way)
		w.done = make(chan struct{})
		w.stopped = make(chan struct{})
		go func() {
			defer close(w.stopped)
			select {
			case err = <-exit:
			case <-w.done:
				select {
				case err = <-exit:
				default:
					return
				}
			}
			if err != nil {
				w.mu.Lock()
				defer w.mu.Unlock()
				report.BrowserFailed()
			}
		}()
	}
	return w
}

func (w *browserWatch) stop() {
	if w != nil && w.done != nil {
		close(w.done)
		<-w.stopped
	}
}
