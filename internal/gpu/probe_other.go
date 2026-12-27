//go:build !linux

package gpu

import "context"

func Probe(context.Context) (Host, error) { return Host{}, ErrUnavailable }
