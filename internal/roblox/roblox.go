// Package roblox mở game Roblox theo placeId và theo dõi tiến trình game.
package roblox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const PlayerExe = "RobloxPlayerBeta.exe"

var placeRe = []*regexp.Regexp{
	regexp.MustCompile(`roblox\.com/(?:[a-z]{2}(?:-[a-z]{2})?/)?games/(\d+)`),
	regexp.MustCompile(`[?&]placeId=(\d+)`),
	regexp.MustCompile(`^\s*(\d{3,})\s*$`),
}

// ParsePlaceID nhận link game Roblox (hoặc số placeId) và trả placeId.
func ParsePlaceID(s string) (string, error) {
	for _, re := range placeRe {
		if m := re.FindStringSubmatch(s); m != nil {
			return m[1], nil
		}
	}
	return "", errors.New("link game không hợp lệ (cần dạng roblox.com/games/<số>/...)")
}

// GameName tra tên game qua API công khai của Roblox.
func GameName(ctx context.Context, placeID string) (string, error) {
	var u struct {
		UniverseID int64 `json:"universeId"`
	}
	if err := getJSON(ctx, "https://apis.roblox.com/universes/v1/places/"+placeID+"/universe", &u); err != nil {
		return "", err
	}
	if u.UniverseID == 0 {
		return "", errors.New("không tìm thấy game")
	}
	var g struct {
		Data []struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := getJSON(ctx, fmt.Sprintf("https://games.roblox.com/v1/games?universeIds=%d", u.UniverseID), &g); err != nil {
		return "", err
	}
	if len(g.Data) == 0 || strings.HasPrefix(g.Data[0].Name, "[") {
		return "", errors.New("không tìm thấy tên game")
	}
	return g.Data[0].Name, nil
}

var slugRe = regexp.MustCompile(`/games/\d+/([^/?#]+)`)

// NameFromURL lấy tên game từ đoạn chữ trong link (roblox.com/games/123/Blox-Fruits → Blox Fruits).
func NameFromURL(u string) string {
	m := slugRe.FindStringSubmatch(u)
	if m == nil {
		return ""
	}
	return strings.ReplaceAll(m[1], "-", " ")
}

func getJSON(ctx context.Context, url string, v any) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	c := &http.Client{Timeout: 10 * time.Second}
	r, err := c.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", r.StatusCode)
	}
	return json.NewDecoder(r.Body).Decode(v)
}

// Launch mở game. launcher rỗng = để Windows mở link roblox:// (Roblox hoặc Bloxstrap).
func Launch(placeID, launcher string) error {
	uri := "roblox://experiences/start?placeId=" + placeID
	if launcher != "" {
		c := exec.Command(launcher, uri)
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: false}
		return c.Start()
	}
	verb, _ := windows.UTF16PtrFromString("open")
	file, _ := windows.UTF16PtrFromString(uri)
	if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("không mở được Roblox (máy đã cài Roblox chưa?): %w", err)
	}
	return nil
}

// PIDs trả về các tiến trình game đang chạy.
func PIDs() []uint32 {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var out []uint32
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), PlayerExe) {
			out = append(out, e.ProcessID)
		}
	}
	return out
}

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	procIsWindowVisible = user32.NewProc("IsWindowVisible")
)

// visibleWindow trả HWND cửa sổ hiện của 1 trong các pid (0 nếu chưa có).
func visibleWindow(pids []uint32) windows.HWND {
	var found windows.HWND
	cb := syscall.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		var pid uint32
		windows.GetWindowThreadProcessId(h, &pid)
		for _, p := range pids {
			if p == pid {
				if v, _, _ := procIsWindowVisible.Call(uintptr(h)); v != 0 {
					found = h
					return 0
				}
			}
		}
		return 1
	})
	windows.EnumWindows(cb, nil)
	return found
}

// WaitWindow chờ cửa sổ game hiện lên.
func WaitWindow(ctx context.Context, timeout time.Duration) (uintptr, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		if pids := PIDs(); len(pids) > 0 {
			if h := visibleWindow(pids); h != 0 {
				return uintptr(h), nil
			}
		}
		select {
		case <-ctx.Done():
			return 0, errors.New("chờ quá lâu mà Roblox chưa mở (kiểm tra Roblox đã cài và đăng nhập)")
		case <-t.C:
		}
	}
}

// Close tắt game.
func Close() {
	for _, pid := range PIDs() {
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
		if err != nil {
			continue
		}
		windows.TerminateProcess(h, 0)
		windows.CloseHandle(h)
	}
}

// Installed: máy có đăng ký link roblox:// chưa (Roblox hoặc Bloxstrap đã cài).
func Installed() bool {
	for _, k := range []string{`roblox`, `roblox-player`} {
		key, err := registry.OpenKey(registry.CLASSES_ROOT, k, registry.QUERY_VALUE)
		if err == nil {
			key.Close()
			return true
		}
	}
	return false
}
