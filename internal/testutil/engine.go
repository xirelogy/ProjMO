package testutil

import (
	"testing"

	"projmo/internal/engine"
)

func Engine(t *testing.T, dir string) *engine.Engine {
	t.Helper()
	e, err := engine.Open(dir)
	Require(t, err)
	t.Cleanup(e.Close)
	return e
}

func Call[T any](t *testing.T, e *engine.Engine, fn func(T) (map[string]any, error), a T) map[string]any {
	t.Helper()
	m, err := e.Run(false, func() (map[string]any, error) { return fn(a) })
	Require(t, err)
	return m
}
