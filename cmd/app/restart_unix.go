//go:build !windows

package main

import (
	"os"
	"syscall"
)

func restartProcess() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	args := append([]string{executable}, os.Args[1:]...)
	return syscall.Exec(executable, args, os.Environ())
}
