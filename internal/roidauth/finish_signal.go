package roidauth

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

/*
cancelOnSignal returns a context that the first Ctrl-C, SIGTERM or closed terminal cancels. release
gives the signals back to the process.

A second Ctrl-C or SIGTERM ends the process, so a person can leave a wait that does not end. SIGHUP
stays caught until release, because a closed terminal often sends it twice. A signal that the
process ignores stays ignored: under nohup a closed terminal stops nothing.
*/
func cancelOnSignal(parent context.Context) (ctx context.Context, release func()) {
	ctx, cancel := context.WithCancel(parent)
	stops := notify(os.Interrupt, syscall.SIGTERM)
	hangups := notify(syscall.SIGHUP)
	released := make(chan struct{})
	go func() {
		select {
		case <-stops:
		case <-hangups:
		case <-released:
			return
		}
		signal.Stop(stops)
		cancel()
	}()
	return ctx, func() {
		close(released)
		signal.Stop(stops)
		signal.Stop(hangups)
		cancel()
	}
}

// notify returns a channel that gets each of signals that the process does not ignore.
func notify(signals ...os.Signal) chan os.Signal {
	got := make(chan os.Signal, 1)
	for _, s := range signals {
		// signal.Notify with no signal means every signal, so it gets one at a time.
		if !signal.Ignored(s) {
			signal.Notify(got, s)
		}
	}
	return got
}
