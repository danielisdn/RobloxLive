// Package config lưu cài đặt của app ở %APPDATA%\RobloxLive\config.json.
// Key / token KHÔNG nằm trong file này: chúng ở Windows Credential Manager (xem secret.go).
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Platform IDs.
const (
	YouTube  = "youtube"
	Facebook = "facebook"
	TikTok   = "tiktok"
)

// Modes for a platform.
const (
	ModeAPI = "api" // đăng nhập, app tự tạo bài
	ModeKey = "key" // chỉ stream key, app chỉ đẩy hình
)

type PlatformCfg struct {
	Enabled bool   `json:"enabled"`
	Mode    string `json:"mode"`
	// Server RTMP(S) cho chế độ key. Key nằm trong keyring.
	Server string `json:"server"`

	// YouTube (chế độ api)
	ChannelID       string `json:"channelId,omitempty"`
	ChannelTitle    string `json:"channelTitle,omitempty"`
	ClientFile      string `json:"clientFile,omitempty"` // đường dẫn client_secret*.json đã chép vào thư mục app
	StreamID        string `json:"streamId,omitempty"`   // luồng (stream key) dùng lại
	PlaylistID      string `json:"playlistId,omitempty"`
	Privacy         string `json:"privacy,omitempty"` // public | unlisted | private (lúc đang live)
	PublicAfter     bool   `json:"publicAfter"`       // END xong đổi bản ghi sang công khai
	MadeForKids     bool   `json:"madeForKids"`
	Latency         string `json:"latency,omitempty"` // normal | low | ultraLow
	EnableDvr       bool   `json:"enableDvr"`
	CategoryID      string `json:"categoryId,omitempty"`
	UseLastFromChan bool   `json:"useLastFromChannel"` // đọc số tập từ bài live gần nhất trên kênh

	// Facebook (chế độ api)
	AppID    string `json:"appId,omitempty"`
	PageID   string `json:"pageId,omitempty"`
	PageName string `json:"pageName,omitempty"`
}

type ThumbStyle struct {
	Text        string  `json:"text"`        // ví dụ "TẬP {n}"
	X           float64 `json:"x"`           // tâm chữ, 0..1 theo chiều ngang
	Y           float64 `json:"y"`           // tâm chữ, 0..1 theo chiều dọc
	Size        float64 `json:"size"`        // chiều cao chữ, tỉ lệ so với chiều cao ảnh
	Color       string  `json:"color"`       // #RRGGBB
	StrokeColor string  `json:"strokeColor"` // #RRGGBB
	Stroke      float64 `json:"stroke"`      // độ dày viền, tỉ lệ so với cỡ chữ
	FontFile    string  `json:"fontFile"`    // trống = font đậm của Windows
}

type Video struct {
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	FPS         int    `json:"fps"`
	BitrateKbps int    `json:"bitrateKbps"`
	Encoder     string `json:"encoder"`     // auto | nvenc | qsv | amf | x264
	Source      string `json:"source"`      // window | screen
	MonitorIdx  int    `json:"monitorIdx"`  // cho source=screen
	AudioKbps   int    `json:"audioKbps"`   //
	SystemAudio bool   `json:"systemAudio"` // âm thanh máy (loopback)
	SystemVol   int    `json:"systemVol"`   // %
	Mic         bool   `json:"mic"`
	MicVol      int    `json:"micVol"` // %
}

type Config struct {
	Platforms map[string]*PlatformCfg `json:"platforms"`

	GameURL      string `json:"gameUrl"`
	PlaceID      string `json:"placeId"`
	GameName     string `json:"gameName"`
	LauncherPath string `json:"launcherPath"` // trống = dùng roblox:// mặc định (Roblox / Bloxstrap)

	TitleTemplate string   `json:"titleTemplate"` // có {n}
	DescTemplate  string   `json:"descTemplate"`
	Tags          []string `json:"tags"`
	LastEpisode   int      `json:"lastEpisode"` // tập đã live xong gần nhất

	ThumbBase  string     `json:"thumbBase"` // ảnh nền gốc (đã chép vào thư mục app)
	ThumbStyle ThumbStyle `json:"thumbStyle"`

	Video Video `json:"video"`

	Countdown      int  `json:"countdown"`
	CloseRobloxEnd bool `json:"closeRobloxOnEnd"`
	SetupDone      bool `json:"setupDone"`
}

func Default() *Config {
	return &Config{
		Platforms: map[string]*PlatformCfg{
			YouTube: {Mode: ModeAPI, Server: "rtmp://a.rtmp.youtube.com/live2", Privacy: "public",
				PublicAfter: true, Latency: "low", EnableDvr: true, CategoryID: "20", UseLastFromChan: true},
			Facebook: {Mode: ModeKey, Server: "rtmps://live-api-s.facebook.com:443/rtmp/"},
			TikTok:   {Mode: ModeKey, Server: ""},
		},
		TitleTemplate: "Roblox - tập {n}",
		DescTemplate:  "Live Roblox tập {n}",
		ThumbStyle: ThumbStyle{Text: "TẬP {n}", X: 0.5, Y: 0.8, Size: 0.2, Color: "#FFD400",
			StrokeColor: "#000000", Stroke: 0.08},
		Video: Video{Width: 1920, Height: 1080, FPS: 60, BitrateKbps: 6000, Encoder: "auto",
			Source: "screen", AudioKbps: 160, SystemAudio: true, SystemVol: 100, MicVol: 100},
		Countdown: 5,
	}
}

// Dir trả về thư mục dữ liệu của app (tạo nếu chưa có).
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, "RobloxLive")
	return d, os.MkdirAll(d, 0o755)
}

var mu sync.Mutex

func path() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "config.json"), nil
}

// Load đọc config; chưa có file thì trả mặc định.
func Load() (*Config, error) {
	mu.Lock()
	defer mu.Unlock()
	p, err := path()
	if err != nil {
		return nil, err
	}
	c := Default()
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	// Bổ sung nền tảng thiếu (file cũ).
	for k, v := range Default().Platforms {
		if c.Platforms[k] == nil {
			c.Platforms[k] = v
		}
	}
	return c, nil
}

// Save ghi config nguyên tử (ghi tạm rồi đổi tên).
func Save(c *Config) error {
	mu.Lock()
	defer mu.Unlock()
	p, err := path()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
