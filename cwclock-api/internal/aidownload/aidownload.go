// Package aidownload is the short-lived file store behind the AI assistant's
// downloadable reports and invoices (ai-instruct-132 follow-up).
//
// When the assistant generates a PDF (a report export or an invoice), the bytes
// can't go back to the model and the user shouldn't have to hunt for them in the
// UI. Instead the file is written to a random, per-user folder here and the agent
// is handed a download URL to post as a clickable link — much like ChatGPT's file
// links. The folder name is `{userID}-ttl-{random}`: the user id scopes the file
// (and drives cleanup), and the unguessable random component is the capability
// that stands in for a token, so the link works when clicked straight from the
// chat in any browser. Everything is swept on a TTL, so nothing lingers.
package aidownload

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// idSeparator sits between the owner's user id and the random capability in a
// folder name: `{userID}-ttl-{random}`. A user id is a UUID (which contains
// hyphens), so the separator is distinctive enough to split on reliably.
const idSeparator = "-ttl-"

var (
	// ErrNotFound: no such download (never existed, or already swept).
	ErrNotFound = errors.New("aidownload: not found")
	// ErrExpired: the download is older than the TTL (and has been removed).
	ErrExpired = errors.New("aidownload: expired")
	// ErrInvalidID: the id isn't a well-formed `{userID}-ttl-{random}` folder name.
	ErrInvalidID = errors.New("aidownload: invalid id")
)

// idPattern is the only shape an id may take: a user id and a random, both drawn
// from a safe alphabet, joined by the separator. This is the first guard against
// path traversal — an id can carry neither '/' nor '.'.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9-]+` + regexp.QuoteMeta(idSeparator) + `[A-Za-z0-9]+$`)

