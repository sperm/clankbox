package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

const shutdownGrace = 5 * time.Second

func stopContainer(name string) error {
	return proc("stop", "-t", strconv.Itoa(int(shutdownGrace/time.Second)), name).Run()
}

// Keep the original command failure if cleanup also fails.
func finishContainer(name string) {
	if err := stopContainer(name); err != nil {
		if prior := recover(); prior != nil {
			fmt.Fprintln(os.Stderr, "clankbox: could not stop", name, err)
			panic(prior)
		}
		panic(fmt.Errorf("could not stop %s: %w", name, err))
	}
}

type interrupted syscall.Signal

// The caller waits for and reaps the child before releasing the project lock.
func signalChild(q *exec.Cmd, sig os.Signal) *time.Timer {
	if err := q.Process.Signal(sig); err != nil && err != os.ErrProcessDone {
		fmt.Fprintln(os.Stderr, "clankbox: signal child:", err)
	}
	return time.AfterFunc(shutdownGrace, func() {
		if err := q.Process.Kill(); err == nil {
			fmt.Fprintln(os.Stderr, "clankbox: child did not stop within", shutdownGrace, "and was killed")
		} else if err != os.ErrProcessDone {
			fmt.Fprintln(os.Stderr, "clankbox: stop child:", err)
		}
	})
}

func runForeground(q *exec.Cmd, signals <-chan os.Signal) {
	check(q.Start())
	done := make(chan error, 1)
	go func() { done <- q.Wait() }()
	select {
	case err := <-done:
		if status, ok := q.ProcessState.Sys().(syscall.WaitStatus); ok {
			if status.Signaled() {
				panic(interrupted(status.Signal()))
			}
			// Podman may relay a guest terminal interrupt as an exit status.
			if status.ExitStatus() == 130 || status.ExitStatus() == 143 {
				panic(interrupted(status.ExitStatus() - 128))
			}
		}
		check(err)
	case sig := <-signals:
		timer := signalChild(q, sig)
		<-done
		timer.Stop()
		panic(interrupted(sig.(syscall.Signal)))
	}
}
