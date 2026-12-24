package model

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReplaceDuringRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	if err := Write(path, "old"); err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- Write(path, "new") }()
	// On Unix the rename can already finish. Windows needs the handle closed.
	time.Sleep(50 * time.Millisecond)
	old, err := io.ReadAll(reader)
	if closeErr := reader.Close(); closeErr != nil {
		t.Error(closeErr)
	}
	if writeErr := <-result; writeErr != nil {
		t.Fatal(writeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	var latest string
	if err := Read(path, &latest); err != nil {
		t.Fatal(err)
	}
	if string(old) != `"old"` || latest != "new" {
		t.Fatalf("in-flight read %s, subsequent read %q", old, latest)
	}
}
