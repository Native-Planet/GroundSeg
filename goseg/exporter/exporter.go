package exporter

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"groundseg/auth"
	"groundseg/config"
	"groundseg/defaults"
	"groundseg/docker"
	"groundseg/structs"

	"github.com/gorilla/mux"
)

type archive struct {
	file    *os.File
	size    int64
	readers sync.WaitGroup
}

var (
	mu       sync.Mutex
	archives = make(map[string]*archive)
)

func ReportReady(container string, state func(string)) bool {
	mu.Lock()
	defer mu.Unlock()
	if archives[container] == nil {
		return false
	}
	state("ready")
	return true
}

// Prepare keeps the finished ZIP available for repeated native browser downloads.
func Prepare(container string, progress func(int), expired func()) error {
	volume := container
	if docker.IsObjectStoreContainerName(container) {
		volume = docker.GetMinIODataVolumeName(container)
	}
	root := filepath.Join(defaults.DockerData("volumes"), volume, "_data")
	if !docker.IsObjectStoreContainerName(container) {
		if custom, ok := config.UrbitConf(container).CustomPierLocation.(string); ok && custom != "" {
			root = custom
		}
	}

	file, err := os.CreateTemp(config.GetStoragePath("export"), "export-*.zip")
	if err != nil {
		return err
	}
	// Linux retains the open file for downloads and releases its disk space on process exit.
	if err := os.Remove(file.Name()); err != nil {
		file.Close()
		return err
	}
	if err := writeArchive(file, root, progress); err != nil {
		file.Close()
		return err
	}
	size, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		file.Close()
		return err
	}
	a := &archive{file: file, size: size}
	mu.Lock()
	archives[container] = a
	mu.Unlock()
	time.AfterFunc(time.Hour, func() {
		mu.Lock()
		delete(archives, container)
		expired()
		mu.Unlock()
		a.readers.Wait()
		file.Close()
	})
	return nil
}

type byteProgress struct {
	total, copied int64
	percent       int
	report        func(int)
}

func (p *byteProgress) Write(b []byte) (int, error) {
	p.copied += int64(len(b))
	if p.total > 0 {
		percent := min(99, int(100*float64(p.copied)/float64(p.total)))
		if percent > p.percent {
			p.percent = percent
			p.report(percent)
		}
	}
	return len(b), nil
}

func writeArchive(out io.Writer, root string, report func(int)) error {
	source, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer source.Close()
	progress := &byteProgress{report: report}
	walkFiles := func(visit func(string, os.FileInfo) error) error {
		return fs.WalkDir(source.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || entry.Name() == "conn.sock" || entry.Type()&os.ModeSocket != 0 {
				return nil
			}
			info, err := source.Stat(name)
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("cannot archive %s (%s)", name, info.Mode())
			}
			return visit(name, info)
		})
	}
	if err := walkFiles(func(_ string, info os.FileInfo) error {
		progress.total += info.Size()
		return nil
	}); err != nil {
		return err
	}

	zipper := zip.NewWriter(out)
	err = walkFiles(func(name string, _ os.FileInfo) error {
		src, err := source.Open(name)
		if err != nil {
			return err
		}
		defer src.Close()
		dst, err := zipper.Create(name)
		if err != nil {
			return err
		}
		_, err = io.Copy(dst, io.TeeReader(src, progress))
		return err
	})
	if err != nil {
		return err
	}
	return zipper.Close()
}

func ExportHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "Use POST to download an export", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid download request", http.StatusBadRequest)
		return
	}
	token := structs.WsTokenStruct{ID: r.PostForm.Get("id"), Token: r.PostForm.Get("token")}
	if _, _, authorized := auth.CheckStreamToken(token, r); !authorized {
		http.Error(w, "Sign in to GroundSeg to download this export", http.StatusUnauthorized)
		return
	}
	serveArchive(w, r, mux.Vars(r)["container"])
}

func serveArchive(w http.ResponseWriter, r *http.Request, container string) {
	mu.Lock()
	a := archives[container]
	if a != nil {
		a.readers.Add(1)
	}
	mu.Unlock()
	if a == nil {
		http.Error(w, "Export unavailable. Prepare a new archive in GroundSeg.", http.StatusGone)
		return
	}
	defer a.readers.Done()
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": container + ".zip"}))
	w.Header().Set("Content-Type", "application/zip")
	http.ServeContent(w, r, container+".zip", time.Time{}, io.NewSectionReader(a.file, 0, a.size))
}
