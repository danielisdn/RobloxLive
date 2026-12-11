// Package platform: tạo / bắt đầu / kết thúc bài live trên từng nền tảng.
package platform

import (
	"context"
	"errors"
	"strings"

	"robloxlive/internal/capture"
	"robloxlive/internal/config"
)

// Post là nội dung bài live tập này.
type Post struct {
	Episode     int      `json:"episode"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	Thumb       []byte   `json:"-"`
}

// Session là 1 bài live đã tạo; lưu xuống đĩa để app crash vẫn END được.
type Session struct {
	Platform  string `json:"platform"`
	Mode      string `json:"mode"`
	ID        string `json:"id,omitempty"` // broadcast id / live video id
	StreamURL string `json:"-"`            // có key: không ghi ra đĩa
	WatchURL  string `json:"watchUrl,omitempty"`
	Live      bool   `json:"live"`
	Ended     bool   `json:"ended"`
	Error     string `json:"error,omitempty"`
}

// Platform là 1 nền tảng ở chế độ đăng nhập (api).
type Platform interface {
	// LastEpisode: số tập lớn nhất thấy trong các bài live gần đây (0 nếu không thấy).
	LastEpisode(ctx context.Context, tpl string) (int, error)
	Create(ctx context.Context, p Post) (*Session, error)
	GoLive(ctx context.Context, s *Session) error
	End(ctx context.Context, s *Session) error
	Discard(ctx context.Context, s *Session) error
}

// KeySession: chế độ chỉ stream key — không tạo bài, chỉ có địa chỉ đẩy hình.
func KeySession(platform string, pc *config.PlatformCfg) (*Session, error) {
	key, err := config.GetSecret(config.KeyName(platform))
	if err != nil {
		return nil, err
	}
	server := strings.TrimSpace(pc.Server)
	key = strings.TrimSpace(key)
	if server == "" {
		return nil, errors.New("chưa nhập server RTMP")
	}
	if key == "" {
		return nil, errors.New("chưa nhập stream key")
	}
	return &Session{Platform: platform, Mode: config.ModeKey, StreamURL: capture.JoinURL(server, key)}, nil
}
