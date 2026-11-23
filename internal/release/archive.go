// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// FileEntry is one regular file to place in an archive.
type FileEntry struct {
	Path string
	Mode fs.FileMode
	Data []byte
}

// ArchiveEntry describes a regular file or directory read back from an archive.
type ArchiveEntry struct {
	Path   string `json:"path"`
	Mode   string `json:"mode"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
	Dir    bool   `json:"dir,omitempty"`
}

// SHA256Hex returns the lowercase hex digest of b.
func SHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// SafeArchivePath accepts only clean, relative, slash-separated paths with no
// parent traversal, so extraction cannot escape its destination.
func SafeArchivePath(p string) error {
	switch {
	case p == "" || p == ".":
		return errors.New("empty archive path")
	case strings.HasPrefix(p, "/"):
		return fmt.Errorf("absolute archive path %q", p)
	case strings.ContainsAny(p, "\\\x00"):
		return fmt.Errorf("archive path %q contains a backslash or NUL", p)
	case path.Clean(p) != p:
		return fmt.Errorf("archive path %q is not clean", p)
	case p == ".." || strings.HasPrefix(p, "../"):
		return fmt.Errorf("archive path %q escapes the destination", p)
	}
	return nil
}

// WriteTarGz writes a deterministic archive: sorted entries, explicit parent
// directories, fixed mtime and root ownership, and a gzip header without a
// name or timestamp.
func WriteTarGz(w io.Writer, files []FileEntry, mtime time.Time) error {
	dirs := map[string]bool{}
	seen := map[string]bool{}
	for _, f := range files {
		if err := SafeArchivePath(f.Path); err != nil {
			return err
		}
		if seen[f.Path] {
			return fmt.Errorf("duplicate archive path %q", f.Path)
		}
		seen[f.Path] = true
		for d := path.Dir(f.Path); d != "."; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	type item struct {
		path string
		file *FileEntry
	}
	var items []item
	for d := range dirs {
		if seen[d] {
			return fmt.Errorf("archive path %q is both a file and a directory", d)
		}
		items = append(items, item{path: d + "/"})
	}
	for i := range files {
		items = append(items, item{path: files[i].Path, file: &files[i]})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].path < items[j].path })

	gz, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(gz)
	mtime = mtime.UTC().Truncate(time.Second)
	for _, it := range items {
		hdr := &tar.Header{Name: it.path, ModTime: mtime, Format: tar.FormatUSTAR, Uname: "root", Gname: "wheel"}
		if it.file == nil {
			hdr.Typeflag, hdr.Mode = tar.TypeDir, 0o755
		} else {
			hdr.Typeflag, hdr.Mode, hdr.Size = tar.TypeReg, int64(it.file.Mode.Perm()), int64(len(it.file.Data))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if it.file != nil {
			if _, err := tw.Write(it.file.Data); err != nil {
				return err
			}
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// ReadTarGz lists an archive, refusing unsafe paths and anything other than
// regular files and directories (no links or devices).
func ReadTarGz(r io.Reader) ([]ArchiveEntry, map[string][]byte, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, nil, fmt.Errorf("not a gzip archive: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var entries []ArchiveEntry
	data := map[string][]byte{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("read archive: %w", err)
		}
		name := strings.TrimSuffix(hdr.Name, "/")
		if err := SafeArchivePath(name); err != nil {
			return nil, nil, err
		}
		mode := fmt.Sprintf("%04o", hdr.Mode&0o7777)
		switch hdr.Typeflag {
		case tar.TypeDir:
			entries = append(entries, ArchiveEntry{Path: name, Mode: mode, Dir: true})
		case tar.TypeReg:
			b, err := io.ReadAll(tr)
			if err != nil {
				return nil, nil, err
			}
			if _, dup := data[name]; dup {
				return nil, nil, fmt.Errorf("duplicate archive entry %q", name)
			}
			data[name] = b
			entries = append(entries, ArchiveEntry{Path: name, Mode: mode, Size: int64(len(b)), SHA256: SHA256Hex(b)})
		default:
			return nil, nil, fmt.Errorf("archive entry %q has unsupported type %q", name, hdr.Typeflag)
		}
	}
	return entries, data, nil
}

// ExtractTarGz extracts a validated archive into an empty or new directory.
func ExtractTarGz(r io.Reader, dest string) ([]ArchiveEntry, error) {
	entries, data, err := ReadTarGz(r)
	if err != nil {
		return nil, err
	}
	if existing, err := os.ReadDir(dest); err == nil && len(existing) > 0 {
		return nil, fmt.Errorf("extraction destination %s is not empty", dest)
	}
	for _, e := range entries {
		target := filepath.Join(dest, filepath.FromSlash(e.Path))
		if e.Dir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return nil, err
			}
			continue
		}
		var mode uint32
		fmt.Sscanf(e.Mode, "%o", &mode)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, data[e.Path], fs.FileMode(mode)); err != nil {
			return nil, err
		}
		if err := os.Chmod(target, fs.FileMode(mode)); err != nil {
			return nil, err
		}
	}
	return entries, nil
}
