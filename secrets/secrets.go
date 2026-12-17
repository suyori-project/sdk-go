// Package secrets provides safe file-based secret loading and redacted secret values.
package secrets

import (
	"crypto/subtle"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
)

// RedactedPlaceholder is the fixed string emitted when a SecretString is formatted or serialized.
const RedactedPlaceholder = "[REDACTED]"

// SecretString wraps sensitive string material so it is never leaked via formatting,
// logging, text marshaling, or JSON marshaling.
type SecretString struct {
	value string
}

// New wraps an already-loaded secret string.
func New(value string) SecretString {
	return SecretString{value: value}
}

// Expose returns the underlying secret value strictly at the point of use.
func (s SecretString) Expose() string {
	return s.value
}

// IsEmpty reports whether the wrapped secret is empty without exposing its contents.
func (s SecretString) IsEmpty() bool {
	return len(s.value) == 0
}

// Equal performs a constant-time comparison against another SecretString.
func (s SecretString) Equal(other SecretString) bool {
	return subtle.ConstantTimeCompare([]byte(s.value), []byte(other.value)) == 1
}

// String implements fmt.Stringer with redaction.
func (s SecretString) String() string {
	return RedactedPlaceholder
}

// GoString implements fmt.GoStringer with redaction.
func (s SecretString) GoString() string {
	return "secrets.SecretString(" + RedactedPlaceholder + ")"
}

// MarshalJSON implements json.Marshaler with redaction.
func (s SecretString) MarshalJSON() ([]byte, error) {
	return []byte(`"` + RedactedPlaceholder + `"`), nil
}

// MarshalText implements encoding.TextMarshaler with redaction.
func (s SecretString) MarshalText() ([]byte, error) {
	return []byte(RedactedPlaceholder), nil
}

// LogValue implements slog.LogValuer with redaction.
func (s SecretString) LogValue() slog.Value {
	return slog.StringValue(RedactedPlaceholder)
}

// ReadSecretFile reads a secret from either a file:// URI (such as file:///run/secrets/token)
// or a local filesystem path. Leading and trailing whitespace are trimmed, and empty secret
// files are rejected without leaking file contents in error messages.
func ReadSecretFile(uriOrPath string) (SecretString, error) {
	path, err := resolveSecretPath(uriOrPath)
	if err != nil {
		return SecretString{}, err
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return SecretString{}, fmt.Errorf("read secret file %q: %w", uriOrPath, err)
	}

	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return SecretString{}, fmt.Errorf("read secret file %q: secret file is empty", uriOrPath)
	}

	return New(trimmed), nil
}

func resolveSecretPath(uriOrPath string) (string, error) {
	if strings.TrimSpace(uriOrPath) == "" {
		return "", fmt.Errorf("read secret file: path or URI must not be empty")
	}

	if strings.HasPrefix(uriOrPath, "file://") {
		parsed, err := url.Parse(uriOrPath)
		if err != nil {
			return "", fmt.Errorf("read secret file %q: invalid file URI: %w", uriOrPath, err)
		}
		if parsed.Host != "" && !strings.EqualFold(parsed.Host, "localhost") {
			return "", fmt.Errorf("read secret file %q: unsupported remote host %q in file URI", uriOrPath, parsed.Host)
		}
		if parsed.Path == "" {
			return "", fmt.Errorf("read secret file %q: file URI has empty path", uriOrPath)
		}
		return parsed.Path, nil
	}

	if strings.Contains(uriOrPath, "://") {
		return "", fmt.Errorf("read secret file %q: unsupported URI scheme (only file:// is supported)", uriOrPath)
	}

	return uriOrPath, nil
}
