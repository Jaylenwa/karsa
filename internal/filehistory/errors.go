package filehistory

import "errors"

// ErrSnapshotNotFound is returned when a snapshot for a given message ID cannot be found.
var ErrSnapshotNotFound = errors.New("snapshot not found for message ID")
