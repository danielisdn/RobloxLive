package capture

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// ffmpegGz là ffmpeg.exe nén gzip, chỉ có trong bản build -tags bundle (xem bundle_on.go).
var ffmpegGz []byte

var (
	bundleOnce sync.Once
	bundlePath string
	bundleErr  error
)

// bundled bung ffmpeg nhúng sẵn ra %LOCALAPPDATA%\RobloxLive\ffmpeg-<hash>.exe (1 lần).
// Trả "" nếu bản build không nhúng ffmpeg.
func bundled() (string, error) {
	if len(ffmpegGz) == 0 {
		return "", nil
	}
	bundleOnce.Do(func() { bundlePath, bundleErr = extract() })
	return bundlePath, bundleErr
}

func extract() (string, error) {
	sum := sha256.Sum256(ffmpegGz)
	base, err := os.UserCacheDir() // %LOCALAPPDATA%
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "RobloxLive")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, "ffmpeg-"+hex.EncodeToString(sum[:6])+".exe")
	if st, err := os.Stat(dst); err == nil && st.Size() > 0 {
		return dst, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(ffmpegGz))
	if err != nil {
		return "", fmt.Errorf("ffmpeg nhúng bị hỏng: %w", err)
	}
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, zr); err != nil {
		f.Close()
		os.Remove(tmp)
		return "", fmt.Errorf("bung ffmpeg: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return "", err
	}
	// Dọn bản cũ của các phiên bản app trước.
	if old, _ := filepath.Glob(filepath.Join(dir, "ffmpeg-*.exe")); len(old) > 1 {
		for _, o := range old {
			if o != dst {
				os.Remove(o)
			}
		}
	}
	return dst, nil
}
