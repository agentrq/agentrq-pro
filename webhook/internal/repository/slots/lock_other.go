// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly)

package slots

import (
	"errors"
	"os"
)

// lockFile has no lock to take here: a server is alone on its folder.
func lockFile(*os.File) error { return errors.ErrUnsupported }
