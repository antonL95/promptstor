package main

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
)

func watchTermination() chan os.Signal {
	signals := make(chan os.Signal, 1)
	for _, sig := range []os.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(sig) {
			signal.Notify(signals, sig)
		}
	}
	return signals
}

func raiseAgain(sig os.Signal) {
	signal.Reset(sig)
	if self, err := os.FindProcess(os.Getpid()); err == nil {
		_ = self.Signal(sig)
	}
}

func restoreOnSignal(signals <-chan os.Signal, detach func(), restore func() error, raise func(os.Signal)) (stop func() error) {
	restoreOnce := sync.OnceValue(restore)
	done := make(chan struct{})
	finished := make(chan struct{})
	die := func(sig os.Signal) {
		_ = restoreOnce()
		raise(sig)
	}
	go func() {
		defer close(finished)
		select {
		case sig := <-signals:
			die(sig)
		case <-done:
			select {
			case sig := <-signals:
				die(sig)
			default:
			}
		}
	}()
	return sync.OnceValue(func() error {
		err := restoreOnce()
		detach()
		close(done)
		<-finished
		return err
	})
}
