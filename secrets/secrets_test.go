package secrets_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/suyori-project/sdk-go/secrets"
)

func TestSecretStringRedaction(t *testing.T) {
	t.Parallel()

	const raw = "super-secret-api-token-9f8e7d6c"
	sec := secrets.New(raw)

	if sec.Expose() != raw {
		t.Fatalf("Expose() = %q, want %q", sec.Expose(), raw)
	}
	if sec.IsEmpty() {
		t.Fatal("IsEmpty() = true, want false")
	}
	if !(secrets.New("")).IsEmpty() {
		t.Fatal("empty secret reported IsEmpty() = false")
	}
	if !sec.Equal(secrets.New(raw)) {
		t.Fatal("Equal() = false for identical secrets")
	}
	if sec.Equal(secrets.New("different-token")) {
		t.Fatal("Equal() = true for distinct secrets")
	}

	checks := map[string]string{
		"String":   sec.String(),
		"GoString": sec.GoString(),
		//lint:ignore S1025 explicitly verify fmt %s formatting redaction
		"fmt_%s":  fmt.Sprintf("%s", sec),
		"fmt_%v":  fmt.Sprintf("%v", sec),
		"fmt_%+v": fmt.Sprintf("%+v", sec),
		"fmt_%#v": fmt.Sprintf("%#v", sec),
		"ptr_%v":  fmt.Sprintf("%v", &sec),
		"ptr_%#v": fmt.Sprintf("%#v", &sec),
	}
	for name, out := range checks {
		if strings.Contains(out, raw) {
			t.Errorf("%s leaked raw secret: %q", name, out)
		}
		if !strings.Contains(out, secrets.RedactedPlaceholder) {
			t.Errorf("%s = %q, want placeholder %q", name, out, secrets.RedactedPlaceholder)
		}
	}

	// JSON marshaling (direct value, pointer, and nested struct field).
	payload := struct {
		Direct  secrets.SecretString  `json:"direct"`
		Pointer *secrets.SecretString `json:"pointer"`
	}{
		Direct:  sec,
		Pointer: &sec,
	}
	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	jsonStr := string(jsonBytes)
	if strings.Contains(jsonStr, raw) {
		t.Fatalf("json.Marshal() leaked raw secret: %s", jsonStr)
	}
	if want := `{"direct":"[REDACTED]","pointer":"[REDACTED]"}`; jsonStr != want {
		t.Fatalf("json.Marshal() = %s, want %s", jsonStr, want)
	}

	// Text marshaling.
	textBytes, err := sec.MarshalText()
	if err != nil {
		t.Fatalf("MarshalText() error = %v", err)
	}
	if string(textBytes) != secrets.RedactedPlaceholder {
		t.Fatalf("MarshalText() = %q, want %q", string(textBytes), secrets.RedactedPlaceholder)
	}

	// slog structured logging.
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	logger.Info("auth configured", "token", sec, "token_ptr", &sec)
	if strings.Contains(logBuf.String(), raw) {
		t.Fatalf("slog leaked raw secret: %s", logBuf.String())
	}
	if !strings.Contains(logBuf.String(), secrets.RedactedPlaceholder) {
		t.Fatalf("slog output missing redacted placeholder: %s", logBuf.String())
	}
}

func TestReadSecretFile(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	secretPath := filepath.Join(tmpDir, "api-token")
	if err := os.WriteFile(secretPath, []byte("  tok_live_example_12345 \n\t"), 0o600); err != nil {
		t.Fatalf("write secret fixture: %v", err)
	}

	spacedPath := filepath.Join(tmpDir, "my secret.txt")
	if err := os.WriteFile(spacedPath, []byte("spaced-secret-value\n"), 0o600); err != nil {
		t.Fatalf("write spaced secret fixture: %v", err)
	}

	emptyPath := filepath.Join(tmpDir, "empty-secret")
	if err := os.WriteFile(emptyPath, []byte("   \n\t  "), 0o600); err != nil {
		t.Fatalf("write empty secret fixture: %v", err)
	}

	t.Run("plain filesystem path", func(t *testing.T) {
		got, err := secrets.ReadSecretFile(secretPath)
		if err != nil {
			t.Fatalf("ReadSecretFile() error = %v", err)
		}
		if got.Expose() != "tok_live_example_12345" {
			t.Fatalf("got %q, want trimmed secret", got.Expose())
		}
	})

	t.Run("file URI", func(t *testing.T) {
		got, err := secrets.ReadSecretFile("file://" + secretPath)
		if err != nil {
			t.Fatalf("ReadSecretFile(file://) error = %v", err)
		}
		if got.Expose() != "tok_live_example_12345" {
			t.Fatalf("got %q, want trimmed secret", got.Expose())
		}
	})

	t.Run("file localhost URI", func(t *testing.T) {
		got, err := secrets.ReadSecretFile("file://localhost" + secretPath)
		if err != nil {
			t.Fatalf("ReadSecretFile(file://localhost) error = %v", err)
		}
		if got.Expose() != "tok_live_example_12345" {
			t.Fatalf("got %q, want trimmed secret", got.Expose())
		}
	})

	t.Run("percent-encoded file URI", func(t *testing.T) {
		uri := "file://" + strings.ReplaceAll(spacedPath, " ", "%20")
		got, err := secrets.ReadSecretFile(uri)
		if err != nil {
			t.Fatalf("ReadSecretFile(percent-encoded) error = %v", err)
		}
		if got.Expose() != "spaced-secret-value" {
			t.Fatalf("got %q, want %q", got.Expose(), "spaced-secret-value")
		}
	})

	errorCases := []struct {
		name  string
		input string
	}{
		{name: "empty path", input: ""},
		{name: "whitespace path", input: "   "},
		{name: "missing file", input: filepath.Join(tmpDir, "does-not-exist")},
		{name: "empty file", input: emptyPath},
		{name: "empty file URI path", input: "file://"},
		{name: "remote host file URI", input: "file://remote.example/run/secrets/token"},
		{name: "unsupported scheme", input: "https://example.com/secret"},
	}

	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := secrets.ReadSecretFile(tc.input); err == nil {
				t.Fatalf("ReadSecretFile(%q) succeeded, want error", tc.input)
			}
		})
	}
}
