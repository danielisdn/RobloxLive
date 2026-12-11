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
	return getRange(ctx, u, 0)
}

// getRange: from > 0 thì xin tải tiếp từ byte from (chấp nhận 206 hoặc 200).
func getRange(ctx context.Context, u string, from int64) (*http.Response, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("User-Agent", userAgent)
	if from > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", from))
	}
	r, err := (&http.Client{}).Do(req) // tải file lớn: không đặt timeout tổng, dùng ctx
	if err != nil {
		return nil, err
	}
	if r.StatusCode != 200 && r.StatusCode != 206 {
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
	h := sha256.New()
	total := info.Size
	var done int64
	buf := make([]byte, 256*1024)
	last := time.Time{}
	fail := func(err error) (string, error) {
		f.Close()
		os.Remove(newPath)
		return "", err
	}

	// Mạng chập chờn: đứt thì tải tiếp từ byte đã có (HTTP Range), tối đa 8 lần.
	const maxTries = 8
	for try := 1; ; try++ {
		// Treo quá 30 giây không nhận byte nào = coi như đứt, tải tiếp.
		actx, acancel := context.WithCancel(ctx)
		idle := time.AfterFunc(30*time.Second, acancel)
		r, err := getRange(actx, info.exeURL, done)
		if err == nil && done > 0 && r.StatusCode == 200 {
			// Máy chủ không hỗ trợ tải tiếp: làm lại từ đầu.
			done = 0
			h.Reset()
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				r.Body.Close()
				return fail(err)
			}
			f.Truncate(0)
		}
		if err == nil {
			if total <= 0 && r.ContentLength > 0 {
				total = done + r.ContentLength
			}
			for {
				n, rerr := r.Body.Read(buf)
				idle.Reset(30 * time.Second)
				if n > 0 {
					if _, werr := f.Write(buf[:n]); werr != nil {
						r.Body.Close()
						return fail(werr)
					}
					h.Write(buf[:n])
					done += int64(n)
					if progress != nil && time.Since(last) > 200*time.Millisecond {
						progress(done, total)
						last = time.Now()
					}
				}
				if rerr != nil {
					if rerr != io.EOF {
						err = rerr
					}
					break
				}
			}
			r.Body.Close()
		}
		idle.Stop()
		acancel()
		if err == nil && (total <= 0 || done >= total) {
			break
		}
		if err == nil {
			err = fmt.Errorf("mới nhận %d/%d byte", done, total)
		}
		if ctx.Err() != nil {
			return fail(ctx.Err())
		}
		if try >= maxTries {
			return fail(fmt.Errorf("tải bị gián đoạn nhiều lần, thử lại sau: %w", err))
		}
		select {
		case <-ctx.Done():
			return fail(ctx.Err())
		case <-time.After(time.Duration(try*2) * time.Second):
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
	return relaunchLater(self)
}

// relaunchLater mở lại exe sau ~2 giây qua cmd. Phải tự ghép dòng lệnh (CmdLine):
// cách Go tự thêm \" vào tham số thì cmd.exe không hiểu.
func relaunchLater(exe string) error {
	c := exec.Command("cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
		CmdLine:       `cmd.exe /S /C "ping -n 3 127.0.0.1 >nul & start "" "` + exe + `""`,
	}
	return c.Start()
}

// Cleanup xoá file còn sót của lần cập nhật trước (gọi lúc app khởi động).
func Cleanup() {
	if self, err := os.Executable(); err == nil {
		os.Remove(self + ".old")
		os.Remove(self + ".new")
	}
}
