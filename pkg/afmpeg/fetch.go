package afmpeg

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/afmpeg/internal/atomicfile"
)

const (
	// maxModuleBytes caps a downloaded (and decompressed) module to guard against
	// a runaway or hostile response; a real ffmpeg.wasm is tens of MB.
	maxModuleBytes = 256 << 20 // 256 MiB

	wasmMagic = "\x00asm"

	cacheDirPerm  = 0o755
	cacheFilePerm = 0o600
)

// ErrChecksumMismatch is returned by a URL-sourced module whose downloaded bytes
// do not match the expected SHA-256.
var ErrChecksumMismatch = errors.NewSentinel("afmpeg.checksum_mismatch", "afmpeg: module checksum mismatch")

// fetchConfig configures a module download.
type fetchConfig struct {
	sha256   string
	gunzip   bool
	cacheDir string
	client   *http.Client
}

// FetchOption configures WithModuleURL.
type FetchOption func(*fetchConfig)

// WithSHA256 verifies the downloaded module against an expected hex SHA-256.
// Strongly recommended — the module is executable code.
func WithSHA256(hexsum string) FetchOption {
	return func(c *fetchConfig) { c.sha256 = hexsum }
}

// WithGunzip decompresses a gzip-compressed download (e.g. an ffmpeg.wasm.gz).
func WithGunzip() FetchOption {
	return func(c *fetchConfig) { c.gunzip = true }
}

// WithCacheDir overrides where the module is cached (default: the OS user cache
// dir, under "afmpeg").
func WithCacheDir(dir string) FetchOption {
	return func(c *fetchConfig) { c.cacheDir = dir }
}

// WithHTTPClient overrides the HTTP client used for the download.
func WithHTTPClient(client *http.Client) FetchOption {
	return func(c *fetchConfig) { c.client = client }
}

// WithModuleURL downloads the wasm module from url and uses it, caching it
// locally so it is fetched only once. The consumer chooses the URL and accepts
// its licence — afmpeg bundles no module (spec 0004 D-C). Pair it with
// WithSHA256: the module is executable code, so verify it.
func WithModuleURL(url string, opts ...FetchOption) Option {
	return func(c *config) error {
		c.fetch = func(ctx context.Context) ([]byte, error) {
			return fetchModule(ctx, url, opts...)
		}

		return nil
	}
}

func fetchModule(ctx context.Context, url string, opts ...FetchOption) ([]byte, error) {
	fc := &fetchConfig{client: http.DefaultClient}
	for _, opt := range opts {
		opt(fc)
	}

	cacheDir, err := resolveCacheDir(fc.cacheDir)
	if err != nil {
		return nil, err
	}

	cachePath := filepath.Join(cacheDir, cacheKey(url, fc.sha256)+".wasm")

	if module, ok := readCache(cachePath, fc.sha256); ok {
		return module, nil
	}

	module, err := download(ctx, fc, url)
	if err != nil {
		return nil, err
	}

	if cacheable(module, fc.sha256) {
		writeCache(cacheDir, cachePath, module) // best-effort
	}

	return module, nil
}

func download(ctx context.Context, fc *fetchConfig, rawURL string) ([]byte, error) {
	what := describeURL(rawURL)

	//nolint:gosec // the module URL is caller-supplied by design (spec 0004 D-C)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, errors.New("afmpeg: the download URL is not valid") // err quotes it, credentials and all
	}

	resp, err := fc.client.Do(req)
	if err != nil {
		return nil, errors.Wrapf(withoutURL(err), "afmpeg: download %s", what)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, errors.Newf("afmpeg: download %s: unexpected status %s", what, resp.Status)
	}

	module, err := readLimited(resp.Body, what)
	if err != nil {
		return nil, err
	}

	if fc.gunzip {
		if module, err = gunzipBytes(module); err != nil {
			return nil, err
		}
	}

	if err := verifyChecksum(module, fc.sha256); err != nil {
		return nil, err
	}

	return module, nil
}

