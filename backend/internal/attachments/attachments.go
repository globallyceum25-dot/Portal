// Package attachments stores the files people upload with requests.
//
// Files are private: they are only ever served by the backend, after it has
// checked that the caller may see the request (never by public URL). Bytes
// go to Supabase Storage when SUPABASE_SERVICE_ROLE_KEY is configured, and to
// the database otherwise.
package attachments

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"lyceumconnect/backend/internal/store"
)

// Blobs is where file bytes live.
type Blobs interface {
	Name() string
	Put(ctx context.Context, key, contentType string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, string, error)
}

// DB keeps files in the backend's own database (attachment_blobs).
type DB struct{ S store.Store }

func (DB) Name() string { return "database" }
func (d DB) Put(ctx context.Context, key, ct string, data []byte) error {
	return d.S.PutBlob(ctx, key, ct, data)
}
func (d DB) Get(ctx context.Context, key string) ([]byte, string, error) {
	return d.S.GetBlob(ctx, key)
}

// Supabase keeps files in a private Supabase Storage bucket, using the
// service-role key (server-side only; never sent to browsers).
type Supabase struct {
	BaseURL    string // https://<ref>.supabase.co
	ServiceKey string
	Bucket     string
	HTTP       *http.Client
}

func (Supabase) Name() string { return "supabase-storage" }

func (s Supabase) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (s Supabase) do(ctx context.Context, method, p string, body []byte, ct string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.BaseURL, "/")+"/storage/v1"+p, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.ServiceKey)
	req.Header.Set("apikey", s.ServiceKey)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	return s.client().Do(req)
}

func objectPath(bucket, key string) string {
	parts := strings.Split(key, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return "/object/" + url.PathEscape(bucket) + "/" + strings.Join(parts, "/")
}

// EnsureBucket creates the private bucket if it doesn't exist.
func (s Supabase) EnsureBucket(ctx context.Context) error {
	resp, err := s.do(ctx, http.MethodGet, "/bucket/"+url.PathEscape(s.Bucket), nil, "")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	body := fmt.Sprintf(`{"id":%q,"name":%q,"public":false,"file_size_limit":%d}`, s.Bucket, s.Bucket, 26<<20)
	resp, err = s.do(ctx, http.MethodPost, "/bucket", []byte(body), "application/json")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("create bucket: %s %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return nil
}

func (s Supabase) Put(ctx context.Context, key, ct string, data []byte) error {
	resp, err := s.do(ctx, http.MethodPost, objectPath(s.Bucket, key), data, ct)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("storage upload: %s %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return nil
}

func (s Supabase) Get(ctx context.Context, key string) ([]byte, string, error) {
	resp, err := s.do(ctx, http.MethodGet, objectPath(s.Bucket, key), nil, "")
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("storage download: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 30<<20))
	return data, resp.Header.Get("Content-Type"), err
}

// ---- checks -------------------------------------------------------------------------

// typeFamilies maps an extension to the content types its bytes may sniff as.
// http.DetectContentType is coarse, so office formats (zip/ole containers)
// are matched by family.
var typeFamilies = map[string][]string{
	"pdf":  {"application/pdf"},
	"jpg":  {"image/jpeg"},
	"jpeg": {"image/jpeg"},
	"png":  {"image/png"},
	"gif":  {"image/gif"},
	"webp": {"image/webp"},
	"heic": {"application/octet-stream"},
	"doc":  {"application/octet-stream", "application/msword"},
	"xls":  {"application/octet-stream", "application/vnd.ms-excel"},
	"ppt":  {"application/octet-stream", "application/vnd.ms-powerpoint"},
	"docx": {"application/zip"},
	"xlsx": {"application/zip"},
	"pptx": {"application/zip"},
	"csv":  {"text/plain; charset=utf-8", "text/csv"},
	"txt":  {"text/plain; charset=utf-8"},
}

// ContentTypes is what a stored file is served as, per extension.
var ContentTypes = map[string]string{
	"pdf": "application/pdf", "jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif",
	"webp": "image/webp", "heic": "image/heic", "doc": "application/msword", "xls": "application/vnd.ms-excel",
	"ppt": "application/vnd.ms-powerpoint", "csv": "text/csv", "txt": "text/plain",
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
}

// Inspect checks a file's name and bytes against the allowed types and
// returns its extension, the content type to store and a SHA-256 checksum.
// Files whose bytes don't match their extension (e.g. an executable renamed
// .pdf) are rejected.
func Inspect(name string, data []byte, accept []string) (ext, contentType, sum string, err error) {
	ext = strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if ext == "" || !contains(accept, ext) {
		return "", "", "", fmt.Errorf("only %s files are accepted", strings.Join(accept, ", "))
	}
	sniffed := http.DetectContentType(data)
	if strings.HasPrefix(sniffed, "application/x-msdownload") || bytes.HasPrefix(data, []byte("MZ")) || bytes.HasPrefix(data, []byte("\x7fELF")) {
		return "", "", "", fmt.Errorf("this file type isn't allowed")
	}
	fam := typeFamilies[ext]
	ok := false
	for _, t := range fam {
		if sniffed == t || strings.HasPrefix(sniffed, strings.TrimSuffix(t, "; charset=utf-8")) {
			ok = true
		}
	}
	if !ok && (ext == "csv" || ext == "txt") && strings.HasPrefix(sniffed, "text/") {
		ok = true
	}
	if !ok {
		return "", "", "", fmt.Errorf("the file's contents don't match its .%s extension", ext)
	}
	h := sha256.Sum256(data)
	return ext, ContentTypes[ext], hex.EncodeToString(h[:]), nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// NewID returns a random upload ID.
func NewID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "upl_" + hex.EncodeToString(b)
}

// SafeName strips path parts and control characters from an uploaded name.
func SafeName(name string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	var b strings.Builder
	for _, r := range name {
		if r < 32 || r == 127 || strings.ContainsRune(`"<>|*?:`, r) {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if r := []rune(out); len(r) > 120 {
		out = string(r[len(r)-120:])
	}
	if out == "" || out == "." {
		out = "file"
	}
	return out
}
