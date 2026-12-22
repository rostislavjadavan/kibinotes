package uploads

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	ErrInvalidStorageKey = errors.New("invalid storage key")
	ErrFileNotFound      = errors.New("upload file not found")
)

// ReadSeekCloser is satisfied by *os.File and allows http.ServeContent to support Range requests.
type ReadSeekCloser interface {
	io.Reader
	io.Seeker
	io.Closer
}

// Store abstracts binary persistence for uploaded files so object storage (S3/R2) can be swapped in later.
type Store interface {
	Put(ctx context.Context, key string, r io.Reader) (int64, error)
	Open(ctx context.Context, key string) (ReadSeekCloser, time.Time, error)
	Delete(ctx context.Context, key string) error
	DeleteWorkspace(ctx context.Context, workspaceID string) error
}

// LocalFSStore stores uploaded files under <baseDir>/<workspaceId>/<file>.
type LocalFSStore struct {
	baseDir string
}

func NewLocalFSStore(baseDir string) *LocalFSStore {
	return &LocalFSStore{baseDir: filepath.Clean(baseDir)}
}

func (s *LocalFSStore) BaseDir() string {
	return s.baseDir
}

func (s *LocalFSStore) resolveKey(key string) (string, error) {
	if key == "" || strings.Contains(key, "\\") || strings.HasPrefix(key, "/") {
		return "", ErrInvalidStorageKey
	}
	parts := strings.Split(key, "/")
	if len(parts) != 2 {
		return "", ErrInvalidStorageKey
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "/\\\x00") {
			return "", ErrInvalidStorageKey
		}
	}

	absBase, err := filepath.Abs(s.baseDir)
	if err != nil {
		return "", fmt.Errorf("resolve uploads dir: %w", err)
	}
	target := filepath.Join(absBase, parts[0], parts[1])
	rel, err := filepath.Rel(absBase, target)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", ErrInvalidStorageKey
	}
	return target, nil
}

func (s *LocalFSStore) Put(_ context.Context, key string, r io.Reader) (int64, error) {
	target, err := s.resolveKey(key)
	if err != nil {
		return 0, err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, fmt.Errorf("create workspace upload dir: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return 0, fmt.Errorf("create temp upload file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	written, err := io.Copy(tmp, r)
	if err != nil {
		return 0, fmt.Errorf("write upload file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return 0, fmt.Errorf("close temp upload file: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return 0, fmt.Errorf("finalize upload file: %w", err)
	}
	cleanup = false
	return written, nil
}

func (s *LocalFSStore) Open(_ context.Context, key string) (ReadSeekCloser, time.Time, error) {
	target, err := s.resolveKey(key)
	if err != nil {
		return nil, time.Time{}, err
	}
	f, err := os.Open(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, time.Time{}, ErrFileNotFound
		}
		return nil, time.Time{}, fmt.Errorf("open upload file: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, time.Time{}, fmt.Errorf("stat upload file: %w", err)
	}
	return f, info.ModTime(), nil
}

func (s *LocalFSStore) Delete(_ context.Context, key string) error {
	target, err := s.resolveKey(key)
	if err != nil {
		return err
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove upload file: %w", err)
	}
	return nil
}

func (s *LocalFSStore) DeleteWorkspace(_ context.Context, workspaceID string) error {
	if workspaceID == "" || workspaceID == "." || workspaceID == ".." || strings.ContainsAny(workspaceID, "/\\\x00") {
		return ErrInvalidStorageKey
	}
	absBase, err := filepath.Abs(s.baseDir)
	if err != nil {
		return fmt.Errorf("resolve uploads dir: %w", err)
	}
	dir := filepath.Join(absBase, workspaceID)
	rel, err := filepath.Rel(absBase, dir)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return ErrInvalidStorageKey
	}
	if err := os.RemoveAll(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove workspace uploads dir: %w", err)
	}
	return nil
}
