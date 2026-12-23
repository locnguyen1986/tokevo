package capturestore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"tokevo/core/internal/domain/content/capture"
)

type Config struct {
	Endpoint     string
	Region       string
	Bucket       string
	Prefix       string
	AccessKeyID  string
	SecretKey    string
	UsePathStyle bool
	HTTPClient   aws.HTTPClient
}

type Store struct {
	client    *s3.Client
	presigner *s3.PresignClient
	bucket    string
	prefix    string
}

func New(cfg Config) (*Store, error) {
	if strings.TrimSpace(cfg.Bucket) == "" || cfg.AccessKeyID == "" || cfg.SecretKey == "" {
		return nil, errors.New("capture bucket, access key and secret are required")
	}
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}
	awsCfg := aws.Config{
		Region:      region,
		Credentials: credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretKey, ""),
	}
	if cfg.HTTPClient != nil {
		awsCfg.HTTPClient = cfg.HTTPClient
	}
	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
		}
		o.UsePathStyle = cfg.UsePathStyle
	})
	return &Store{client: client, presigner: s3.NewPresignClient(client), bucket: cfg.Bucket, prefix: strings.Trim(cfg.Prefix, "/")}, nil
}

func (s *Store) Bucket() string { return s.bucket }
func (s *Store) Prefix() string { return s.prefix }

func (s *Store) Put(ctx context.Context, key string, body []byte, contentType, contentEncoding string) error {
	in := &s3.PutObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key), Body: bytes.NewReader(body),
		ContentLength: aws.Int64(int64(len(body))), CacheControl: aws.String("no-transform")}
	if contentType != "" {
		in.ContentType = aws.String(contentType)
	}
	if contentEncoding != "" {
		in.ContentEncoding = aws.String(contentEncoding)
	}
	_, err := s.client.PutObject(ctx, in)
	return err
}

var maxObjectBytes int64 = 256 << 20

var ErrObjectTooLarge = errors.New("capture: object exceeds the read limit")

var ErrShortObject = fmt.Errorf("capture: object shorter than its declared length: %w", io.ErrUnexpectedEOF)

func readCapped(r io.Reader, size int64, key string) ([]byte, error) {
	if size > maxObjectBytes {
		return nil, fmt.Errorf("%w: %s is %d bytes (limit %d)", ErrObjectTooLarge, key, size, maxObjectBytes)
	}
	b, err := io.ReadAll(io.LimitReader(r, maxObjectBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxObjectBytes {
		return nil, fmt.Errorf("%w: %s (limit %d)", ErrObjectTooLarge, key, maxObjectBytes)
	}
	if size >= 0 && int64(len(b)) != size {
		return nil, fmt.Errorf("%w: %s read %d of %d bytes", ErrShortObject, key, len(b), size)
	}
	return b, nil
}

func (s *Store) Get(ctx context.Context, key string) ([]byte, error) {
	body, size, err := s.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return readCapped(body, size, key)
}

func (s *Store) Open(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		return nil, 0, err
	}
	size := int64(-1)
	if out.ContentLength != nil {
		size = *out.ContentLength
	}
	return out.Body, size, nil
}

func (s *Store) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil && isNotFound(err) {
		return fmt.Errorf("%w: %w", capture.ErrNotFound, err)
	}
	return err
}

func isNotFound(err error) bool {
	var coded interface{ ErrorCode() string }
	if errors.As(err, &coded) {
		switch coded.ErrorCode() {
		case "NoSuchKey", "NotFound":
			return true
		}
	}
	var status interface{ HTTPStatusCode() int }
	return errors.As(err, &status) && status.HTTPStatusCode() == http.StatusNotFound
}

func (s *Store) Presign(ctx context.Context, key string, ttl time.Duration) (string, error) {
	req, err := s.presigner.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)},
		s3.WithPresignExpires(ttl))
	if err != nil {
		return "", err
	}
	return req.URL, nil
}

var _ capture.ObjectOpener = (*Store)(nil)

type Factory struct {
	platform     capture.ObjectStore
	allowPrivate bool
	guarded      aws.HTTPClient
	mu           sync.Mutex
	cache        map[string]*Store
}

func NewFactory(platform capture.ObjectStore, allowPrivateEndpoints bool) *Factory {
	switch p := platform.(type) {
	case *Store:
		if p == nil {
			platform = nil
		}
	case *LocalStore:
		if p == nil {
			platform = nil
		}
	}
	f := &Factory{platform: platform, allowPrivate: allowPrivateEndpoints, cache: map[string]*Store{}}
	f.guarded = GuardedHTTPClient()
	if allowPrivateEndpoints {
		f.guarded = guardedClient(MetadataControl)
	}
	return f
}

func GuardedControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: unparseable dial address", capture.ErrEndpointBlocked)
	}
	if capture.BlockedAddr(ap.Addr()) {
		return capture.ErrEndpointBlocked
	}
	return nil
}

func GuardedHTTPClient() aws.HTTPClient { return guardedClient(GuardedControl) }

func MetadataControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: unparseable dial address", capture.ErrEndpointBlocked)
	}
	if capture.MetadataAddr(ap.Addr()) {
		return capture.ErrEndpointBlocked
	}
	return nil
}

func guardedClient(control func(network, address string, c syscall.RawConn) error) aws.HTTPClient {
	return awshttp.NewBuildableClient().
		WithDialerOptions(func(d *net.Dialer) { d.Control = control }).
		WithTransportOptions(func(t *http.Transport) { t.Proxy = nil })
}

func (f *Factory) Platform() capture.ObjectStore { return f.platform }

func (f *Factory) ForDestination(_ context.Context, d capture.Destination) (capture.ObjectStore, error) {
	key := fmt.Sprintf("%d:%d:%s", d.OrganizationID, d.UpdatedAt.UnixNano(), d.AccessKeyID)
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.cache[key]; ok {
		return s, nil
	}
	if err := capture.ValidateEndpoint(d.Endpoint, f.allowPrivate); err != nil {
		return nil, err
	}
	s, err := New(Config{Endpoint: d.Endpoint, Region: d.Region, Bucket: d.Bucket, Prefix: d.Prefix,
		AccessKeyID: d.AccessKeyID, SecretKey: d.SecretAccessKey, UsePathStyle: d.PathStyle, HTTPClient: f.guarded})
	if err != nil {
		return nil, err
	}
	if len(f.cache) > 256 {
		f.cache = map[string]*Store{}
	}
	f.cache[key] = s
	return s, nil
}
