package cmd

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestALineThatWasReadBeforeTheQuestionDoesNotAnswerIt(t *testing.T) {
	source, keyboard := io.Pipe()
	t.Cleanup(func() { keyboard.Close() })
	lines := newLineReader(source, func() {})
	stopped, stop := context.WithCancel(context.Background())
	stop()
	// This starts the reader, which then holds one line that nobody asked for.
	if _, err := lines.next(stopped); !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v, want the cancelled context", err)
	}
	if _, err := io.WriteString(keyboard, "old\nc\nyes\n"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Second); len(lines.lines) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the reader did not read the line")
		}
	}

	lines.discard()
	go func() {
		_, _ = io.WriteString(keyboard, "n\n")
		keyboard.Close()
	}()

	if got, err := lines.next(context.Background()); got != "n" || err != nil {
		t.Errorf("line %q, error %v, want the line typed after the question", got, err)
	}
	if _, err := lines.next(context.Background()); !errors.Is(err, io.EOF) {
		t.Errorf("error %v, want the end of input", err)
	}
	if _, err := lines.next(context.Background()); !errors.Is(err, io.EOF) {
		t.Errorf("a second read gave %v, want the end of input again", err)
	}
}

func TestAWaitForALineEndsWithItsContext(t *testing.T) {
	source, keyboard := io.Pipe()
	t.Cleanup(func() { keyboard.Close() })
	lines := newLineReader(source, func() {})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	if _, err := lines.next(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error %v, want the end of the context", err)
	}
}

// A line that the input ended in the middle of was never finished by the person.
func TestALineWithoutAnEndIsNoLine(t *testing.T) {
	lines := newLineReader(strings.NewReader("yes\ny"), func() {})

	if got, err := lines.next(context.Background()); got != "yes" || err != nil {
		t.Errorf("line %q, error %v, want the finished line", got, err)
	}
	if got, err := lines.next(context.Background()); got != "" || !errors.Is(err, io.EOF) {
		t.Errorf("line %q, error %v, want the end of input", got, err)
	}
}
