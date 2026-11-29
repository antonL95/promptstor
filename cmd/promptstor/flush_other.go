//go:build !linux && !darwin

package main

func (t stdinTerminal) DiscardInput() error { return nil }
