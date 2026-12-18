package storage

import (
	"errors"
	"io"
)

var (
	ErrInvalidStoragePath = errors.New("invalid storage path")
	ErrBlobNotFound       = errors.New("stored blob not found")
)

// Store abstracts atomic persistence, reading, and deletion of blobs addressed by slash-separated keys.
type Store interface {
	Stage() (StagedFile, error)
	Open(key string) (io.ReadSeekCloser, error)
	Delete(key string) error
}

// StagedFile is a blob being assembled before it is published atomically under a storage key.
type StagedFile interface {
	io.Writer
	Open() (io.ReadCloser, error)
	Commit(key string) (int64, error)
	Discard()
}
