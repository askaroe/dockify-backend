package extractor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtractTextPlain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("hemoglobin 120"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Unknown types fall back to plain text.
	for _, contentType := range []string{"text/plain", "text/csv", "application/octet-stream"} {
		got, err := ExtractText(path, contentType)
		if err != nil || got != "hemoglobin 120" {
			t.Errorf("%s: got %q, err %v", contentType, got, err)
		}
	}
}

func TestExtractTextErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for _, contentType := range []string{
		"text/plain",
		"application/pdf",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	} {
		if _, err := ExtractText(missing, contentType); err == nil {
			t.Errorf("%s: expected an error for a missing file", contentType)
		}
	}
}
