package tui

import (
	"os"
	"os/signal"
	"syscall"
)

func quitOnSignal(quit func()) (stop func() (caught os.Signal)) {
	signals := make(chan os.Signal, 1)
	for _, sig := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(sig) {
			signal.Notify(signals, sig)
		}
	}
	done := make(chan struct{})
	result := make(chan os.Signal, 1)
	go func() {
		select {
		case sig := <-signals:
			result <- sig
			quit()
		case <-done:
			select {
			case sig := <-signals:
				result <- sig
			default:
				result <- nil
			}
		}
	}()
	return func() os.Signal {
		signal.Stop(signals)
		close(done)
		return <-result
	}
}
