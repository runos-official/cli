package cmd

import (
	"bufio"
	"context"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
)

/*
lineReader is the one reader of the lines that a person types while a sign-in runs. One process must
not read stdin twice, because each reader takes lines from the other.

It starts only when a caller first asks for a line. A sign-in that has no question reads nothing,
because the shell stops a program in the background that reads its terminal.
*/
type lineReader struct {
	source io.Reader
	// flush drops what is typed and not yet read.
	flush func()
	lines chan typedLine
	start sync.Once
	// discards counts the calls of discard. A line that was read before the last one is stale.
	discards atomic.Uint64
}

type typedLine struct {
	text     string
	discards uint64
}

func newLineReader(source io.Reader, flush func()) *lineReader {
	return &lineReader{source: source, flush: flush, lines: make(chan typedLine, 1)}
}

// terminalLines returns the reader of the lines that are typed at stdin. A var so that a test can
// type.
var terminalLines = sync.OnceValue(func() *lineReader {
	return newLineReader(os.Stdin, func() { discardTerminalInput(os.Stdin) })
})

// discard drops the lines that were typed until now. A caller does this before it shows a
// question, so that an old line does not answer a question that the person did not see.
func (r *lineReader) discard() {
	r.flush()
	r.discards.Add(1)
}

// next returns the next line that has a line end, without it. It returns io.EOF at the end of the input, and the error of ctx when
// ctx ends first.
func (r *lineReader) next(ctx context.Context) (string, error) {
	r.start.Do(func() { go r.read() })
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case line, open := <-r.lines:
			if !open {
				return "", io.EOF
			}
			if line.discards == r.discards.Load() {
				return line.text, nil
			}
		}
	}
}

// read sends the lines that have an end. Text that the input ends in the middle of is no line: at a
// terminal, Ctrl-D hands over a half-typed line, and the person did not answer with it.
func (r *lineReader) read() {
	defer close(r.lines)
	input := bufio.NewReader(r.source)
	var discards uint64
	for {
		// A single read can hold several lines. Keep the age of the whole batch
		// even if sending a line blocks until after the next question.
		if input.Buffered() == 0 {
			if _, err := input.Peek(1); err != nil {
				return
			}
			discards = r.discards.Load()
		}
		// A read that fails ends the input, as the end of the input does.
		text, err := input.ReadString('\n')
		if err != nil {
			return
		}
		r.lines <- typedLine{text: strings.TrimRight(text, "\r\n"), discards: discards}
	}
}
