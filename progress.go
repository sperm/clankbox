package main

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/mattn/go-isatty"
)

type startupSpinner struct {
	mu         sync.Mutex
	operation  string
	stop, done chan struct{}
}

var startup *startupSpinner

func spin(out io.Writer, operation string) *startupSpinner {
	s := &startupSpinner{operation: operation, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
		for i := 0; ; i++ {
			s.mu.Lock()
			fmt.Fprintf(out, "\r\033[2K%c Please wait… %s", frames[i%len(frames)], s.operation)
			s.mu.Unlock()
			select {
			case <-s.stop:
				fmt.Fprint(out, "\r\033[2K")
				return
			case <-ticker.C:
			}
		}
	}()
	return s
}

func beginProgress(operation string) {
	if os.Getenv("TERM") != "dumb" && isatty.IsTerminal(os.Stdin.Fd()) && isatty.IsTerminal(os.Stdout.Fd()) && isatty.IsTerminal(os.Stderr.Fd()) {
		startup = spin(os.Stderr, operation)
	}
}

func progress(operation string) {
	if startup != nil {
		startup.mu.Lock()
		startup.operation = operation
		startup.mu.Unlock()
	}
}

func finishProgress() {
	if startup != nil {
		close(startup.stop)
		<-startup.done
		startup = nil
	}
}