// Remote is an object store (an S3 bucket) the files go to instead of
// baseDir, so that any instance of the API serves a link another one made.
type Remote interface {
	Put(ctx context.Context, key, contentType string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
	List(ctx context.Context, prefix string) ([]RemoteObject, error)
}

// RemoteObject is a listed remote file.
type RemoteObject struct {
	Key      string
	Modified time.Time
}

// File is an opened download: on disk (Path) or read from the remote (Data).
type File struct {
	Path        string
	Data        []byte
	Name        string
	ContentType string
	Modified    time.Time
}

// Store writes generated files under baseDir (or to a Remote), one random
// folder per file, and resolves/sweeps them. Safe for concurrent use (the
// filesystem, or the bucket, is the state).
type Store struct {
	// Remote, when set and returning non-nil, is where new files go (and the
	// first place a download is looked up); nil: baseDir.
	Remote func(ctx context.Context) Remote

	baseDir    string
	ttl        time.Duration
	sweep      time.Duration
	maxBytes   int64
	publicBase string // e.g. https://api.example.com — the base of the download URL
	log        *slog.Logger
}

// New builds a Store. baseDir is created lazily on the first Save. sweep is how
// often the purge job runs. publicBase is the user-facing base URL of this API
// (CWCLOCK_API_URL), used to build the links the agent posts — NOT the loopback
// base the tool calls the API with.
func New(baseDir string, ttl, sweep time.Duration, maxBytes int64, publicBase string, log *slog.Logger) *Store {
	if log == nil {
		log = slog.Default()
	}
	return &Store{
		baseDir:    baseDir,
		ttl:        ttl,
		sweep:      sweep,
		maxBytes:   maxBytes,
		publicBase: strings.TrimRight(publicBase, "/"),
		log:        log,
	}
}

// MaxBytes is the per-file cap (so the caller can bound how much it reads before
// handing the bytes over). Zero/negative means "no explicit cap".
func (s *Store) MaxBytes() int64 { return s.maxBytes }

// TTL is how long a generated file (and its download link) stays usable. The chat
// surfaces this so it can show a link as expired once a message is older than it.
func (s *Store) TTL() time.Duration { return s.ttl }

// SweepInterval is how often the background purge job runs (the configured value;
// falls back to one minute if misconfigured, so the ticker never gets a non-
// positive period).
func (s *Store) SweepInterval() time.Duration {
	if s.sweep <= 0 {
		return time.Minute
	}
	return s.sweep
}

// Save writes data to `{baseDir}/{userID}-ttl-{random}/{filename}` and returns
// the public download URL plus the folder id. filename is reduced to a safe base
// name; userID must be a plain id (a UUID), never a path.
func (s *Store) Save(ctx context.Context, userID, filename string, data []byte) (url, id string, err error) {
	userID = strings.TrimSpace(userID)
	if userID == "" || strings.ContainsAny(userID, `/\`) || strings.Contains(userID, "..") {
		return "", "", fmt.Errorf("aidownload: bad user id")
	}

	name := safeFilename(filename)

	random, err := randomToken()
	if err != nil {
		return "", "", err
	}
	id = userID + idSeparator + random

	if remote := s.remote(ctx); remote != nil {
		if err := remote.Put(ctx, id+"/"+name, contentTypeFor(name), data); err != nil {
			return "", "", fmt.Errorf("aidownload: writing file: %w", err)
		}
		return s.publicBase + "/v1/ai-downloads/" + id, id, nil
	}

	dir := filepath.Join(s.baseDir, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", fmt.Errorf("aidownload: creating folder: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		// Don't leave an empty folder behind on a write failure.
		_ = os.RemoveAll(dir)
		return "", "", fmt.Errorf("aidownload: writing file: %w", err)
	}

	return s.publicBase + "/v1/ai-downloads/" + id, id, nil
}

func (s *Store) remote(ctx context.Context) Remote {
	if s.Remote == nil {
		return nil
	}
	return s.Remote(ctx)
}

// Open resolves an id to its file, for serving: from the remote when one is
// set (then from the disk, for a file written before the switch). A file
// older than the TTL is treated as expired (and removed), so a stale link
// never serves even if the sweeper hasn't run yet.
func (s *Store) Open(ctx context.Context, id string) (File, error) {
	id = strings.TrimSpace(id)
	if !idPattern.MatchString(id) {
		return File{}, ErrInvalidID
	}
	if remote := s.remote(ctx); remote != nil {
		f, err := s.openRemote(ctx, remote, id)
		if !errors.Is(err, ErrNotFound) {
			return f, err
		}
	}
	path, name, ct, err := s.openDisk(id)
	if err != nil {
		return File{}, err
	}
	f := File{Path: path, Name: name, ContentType: ct}
	if info, err := os.Stat(path); err == nil {
		f.Modified = info.ModTime()
	}
	return f, nil
}

func (s *Store) openRemote(ctx context.Context, remote Remote, id string) (File, error) {
	objects, err := remote.List(ctx, id+"/")
	if err != nil {
		return File{}, fmt.Errorf("aidownload: listing: %w", err)
	}
	for _, o := range objects {
		name := strings.TrimPrefix(o.Key, id+"/")
		if name == "" || strings.Contains(name, "/") {
			continue
		}
		if s.ttl > 0 && time.Since(o.Modified) > s.ttl {
			_ = remote.Delete(ctx, o.Key)
			return File{}, ErrExpired
		}
		data, err := remote.Get(ctx, o.Key)
		if err != nil {
			return File{}, fmt.Errorf("aidownload: reading: %w", err)
		}
		return File{Data: data, Name: name, ContentType: contentTypeFor(name), Modified: o.Modified}, nil
	}
	return File{}, ErrNotFound
}

func (s *Store) openDisk(id string) (path, filename, contentType string, err error) {

	dir := filepath.Join(s.baseDir, id)
	// Defence in depth: the resolved path must still sit directly under baseDir.
	if filepath.Dir(dir) != filepath.Clean(s.baseDir) {
		return "", "", "", ErrInvalidID
	}

	info, statErr := os.Stat(dir)
	if statErr != nil || !info.IsDir() {
		return "", "", "", ErrNotFound
	}
	if s.ttl > 0 && time.Since(info.ModTime()) > s.ttl {
		_ = os.RemoveAll(dir)
		return "", "", "", ErrExpired
	}

	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		return "", "", "", ErrNotFound
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		return filepath.Join(dir, name), name, contentTypeFor(name), nil
	}
	return "", "", "", ErrNotFound
}

// Sweep removes every download older than the TTL, on the remote and on the
// disk. Returns how many it removed. A TTL of zero disables sweeping (nothing
// is ever old enough).
func (s *Store) Sweep(ctx context.Context) (int, error) {
	if s.ttl <= 0 {
		return 0, nil
	}
	removed := 0
	if remote := s.remote(ctx); remote != nil {
		objects, err := remote.List(ctx, "")
		if err != nil {
			return 0, err
		}
		cutoff := time.Now().Add(-s.ttl)
		for _, o := range objects {
			if strings.Contains(o.Key, idSeparator) && o.Modified.Before(cutoff) {
				if err := remote.Delete(ctx, o.Key); err == nil {
					removed++
				}
			}
		}
	}
	n, err := s.sweepDisk()
	return removed + n, err
}

func (s *Store) sweepDisk() (int, error) {
	entries, err := os.ReadDir(s.baseDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil // nothing generated yet
		}
		return 0, err
	}

	removed := 0
	cutoff := time.Now().Add(-s.ttl)
	for _, entry := range entries {
		if !entry.IsDir() || !strings.Contains(entry.Name(), idSeparator) {
			continue // leave anything that isn't one of our folders alone
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			if err := os.RemoveAll(filepath.Join(s.baseDir, entry.Name())); err == nil {
				removed++
			}
		}
	}
	return removed, nil
}

// StartSweeper sweeps once now, then every SweepInterval until ctx is done. Meant
// to run in its own goroutine for the life of the process.
func (s *Store) StartSweeper(ctx context.Context) {
	sweep := func() {
		if n, err := s.Sweep(ctx); err != nil {
			s.log.Warn("ai download sweep failed", "error", err)
		} else if n > 0 {
			s.log.Info("ai download sweep removed expired files", "count", n)
		}
	}

	sweep()
	ticker := time.NewTicker(s.SweepInterval())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sweep()
		}
	}
}

// safeFilename reduces whatever the upstream Content-Disposition carried to a
// single, harmless base name: no path (so it can never escape the folder), and no
// quote/backslash/control character (so it's always safe to put in a
// `Content-Disposition: attachment; filename="…"` header later).
func safeFilename(name string) string {
	name = strings.TrimSpace(name)
	name = filepath.Base(filepath.FromSlash(name))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' || r == '\\' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(strings.Trim(name, `/\.`))
	if name == "" || name == "." || name == ".." {
		return "download"
	}
	return name
}

// randomToken is a 128-bit capability, hex-encoded: the unguessable part of a
// download id.
func randomToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("aidownload: generating token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// contentTypeFor maps a filename to a content type, covering the two the
// assistant actually produces (PDF, CSV) and falling back for anything else.
func contentTypeFor(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		return "application/pdf"
	case ".csv":
		return "text/csv; charset=utf-8"
	}
	if ct := mime.TypeByExtension(filepath.Ext(name)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}
