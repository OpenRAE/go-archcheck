package main

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestComponentBaseRejectsSpecialFiles(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	checkBase(t, dir, "pipe", "cannot read base report")
}
