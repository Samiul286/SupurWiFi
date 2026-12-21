package updater

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeTarGz(t *testing.T, path string, entries []struct {
	name     string
	typeflag byte
	body     string
	link     string
}) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{
			Name:     e.name,
			Typeflag: e.typeflag,
			Mode:     0o755,
			Linkname: e.link,
		}
		if e.typeflag == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if e.typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCheckFreeSpaceRequires64MiB(t *testing.T) {
	if MinFreeBytes != 64*1024*1024 {
		t.Fatalf("MinFreeBytes=%d, want 67108864", MinFreeBytes)
	}
	// 63 MiB -> rejected.
	err := checkFreeSpaceWith("/tmp", func(string) (int64, error) { return 63 * 1024 * 1024, nil })
	if err == nil || !strings.Contains(err.Error(), "64 MiB") {
		t.Fatalf("expected 64 MiB error for 63 MiB free, got %v", err)
	}
	// Exactly 64 MiB -> accepted.
	if err := checkFreeSpaceWith("/tmp", func(string) (int64, error) { return 64 * 1024 * 1024, nil }); err != nil {
		t.Fatalf("expected 64 MiB free to pass, got %v", err)
	}
}

func TestStageAndInstallIdenticalMulticallCopyCreatesSymlink(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "superwifi-linux-x86_64.tar.gz")
	payload := "multicall-superwifid-binary-bytes"
	makeTarGz(t, archive, []struct {
		name     string
		typeflag byte
		body     string
		link     string
	}{
		{"superwifi/bin/superwifid", tar.TypeReg, payload, ""},
		{"superwifi/bin/sw", tar.TypeReg, payload, ""},
	})

	// Low free space fails before extraction/install.
	targetLow := filepath.Join(dir, "bin-low")
	_, err := stageAndInstallWith(archive, dir, targetLow, func(string) (int64, error) { return 32 * 1024 * 1024, nil })
	if err == nil {
		t.Fatal("expected failure when free space < 64 MiB")
	}

	// Sufficient free space installs superwifid and symlinks sw -> superwifid.
	target := filepath.Join(dir, "bin")
	symlinked, err := stageAndInstallWith(archive, dir, target, func(string) (int64, error) { return 128 * 1024 * 1024, nil })
	if err != nil {
		t.Fatalf("stageAndInstallWith failed: %v", err)
	}
	if !symlinked {
		t.Fatal("expected identical multicall copy to install as sw -> superwifid symlink")
	}
	fi, err := os.Lstat(filepath.Join(target, "sw"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected sw to be symlink, got mode %v", fi.Mode())
	}
	linkTarget, err := os.Readlink(filepath.Join(target, "sw"))
	if err != nil || linkTarget != "superwifid" {
		t.Fatalf("expected symlink target superwifid, got %q err=%v", linkTarget, err)
	}
}

func TestInstallDistinctStandaloneSWCopiesRegularFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "pkg-bin")
	dst := filepath.Join(dir, "dst-bin")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "superwifid"), []byte("daemon-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sw"), []byte("standalone-cli-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinked, err := InstallBinaries(src, dst)
	if err != nil {
		t.Fatal(err)
	}
	if symlinked {
		t.Fatal("expected distinct standalone sw binary to remain a regular file")
	}
	fi, err := os.Lstat(filepath.Join(dst, "sw"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		t.Fatal("expected regular file, got symlink")
	}
}

func TestVerifySHA256Sums(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "superwifi-linux-x86_64.tar.gz")
	data := []byte("archive-data")
	if err := os.WriteFile(archive, data, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	sumsFile := filepath.Join(dir, "SHA256SUMS")
	if err := os.WriteFile(sumsFile, []byte(hex.EncodeToString(sum[:])+"  superwifi-linux-x86_64.tar.gz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifySHA256Sums(archive, sumsFile); err != nil {
		t.Fatalf("expected valid checksum, got %v", err)
	}
	if err := os.WriteFile(sumsFile, []byte(strings.Repeat("0", 64)+"  superwifi-linux-x86_64.tar.gz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifySHA256Sums(archive, sumsFile); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
}

func TestExtractArchiveRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "evil.tar.gz")
	makeTarGz(t, archive, []struct {
		name     string
		typeflag byte
		body     string
		link     string
	}{
		{"../escape", tar.TypeReg, "bad", ""},
	})
	if err := ExtractArchive(archive, filepath.Join(dir, "out")); err == nil {
		t.Fatal("expected path traversal rejection")
	}
}

func TestStageAndInstallCanonicalSymlinkArchive(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "superwifi-linux-x86_64.tar.gz")
	payload := "uncompressed-multicall-superwifid-elf"
	makeTarGz(t, archive, []struct {
		name     string
		typeflag byte
		body     string
		link     string
	}{
		{"superwifi/bin/superwifid", tar.TypeReg, payload, ""},
		{"superwifi/bin/sw", tar.TypeSymlink, "", "superwifid"},
	})

	target := filepath.Join(dir, "bin")
	symlinked, err := stageAndInstallWith(archive, dir, target, func(string) (int64, error) { return 64 * 1024 * 1024, nil })
	if err != nil {
		t.Fatalf("stageAndInstallWith failed: %v", err)
	}
	if !symlinked {
		t.Fatal("expected canonical symlink archive to install sw -> superwifid")
	}
	gotBin, err := os.ReadFile(filepath.Join(target, "superwifid"))
	if err != nil || string(gotBin) != payload {
		t.Fatalf("installed superwifid mismatch: got %q err=%v", string(gotBin), err)
	}
	fi, err := os.Lstat(filepath.Join(target, "sw"))
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected sw symlink, got fi=%v err=%v", fi, err)
	}
	linkTarget, err := os.Readlink(filepath.Join(target, "sw"))
	if err != nil || linkTarget != "superwifid" {
		t.Fatalf("expected symlink target superwifid, got %q err=%v", linkTarget, err)
	}
}
