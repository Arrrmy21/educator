// Package storage is the Media Service's object storage: one MinIO bucket.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Config holds the connection settings for MinIO.
type Config struct {
	Endpoint  string // host:port, without scheme
	AccessKey string
	SecretKey string
	Bucket    string
	UseSSL    bool
}

// partSize is the multipart chunk size for uploads of unknown length. minio-go buffers
// one part in memory per upload, and without a fixed size it would pick about 512 MiB
// (5 TiB / 10000 parts). 16 MiB x 10000 parts still allows objects up to 160 GiB.
const partSize = 16 << 20

// Store reads and writes objects in a single bucket.
type Store struct {
	client *minio.Client
	bucket string
}

// New returns a Store for cfg. It does not contact MinIO.
func New(cfg Config) (*Store, error) {
	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("storage: new minio client: %w", err)
	}
	return &Store{client: client, bucket: cfg.Bucket}, nil
}

// EnsureBucket creates the bucket if it does not exist yet.
func (s *Store) EnsureBucket(ctx context.Context) error {
	exists, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("storage: check bucket %q: %w", s.bucket, err)
	}
	if exists {
		return nil
	}
	if err := s.client.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{}); err != nil {
		// Another replica may have created it between the check and the create.
		if minio.ToErrorResponse(err).Code == "BucketAlreadyOwnedByYou" {
			return nil
		}
		return fmt.Errorf("storage: create bucket %q: %w", s.bucket, err)
	}
	return nil
}

// Ping reports whether MinIO is reachable, accepts the credentials and holds the
// bucket, so readiness fails when uploads would.
func (s *Store) Ping(ctx context.Context) error {
	exists, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("storage: check bucket %q: %w", s.bucket, err)
	}
	if !exists {
		return errors.New("storage: bucket " + s.bucket + " does not exist")
	}
	return nil
}

// Put streams r into the object key until EOF and returns the number of bytes stored.
// If reading r fails, the upload is aborted and nothing is stored.
func (s *Store) Put(ctx context.Context, key string, r io.Reader, contentType string) (int64, error) {
	info, err := s.client.PutObject(ctx, s.bucket, key, r, -1, minio.PutObjectOptions{
		ContentType: contentType,
		PartSize:    partSize,
	})
	if err != nil {
		return 0, fmt.Errorf("storage: put %q: %w", key, err)
	}
	return info.Size, nil
}

// Remove deletes the object key. Removing a missing object is not an error.
func (s *Store) Remove(ctx context.Context, key string) error {
	if err := s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("storage: remove %q: %w", key, err)
	}
	return nil
}

// ErrNotFound means the object does not exist.
var ErrNotFound = errors.New("storage: object not found")

// Download writes the object key to the file at path, replacing it. A missing object
// is ErrNotFound.
func (s *Store) Download(ctx context.Context, key, path string) error {
	if err := s.client.FGetObject(ctx, s.bucket, key, path, minio.GetObjectOptions{}); err != nil {
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return fmt.Errorf("storage: download %q: %w", key, ErrNotFound)
		}
		return fmt.Errorf("storage: download %q: %w", key, err)
	}
	return nil
}

// UploadFile stores the file at path as the object key.
func (s *Store) UploadFile(ctx context.Context, key, path, contentType string) error {
	if _, err := s.client.FPutObject(ctx, s.bucket, key, path, minio.PutObjectOptions{ContentType: contentType, PartSize: partSize}); err != nil {
		return fmt.Errorf("storage: upload %q: %w", key, err)
	}
	return nil
}

// Open returns a reader for the object key and its size, or ErrNotFound. The caller
// closes the reader.
func (s *Store) Open(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, 0, fmt.Errorf("storage: open %q: %w", key, err)
	}
	// GetObject is lazy; Stat makes the request, so a missing object fails here and not
	// halfway through a response.
	info, err := obj.Stat()
	if err != nil {
		_ = obj.Close()
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return nil, 0, fmt.Errorf("storage: open %q: %w", key, ErrNotFound)
		}
		return nil, 0, fmt.Errorf("storage: open %q: %w", key, err)
	}
	return obj, info.Size, nil
}
