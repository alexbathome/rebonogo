//go:build !linux

// Package kexec loads a UKI for kexec and switches to it.
package kexec

import (
	"errors"

	"github.com/alexbathome/rebonogo/internal/uki"
)

var errUnsupported = errors.New("kexec is only supported on Linux")

// Load is not available on this platform.
func Load(*uki.Image) error { return errUnsupported }

// Exec is not available on this platform.
func Exec() error { return errUnsupported }
