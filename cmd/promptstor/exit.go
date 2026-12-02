package main

import (
	"errors"
	"os"
	"os/signal"
	"time"

	"github.com/antonL95/promptstor/internal/cli"
	"github.com/antonL95/promptstor/internal/doctor"
)

const signalDelivery = time.Second

func exitStatus(err error, raise func(os.Signal)) int {
	var signalled doctor.Signalled
	if errors.As(err, &signalled) {
		raise(signalled.Signal)
	}
	var exit cli.ExitCode
	if errors.As(err, &exit) {
		return int(exit)
	}
	return 1
}

func raiseAgain(sig os.Signal) {
	signal.Reset(sig)
	self, err := os.FindProcess(os.Getpid())
	if err != nil || self.Signal(sig) != nil {
		return
	}
	time.Sleep(signalDelivery)
}
