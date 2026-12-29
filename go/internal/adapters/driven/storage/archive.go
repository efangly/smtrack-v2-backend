package storage

import (
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/minio/minio-go/v7"

	"github.com/efangly/smtrack-backend/internal/core/ports"
)

var _ ports.Objects = (*Bucket)(nil)

// partSize bounds the memory one streaming upload holds.
const partSize = 16 << 20

func (b *Bucket) Upload(ctx context.Context, key string, body io.Reader, contentType string) error {
	_, err := b.client.PutObject(ctx, b.bucket, key, body, -1,
		minio.PutObjectOptions{ContentType: contentType, PartSize: partSize})
	if err != nil {
		return fmt.Errorf("upload s3://%s/%s: %w", b.bucket, key, err)
	}
	return nil
}

func (b *Bucket) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	obj, err := b.client.GetObject(ctx, b.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("read s3://%s/%s: %w", b.bucket, key, err)
	}
	return obj, nil
}

func (b *Bucket) Exists(ctx context.Context, key string) (bool, error) {
	_, err := b.client.StatObject(ctx, b.bucket, key, minio.StatObjectOptions{})
	if err != nil {
		if minio.ToErrorResponse(err).StatusCode == http.StatusNotFound {
			return false, nil
		}
		return false, fmt.Errorf("stat s3://%s/%s: %w", b.bucket, key, err)
	}
	return true, nil
}

func (b *Bucket) Copy(ctx context.Context, from, to string) error {
	_, err := b.client.CopyObject(ctx, minio.CopyDestOptions{Bucket: b.bucket, Object: to},
		minio.CopySrcOptions{Bucket: b.bucket, Object: from})
	if err != nil {
		return fmt.Errorf("copy s3://%s/%s to %s: %w", b.bucket, from, to, err)
	}
	return nil
}

func (b *Bucket) List(ctx context.Context, prefix string) ([]ports.Object, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var out []ports.Object
	for o := range b.client.ListObjects(ctx, b.bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if o.Err != nil {
			return nil, fmt.Errorf("list s3://%s/%s: %w", b.bucket, prefix, o.Err)
		}
		out = append(out, ports.Object{Key: o.Key, Size: o.Size})
	}
	return out, nil
}
