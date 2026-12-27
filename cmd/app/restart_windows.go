//go:build windows

package main

import (
	"os"
	"os/exec"
)

func restartProcess() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	command := exec.Command(executable, os.Args[1:]...)
	command.Dir, err = os.Getwd()
	if err != nil {
		return err
	}
	command.Env = os.Environ()
	return command.Start()
}
