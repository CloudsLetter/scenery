// Package s3 implements the StorageDriver for every S3-compatible backend:
// AWS S3 (virtual-hosted style), MinIO (path style + custom endpoint) and
// Cloudflare R2 (region auto + custom endpoint).
package s3

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"scenery/server/internal/storage"
)

// Config is the driver configuration (stored AES-256-GCM encrypted).
type Config struct {
	Endpoint     string `json:"endpoint"`
	Region       string `json:"region"`
	Bucket       string `json:"bucket"`
	BasePath     string `json:"base_path"`
	UsePathStyle bool   `json:"use_path_style"`
	AccessKeyID  string `json:"access_key_id"`
	SecretKey    string `json:"secret_access_key"`
}

// Validate checks the fields a UI can check before saving.
func (c *Config) Validate() error {
	if c.Bucket == "" {
		return errors.New("bucket is required")
	}
	if c.AccessKeyID == "" {
		return errors.New("access key id is required")
	}
	if c.SecretKey == "" {
		return errors.New("secret access key is required")
	}
	if c.Endpoint != "" {
		u, err := url.Parse(c.Endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("endpoint must be an http(s) URL")
		}
	}
	if c.Region == "" {
		c.Region = "auto" // R2-compatible default
	}
	c.BasePath = strings.Trim(c.BasePath, "/")
	return nil
}

// Driver talks to one bucket through the AWS SDK.
type Driver struct {
	client  *s3.Client
	presign *s3.PresignClient
	bucket  string
	base    string
}

// New builds the driver from decrypted configuration.
func New(ctx context.Context, cfg Config) (*Driver, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	opts := []func(*awsconfig.LoadOptions) error{
		awsconfig.WithRegion(cfg.Region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			cfg.AccessKeyID, cfg.SecretKey, "")),
	}
	if cfg.Endpoint != "" {
		opts = append(opts, awsconfig.WithBaseEndpoint(cfg.Endpoint))
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}

	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.UsePathStyle = cfg.UsePathStyle
	})
	return &Driver{
		client:  client,
		presign: s3.NewPresignClient(client),
		bucket:  cfg.Bucket,
		base:    cfg.BasePath,
	}, nil
}

func (d *Driver) Kind() string { return "s3" }

func (d *Driver) key(k string) string {
	if d.base == "" {
		return k
	}
	return d.base + "/" + k
}

// ErrNotFound surfaces a missing object as the shared storage error.
func asNotFound(err error) error {
	var respErr *awshttp.ResponseError
	if errors.As(err, &respErr) {
		if respErr.HTTPStatusCode() == http.StatusNotFound {
			return storage.ErrObjectNotFound
		}
	}
	return err
}

func (d *Driver) Put(ctx context.Context, in storage.PutInput) error {
	if in.ContentType == "" {
		in.ContentType = "application/octet-stream"
	}
	cache := in.CacheControl
	if cache == "" {
		cache = "private, max-age=0"
	}
	_, err := d.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:       aws.String(d.bucket),
		Key:          aws.String(d.key(in.Key)),
		Body:         in.Body,
		ContentType:  aws.String(in.ContentType),
		CacheControl: aws.String(cache),
	})
	return err
}

func (d *Driver) Open(ctx context.Context, key string) (io.ReadCloser, storage.ObjectStat, error) {
	out, err := d.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(d.bucket),
		Key:    aws.String(d.key(key)),
	})
	if err != nil {
		return nil, storage.ObjectStat{}, asNotFound(err)
	}
	return out.Body, storage.ObjectStat{
		SizeBytes: aws.ToInt64(out.ContentLength),
		MimeType:  aws.ToString(out.ContentType),
	}, nil
}

func (d *Driver) Stat(ctx context.Context, key string) (storage.ObjectStat, error) {
	out, err := d.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(d.bucket),
		Key:    aws.String(d.key(key)),
	})
	if err != nil {
		return storage.ObjectStat{}, asNotFound(err)
	}
	return storage.ObjectStat{
		SizeBytes: aws.ToInt64(out.ContentLength),
		MimeType:  aws.ToString(out.ContentType),
	}, nil
}

func (d *Driver) Delete(ctx context.Context, key string) error {
	// S3 deletes of missing objects succeed; that matches our contract.
	_, err := d.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(d.bucket),
		Key:    aws.String(d.key(key)),
	})
	return err
}

func (d *Driver) PresignGet(ctx context.Context, key string, opts storage.PresignOptions) (string, bool, error) {
	if opts.Expires <= 0 {
		opts.Expires = 10 * time.Minute
	}
	req, err := d.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket:                     aws.String(d.bucket),
		Key:                        aws.String(d.key(key)),
		ResponseContentDisposition: contentDisposition(opts.ResponseFilename),
	}, s3.WithPresignExpires(opts.Expires))
	if err != nil {
		return "", false, err
	}
	return req.URL, true, nil
}

func (d *Driver) HealthCheck(ctx context.Context) error {
	_, err := d.client.HeadBucket(ctx, &s3.HeadBucketInput{
		Bucket: aws.String(d.bucket),
	})
	if err != nil {
		return asNotFound(err)
	}
	return nil
}

func contentDisposition(filename string) *string {
	if filename == "" {
		return nil
	}
	return aws.String(fmt.Sprintf("inline; filename=%q", filename))
}
