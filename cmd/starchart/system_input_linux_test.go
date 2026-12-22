package main

import (
	"os"
	"syscall"
	"testing"
)

func TestSystemRejectsSpecialFiles(t *testing.T) {
	dir := systemDir(t)
	if err := syscall.Mkfifo(dir+"/pipe", 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	reader := systemReader{root: root}
	if _, err := reader.read(t.Context(), "pipe", 32); err == nil {
		t.Fatal("special file accepted")
	}
}
