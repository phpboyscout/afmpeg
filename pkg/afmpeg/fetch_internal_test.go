package afmpeg

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func sha256hex(b []byte) string {
	sum := sha256.Sum256(b)

	return hex.EncodeToString(sum[:])
}

func gzipBytes(b []byte) []byte {
	var buf bytes.Buffer

	w := gzip.NewWriter(&buf)
	_, _ = w.Write(b)
	_ = w.Close()

	return buf.Bytes()
}

func serve(body []byte, hits *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits != nil {
			hits.Add(1)
		}

		_, _ = w.Write(body)
	}))
}

func TestFetchModule_DownloadThenCache(t *testing.T) {
	t.Parallel()

	content := []byte("fake wasm module bytes")

	var hits atomic.Int32

	srv := serve(content, &hits)
	t.Cleanup(srv.Close)

	dir := t.TempDir()

	for range 2 { // second call must hit the cache, not the server
		got, err := fetchModule(context.Background(), srv.URL, WithCacheDir(dir), WithSHA256(sha256hex(content)))
		if err != nil || !bytes.Equal(got, content) {
			t.Fatalf("fetchModule: err=%v got=%q", err, got)
		}
	}

	if hits.Load() != 1 {
		t.Fatalf("server hit %d times, want 1 (second call should be cached)", hits.Load())
	}
}

func TestFetchModule_ChecksumMismatch(t *testing.T) {
	t.Parallel()

	srv := serve([]byte("actual content"), nil)
	t.Cleanup(srv.Close)

	_, err := fetchModule(context.Background(), srv.URL, WithCacheDir(t.TempDir()), WithSHA256(sha256hex([]byte("expected something else"))))
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("err = %v, want ErrChecksumMismatch", err)
	}
}

func TestFetchModule_Gunzip(t *testing.T) {
	t.Parallel()

	content := []byte("decompressed wasm content")

	srv := serve(gzipBytes(content), nil)
	t.Cleanup(srv.Close)

	got, err := fetchModule(context.Background(), srv.URL, WithCacheDir(t.TempDir()), WithGunzip(), WithSHA256(sha256hex(content)))
	if err != nil || !bytes.Equal(got, content) {
		t.Fatalf("gunzip fetch: err=%v got=%q", err, got)
	}
}

func TestFetchModule_BadStatus(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)

	if _, err := fetchModule(context.Background(), srv.URL, WithCacheDir(t.TempDir())); err == nil {
		t.Fatal("want an error for a 404 response")
	}
}

func TestFetchModule_BadGzip(t *testing.T) {
	t.Parallel()

	srv := serve([]byte("not gzip"), nil)
	t.Cleanup(srv.Close)

	if _, err := fetchModule(context.Background(), srv.URL, WithCacheDir(t.TempDir()), WithGunzip()); err == nil {
		t.Fatal("want an error for non-gzip data with WithGunzip")
	}
}

// A URL with no checksum recovers from one bad 200 response instead of serving it
// from the cache for ever (afmpeg#26).
func TestFetchModule_BadDownloadIsNotCached(t *testing.T) {
	t.Parallel()

	module := []byte("\x00asm\x01\x00\x00\x00")

	for name, c := range map[string]struct {
		first, then         []byte
		firstOpts, thenOpts []FetchOption
	}{
		"an error page, then the module": {
			first: []byte("<html>captive portal</html>"), then: module,
		},
		"a .gz fetched without WithGunzip, then with it": {
			first: gzipBytes(module), then: gzipBytes(module), thenOpts: []FetchOption{WithGunzip()},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var hits atomic.Int32

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if hits.Add(1) == 1 {
					_, _ = w.Write(c.first)

					return
				}

				_, _ = w.Write(c.then)
			}))
			t.Cleanup(srv.Close)

			cache := t.TempDir()
			dir := WithCacheDir(cache)

			if got, err := fetchModule(t.Context(), srv.URL, append(c.firstOpts, dir)...); err != nil || !bytes.Equal(got, c.first) {
				t.Fatalf("first fetch: err=%v got=%q", err, got)
			}

			if left, err := os.ReadDir(cache); err != nil || len(left) != 0 {
				t.Errorf("cached %v, %v; want nothing", left, err)
			}

			for range 2 {
				if got, err := fetchModule(t.Context(), srv.URL, append(c.thenOpts, dir)...); err != nil || !bytes.Equal(got, module) {
					t.Fatalf("later fetch: err=%v got=%q, want the module", err, got)
				}
			}

			if hits.Load() != 2 {
				t.Errorf("%d downloads, want 2: the good module should be cached", hits.Load())
			}
		})
	}
}

