package main

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestImpactInputRejectsSpecialFiles(t *testing.T) {
	_, dir := impactInputDir(t)
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	checkImpactInput(t, dir, "pipe", "cannot read INPUT")
}
