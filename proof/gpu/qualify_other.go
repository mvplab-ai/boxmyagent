//go:build !linux

package main

import (
	"boxmyagent/internal/gpu"
	"context"
)

func qualify(context.Context, string, string, int) (gpu.Evidence, error) {
	return gpu.Evidence{}, gpu.ErrUnavailable
}
