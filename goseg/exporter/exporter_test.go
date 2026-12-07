package exporter

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveReportsProgressWithinFile(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "zod"), 0700); err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte("pier data"), 100000)
	if err := os.WriteFile(filepath.Join(root, "zod", "data.mdb"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "zod", "conn.sock"), nil, 0600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	var updates []int
	if err := writeArchive(&out, root, func(n int) { updates = append(updates, n) }); err != nil {
		t.Fatal(err)
	}
	if len(updates) < 2 || updates[0] >= updates[len(updates)-1] {
		t.Fatalf("progress: %v", updates)
	}
	reader, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.File) != 1 || reader.File[0].Name != "zod/data.mdb" {
		t.Fatal("unexpected archive entries", reader.File)
	}
	f, err := reader.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := io.ReadAll(f)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("archive contents differ", err)
	}
}

func TestDownloadRequiresSession(t *testing.T) {
	w := httptest.NewRecorder()
	ExportHandler(w, httptest.NewRequest(http.MethodPost, "/export/zod", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("got status %d", w.Code)
	}
}

func TestPreparedDownloadsAreIndependent(t *testing.T) {
	const name = "test-ship"
	payload := []byte("prepared archive contents")
	file, err := os.CreateTemp(t.TempDir(), "archive-*.zip")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Write(payload); err != nil {
		t.Fatal(err)
	}
	archives[name] = &archive{file: file, size: int64(len(payload))}
	defer delete(archives, name)
	for i := range 2 {
		w := httptest.NewRecorder()
		serveArchive(w, httptest.NewRequest(http.MethodPost, "/export/"+name, nil), name)
		if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), payload) || w.Header().Get("Content-Disposition") != "attachment; filename=test-ship.zip" {
			t.Fatalf("download %d: status %d, headers %v, content %q", i, w.Code, w.Header(), w.Body.Bytes())
		}
	}
}
