//go:build !unix

package main

import (
	"errors"
	"os"
)

// termSize is not implemented here: the snapshot falls back to its
// default size.
func termSize(*os.File) (cols, rows int, err error) {
	return 0, 0, errors.ErrUnsupported
}
