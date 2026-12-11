// Package update kiểm tra bản mới trên GitHub Releases và tự thay file exe.
//
// Bản phát hành phải có 2 file: RobloxLive.exe và RobloxLive.exe.sha256
// (scripts/publish-release.ps1 tạo sẵn). Không có file .sha256 thì không cập nhật.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	Repo      = "danielisdn/RobloxLive"
	exeAsset  = "RobloxLive.exe"
	shaAsset  = "RobloxLive.exe.sha256"
	userAgent = "RobloxLive-updater"
)

type Info struct {
	Version string `json:"version"` // vd 0.2.0
	Notes   string `json:"notes"`   // nội dung bản phát hành
	PageURL string `json:"pageUrl"` // trang Release trên GitHub
	Size    int64  `json:"size"`    // byte
	exeURL  string
	shaURL  string
}

// Check trả về bản mới hơn current, hoặc nil nếu đang là bản mới nhất.
func Check(ctx context.Context, current string) (*Info, error) {
	var rel struct {
		TagName    string `json:"tag_name"`
		Body       string `json:"body"`
		HTMLURL    string `json:"html_url"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/"+Repo+"/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgent)
	r, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("không kết nối được GitHub: %w", err)
	}
	defer r.Body.Close()
	if r.StatusCode == 404 {
		return nil, nil // chưa có bản phát hành nào
	}
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub trả HTTP %d", r.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&rel); err != nil {
		return nil, err
	}
	if rel.Draft || rel.Prerelease || !Newer(rel.TagName, current) {
		return nil, nil
	}
	info := &Info{Version: strings.TrimPrefix(rel.TagName, "v"), Notes: rel.Body, PageURL: rel.HTMLURL}
	for _, a := range rel.Assets {
		switch a.Name {
		case exeAsset:
			info.exeURL, info.Size = a.URL, a.Size
		case shaAsset:
			info.shaURL = a.URL
		}
	}
	if info.exeURL == "" || info.shaURL == "" {
		return nil, nil // bản phát hành chưa đủ file, coi như chưa có
	}
	for _, u := range []string{info.exeURL, info.shaURL} {
		if !trustedURL(u) {
			return nil, fmt.Errorf("địa chỉ tải lạ: %s", u)
		}
	}
	return info, nil
}

// trustedURL: chỉ tải từ trang Release của đúng repo.
func trustedURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "github.com" &&
		strings.HasPrefix(u.Path, "/"+Repo+"/releases/download/")
}

// Newer: tag (vd "v0.2.0") có mới hơn current ("0.1.0") không. current "dev" = không bao giờ.
func Newer(tag, current string) bool {
	a, ok1 := parse(tag)
	b, ok2 := parse(current)
	if !ok1 || !ok2 {
		return false
	}
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func parse(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func get(ctx context.Context, u string) (*http.Response, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("User-Agent", userAgent)
	r, err := (&http.Client{}).Do(req) // tải file lớn: không đặt timeout tổng, dùng ctx
	if err != nil {
		return nil, err
	}
	if r.StatusCode != 200 {
		r.Body.Close()
		return nil, fmt.Errorf("HTTP %d", r.StatusCode)
	}
	return r, nil
}

// Download tải exe mới về cạnh exe đang chạy (*.new) và kiểm SHA256. Trả đường dẫn file mới.
func Download(ctx context.Context, info *Info, progress func(done, total int64)) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	// Checksum trước.
	r, err := get(ctx, info.shaURL)
	if err != nil {
		return "", fmt.Errorf("tải mã kiểm tra: %w", err)
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
	r.Body.Close()
	fields := strings.Fields(string(raw))
	if len(fields) == 0 || len(fields[0]) != 64 {
		return "", errors.New("file mã kiểm tra không hợp lệ")
	}
	want := strings.ToLower(fields[0])

	newPath := self + ".new"
	f, err := os.Create(newPath)
	if err != nil {
		return "", fmt.Errorf("không ghi được vào thư mục app (thử chuyển app ra Desktop hoặc chạy quyền admin): %w", err)
	}
	r, err = get(ctx, info.exeURL)
	if err != nil {
		f.Close()
		os.Remove(newPath)
		return "", fmt.Errorf("tải bản mới: %w", err)
	}
	defer r.Body.Close()
	h := sha256.New()
	total := r.ContentLength
	if total <= 0 {
		total = info.Size
	}
	var done int64
	buf := make([]byte, 256*1024)
	last := time.Time{}
	for {
		n, rerr := r.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				f.Close()
				os.Remove(newPath)
				return "", err
			}
			h.Write(buf[:n])
			done += int64(n)
			if progress != nil && time.Since(last) > 200*time.Millisecond {
				progress(done, total)
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(newPath)
			return "", fmt.Errorf("tải bị gián đoạn: %w", rerr)
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(newPath)
		return "", err
	}
	if progress != nil {
		progress(done, total)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		os.Remove(newPath)
		return "", errors.New("file tải về không khớp mã kiểm tra, đã huỷ cập nhật")
	}
	return newPath, nil
}

// Install thay exe đang chạy bằng bản mới rồi hẹn mở lại app sau khi app này thoát.
// Windows cho đổi tên file exe đang chạy, nên: exe → exe.old, exe.new → exe.
func Install(newPath string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	old := self + ".old"
	os.Remove(old)
	if err := os.Rename(self, old); err != nil {
		return fmt.Errorf("không thay được file app: %w", err)
	}
	if err := os.Rename(newPath, self); err != nil {
		os.Rename(old, self) // trả lại như cũ
		return fmt.Errorf("không thay được file app: %w", err)
	}
	// App chỉ cho chạy 1 bản cùng lúc, nên đợi 2 giây cho bản này thoát rồi mới mở bản mới.
	c := exec.Command("cmd", "/C", "ping -n 3 127.0.0.1 >nul & start \"\" \""+self+"\"")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c.Start()
}

// Cleanup xoá file còn sót của lần cập nhật trước (gọi lúc app khởi động).
func Cleanup() {
	if self, err := os.Executable(); err == nil {
		os.Remove(self + ".old")
		os.Remove(self + ".new")
	}
}
