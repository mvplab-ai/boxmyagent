//go:build !linux

package runtime

import (
	"context"
	"errors"
	"io"
)

var errPlatform = errors.New("sandbox providers require Linux")

func PreparePythonCache(context.Context, string) (string, error) { return "", errPlatform }
func Check(string) error                                         { return errPlatform }
func startDocker(context.Context, Spec) error                    { return errPlatform }
func fenceDocker(context.Context, Spec) error                    { return errPlatform }
func fenceLocal(Spec) error                                      { return errPlatform }
func runDocker(context.Context, Spec, Command, io.Reader, io.Writer, io.Writer) (int, error) {
	return -1, errPlatform
}
func runLocal(context.Context, Spec, Command, io.Reader, io.Writer, io.Writer) (int, error) {
	return -1, errPlatform
}
