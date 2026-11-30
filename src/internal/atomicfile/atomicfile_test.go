package atomicfile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func write(content string) func(io.Writer) error {
	return func(w io.Writer) error {
		_, err := io.WriteString(w, content)
		return err
	}
}

func TestWriteCreatesAndReplaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "file.json")

	for _, content := range []string{"first", "second"} {
		if err := Write(path, write(content)); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != content {
			t.Errorf("content = %q, want %q", got, content)
		}
	}

	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Errorf("found %d files, want only the written one", len(files))
	}
}

func TestWriteKeepsTheOldContentOnFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.json")
	if err := Write(path, write("old")); err != nil {
		t.Fatal(err)
	}

	boom := errors.New("boom")
	if err := Write(path, func(w io.Writer) error {
		_, _ = io.WriteString(w, "partial")
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}

	if got, _ := os.ReadFile(path); string(got) != "old" {
		t.Errorf("content = %q, want the old content", got)
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Errorf("found %d files, want the temporary file removed", len(files))
	}
}
