package asc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	artifactTTL   = 24 * time.Hour
	maxImageBytes = 20 << 20
	maxVideoBytes = 256 << 20
	maxBuildBytes = 4 << 30
)

var (
	artifactIDPattern = regexp.MustCompile(`^[0-9a-f]{64}\.(png|jpg|jpeg|mp4|ipa|pkg)$`)
	principalPattern  = regexp.MustCompile(`^(local|[0-9a-f]{64})$`)
	errArtifact       = errors.New("artifact is unavailable, expired or invalid")
)

type ArtifactInfo struct {
	ID          string `json:"id"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
	ExpiresAt   string `json:"expires_at"`
}

type ArtifactNamespace struct {
	Enabled   bool   `json:"enabled"`
	Namespace string `json:"namespace,omitempty"`
}

// ArtifactNamespace returns only the verified caller's partition, not a path.
func (r *Runner) ArtifactNamespace(principal string) ArtifactNamespace {
	if r.config.ArtifactDir == "" || !principalPattern.MatchString(principal) {
		return ArtifactNamespace{}
	}
	return ArtifactNamespace{Enabled: true, Namespace: principal}
}

func openPrivateDirectory(parent int, name string) (int, error) {
	fd, err := unix.Openat(parent, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, errArtifact
	}
	var info unix.Stat_t
	if unix.Fstat(fd, &info) != nil || info.Uid != uint32(os.Geteuid()) || info.Mode&0077 != 0 {
		_ = unix.Close(fd)
		return -1, errArtifact
	}
	return fd, nil
}

func artifactLimit(id string) int64 {
	switch filepath.Ext(id) {
	case ".mp4":
		return maxVideoBytes
	case ".ipa", ".pkg":
		return maxBuildBytes
	default:
		return maxImageBytes
	}
}

func artifactMediaType(id string, prefix []byte) (string, bool) {
	kind := http.DetectContentType(prefix)
	switch filepath.Ext(id) {
	case ".png":
		return kind, kind == "image/png"
	case ".jpg", ".jpeg":
		return kind, kind == "image/jpeg"
	case ".mp4":
		return kind, kind == "video/mp4"
	case ".ipa":
		return "application/zip", kind == "application/zip" && bytes.HasPrefix(prefix, []byte("PK\x03\x04"))
	case ".pkg":
		return "application/x-xar", bytes.HasPrefix(prefix, []byte("xar!"))
	default:
		return "", false
	}
}

type artifactReader struct {
	ctx context.Context
	r   io.Reader
}

func (r artifactReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// inspectArtifact binds a private, operator-staged file to a content digest.
// If dst is supplied, the same checked bytes become a private CLI snapshot.
func (r *Runner) inspectArtifact(ctx context.Context, principal, id string, dst io.Writer) (ArtifactInfo, error) {
	if !r.ArtifactNamespace(principal).Enabled || !artifactIDPattern.MatchString(id) {
		return ArtifactInfo{}, errArtifact
	}
	root, err := openPrivateDirectory(unix.AT_FDCWD, r.config.ArtifactDir)
	if err != nil {
		return ArtifactInfo{}, err
	}
	defer unix.Close(root)
	namespace, err := openPrivateDirectory(root, principal)
	if err != nil {
		return ArtifactInfo{}, err
	}
	defer unix.Close(namespace)
	var initial unix.Stat_t
	if unix.Fstatat(namespace, id, &initial, unix.AT_SYMLINK_NOFOLLOW) != nil || initial.Mode&unix.S_IFMT != unix.S_IFREG {
		return ArtifactInfo{}, errArtifact
	}
	fd, err := unix.Openat(namespace, id, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return ArtifactInfo{}, errArtifact
	}
	f := os.NewFile(uintptr(fd), "staged-artifact")
	defer f.Close()
	var stat unix.Stat_t
	info, err := f.Stat()
	if err != nil || unix.Fstat(fd, &stat) != nil || !info.Mode().IsRegular() ||
		stat.Dev != initial.Dev || stat.Ino != initial.Ino || stat.Uid != uint32(os.Geteuid()) ||
		stat.Nlink != 1 || info.Mode().Perm()&0077 != 0 || info.Size() <= 0 || info.Size() > artifactLimit(id) {
		return ArtifactInfo{}, errArtifact
	}
	now := time.Now()
	expiry := info.ModTime().Add(artifactTTL)
	if info.ModTime().After(now) || !now.Before(expiry) {
		return ArtifactInfo{}, errArtifact
	}
	reader := io.LimitReader(artifactReader{ctx, f}, artifactLimit(id)+1)
	var prefix [512]byte
	n, err := io.ReadFull(reader, prefix[:])
	if err != nil && err != io.ErrUnexpectedEOF {
		return ArtifactInfo{}, errArtifact
	}
	kind, ok := artifactMediaType(id, prefix[:n])
	if !ok {
		return ArtifactInfo{}, errArtifact
	}
	hash := sha256.New()
	var sink io.Writer = hash
	if dst != nil {
		sink = io.MultiWriter(hash, dst)
	}
	if _, err := sink.Write(prefix[:n]); err != nil {
		return ArtifactInfo{}, errArtifact
	}
	rest, err := io.Copy(sink, reader)
	size := int64(n) + rest
	digest := hex.EncodeToString(hash.Sum(nil))
	if err != nil || size != info.Size() || size > artifactLimit(id) || digest != strings.SplitN(id, ".", 2)[0] ||
		!time.Now().Before(expiry) {
		return ArtifactInfo{}, errArtifact
	}
	return ArtifactInfo{ID: id, SHA256: digest, SizeBytes: size, ContentType: kind,
		ExpiresAt: expiry.UTC().Format(time.RFC3339Nano)}, nil
}
