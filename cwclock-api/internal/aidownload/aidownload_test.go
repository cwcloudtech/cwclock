package aidownload

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeRemote struct {
	objects map[string]RemoteObject
	data    map[string][]byte
}

func newFakeRemote() *fakeRemote {
	return &fakeRemote{objects: map[string]RemoteObject{}, data: map[string][]byte{}}
}

func (f *fakeRemote) Put(_ context.Context, key, _ string, data []byte) error {
	f.objects[key], f.data[key] = RemoteObject{Key: key, Modified: time.Now()}, data
	return nil
}
func (f *fakeRemote) Get(_ context.Context, key string) ([]byte, error) { return f.data[key], nil }
func (f *fakeRemote) Delete(_ context.Context, key string) error {
	delete(f.objects, key)
	delete(f.data, key)
	return nil
}
func (f *fakeRemote) List(_ context.Context, prefix string) ([]RemoteObject, error) {
	out := []RemoteObject{}
	for k, o := range f.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, o)
		}
	}
	return out, nil
}

func (f *fakeRemote) age(key string, d time.Duration) {
	f.objects[key] = RemoteObject{Key: key, Modified: time.Now().Add(-d)}
}

func TestRemoteSaveOpen(t *testing.T) {
	ctx := context.Background()
	remote := newFakeRemote()
	dir := t.TempDir()
	s := New(dir, time.Hour, time.Minute, 0, "https://api.test/", nil)
	s.Remote = func(context.Context) Remote { return remote }

	url, id, err := s.Save(ctx, "u1", "../report.pdf", []byte("pdf"))
	if err != nil || url != "https://api.test/v1/ai-downloads/"+id {
		t.Fatalf("save: %v %s", err, url)
	}
	if _, ok := remote.data[id+"/report.pdf"]; !ok {
		t.Fatalf("object not under {id}/{filename}: %v", remote.objects)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("s3 mode wrote to disk: %v", entries)
	}

	f, err := s.Open(ctx, id)
	if err != nil || string(f.Data) != "pdf" || f.Name != "report.pdf" || f.ContentType != "application/pdf" || f.Path != "" || f.Modified.IsZero() {
		t.Fatalf("open: %v %+v", err, f)
	}
	if _, err := s.Open(ctx, "u1-ttl-deadbeef"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := s.Open(ctx, "../etc"); !errors.Is(err, ErrInvalidID) {
		t.Fatalf("invalid: %v", err)
	}
}

func TestRemoteExpired(t *testing.T) {
	ctx := context.Background()
	remote := newFakeRemote()
	s := New(t.TempDir(), time.Hour, time.Minute, 0, "https://api.test", nil)
	s.Remote = func(context.Context) Remote { return remote }

	_, id, err := s.Save(ctx, "u1", "r.csv", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	remote.age(id+"/r.csv", 2*time.Hour)
	if _, err := s.Open(ctx, id); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired: %v", err)
	}
	if len(remote.objects) != 0 {
		t.Fatalf("expired object not deleted: %v", remote.objects)
	}
}

func TestRemoteSweepAlsoSweepsDisk(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := New(dir, time.Hour, time.Minute, 0, "https://api.test", nil)

	// A disk file written before the switch to s3, now stale.
	_, diskID, err := s.Save(ctx, "u1", "old.pdf", []byte("pdf"))
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, diskID), old, old); err != nil {
		t.Fatal(err)
	}

	remote := newFakeRemote()
	s.Remote = func(context.Context) Remote { return remote }
	_, stale, _ := s.Save(ctx, "u1", "a.csv", []byte("x"))
	_, fresh, _ := s.Save(ctx, "u1", "b.csv", []byte("y"))
	remote.age(stale+"/a.csv", 2*time.Hour)
	remote.objects["not-ours/x"] = RemoteObject{Key: "not-ours/x", Modified: old}

	n, err := s.Sweep(ctx)
	if err != nil || n != 2 {
		t.Fatalf("sweep: %d %v", n, err)
	}
	if _, ok := remote.objects[fresh+"/b.csv"]; !ok {
		t.Fatal("fresh object swept")
	}
	if _, ok := remote.objects["not-ours/x"]; !ok {
		t.Fatal("foreign object swept")
	}
	if _, err := os.Stat(filepath.Join(dir, diskID)); !os.IsNotExist(err) {
		t.Fatalf("stale disk folder kept: %v", err)
	}
}

func TestDiskFallbackWhenNotOnRemote(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir(), time.Hour, time.Minute, 0, "https://api.test", nil)
	_, id, err := s.Save(ctx, "u1", "r.pdf", []byte("pdf"))
	if err != nil {
		t.Fatal(err)
	}
	s.Remote = func(context.Context) Remote { return newFakeRemote() }
	f, err := s.Open(ctx, id)
	if err != nil || f.Path == "" || f.Name != "r.pdf" {
		t.Fatalf("disk file after the switch: %v %+v", err, f)
	}
}

func TestDiskModeUnchanged(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := New(dir, time.Hour, time.Minute, 0, "https://api.test", nil)
	_, id, err := s.Save(ctx, "u1", "r.pdf", []byte("pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, id, "r.pdf")); err != nil {
		t.Fatalf("disk layout changed: %v", err)
	}
	old := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(filepath.Join(dir, id), old, old)
	if _, err := s.Open(ctx, id); !errors.Is(err, ErrExpired) {
		t.Fatalf("disk expiry: %v", err)
	}
}

// TestS3Client drives the SigV4 client against a minimal in-memory S3
// (path-style), checking the keys land under the prefix and come back.
func TestS3Client(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AK/") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/bkt" && r.Method == http.MethodGet {
			type content struct {
				Key          string
				LastModified time.Time
			}
			var res struct {
				XMLName  xml.Name `xml:"ListBucketResult"`
				Contents []content
			}
			for k := range objects {
				if strings.HasPrefix(k, r.URL.Query().Get("prefix")) {
					res.Contents = append(res.Contents, content{Key: k, LastModified: time.Now()})
				}
			}
			_ = xml.NewEncoder(w).Encode(res)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/bkt/")
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			objects[key] = b
		case http.MethodGet:
			b, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(b)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	c := &S3{Endpoint: srv.URL, Bucket: "bkt", AccessKey: "AK", SecretKey: "SK", Prefix: "cwclock/ai-downloads/", PathStyle: true}
	ctx := context.Background()
	s := New(t.TempDir(), time.Hour, time.Minute, 0, "https://api.test", nil)
	s.Remote = func(context.Context) Remote { return c }

	_, id, err := s.Save(ctx, "u1", "r.pdf", []byte("pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := objects["cwclock/ai-downloads/"+id+"/r.pdf"]; !ok {
		t.Fatalf("key not under the prefix: %v", objects)
	}
	f, err := s.Open(ctx, id)
	if err != nil || string(f.Data) != "pdf" || f.Name != "r.pdf" {
		t.Fatalf("open: %v %+v", err, f)
	}
	if err := c.Delete(ctx, id+"/r.pdf"); err != nil || len(objects) != 0 {
		t.Fatalf("delete: %v %v", err, objects)
	}
	if (&S3{Bucket: "b"}).Configured() {
		t.Fatal("configured without keys")
	}
}
