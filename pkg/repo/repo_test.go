package repo

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type entry struct {
	name     string
	body     string
	typeflag byte
}

func tarball(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body)), Typeflag: e.typeflag}
		if e.typeflag == 0 {
			hdr.Typeflag = tar.TypeReg
		}
		if hdr.Typeflag == tar.TypeSymlink {
			hdr.Linkname = e.body
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractStripsTopLevelFolderAndFiltersSubdir(t *testing.T) {
	archive := tarball(t,
		entry{name: "skills-main/README.md", body: "readme"},
		entry{name: "skills-main/skills/debi/SKILL.md", body: "skill"},
		entry{name: "skills-main/skillsets/other.md", body: "not under skills/"},
	)

	dest := t.TempDir()
	got, err := ExtractTarGz(bytes.NewReader(archive), "skills", dest)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"debi/SKILL.md"}) {
		t.Fatalf("extracted %v", got)
	}
	body, err := os.ReadFile(filepath.Join(dest, "debi", "SKILL.md"))
	if err != nil || string(body) != "skill" {
		t.Fatalf("SKILL.md = %q, %v", body, err)
	}
}

func TestExtractEverythingWithoutSubdir(t *testing.T) {
	archive := tarball(t,
		entry{name: "examples-main/", typeflag: tar.TypeDir},
		entry{name: "examples-main/.env.example", body: "A=1"},
		entry{name: "examples-main/app/page.tsx", body: "page"},
	)

	got, err := ExtractTarGz(bytes.NewReader(archive), "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{".env.example", "app/page.tsx"}) {
		t.Fatalf("extracted %v", got)
	}
}

func TestExtractRejectsPathsOutsideDestination(t *testing.T) {
	archive := tarball(t, entry{name: "repo-main/../../evil.txt", body: "x"})

	dest := filepath.Join(t.TempDir(), "dest")
	if _, err := ExtractTarGz(bytes.NewReader(archive), "", dest); err == nil {
		t.Fatal("expected an error for a path escaping the destination")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "evil.txt")); !os.IsNotExist(err) {
		t.Fatal("file was written outside the destination")
	}
}

func TestExtractSkipsSymlinks(t *testing.T) {
	archive := tarball(t,
		entry{name: "repo-main/link", body: "/etc/passwd", typeflag: tar.TypeSymlink},
		entry{name: "repo-main/file.txt", body: "ok"},
	)

	dest := t.TempDir()
	got, err := ExtractTarGz(bytes.NewReader(archive), "", dest)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"file.txt"}) {
		t.Fatalf("extracted %v", got)
	}
	if _, err := os.Lstat(filepath.Join(dest, "link")); !os.IsNotExist(err) {
		t.Fatal("symlink was created")
	}
}

func TestFetchFailsOnNon200(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()

	if _, err := Fetch(t.Context(), srv.URL); err == nil {
		t.Fatal("expected an error for HTTP 404")
	}
}
