//go:build windows

package api

import (
	"errors"

	"golang.org/x/sys/windows"
)

// retryableRemoveErr reports whether a failed os.Remove is one of the transient
// Windows conditions worth retrying: a sharing violation (another process — an
// antivirus scanner or indexer — momentarily holds a handle on the just-written
// file) or an access-denied that the same transient locking surfaces as. Any
// other error (a genuine permission problem, a path that is a non-empty
// directory, etc.) is not retried.
func retryableRemoveErr(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_ACCESS_DENIED)
}
