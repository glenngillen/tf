// SPDX-License-Identifier: GPL-3.0-only

package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

var epoch = time.Unix(1_790_000_000, 0)

func TestTarGzIsDeterministicAndRoundTrips(t *testing.T) {
	files := []FileEntry{
		{Path: "d/tf", Mode: 0o755, Data: []byte("bin")},
		{Path: "d/LICENSE", Mode: 0o644, Data: []byte("gpl")},
		{Path: "d/third_party/x/LICENSE", Mode: 0o644, Data: []byte("mit")},
	}
	var a, b bytes.Buffer
	if err := WriteTarGz(&a, files, epoch); err != nil {
		t.Fatal(err)
	}
	reversed := []FileEntry{files[2], files[1], files[0]}
	if err := WriteTarGz(&b, reversed, epoch); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("archive depends on input order")
	}
	entries, data, err := ReadTarGz(bytes.NewReader(a.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, e := range entries {
		paths = append(paths, e.Path+":"+e.Mode)
	}
	want := "d:0755,d/LICENSE:0644,d/tf:0755,d/third_party:0755,d/third_party/x:0755,d/third_party/x/LICENSE:0644"
	if strings.Join(paths, ",") != want {
		t.Fatalf("entries %v", paths)
	}
	if string(data["d/tf"]) != "bin" {
		t.Fatal("data mismatch")
	}

	dest := t.TempDir()
	if _, err := ExtractTarGz(bytes.NewReader(a.Bytes()), dest); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dest, "d", "tf"))
	if err != nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("extracted mode %v %v", st, err)
	}
	if _, err := ExtractTarGz(bytes.NewReader(a.Bytes()), dest); err == nil {
		t.Fatal("extraction into non-empty directory accepted")
	}
}

func TestReadTarGzRejectsUnsafeEntries(t *testing.T) {
	for name, hdr := range map[string]tar.Header{
		"traversal": {Name: "../evil", Typeflag: tar.TypeReg, Mode: 0o644},
		"absolute":  {Name: "/etc/evil", Typeflag: tar.TypeReg, Mode: 0o644},
		"symlink":   {Name: "d/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
	} {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		h := hdr
		_ = tw.WriteHeader(&h)
		_ = tw.Close()
		_ = gz.Close()
		if _, _, err := ReadTarGz(&buf); err == nil {
			t.Errorf("%s entry accepted", name)
		}
	}
	if err := WriteTarGz(&bytes.Buffer{}, []FileEntry{{Path: "a"}, {Path: "a"}}, epoch); err == nil {
		t.Error("duplicate path accepted")
	}
}

func TestPropertiesArchive(t *testing.T) {
	segment := rapid.StringMatching(`[A-Za-z0-9._-]{1,8}`)
	rapid.Check(t, func(t *rapid.T) {
		p := rapid.String().Draw(t, "path")
		if SafeArchivePath(p) == nil {
			joined := filepath.Join("/dest", filepath.FromSlash(p))
			if !strings.HasPrefix(joined, "/dest/") {
				t.Fatalf("safe path %q escapes: %s", p, joined)
			}
		}
	})
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 6).Draw(t, "n")
		seen := map[string]bool{}
		var files []FileEntry
		for i := 0; i < n; i++ {
			p := "root/" + segment.Draw(t, "seg")
			if seen[p] || SafeArchivePath(p) != nil {
				continue
			}
			seen[p] = true
			files = append(files, FileEntry{Path: p, Mode: 0o644, Data: rapid.SliceOf(rapid.Byte()).Draw(t, "data")})
		}
		if len(files) == 0 {
			return
		}
		var buf bytes.Buffer
		if err := WriteTarGz(&buf, files, epoch); err != nil {
			t.Fatal(err)
		}
		_, data, err := ReadTarGz(&buf)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if !bytes.Equal(data[f.Path], f.Data) {
				t.Fatalf("roundtrip mismatch for %s", f.Path)
			}
		}
	})
}
