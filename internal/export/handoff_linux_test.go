package export

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// Stop the actual writer after a partial write without running defers.
type crashWriter struct{ io.Writer }

func (w crashWriter) Write(p []byte) (int, error) {
	if n, err := w.Writer.Write(p[:3]); n == 3 && err == nil {
		os.Exit(83)
	}
	return 0, io.ErrShortWrite
}

// SE-AC-12. No age-based pruning or ownership assumptions are safe in a
// shared directory. An anonymous transfer needs no crash recovery at all.
func TestScheduledDirectoryAbruptExit(t *testing.T) {
	const env = "SIGNALS_TEST_CRASH_DIR"
	newExporter := func(dest string) *ScheduledExporter {
		fw := &fakeWriter{targetIDs: []int64{1}, payload: []byte("complete archive")}
		return NewScheduledExporter(fw, dest, "unit", nil, nil)
	}
	if path := os.Getenv(env); path != "" {
		se := newExporter(path)
		se.wrapHandoff = func(w io.Writer) io.Writer { return crashWriter{w} }
		_, err := se.ExportLatest(t.Context())
		t.Fatalf("expected interrupted writer, got %v", err)
	}

	dest := t.TempDir()
	fd, err := unix.Open(dest, unix.O_TMPFILE|unix.O_WRONLY|unix.O_CLOEXEC, 0600)
	if errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.EISDIR) {
		t.Skip("test filesystem lacks anonymous temporary files")
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Close(fd); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(dest, ".unit-t1-20261215T000000.000000000Z.zip-123.tmp")
	if err := os.WriteFile(foreign, []byte("active"), 0600); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestScheduledDirectoryAbruptExit$")
		cmd.Env = append(os.Environ(), env+"="+dest)
		output, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 83 {
			t.Fatalf("expected mid-transfer exit, got %v: %s", err, output)
		}
	}
	paths, err := newExporter(dest).ExportLatest(t.Context())
	if err != nil || len(paths) != 1 {
		t.Fatalf("recovery paths=%v err=%v", paths, err)
	}
	for name, want := range map[string]string{foreign: "active", paths[0]: "complete archive"} {
		if b, err := os.ReadFile(name); err != nil || string(b) != want {
			t.Fatalf("read %s: got %q err=%v", name, b, err)
		}
	}
	if entries, err := os.ReadDir(dest); err != nil || len(entries) != 2 {
		t.Fatalf("temporary files survived abrupt exits: %v err=%v", entries, err)
	}
}