// A bad entry an earlier afmpeg cached is replaced.
func TestFetchModule_BadCacheEntryIsReplaced(t *testing.T) {
	t.Parallel()

	module := []byte("\x00asm\x01\x00\x00\x00")

	srv := serve(module, nil)
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, cacheKey(srv.URL, "")+".wasm"), []byte("<html>"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got, err := fetchModule(t.Context(), srv.URL, WithCacheDir(dir)); err != nil || !bytes.Equal(got, module) {
		t.Fatalf("err=%v got=%q, want the module", err, got)
	}
}

func TestWithHTTPClientAndDefaultCacheDir(t *testing.T) {
	t.Parallel()

	if dir, err := resolveCacheDir(""); err != nil || dir == "" {
		t.Fatalf("resolveCacheDir(\"\") = %q err=%v", dir, err)
	}

	content := []byte("client-fetched wasm")

	srv := serve(content, nil)
	t.Cleanup(srv.Close)

	got, err := fetchModule(context.Background(), srv.URL,
		WithCacheDir(t.TempDir()), WithHTTPClient(srv.Client()), WithSHA256(sha256hex(content)))
	if err != nil || !bytes.Equal(got, content) {
		t.Fatalf("WithHTTPClient fetch: err=%v got=%q", err, got)
	}
}

func TestCacheKey(t *testing.T) {
	t.Parallel()

	if got := cacheKey("https://x/m.wasm", "ABCDEF"); got != "abcdef" {
		t.Fatalf("cacheKey with sha = %q, want lowercased sha", got)
	}

	if cacheKey("https://a", "") == cacheKey("https://b", "") {
		t.Fatal("distinct URLs should yield distinct cache keys")
	}
}

func TestDownload_AnAnswerThatCannotBeReadIsNotQuoted(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ location, want string }{
		"an address that doesn't parse":  {"http://bad host/?sig=hunter2", "redirected to an address"},
		"a control byte in the header":   {"/new?sig=hunter2\x01", "a header that can't be read"},
		"an address cut short":           {"http://hunter2:/pw@127.0.0.1:1/new", "one it redirects to"},
		"an address that doesn't answer": {"http://127.0.0.1:1/new?sig=hunter2", "refused"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// net/http's own server would tidy the header, so this writes it raw.
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				conn, _, err := http.NewResponseController(w).Hijack()
				if err != nil {
					t.Error(err)

					return
				}
				defer func() { _ = conn.Close() }()

				_, _ = io.WriteString(conn, "HTTP/1.1 302 Found\r\nLocation: "+tc.location+"\r\nContent-Length: 0\r\n\r\n")
			}))
			t.Cleanup(srv.Close)

			_, err := download(t.Context(), &fetchConfig{client: srv.Client()}, srv.URL)
			if err == nil || strings.Contains(err.Error(), "hunter2") || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one with %q and no secret", err, tc.want)
			}
		})
	}
}

func TestDescribeURL(t *testing.T) {
	t.Parallel()

	for raw, want := range map[string]string{ //nolint:gosec // G101: made-up passwords
		"https://example.invalid/m.wasm":                      "https://example.invalid/m.wasm",
		"https://user:pw@example.invalid:8443/m.wasm?sig=x#y": "https://example.invalid:8443/m.wasm",
		"https://user:p@w@example.invalid/m.wasm":             "https://example.invalid/m.wasm",
		"https://example.invalid/%40scope/m.wasm":             "https://example.invalid/@scope/m.wasm",
		"https://example.invalid/@scope/m.wasm":               "asset",
		"https://example.invalid/m.wasm?sig=a@b":              "asset",
		"https://user:/pw@example.invalid/m.wasm":             "asset",
		"https://user:?pw@example.invalid/m.wasm":             "asset",
		"https://user:#pw@example.invalid/m.wasm":             "asset",
		"https://us/er:pw@example.invalid/m.wasm":             "asset",
		"https:user:pw@example.invalid/m.wasm":                "asset",
		"https://user:pw/x@example.invalid/m.wasm":            "asset",
	} {
		if got := describeURL(raw); got != want {
			t.Errorf("describeURL(%q) = %q, want %q", raw, got, want)
		}
	}
}
