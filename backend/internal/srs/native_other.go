//go:build !windows

package srs

import (
	"context"
	"errors"
)

func (a *Announcer) synthesizeNative(context.Context, string) (string, error) {
	return "", errors.New("Windows TTS is only available on Windows")
}
