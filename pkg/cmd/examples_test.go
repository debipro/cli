package cmd

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const testManifest = `{
  "schema_version": 1,
  "examples": [
    {
      "id": "hosted-checkout",
      "path": "app/hosted-checkout",
      "title": "Hosted checkout",
      "summary": "Redirect to Debi's hosted checkout.",
      "integration": "hosted",
      "use_cases": ["landing de pago", "donación"],
      "payment_methods": ["card", "cbu"],
      "debi_api": ["POST /v1/sessions"],
      "webhooks": ["checkout.session.*"],
      "env": [{"name": "DEBI_SECRET_KEY", "required": true}, {"name": "APP_URL", "required": false}],
      "account_requirements": [],
      "url": "/hosted-checkout"
    }
  ]
}`

const testEnvTemplate = `# Secret key, server-side only.
DEBI_SECRET_KEY=sk_test_xxx

NEXT_PUBLIC_DEBI_PUBLIC_KEY=pk_test_xxx

DEBI_WEBHOOK_SECRET=whsec_local_dev

# APP_URL=https://examples.debi.pro
`

// testTarball builds a GitHub-style tarball: every file inside one
// top-level folder.
func testTarball(t *testing.T, top string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		hdr := &tar.Header{Name: top + "/" + name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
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

func serveExamples(t *testing.T) {
	t.Helper()
	archive := testTarball(t, "examples-main", map[string]string{
		".env.example":  testEnvTemplate,
		"examples.json": testManifest,
		"app/page.tsx":  "export default function Page() {}",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/examples.json":
			_, _ = w.Write([]byte(testManifest))
		case "/examples.tar.gz":
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	manifestURL, archiveURL := examplesManifestURL, examplesArchiveURL
	examplesManifestURL, examplesArchiveURL = srv.URL+"/examples.json", srv.URL+"/examples.tar.gz"
	t.Cleanup(func() { examplesManifestURL, examplesArchiveURL = manifestURL, archiveURL })
}

func runCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	t.Setenv("DEBI_CONFIG_DIR", t.TempDir())
	t.Setenv("DEBI_API_KEY", "")
	app := &App{}
	root, err := app.rootCmd()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err = root.Execute()
	return out.String(), err
}

func TestExamplesListAndInfo(t *testing.T) {
	serveExamples(t)

	out, err := runCLI(t, "examples", "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "hosted-checkout") || !strings.Contains(out, "Redirect to Debi's hosted checkout.") {
		t.Fatalf("list output: %q", out)
	}

	out, err = runCLI(t, "examples", "info", "hosted-checkout")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"https://examples.debi.pro/hosted-checkout", "POST /v1/sessions", "DEBI_SECRET_KEY"} {
		if !strings.Contains(out, want) {
			t.Errorf("info output missing %q: %q", want, out)
		}
	}
	if strings.Contains(out, "APP_URL") {
		t.Errorf("info lists optional env vars as needed: %q", out)
	}

	if _, err := runCLI(t, "examples", "info", "nope"); err == nil || !strings.Contains(err.Error(), "unknown example") {
		t.Fatalf("expected unknown example error, got %v", err)
	}
}

func TestExamplesInitWritesSandboxKeys(t *testing.T) {
	serveExamples(t)
	dir := filepath.Join(t.TempDir(), "mi-landing")

	out, err := runCLI(t, "examples", "init", dir, "--api-key", "sk_test_secret", "--publishable-key", "pk_test_public")
	if err != nil {
		t.Fatal(err)
	}

	env, err := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DEBI_SECRET_KEY=sk_test_secret\n", "NEXT_PUBLIC_DEBI_PUBLIC_KEY=pk_test_public\n", "DEBI_WEBHOOK_SECRET=whsec_local_dev\n", "# APP_URL=https://examples.debi.pro\n"} {
		if !strings.Contains(string(env), want) {
			t.Errorf(".env missing %q:\n%s", want, env)
		}
	}
	info, err := os.Stat(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no Unix permission bits.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf(".env mode = %v, want 0600", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(dir, "app", "page.tsx")); err != nil {
		t.Errorf("app not extracted: %v", err)
	}
	if !strings.Contains(out, "debi events tail --forward-to http://localhost:3000/api/webhooks --webhook-secret whsec_local_dev") {
		t.Errorf("next steps missing the webhook command: %q", out)
	}
	if strings.Contains(out, "sk_test_secret") {
		t.Error("output prints the secret key")
	}
}

func TestExamplesInitNeverWritesLiveKeys(t *testing.T) {
	serveExamples(t)
	dir := filepath.Join(t.TempDir(), "app")

	if _, err := runCLI(t, "examples", "init", dir, "--api-key", "sk_live_secret", "--publishable-key", "pk_test_public"); err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(env), "sk_live_secret") {
		t.Fatalf(".env contains the live key:\n%s", env)
	}

	_, err = runCLI(t, "examples", "init", filepath.Join(t.TempDir(), "other"), "--api-key", "sk_test_secret", "--publishable-key", "pk_live_public")
	if err == nil || !strings.Contains(err.Error(), "pk_test_") {
		t.Fatalf("expected a live publishable key to be rejected, got %v", err)
	}
}

func TestExamplesInitRefusesNonEmptyDirectory(t *testing.T) {
	serveExamples(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := runCLI(t, "examples", "init", dir, "--api-key", "sk_test_secret")
	if err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("expected non-empty directory error, got %v", err)
	}
}

func TestRenderEnvOnlyTouchesUncommentedKeys(t *testing.T) {
	got := renderEnv("# DEBI_SECRET_KEY=doc\nDEBI_SECRET_KEY=sk_test_xxx\nOTHER=1", map[string]string{"DEBI_SECRET_KEY": "sk_test_real"})
	want := "# DEBI_SECRET_KEY=doc\nDEBI_SECRET_KEY=sk_test_real\nOTHER=1"
	if got != want {
		t.Fatalf("renderEnv = %q, want %q", got, want)
	}
}
