//go:build !windows

package api

// retryableRemoveErr is always false off Windows: the sharing-violation /
// access-denied transient-lock conditions the retry exists for are
// Windows-specific, so any removal error here is returned immediately.
func retryableRemoveErr(error) bool { return false }
