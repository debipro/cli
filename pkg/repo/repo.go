// Package repo downloads files and tarballs from public GitHub repositories
// (debipro/examples, debipro/skills) and unpacks them safely.
package repo

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/debipro/cli/pkg/version"
)

// maxArchiveBytes caps how much an archive may expand to on disk.
const maxArchiveBytes = 200 << 20

var httpClient = &http.Client{Timeout: 2 * time.Minute}

// Fetch GETs url and returns the body of a 200 response.
func Fetch(ctx context.Context, url string) ([]byte, error) {
	body, err := open(ctx, url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	return io.ReadAll(body)
}

// DownloadTarGz fetches a .tar.gz archive (such as a GitHub codeload tarball)
// and extracts the files under subdir of its single top-level folder into
// dest. An empty subdir extracts everything. Symlinks and other special
// files are skipped, and paths that would escape dest are rejected.
// It returns the extracted paths, relative to dest.
func DownloadTarGz(ctx context.Context, url, subdir, dest string) ([]string, error) {
	body, err := open(ctx, url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	return ExtractTarGz(body, subdir, dest)
}

// ExtractTarGz is the extraction half of DownloadTarGz.
func ExtractTarGz(r io.Reader, subdir, dest string) ([]string, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("reading archive: %w", err)
	}
	defer func() { _ = gz.Close() }()

	prefix := strings.Trim(subdir, "/")
	if prefix != "" {
		prefix += "/"
	}

	var (
		written   int64
		extracted []string
	)
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("reading archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeDir {
			continue
		}

		name := path.Clean(hdr.Name)
		if !filepath.IsLocal(name) {
			return nil, fmt.Errorf("archive entry %q escapes the destination", hdr.Name)
		}
		// GitHub tarballs wrap everything in "<repo>-<ref>/".
		_, rel, found := strings.Cut(name, "/")
		if !found || !strings.HasPrefix(rel+"/", prefix) {
			continue
		}
		rel = strings.TrimPrefix(rel, prefix)
		if rel == "" || rel == "." {
			continue
		}
		if !filepath.IsLocal(rel) {
			return nil, fmt.Errorf("archive entry %q escapes the destination", hdr.Name)
		}
		target := filepath.Join(dest, filepath.FromSlash(rel))

		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return nil, err
			}
			continue
		}

		written += hdr.Size
		if written > maxArchiveBytes {
			return nil, fmt.Errorf("archive is larger than %d MB", maxArchiveBytes>>20)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		mode := os.FileMode(0o644)
		if hdr.Mode&0o111 != 0 {
			mode = 0o755
		}
		if err := writeFile(target, tr, hdr.Size, mode); err != nil {
			return nil, err
		}
		extracted = append(extracted, filepath.ToSlash(rel))
	}
	return extracted, nil
}

func writeFile(target string, r io.Reader, size int64, mode os.FileMode) error {
	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.CopyN(f, r, size); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func open(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "debi-cli/"+version.Version)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("downloading %s: HTTP %d", url, resp.StatusCode)
	}
	return resp.Body, nil
}
