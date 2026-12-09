package store

import (
	"context"
	"io"
)

// Backend abstracts object storage operations so AWS S3 is the initial
// implementation while keeping the action provider-agnostic.
type Backend interface {
	Head(ctx context.Context, key string) (exists bool, err error)
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	FindLatestByPrefix(ctx context.Context, prefix string) (key string, found bool, err error)
	PutIfAbsent(ctx context.Context, key string, body io.Reader) (uploaded bool, err error)
}
