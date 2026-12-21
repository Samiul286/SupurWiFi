// Package updater stages and installs SuperWiFi release archives safely.
package updater

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// MinFreeBytes is the minimum free space required in the staging directory
// before downloading or extracting a release archive.
const MinFreeBytes int64 = 64 * 1024 * 1024 // 64 MiB

// CheckFreeSpace ensures dir has at least MinFreeBytes available.
func CheckFreeSpace(dir string) error {
	return checkFreeSpaceWith(dir, freeBytesAt)
}

func checkFreeSpaceWith(dir string, statFn func(string) (int64, error)) error {
	if statFn == nil {
		return errors.New("missing free-space check function")
	}
	avail, err := statFn(dir)
	if err != nil {
		return fmt.Errorf("check free space in %s: %w", dir, err)
	}
	if avail < MinFreeBytes {
		return fmt.Errorf("insufficient free space in %s: %d MiB free, at least %d MiB required",
			dir, avail/(1024*1024), MinFreeBytes/(1024*1024))
	}
	return nil
}

// VerifySHA256Sums verifies archivePath against a SHA256SUMS manifest file.
func VerifySHA256Sums(archivePath, sumsPath string) error {
	wantName := filepath.Base(archivePath)
	f, err := os.Open(sumsPath)
	if err != nil {
		return err
	}
	defer f.Close()
	var expected string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == wantName || filepath.Base(name) == wantName {
			expected = strings.ToLower(fields[0])
			break
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if expected == "" {
		return fmt.Errorf("checksum entry for %s not found in SHA256SUMS", wantName)
	}
	actual, err := fileSHA256(archivePath)
	if err != nil {
		return err
	}
	if actual != expected {
		return fmt.Errorf("checksum mismatch for %s: got %s want %s", wantName, actual, expected)
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// filesIdentical reports whether two regular files have identical contents.
func filesIdentical(a, b string) (bool, error) {
	fiA, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	fiB, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	if fiA.Size() != fiB.Size() {
		return false, nil
	}
	hashA, err := fileSHA256(a)
	if err != nil {
		return false, err
	}
	hashB, err := fileSHA256(b)
	if err != nil {
		return false, err
	}
	return hashA == hashB, nil
}

// ExtractArchive safely extracts a .tar.gz release archive into destDir.
func ExtractArchive(archivePath, destDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	cleanDest := filepath.Clean(destDir)
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(hdr.Name)
		if name == "." || name == "" {
			continue
		}
		if filepath.IsAbs(name) || strings.HasPrefix(name, "..") {
			return fmt.Errorf("unsafe archive path: %s", hdr.Name)
		}
		target := filepath.Join(cleanDest, name)
		if target != cleanDest && !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
			return fmt.Errorf("archive path escapes destination: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if filepath.IsAbs(hdr.Linkname) {
				return fmt.Errorf("unsafe absolute symlink target: %s -> %s", hdr.Name, hdr.Linkname)
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(target), hdr.Linkname))
			if resolved != cleanDest && !strings.HasPrefix(resolved, cleanDest+string(os.PathSeparator)) {
				return fmt.Errorf("symlink escapes destination: %s -> %s", hdr.Name, hdr.Linkname)
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		}
	}
	return nil
}

// InstallBinaries installs superwifid and sw from pkgBinDir into targetBinDir.
// When sw is a symlink to superwifid or a byte-identical multicall copy, it
// installs the normal sw -> superwifid symlink instead of a duplicate binary.
func InstallBinaries(pkgBinDir, targetBinDir string) (symlinked bool, err error) {
	srcDaemon := filepath.Join(pkgBinDir, "superwifid")
	srcSW := filepath.Join(pkgBinDir, "sw")
	if _, err := os.Stat(srcDaemon); err != nil {
		return false, fmt.Errorf("release missing superwifid: %w", err)
	}
	if err := os.MkdirAll(targetBinDir, 0o755); err != nil {
		return false, err
	}
	if err := copyFileAtomic(srcDaemon, filepath.Join(targetBinDir, "superwifid"), 0o755); err != nil {
		return false, err
	}

	useSymlink := false
	swInfo, err := os.Lstat(srcSW)
	if err != nil {
		return false, fmt.Errorf("release missing sw: %w", err)
	}
	if swInfo.Mode()&os.ModeSymlink != 0 {
		linkTarget, err := os.Readlink(srcSW)
		if err != nil {
			return false, err
		}
		if filepath.Base(linkTarget) == "superwifid" {
			useSymlink = true
		}
	} else {
		same, err := filesIdentical(srcDaemon, srcSW)
		if err != nil {
			return false, err
		}
		useSymlink = same
	}

	dstSW := filepath.Join(targetBinDir, "sw")
	if useSymlink {
		tmpLink := dstSW + ".new"
		_ = os.Remove(tmpLink)
		if err := os.Symlink("superwifid", tmpLink); err != nil {
			return false, err
		}
		if err := os.Rename(tmpLink, dstSW); err != nil {
			_ = os.Remove(tmpLink)
			return false, err
		}
		return true, nil
	}
	if err := copyFileAtomic(srcSW, dstSW, 0o755); err != nil {
		return false, err
	}
	return false, nil
}

// StageAndInstall checks staging free space (>= 64 MiB), extracts archivePath
// into a temporary directory under stagingDir, and installs the binaries into
// targetBinDir.
func StageAndInstall(archivePath, stagingDir, targetBinDir string) (symlinked bool, err error) {
	return stageAndInstallWith(archivePath, stagingDir, targetBinDir, freeBytesAt)
}

func stageAndInstallWith(archivePath, stagingDir, targetBinDir string, statFn func(string) (int64, error)) (bool, error) {
	if err := checkFreeSpaceWith(stagingDir, statFn); err != nil {
		return false, err
	}
	work, err := os.MkdirTemp(stagingDir, "sw-stage-*")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(work)

	if err := ExtractArchive(archivePath, work); err != nil {
		return false, err
	}
	binDir := filepath.Join(work, "superwifi", "bin")
	if _, err := os.Stat(binDir); err != nil {
		binDir = filepath.Join(work, "bin")
	}
	return InstallBinaries(binDir, targetBinDir)
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	ok = true
	return nil
}

// ArchName maps Go's GOARCH to SuperWiFi release archive architecture names.
func ArchName(goarch string) (string, error) {
	switch goarch {
	case "amd64":
		return "x86_64", nil
	case "arm64":
		return "arm64", nil
	case "arm":
		return "armv7", nil
	default:
		return "", fmt.Errorf("unsupported architecture: %s", goarch)
	}
}
