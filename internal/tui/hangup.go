package tui

import (
	"os"
	"os/signal"
	"syscall"
)

func quitOnHangup(quit func()) (stop func() (hungUp bool)) {
	signals := make(chan os.Signal, 1)
	if !signal.Ignored(syscall.SIGHUP) {
		signal.Notify(signals, syscall.SIGHUP)
	}
	done := make(chan struct{})
	result := make(chan bool, 1)
	go func() {
		select {
		case <-signals:
			quit()
			result <- true
		case <-done:
			select {
			case <-signals:
				result <- true
			default:
				result <- false
			}
		}
	}()
	return func() bool {
		signal.Stop(signals)
		close(done)
		return <-result
	}
}
