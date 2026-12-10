package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

type S3Backend struct {
	bucket   string
	client   *s3.Client
	transfer *transfermanager.Client
}

func NewS3Backend(cfg aws.Config, bucket string, optFns ...func(*s3.Options)) *S3Backend {
	client := s3.NewFromConfig(cfg, optFns...)
	tm := transfermanager.New(client, func(o *transfermanager.Options) {
		o.PartSizeBytes = 16 * 1024 * 1024 // 16 MiB multipart chunks
		o.Concurrency = 4
	})
	return &S3Backend{
		bucket:   bucket,
		client:   client,
		transfer: tm,
	}
}

func (b *S3Backend) Head(ctx context.Context, key string) (bool, error) {
	_, err := b.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(b.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return false, nil
		}
		var response *awshttp.ResponseError
		if errors.As(err, &response) && response.HTTPStatusCode() == http.StatusForbidden {
			// Roles restricted by s3:prefix cannot distinguish a missing key using HEAD.
			page, listErr := b.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
				Bucket: aws.String(b.bucket), Prefix: aws.String(key), MaxKeys: aws.Int32(1),
			})
			if listErr != nil {
				return false, fmt.Errorf("s3 list exact key %s: %w", key, listErr)
			}
			if len(page.Contents) == 0 || aws.ToString(page.Contents[0].Key) != key {
				return false, nil
			}
		}
		return false, fmt.Errorf("s3 head %s: %w", key, err)
	}
	return true, nil
}

func (b *S3Backend) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := b.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(b.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, fmt.Errorf("s3 get %s: %w", key, err)
	}
	return out.Body, nil
}

func (b *S3Backend) FindLatestByPrefix(ctx context.Context, prefix string) (string, bool, error) {
	paginator := s3.NewListObjectsV2Paginator(b.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(b.bucket),
		Prefix: aws.String(prefix),
	})

	var bestKey string
	var bestTime time.Time
	found := false

	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return "", false, fmt.Errorf("s3 list prefix %s: %w", prefix, err)
		}
		for _, obj := range page.Contents {
			if obj.Key == nil {
				continue
			}
			mod := aws.ToTime(obj.LastModified)
			if !found || mod.After(bestTime) {
				bestKey = *obj.Key
				bestTime = mod
				found = true
			}
		}
	}
	return bestKey, found, nil
}

func (b *S3Backend) PutIfAbsent(ctx context.Context, key string, body io.Reader) (bool, error) {
	_, err := b.transfer.UploadObject(ctx, &transfermanager.UploadObjectInput{
		Bucket:      aws.String(b.bucket),
		Key:         aws.String(key),
		Body:        body,
		IfNoneMatch: aws.String("*"),
	})
	if err != nil {
		if isPreconditionFailed(err) {
			return false, nil
		}
		return false, fmt.Errorf("s3 upload %s: %w", key, err)
	}
	return true, nil
}

func isNotFound(err error) bool {
	var respErr *awshttp.ResponseError
	if errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusNotFound {
		return true
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code := apiErr.ErrorCode()
		return code == "NotFound" || code == "NoSuchKey" || code == "404"
	}
	return false
}

func isPreconditionFailed(err error) bool {
	var respErr *awshttp.ResponseError
	if errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusPreconditionFailed {
		return true
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		return apiErr.ErrorCode() == "PreconditionFailed"
	}
	return false
}
