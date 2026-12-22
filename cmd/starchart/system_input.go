package main

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/autarchy-ai/starchart/internal/model"
)

// systemReader opens only explicit, regular files below the working directory.
type systemReader struct {
	root  *os.Root
	total int
}

func (r *systemReader) read(ctx context.Context, name string, limit int) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if r.total >= model.AggregateLimit {
		return nil, errors.New(model.RuleResourceLimit)
	}
	if err := r.validatePath(name); err != nil {
		return nil, err
	}
	file, err := r.root.Open(name)
	if err != nil {
		return nil, errors.New(inputErrorRule)
	}
	defer func() { _ = file.Close() }()
	bound := min(limit, model.AggregateLimit-r.total)
	data, err := io.ReadAll(io.LimitReader(file, int64(bound)+1))
	r.total += len(data)
	if err != nil {
		return nil, errors.New(inputErrorRule)
	}
	if len(data) > bound {
		return nil, errors.New(model.RuleResourceLimit)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return data, nil
}

func (r *systemReader) validatePath(name string) error {
	if !model.SafePath(name) {
		return errors.New(inputErrorRule)
	}
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := r.root.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return errors.New(inputErrorRule)
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() || i < len(parts)-1 && !info.IsDir() {
			return errors.New(inputErrorRule)
		}
	}
	return nil
}
