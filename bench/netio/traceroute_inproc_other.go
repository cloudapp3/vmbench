//go:build !linux

package netio

import (
	"context"
	"errors"
)

func inprocTCPTrace(_ context.Context, _ string, _ int, _ int) ([]Hop, bool, error) {
	return nil, false, errors.New("in-process TCP error-queue probe requires Linux")
}
