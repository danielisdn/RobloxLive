package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"robloxlive/internal/config"
	"robloxlive/internal/episode"
)

const graph = "https://graph.facebook.com/v23.0/"

// FBRedirectPort: cổng cố định để khai báo trong Facebook App
// (Valid OAuth Redirect URIs: http://localhost:53682/).
const FBRedirectPort = 53682

type FBPage struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Token string `json:"-"`
}

func fbCall(ctx context.Context, method, path string, q url.Values, out any) error {
	var req *http.Request
	if method == "GET" {
		req, _ = http.NewRequestWithContext(ctx, "GET", graph+path+"?"+q.Encode(), nil)
	} else {
		req, _ = http.NewRequestWithContext(ctx, method, graph+path, strings.NewReader(q.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	c := &http.Client{Timeout: 30 * time.Second}
	r, err := c.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if r.StatusCode >= 300 {
		var e struct {
			Error struct {
				Message string `json:"message"`
				Code    int    `json:"code"`
			} `json:"error"`
		}
		json.Unmarshal(b, &e)
		if e.Error.Code == 190 {
			return errors.New("token Facebook hết hạn; vào Cài đặt kết nối lại")
		}
		return fmt.Errorf("Facebook %d: %s", r.StatusCode, e.Error.Message)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// ConnectFacebook: đăng nhập Facebook bằng App ID/Secret của người dùng, trả danh sách Page.
func ConnectFacebook(ctx context.Context, appID, appSecret string, open func(string)) ([]FBPage, error) {
	if appID == "" || appSecret == "" {
		return nil, errors.New("cần App ID và App Secret của Facebook App")
	}
	code, redirect, err := LoopbackCode(ctx, fmt.Sprintf("localhost:%d", FBRedirectPort), func(redirect, state string) string {
		q := url.Values{"client_id": {appID}, "redirect_uri": {redirect}, "state": {state},
			"scope": {"pages_show_list,pages_read_engagement,pages_manage_posts,publish_video"}}
		return "https://www.facebook.com/v23.0/dialog/oauth?" + q.Encode()
	}, open)
	if err != nil {
		return nil, err
	}
	var short struct {
		AccessToken string `json:"access_token"`
	}
	if err := fbCall(ctx, "GET", "oauth/access_token", url.Values{"client_id": {appID}, "client_secret": {appSecret},
		"redirect_uri": {redirect}, "code": {code}}, &short); err != nil {
		return nil, err
	}
	// Token dài hạn → token Page không hết hạn.
	var long struct {
		AccessToken string `json:"access_token"`
	}
	if err := fbCall(ctx, "GET", "oauth/access_token", url.Values{"grant_type": {"fb_exchange_token"},
		"client_id": {appID}, "client_secret": {appSecret}, "fb_exchange_token": {short.AccessToken}}, &long); err != nil {
		return nil, err
	}
	return FBPages(ctx, long.AccessToken)
}

// FBPages liệt kê Page người dùng quản lý (kèm token Page).
func FBPages(ctx context.Context, userToken string) ([]FBPage, error) {
	var r struct {
		Data []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	if err := fbCall(ctx, "GET", "me/accounts", url.Values{"access_token": {userToken}, "fields": {"id,name,access_token"}, "limit": {"100"}}, &r); err != nil {
		return nil, err
	}
	var out []FBPage
	for _, p := range r.Data {
		out = append(out, FBPage{p.ID, p.Name, p.AccessToken})
	}
	if len(out) == 0 {
		// Có thể người dùng dán thẳng token Page.
		var me struct{ ID, Name string }
		if err := fbCall(ctx, "GET", "me", url.Values{"access_token": {userToken}, "fields": {"id,name"}}, &me); err == nil && me.ID != "" {
			return []FBPage{{me.ID, me.Name, userToken}}, nil
		}
		return nil, errors.New("tài khoản không quản lý Page nào")
	}
	return out, nil
}

type Facebook struct {
	pc    *config.PlatformCfg
	token string
}

func NewFacebook(pc *config.PlatformCfg) (*Facebook, error) {
	t, err := config.GetSecret(config.TokenName(config.Facebook))
	if err != nil {
		return nil, err
	}
	if t == "" || pc.PageID == "" {
		return nil, errors.New("Facebook chưa kết nối Page")
	}
	return &Facebook{pc: pc, token: t}, nil
}

func (f *Facebook) LastEpisode(ctx context.Context, tpl string) (int, error) {
	var r struct {
		Data []struct {
			Title string `json:"title"`
		} `json:"data"`
	}
	if err := fbCall(ctx, "GET", f.pc.PageID+"/live_videos", url.Values{"access_token": {f.token},
		"fields": {"title"}, "limit": {"25"}}, &r); err != nil {
		return 0, err
	}
	best := 0
	for _, v := range r.Data {
		if n, ok := episode.Parse(tpl, v.Title); ok && n > best && n < 100000 {
			best = n
		}
	}
	return best, nil
}

func (f *Facebook) Create(ctx context.Context, p Post) (*Session, error) {
	var r struct {
		ID              string `json:"id"`
		SecureStreamURL string `json:"secure_stream_url"`
		StreamURL       string `json:"stream_url"`
	}
	if err := fbCall(ctx, "POST", f.pc.PageID+"/live_videos", url.Values{"access_token": {f.token},
		"status": {"UNPUBLISHED"}, "title": {p.Title}, "description": {p.Description}}, &r); err != nil {
		return nil, fmt.Errorf("tạo bài live Facebook: %w", err)
	}
	s := &Session{Platform: config.Facebook, Mode: config.ModeAPI, ID: r.ID, StreamURL: r.SecureStreamURL}
	if s.StreamURL == "" {
		s.StreamURL = r.StreamURL
	}
	var link struct {
		PermalinkURL string `json:"permalink_url"`
	}
	if fbCall(ctx, "GET", r.ID, url.Values{"access_token": {f.token}, "fields": {"permalink_url"}}, &link) == nil && link.PermalinkURL != "" {
		s.WatchURL = link.PermalinkURL
		if strings.HasPrefix(s.WatchURL, "/") {
			s.WatchURL = "https://www.facebook.com" + s.WatchURL
		}
	}
	return s, nil
}

func (f *Facebook) GoLive(ctx context.Context, s *Session) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var last error
	for {
		last = fbCall(ctx, "POST", s.ID, url.Values{"access_token": {f.token}, "status": {"LIVE_NOW"}}, nil)
		if last == nil {
			s.Live = true
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("Facebook chưa lên live: %w", last)
		case <-time.After(5 * time.Second):
		}
	}
}

func (f *Facebook) End(ctx context.Context, s *Session) error {
	err := fbCall(ctx, "POST", s.ID, url.Values{"access_token": {f.token}, "end_live_video": {"true"}}, nil)
	if err == nil {
		s.Ended = true
	}
	return err
}

// Discard xoá bài live chưa phát.
func (f *Facebook) Discard(ctx context.Context, s *Session) error {
	return fbCall(ctx, "DELETE", s.ID+"?access_token="+url.QueryEscape(f.token), nil, nil)
}