// withoutURL is why a download failed, without the URL that net/http puts in the
// error. describeURL has already named the download.
func withoutURL(err error) error {
	// A transport that uses another client adds a url.Error of its own.
	for ue := (*url.Error)(nil); errors.As(err, &ue); {
		// After a redirect this is the address it led to, not the caller's.
		if u, perr := url.Parse(ue.URL); perr != nil || splitCredentials(u) {
			return &unsaidError{err}
		}

		err = ue.Err
	}

	// These two quote what the server sent, and net/http has no type for the first.
	if strings.HasPrefix(err.Error(), "failed to parse Location header") {
		return errors.New("it was redirected to an address that can't be read")
	}

	if bad := textproto.ProtocolError(""); errors.As(err, &bad) {
		return errors.New("the answer has a header that can't be read")
	}

	return err
}

// splitCredentials reports whether u has an "@" after its host. An unescaped "/",
// "?" or "#" in a user name or password leaves one there, and then no part of u can
// be trusted to be what it is called, the host included.
func splitCredentials(u *url.URL) bool {
	return strings.Contains(u.Opaque+u.EscapedPath()+u.RawQuery+u.EscapedFragment(), "@")
}

// unsaidError stands in for a cause that may name part of a password. errors.Is
// still finds the cause.
type unsaidError struct{ cause error }

func (*unsaidError) Error() string {
	return "it failed, and the address, or one it redirects to, has an @ after its host: " +
		"escape any /, ? or # in the user name or password"
}

func (e *unsaidError) Unwrap() error { return e.cause }

// describeURL names a download in an error. The query and userinfo are dropped
// because a caller-supplied mirror URL can carry credentials in either.
func describeURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || splitCredentials(u) {
		return "asset"
	}

	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
}

func readLimited(r io.Reader, what string) ([]byte, error) {
	module, err := io.ReadAll(io.LimitReader(r, maxModuleBytes+1))
	if err != nil {
		return nil, errors.Wrapf(err, "afmpeg: read %s", what)
	}

	if int64(len(module)) > maxModuleBytes {
		return nil, errors.Newf("afmpeg: %s exceeds the %d-byte limit", what, maxModuleBytes)
	}

	return module, nil
}

func gunzipBytes(data []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, errors.Wrap(err, "afmpeg: gunzip module")
	}
	defer func() { _ = zr.Close() }()

	module, err := readLimited(zr, "decompressed module")
	if err != nil {
		return nil, errors.Wrap(err, "afmpeg: gunzip module")
	}

	return module, nil
}

func verifyChecksum(module []byte, want string) error {
	if want == "" {
		return nil
	}

	got := sha256.Sum256(module)
	if !strings.EqualFold(hex.EncodeToString(got[:]), want) {
		return errors.Wrapf(ErrChecksumMismatch, "got %s", hex.EncodeToString(got[:]))
	}

	return nil
}

func resolveCacheDir(override string) (string, error) {
	if override != "" {
		return override, nil
	}

	base, err := os.UserCacheDir()
	if err != nil {
		return "", errors.Wrap(err, "afmpeg: resolve cache dir")
	}

	return filepath.Join(base, "afmpeg"), nil
}

// cacheKey is the cache filename stem: the expected SHA (content-addressed) when
// known, else a hash of the URL.
func cacheKey(url, sha string) string {
	if sha != "" {
		return strings.ToLower(sha)
	}

	sum := sha256.Sum256([]byte(url))

	return hex.EncodeToString(sum[:])
}

// cacheable keeps an error page out of the cache when there is no checksum to catch
// it later. With a checksum any content will do: native drivers come this way too.
func cacheable(content []byte, sha string) bool {
	return sha != "" || bytes.HasPrefix(content, []byte(wasmMagic))
}

func readCache(path, sha string) ([]byte, bool) {
	module, err := os.ReadFile(path) //nolint:gosec // cache path derived from the caller's URL/sha
	if err != nil {
		return nil, false
	}

	if !cacheable(module, sha) || verifyChecksum(module, sha) != nil {
		return nil, false
	}

	return module, true
}

func writeCache(dir, path string, module []byte) {
	if err := os.MkdirAll(dir, cacheDirPerm); err != nil {
		return
	}

	_ = atomicfile.Write(path, module, cacheFilePerm)
}
