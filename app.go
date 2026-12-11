package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"robloxlive/internal/capture"
	"robloxlive/internal/config"
	"robloxlive/internal/episode"
	"robloxlive/internal/platform"
	"robloxlive/internal/roblox"
	"robloxlive/internal/thumb"
	"robloxlive/internal/update"
)

// Phases.
const (
	PhaseSetup     = "setup"
	PhaseReady     = "ready"
	PhaseCountdown = "countdown"
	PhaseStarting  = "starting"
	PhaseLive      = "live"
	PhaseEnding    = "ending"
	PhaseDone      = "done"
)

var allPlatforms = []string{config.YouTube, config.Facebook, config.TikTok}

type App struct {
	ctx context.Context

	mu       sync.Mutex
	cfg      *config.Config
	encoders []string
	phase    string
	run      *liveRun // buổi đang chạy (countdown → done)
	fbPages  []platform.FBPage
	logLines []string
	upd      *update.Info // bản mới tìm thấy
	updating bool
}

// liveRun là trạng thái 1 buổi live; ghi ra session.json để khôi phục.
type liveRun struct {
	Phase     string              `json:"phase"`
	Episode   int                 `json:"episode"`
	Title     string              `json:"title"`
	StartedAt time.Time           `json:"startedAt"`
	Sessions  []*platform.Session `json:"sessions"`
	Error     string              `json:"error,omitempty"`

	cancel   context.CancelFunc
	pipeline *capture.Pipeline
	apis     map[string]platform.Platform
}

func NewApp() *App { return &App{phase: PhaseSetup} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	update.Cleanup()
	cfg, err := config.Load()
	if err != nil {
		a.logf("đọc cấu hình lỗi: %v (dùng mặc định)", err)
		cfg = config.Default()
	}
	a.cfg = cfg
	if cfg.SetupDone {
		a.phase = PhaseReady
	}
	// Buổi trước chưa END (app tắt/crash giữa chừng)?
	if r := loadRun(); r != nil && !allEnded(r) && r.Phase != PhaseDone {
		r.Phase = "recover"
		a.run = r
	}
	go func() {
		e := capture.DetectEncoders(ctx)
		a.mu.Lock()
		a.encoders = e
		a.mu.Unlock()
		runtime.EventsEmit(ctx, "encoders", e)
	}()
}

func (a *App) shutdown(ctx context.Context) {
	a.mu.Lock()
	r := a.run
	a.mu.Unlock()
	if r != nil && r.pipeline != nil {
		r.pipeline.Stop()
	}
}

// ---------- trạng thái chung ----------

type PlatformInfo struct {
	ID        string `json:"id"`
	HasKey    bool   `json:"hasKey"`
	Connected bool   `json:"connected"`
	HasSecret bool   `json:"hasSecret"`
}

type State struct {
	Phase     string                  `json:"phase"`
	Config    *config.Config          `json:"config"`
	Encoders  []string                `json:"encoders"`
	Platforms map[string]PlatformInfo `json:"platforms"`
	Run       *liveRun                `json:"run"`
	ConfigDir string                  `json:"configDir"`
	Version   string                  `json:"version"`
	FFmpeg    string                  `json:"ffmpeg"`
}

func (a *App) GetState() State {
	a.mu.Lock()
	defer a.mu.Unlock()
	pi := map[string]PlatformInfo{}
	for _, p := range allPlatforms {
		k, _ := config.GetSecret(config.KeyName(p))
		t, _ := config.GetSecret(config.TokenName(p))
		s, _ := config.GetSecret(config.AppSecretName(p))
		pi[p] = PlatformInfo{ID: p, HasKey: k != "", Connected: t != "", HasSecret: s != ""}
	}
	dir, _ := config.Dir()
	ff, err := capture.FFmpeg()
	if err != nil {
		ff = ""
	}
	return State{Phase: a.phase, Config: a.cfg, Encoders: a.encoders, Platforms: pi, Run: a.run, ConfigDir: dir, FFmpeg: ff, Version: Version}
}

func (a *App) logf(f string, args ...any) {
	line := time.Now().Format("15:04:05 ") + fmt.Sprintf(f, args...)
	a.mu.Lock()
	a.logLines = append(a.logLines, line)
	if len(a.logLines) > 500 {
		a.logLines = a.logLines[len(a.logLines)-500:]
	}
	a.mu.Unlock()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "log", line)
	}
	if d, err := config.Dir(); err == nil {
		if f, err := os.OpenFile(filepath.Join(d, "robloxlive.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			f.WriteString(line + "\n")
			f.Close()
		}
	}
}

func (a *App) GetLog() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.logLines...)
}

// ---------- cài đặt ----------

// SaveConfig lưu cài đặt từ giao diện. Mẫu tiêu đề được chuẩn hoá về dạng {n}.
func (a *App) SaveConfig(c config.Config) (*config.Config, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.phase == PhaseLive || a.phase == PhaseCountdown || a.phase == PhaseStarting {
		return nil, errors.New("đang live, không đổi cài đặt được")
	}
	old := a.cfg
	norm, start, _ := episode.Normalize(c.TitleTemplate)
	// Mẫu "Roblox - tập 1" lần đầu: tập 1 là tập live đầu tiên.
	if start > 0 && !strings.Contains(c.TitleTemplate, episode.Placeholder) && c.LastEpisode == old.LastEpisode {
		c.LastEpisode = start - 1
	}
	c.TitleTemplate = norm
	if c.ThumbStyle.Text == "" {
		c.ThumbStyle.Text = "TẬP {n}"
	}
	if c.Countdown < 0 || c.Countdown > 60 {
		c.Countdown = 5
	}
	v := &c.Video
	if v.Width <= 0 || v.Height <= 0 {
		v.Width, v.Height = 1920, 1080
	}
	if v.FPS <= 0 {
		v.FPS = 30
	}
	if v.BitrateKbps < 500 {
		v.BitrateKbps = 500
	}
	if v.AudioKbps <= 0 {
		v.AudioKbps = 160
	}
	if c.GameURL != "" {
		id, err := roblox.ParsePlaceID(c.GameURL)
		if err != nil {
			return nil, err
		}
		c.PlaceID = id
	}
	// Giữ các trường do app quản lý (không cho giao diện ghi đè nhầm).
	for k, p := range c.Platforms {
		if op := old.Platforms[k]; op != nil && p != nil {
			p.StreamID = op.StreamID
			if p.ClientFile == "" {
				p.ClientFile = op.ClientFile
			}
		}
	}
	if c.ThumbBase == "" {
		c.ThumbBase = old.ThumbBase
	}
	c.SetupDone = true
	if err := config.Save(&c); err != nil {
		return nil, err
	}
	a.cfg = &c
	if a.phase == PhaseSetup || a.phase == PhaseDone {
		a.phase = PhaseReady
	}
	return a.cfg, nil
}

func (a *App) OpenSetup() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.phase == PhaseReady || a.phase == PhaseDone {
		a.phase = PhaseSetup
	}
}

func (a *App) SetStreamKey(p, key string) error {
	return config.SetSecret(config.KeyName(p), strings.TrimSpace(key))
}

func (a *App) Disconnect(p string) error {
	if err := config.SetSecret(config.TokenName(p), ""); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if pc := a.cfg.Platforms[p]; pc != nil {
		pc.ChannelID, pc.ChannelTitle, pc.PageID, pc.PageName, pc.StreamID = "", "", "", "", ""
	}
	return config.Save(a.cfg)
}

type GameInfo struct {
	PlaceID string `json:"placeId"`
	Name    string `json:"name"`
}

func (a *App) ResolveGame(link string) (GameInfo, error) {
	id, err := roblox.ParsePlaceID(link)
	if err != nil {
		return GameInfo{}, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	defer cancel()
	name, err := roblox.GameName(ctx, id)
	if err != nil || name == "" {
		name = roblox.NameFromURL(link)
	}
	return GameInfo{id, name}, nil
}

func (a *App) PickLauncher() (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Chọn file chạy Roblox / Bloxstrap",
		Filters: []runtime.FileFilter{{DisplayName: "Chương trình (*.exe)", Pattern: "*.exe"}}})
}

// copyIntoApp chép file vào thư mục dữ liệu app (để app chạy được dù file gốc bị xoá).
func copyIntoApp(src, name string) (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	dst := filepath.Join(dir, name+strings.ToLower(filepath.Ext(src)))
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return "", err
	}
	return dst, out.Close()
}

var imageFilter = []runtime.FileFilter{{DisplayName: "Ảnh (*.jpg, *.png, *.webp)", Pattern: "*.jpg;*.jpeg;*.png;*.webp"}}

// PickThumbBase chọn ảnh nền mặc định cho thumbnail.
func (a *App) PickThumbBase() (string, error) {
	p, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Chọn ảnh nền thumbnail", Filters: imageFilter})
	if err != nil || p == "" {
		return "", err
	}
	dst, err := copyIntoApp(p, fmt.Sprintf("thumb-base-%d", time.Now().Unix()))
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	a.cfg.ThumbBase = dst
	err = config.Save(a.cfg)
	a.mu.Unlock()
	return dst, err
}

// PickSessionThumb chọn ảnh khác chỉ cho buổi này (không đổi ảnh mặc định).
func (a *App) PickSessionThumb() (string, error) {
	p, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Chọn ảnh cho buổi live này", Filters: imageFilter})
	if err != nil || p == "" {
		return "", err
	}
	return copyIntoApp(p, "thumb-session")
}

func (a *App) PickFont() (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Chọn font chữ",
		Filters: []runtime.FileFilter{{DisplayName: "Font (*.ttf)", Pattern: "*.ttf"}}})
}

// ThumbPreview vẽ thumbnail tập n (base rỗng = ảnh nền mặc định).
func (a *App) ThumbPreview(n int, st config.ThumbStyle, base string) (string, error) {
	if base == "" {
		a.mu.Lock()
		base = a.cfg.ThumbBase
		a.mu.Unlock()
	}
	b, err := thumb.Render(base, episode.Render(st.Text, n), st)
	if err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b), nil
}

// ---------- YouTube ----------

func (a *App) ImportYouTubeClient() (string, error) {
	p, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Chọn file client_secret*.json (Google Cloud → OAuth client → Desktop app)",
		Filters: []runtime.FileFilter{{DisplayName: "JSON", Pattern: "*.json"}}})
	if err != nil || p == "" {
		return "", err
	}
	if _, err := platform.YouTubeClientConfig(p); err != nil {
		return "", err
	}
	dst, err := copyIntoApp(p, "youtube-client")
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	a.cfg.Platforms[config.YouTube].ClientFile = dst
	err = config.Save(a.cfg)
	a.mu.Unlock()
	return dst, err
}

func (a *App) ConnectYouTube() (string, error) {
	a.mu.Lock()
	file := a.cfg.Platforms[config.YouTube].ClientFile
	a.mu.Unlock()
	id, title, err := platform.ConnectYouTube(a.ctx, file, func(u string) { runtime.BrowserOpenURL(a.ctx, u) })
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	pc := a.cfg.Platforms[config.YouTube]
	if pc.ChannelID != id {
		pc.StreamID = "" // kênh khác: luồng cũ không dùng được
		pc.PlaylistID = ""
	}
	pc.ChannelID, pc.ChannelTitle = id, title
	pc.Mode = config.ModeAPI
	a.logf("đã kết nối YouTube: %s", title)
	return title, config.Save(a.cfg)
}

func (a *App) YouTubePlaylists() ([]platform.Playlist, error) {
	a.mu.Lock()
	pc := *a.cfg.Platforms[config.YouTube]
	a.mu.Unlock()
	yt, err := platform.NewYouTube(&pc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	return yt.Playlists(ctx)
}

// UseYouTubeThumb tải thumbnail bài live gần nhất làm ảnh nền mặc định.
// Lưu ý: ảnh cũ có thể đã có chữ số tập cũ — nên dùng ảnh nền sạch nếu có.
func (a *App) UseYouTubeThumb() (string, error) {
	a.mu.Lock()
	pc := *a.cfg.Platforms[config.YouTube]
	a.mu.Unlock()
	yt, err := platform.NewYouTube(&pc)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	u, err := yt.LastThumbnailURL(ctx)
	if err != nil {
		return "", err
	}
	if u == "" {
		return "", errors.New("kênh chưa có bài live nào")
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	dir, _ := config.Dir()
	dst := filepath.Join(dir, fmt.Sprintf("thumb-base-%d.jpg", time.Now().Unix()))
	f, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, io.LimitReader(r.Body, 10<<20)); err != nil {
		f.Close()
		return "", err
	}
	f.Close()
	a.mu.Lock()
	a.cfg.ThumbBase = dst
	err = config.Save(a.cfg)
	a.mu.Unlock()
	return dst, err
}

// ---------- Facebook ----------

func (a *App) ConnectFacebook(appID, appSecret string) ([]platform.FBPage, error) {
	if appSecret == "" {
		appSecret, _ = config.GetSecret(config.AppSecretName(config.Facebook))
	} else if err := config.SetSecret(config.AppSecretName(config.Facebook), appSecret); err != nil {
		return nil, err
	}
	pages, err := platform.ConnectFacebook(a.ctx, appID, appSecret, func(u string) { runtime.BrowserOpenURL(a.ctx, u) })
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.fbPages = pages
	a.cfg.Platforms[config.Facebook].AppID = appID
	config.Save(a.cfg)
	a.mu.Unlock()
	return pages, nil
}

// ConnectFacebookToken: dán token (User hoặc Page) thay cho đăng nhập.
func (a *App) ConnectFacebookToken(token string) ([]platform.FBPage, error) {
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	pages, err := platform.FBPages(ctx, strings.TrimSpace(token))
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.fbPages = pages
	a.mu.Unlock()
	return pages, nil
}

func (a *App) SelectFacebookPage(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.fbPages {
		if p.ID == id {
			if err := config.SetSecret(config.TokenName(config.Facebook), p.Token); err != nil {
				return err
			}
			pc := a.cfg.Platforms[config.Facebook]
			pc.PageID, pc.PageName, pc.Mode = p.ID, p.Name, config.ModeAPI
			return config.Save(a.cfg)
		}
	}
	return errors.New("không thấy Page này, hãy kết nối lại")
}

func (a *App) OpenURL(u string) {
	if strings.HasPrefix(u, "https://") {
		runtime.BrowserOpenURL(a.ctx, u)
	}
}

// ---------- chuẩn bị buổi live ----------

type Ready struct {
	Episode     int               `json:"episode"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Thumb       string            `json:"thumb"` // data URL
	Platforms   []ReadyPlatform   `json:"platforms"`
	Warnings    []string          `json:"warnings"`
	CanLive     bool              `json:"canLive"`
	FromChannel map[string]int    `json:"fromChannel"`
	Game        string            `json:"game"`
	Extra       map[string]string `json:"extra"`
}

type ReadyPlatform struct {
	ID     string `json:"id"`
	Mode   string `json:"mode"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

func (a *App) apiFor(p string, pc *config.PlatformCfg) (platform.Platform, error) {
	switch p {
	case config.YouTube:
		return platform.NewYouTube(pc)
	case config.Facebook:
		return platform.NewFacebook(pc)
	}
	return nil, fmt.Errorf("%s không hỗ trợ đăng nhập", p)
}

// PrepareNext soạn gợi ý cho buổi kế tiếp.
func (a *App) PrepareNext() Ready {
	a.mu.Lock()
	cfg := *a.cfg
	a.mu.Unlock()
	r := Ready{FromChannel: map[string]int{}, Game: cfg.GameName}
	if r.Game == "" {
		r.Game = cfg.PlaceID
	}

	last := cfg.LastEpisode
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	enabled := 0
	for _, id := range allPlatforms {
		pc := cfg.Platforms[id]
		if pc == nil || !pc.Enabled {
			continue
		}
		enabled++
		rp := ReadyPlatform{ID: id, Mode: pc.Mode}
		if pc.Mode == config.ModeAPI && id != config.TikTok {
			api, err := a.apiFor(id, pc)
			if err != nil {
				rp.Detail = err.Error()
			} else {
				rp.OK = true
				rp.Detail = pc.ChannelTitle + pc.PageName
				if id == config.YouTube && pc.UseLastFromChan || id == config.Facebook {
					if n, err := api.LastEpisode(ctx, cfg.TitleTemplate); err == nil {
						r.FromChannel[id] = n
						if n > last {
							last = n
						}
					} else {
						r.Warnings = append(r.Warnings, fmt.Sprintf("%s: không đọc được bài cũ (%v)", id, err))
					}
				}
			}
		} else {
			if _, err := platform.KeySession(id, pc); err != nil {
				rp.Detail = err.Error()
			} else {
				rp.OK = true
				rp.Detail = "stream key"
			}
		}
		r.Platforms = append(r.Platforms, rp)
	}
	r.Episode = last + 1
	r.Title = episode.Render(cfg.TitleTemplate, r.Episode)
	r.Description = episode.Render(cfg.DescTemplate, r.Episode)
	if t, err := thumb.Render(cfg.ThumbBase, episode.Render(cfg.ThumbStyle.Text, r.Episode), cfg.ThumbStyle); err == nil {
		r.Thumb = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(t)
	} else {
		r.Warnings = append(r.Warnings, "thumbnail: "+err.Error())
	}

	r.CanLive = true
	if enabled == 0 {
		r.CanLive = false
		r.Warnings = append(r.Warnings, "chưa bật nền tảng nào (vào Cài đặt)")
	}
	for _, p := range r.Platforms {
		if !p.OK {
			r.CanLive = false
		}
	}
	if cfg.PlaceID == "" {
		r.CanLive = false
		r.Warnings = append(r.Warnings, "chưa chọn game Roblox")
	}
	if cfg.LauncherPath == "" && !roblox.Installed() {
		r.CanLive = false
		r.Warnings = append(r.Warnings, "máy chưa cài Roblox (tải ở roblox.com/download) hoặc chọn trình mở Roblox trong Cài đặt")
	}
	if _, err := capture.FFmpeg(); err != nil {
		r.CanLive = false
		r.Warnings = append(r.Warnings, err.Error())
	}
	return r
}

// ---------- LIVE ----------

type StartReq struct {
	Episode     int    `json:"episode"`
	Title       string `json:"title"`
	Description string `json:"description"`
	ThumbBase   string `json:"thumbBase"` // ảnh riêng buổi này (rỗng = mặc định)
}

func (a *App) emitRun() {
	a.mu.Lock()
	r := a.run
	ph := a.phase
	a.mu.Unlock()
	runtime.EventsEmit(a.ctx, "run", map[string]any{"phase": ph, "run": r})
	if r != nil {
		saveRun(r)
	}
}

func (a *App) setPhase(p string) {
	a.mu.Lock()
	a.phase = p
	if a.run != nil {
		a.run.Phase = p
	}
	a.mu.Unlock()
	a.emitRun()
}

// StartLive: đếm ngược, trong lúc đó tạo bài; hết đếm thì mở Roblox và phát.
func (a *App) StartLive(req StartReq) error {
	a.mu.Lock()
	if a.phase == PhaseCountdown || a.phase == PhaseStarting || a.phase == PhaseLive || a.phase == PhaseEnding {
		a.mu.Unlock()
		return errors.New("đang có buổi live")
	}
	if a.run != nil && a.run.Phase == "recover" {
		a.mu.Unlock()
		return errors.New("buổi trước chưa kết thúc — bấm END cho buổi đó trước")
	}
	cfg := *a.cfg
	ctx, cancel := context.WithCancel(a.ctx)
	run := &liveRun{Phase: PhaseCountdown, Episode: req.Episode, Title: req.Title, cancel: cancel,
		apis: map[string]platform.Platform{}}
	a.run = run
	a.phase = PhaseCountdown
	a.mu.Unlock()
	a.emitRun()
	a.logf("bắt đầu: %s", req.Title)

	go a.startFlow(ctx, run, cfg, req)
	return nil
}

func (a *App) startFlow(ctx context.Context, run *liveRun, cfg config.Config, req StartReq) {
	fail := func(err error) {
		a.logf("lỗi khi bắt đầu: %v", err)
		a.abort(run, err.Error())
	}

	// 1) Tạo bài trên các nền tảng, song song với đếm ngược.
	results := make(chan created, len(allPlatforms))
	n := 0
	base := req.ThumbBase
	if base == "" {
		base = cfg.ThumbBase
	}
	thumbBytes, terr := thumb.Render(base, episode.Render(cfg.ThumbStyle.Text, req.Episode), cfg.ThumbStyle)
	if terr != nil {
		a.logf("thumbnail lỗi: %v", terr)
	}
	post := platform.Post{Episode: req.Episode, Title: req.Title, Description: req.Description,
		Tags: cfg.Tags, Thumb: thumbBytes}
	for _, id := range allPlatforms {
		pc := cfg.Platforms[id]
		if pc == nil || !pc.Enabled {
			continue
		}
		n++
		go func(id string, pc config.PlatformCfg) {
			if pc.Mode == config.ModeAPI && id != config.TikTok {
				api, err := a.apiFor(id, &pc)
				if err != nil {
					results <- created{err: fmt.Errorf("%s: %w", id, err)}
					return
				}
				cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
				defer cancel()
				s, err := api.Create(cctx, post)
				if err != nil {
					results <- created{s: s, api: api, err: fmt.Errorf("%s: %w", id, err)}
					return
				}
				if id == config.YouTube && pc.StreamID != "" {
					a.mu.Lock()
					if a.cfg.Platforms[id].StreamID != pc.StreamID {
						a.cfg.Platforms[id].StreamID = pc.StreamID
						config.Save(a.cfg)
					}
					a.mu.Unlock()
				}
				results <- created{s: s, api: api}
				return
			}
			s, err := platform.KeySession(id, &pc)
			if err != nil {
				err = fmt.Errorf("%s: %w", id, err)
			}
			results <- created{s: s, err: err}
		}(id, *pc)
	}

	// Đếm ngược.
	for i := cfg.Countdown; i > 0; i-- {
		runtime.EventsEmit(a.ctx, "countdown", i)
		select {
		case <-ctx.Done():
			// Huỷ: chờ các bài đang tạo xong rồi xoá.
			go a.collectAndDiscard(results, n)
			return
		case <-time.After(time.Second):
		}
	}
	runtime.EventsEmit(a.ctx, "countdown", 0)
	a.setPhase(PhaseStarting)

	var firstErr error
	for i := 0; i < n; i++ {
		c := <-results
		if c.s != nil {
			a.mu.Lock()
			run.Sessions = append(run.Sessions, c.s)
			if c.api != nil {
				run.apis[c.s.Platform] = c.api
			}
			a.mu.Unlock()
			if c.s.Error != "" {
				a.logf("%s: %s", c.s.Platform, c.s.Error)
			}
		}
		if c.err != nil && firstErr == nil {
			firstErr = c.err
		}
	}
	a.emitRun()
	if firstErr != nil {
		fail(firstErr)
		return
	}
	if ctx.Err() != nil {
		a.abort(run, "đã huỷ")
		return
	}

	// 2) Mở Roblox.
	if len(roblox.PIDs()) == 0 {
		if cfg.LauncherPath == "" && !roblox.Installed() {
			fail(errors.New("máy chưa cài Roblox"))
			return
		}
		a.logf("mở Roblox game %s", cfg.PlaceID)
		if err := roblox.Launch(cfg.PlaceID, cfg.LauncherPath); err != nil {
			fail(err)
			return
		}
	} else {
		a.logf("Roblox đang chạy sẵn, dùng luôn")
	}
	if _, err := roblox.WaitWindow(ctx, 90*time.Second); err != nil {
		fail(err)
		return
	}
	// Cho game kịp vẽ khung đầu tiên.
	select {
	case <-ctx.Done():
		a.abort(run, "đã huỷ")
		return
	case <-time.After(2 * time.Second):
	}

	// 3) Phát.
	var targets []capture.Target
	for _, s := range run.Sessions {
		targets = append(targets, capture.Target{Platform: s.Platform, URL: s.StreamURL})
	}
	a.mu.Lock()
	enc := capture.ResolveEncoder(cfg.Video.Encoder, a.encoders)
	a.mu.Unlock()
	p, err := capture.Start(ctx, capture.Options{
		Video: cfg.Video, Encoder: enc, WindowExe: roblox.PlayerExe, Targets: targets,
		OnStats: func(s capture.Stats) { a.onStats(run, s) },
		Log:     func(l string) { a.logf("%s", l) },
	})
	if err != nil {
		fail(err)
		return
	}
	a.mu.Lock()
	run.pipeline = p
	run.StartedAt = time.Now()
	a.mu.Unlock()
	a.setPhase(PhaseLive)
	a.logf("đang phát (%s, %dx%d@%d, %d kbps)", enc, cfg.Video.Width, cfg.Video.Height, cfg.Video.FPS, cfg.Video.BitrateKbps)

	// 4) Chuyển bài sang LIVE trên các nền tảng đăng nhập.
	for _, s := range run.Sessions {
		api := run.apis[s.Platform]
		if api == nil {
			continue
		}
		go func(s *platform.Session, api platform.Platform) {
			if err := api.GoLive(ctx, s); err != nil {
				a.mu.Lock()
				s.Error = err.Error()
				a.mu.Unlock()
				a.logf("%s: %v", s.Platform, err)
			} else {
				a.logf("%s đã lên sóng: %s", s.Platform, s.WatchURL)
			}
			a.emitRun()
		}(s, api)
	}
}

func (a *App) onStats(run *liveRun, s capture.Stats) {
	a.mu.Lock()
	elapsed := time.Since(run.StartedAt).Round(time.Second)
	a.mu.Unlock()
	runtime.EventsEmit(a.ctx, "stats", map[string]any{"stats": s, "elapsed": elapsed.Seconds()})
}

type created struct {
	s   *platform.Session
	api platform.Platform
	err error
}

// collectAndDiscard: sau khi huỷ, chờ các bài đang tạo dở rồi xoá chúng.
func (a *App) collectAndDiscard(results chan created, n int) {
	ctx, cancel := context.WithTimeout(a.ctx, 90*time.Second)
	defer cancel()
	for i := 0; i < n; i++ {
		select {
		case c := <-results:
			if c.s != nil && c.api != nil && c.s.ID != "" {
				if err := c.api.Discard(ctx, c.s); err != nil {
					a.logf("%s: không xoá được bài nháp: %v", c.s.Platform, err)
				}
			}
		case <-ctx.Done():
			return
		}
	}
}

// CancelLive huỷ trong lúc đếm ngược / đang khởi động.
func (a *App) CancelLive() {
	a.mu.Lock()
	r := a.run
	ph := a.phase
	a.mu.Unlock()
	if r == nil || (ph != PhaseCountdown && ph != PhaseStarting) {
		return
	}
	r.cancel()
	if ph == PhaseCountdown {
		a.mu.Lock()
		a.run = nil
		a.phase = PhaseReady
		a.mu.Unlock()
		clearRun()
		a.emitRun()
		a.logf("đã huỷ đếm ngược")
	}
}

// abort: lỗi trước khi lên sóng → dừng phát, xoá bài đã tạo, về màn Sẵn sàng.
func (a *App) abort(run *liveRun, msg string) {
	if run.pipeline != nil {
		run.pipeline.Stop()
	}
	ctx, cancel := context.WithTimeout(a.ctx, 60*time.Second)
	defer cancel()
	for _, s := range run.Sessions {
		if api := run.apis[s.Platform]; api != nil && s.ID != "" {
			if err := api.Discard(ctx, s); err != nil {
				a.logf("%s: không xoá được bài nháp: %v", s.Platform, err)
			}
		}
	}
	a.mu.Lock()
	a.run = nil
	a.phase = PhaseReady
	a.mu.Unlock()
	clearRun()
	runtime.EventsEmit(a.ctx, "run", map[string]any{"phase": PhaseReady, "run": nil, "error": msg})
}

// EndLive: dừng phát, kết thúc bài trên từng nền tảng, đưa bản ghi lên công khai.
func (a *App) EndLive() error {
	a.mu.Lock()
	run := a.run
	if run == nil || (a.phase != PhaseLive && run.Phase != "recover") {
		a.mu.Unlock()
		return errors.New("không có buổi live nào đang chạy")
	}
	cfg := *a.cfg
	a.phase = PhaseEnding
	run.Phase = PhaseEnding
	a.mu.Unlock()
	a.emitRun()

	if run.pipeline != nil {
		run.pipeline.Stop()
	}
	if run.cancel != nil {
		run.cancel()
	}
	a.logf("đã dừng phát, đang kết thúc bài trên các nền tảng")

	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	var wg sync.WaitGroup
	for _, s := range run.Sessions {
		if s.Ended || s.ID == "" {
			s.Ended = true
			continue
		}
		api := run.apis[s.Platform]
		if api == nil { // khôi phục sau crash: dựng lại client
			pc := cfg.Platforms[s.Platform]
			var err error
			if api, err = a.apiFor(s.Platform, pc); err != nil {
				s.Error = err.Error()
				continue
			}
		}
		wg.Add(1)
		go func(s *platform.Session, api platform.Platform) {
			defer wg.Done()
			if err := api.End(ctx, s); err != nil {
				a.mu.Lock()
				s.Error = err.Error()
				a.mu.Unlock()
				a.logf("%s: %v", s.Platform, err)
			} else {
				a.logf("%s: đã kết thúc%s", s.Platform, map[bool]string{true: ", bản ghi đã công khai", false: ""}[s.Platform == config.YouTube && cfg.Platforms[config.YouTube].PublicAfter])
			}
		}(s, api)
	}
	wg.Wait()

	if cfg.CloseRobloxEnd {
		roblox.Close()
	}
	a.mu.Lock()
	if run.Episode > a.cfg.LastEpisode {
		a.cfg.LastEpisode = run.Episode
	}
	config.Save(a.cfg)
	run.Phase = PhaseDone
	a.phase = PhaseDone
	a.mu.Unlock()
	saveRun(run)
	a.emitRun()
	return nil
}

// Dismiss đóng màn Hoàn tất, về Sẵn sàng.
func (a *App) Dismiss() {
	a.mu.Lock()
	if a.phase == PhaseDone || (a.run != nil && a.run.Phase == PhaseDone) {
		a.run = nil
		a.phase = PhaseReady
	}
	a.mu.Unlock()
	clearRun()
}

// ---------- kiểm tra ----------

type CheckResult struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// RunCheck: thử mã hoá 4 giây và thử kết nối tới từng máy chủ phát.
func (a *App) RunCheck() []CheckResult {
	a.mu.Lock()
	cfg := *a.cfg
	enc := capture.ResolveEncoder(cfg.Video.Encoder, a.encoders)
	a.mu.Unlock()
	var out []CheckResult

	ff, err := capture.FFmpeg()
	out = append(out, CheckResult{"ffmpeg", err == nil, firstNonEmpty(ff, errStr(err))})

	ctx, cancel := context.WithTimeout(a.ctx, 40*time.Second)
	defer cancel()
	if err == nil {
		v := cfg.Video
		v.SystemAudio, v.Mic = false, false
		if v.Source == "window" && len(roblox.PIDs()) == 0 {
			v.Source = "screen" // chưa mở game: thử bằng màn hình
		}
		args := capture.EncoderArgs(v, enc, roblox.PlayerExe, nil, nil)
		args = append(args[:len(args)-1], "-t", "4", "-y", filepath.Join(os.TempDir(), "robloxlive-check.ts"))
		perr := capture.Probe(ctx, args)
		out = append(out, CheckResult{"Mã hoá hình (" + enc + ")", perr == nil, errStr(perr)})
	}
	for _, id := range allPlatforms {
		pc := cfg.Platforms[id]
		if pc == nil || !pc.Enabled {
			continue
		}
		if pc.Mode == config.ModeAPI && id != config.TikTok {
			api, err := a.apiFor(id, pc)
			if err == nil {
				_, err = api.LastEpisode(ctx, cfg.TitleTemplate)
			}
			out = append(out, CheckResult{id + " (đăng nhập)", err == nil, errStr(err)})
			continue
		}
		s, err := platform.KeySession(id, pc)
		if err == nil {
			err = dial(s.StreamURL)
		}
		out = append(out, CheckResult{id + " (stream key)", err == nil, errStr(err)})
	}
	if cfg.PlaceID == "" {
		out = append(out, CheckResult{"Game Roblox", false, "chưa nhập link game"})
	} else {
		out = append(out, CheckResult{"Game Roblox", true, firstNonEmpty(cfg.GameName, cfg.PlaceID)})
	}
	return out
}

func dial(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"rtmp": "1935", "rtmps": "443"}[u.Scheme]
	}
	if port == "" {
		return fmt.Errorf("địa chỉ server phải bắt đầu bằng rtmp:// hoặc rtmps://")
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort(u.Hostname(), port), 8*time.Second)
	if err != nil {
		return fmt.Errorf("không kết nối được %s: %v", u.Hostname(), err)
	}
	c.Close()
	return nil
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// ---------- lưu phiên ----------

func runPath() string {
	d, _ := config.Dir()
	return filepath.Join(d, "session.json")
}

func saveRun(r *liveRun) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return
	}
	p := runPath()
	os.WriteFile(p+".tmp", b, 0o600)
	os.Rename(p+".tmp", p)
}

func loadRun() *liveRun {
	b, err := os.ReadFile(runPath())
	if err != nil {
		return nil
	}
	var r liveRun
	if json.Unmarshal(b, &r) != nil {
		return nil
	}
	r.apis = map[string]platform.Platform{}
	return &r
}

func clearRun() { os.Remove(runPath()) }

func allEnded(r *liveRun) bool {
	for _, s := range r.Sessions {
		if s.ID != "" && !s.Ended {
			return false
		}
	}
	return true
}

// CloseSetup rời màn Cài đặt mà không lưu (chỉ khi đã cài đặt xong trước đó).
func (a *App) CloseSetup() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.phase == PhaseSetup && a.cfg.SetupDone {
		a.phase = PhaseReady
	}
}

// ---------- cập nhật ----------

// CheckUpdate hỏi GitHub có bản mới không (nil = đang mới nhất). Bản "dev" không kiểm tra.
func (a *App) CheckUpdate() (*update.Info, error) {
	if Version == "dev" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(a.ctx, 20*time.Second)
	defer cancel()
	info, err := update.Check(ctx, Version)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.upd = info
	a.mu.Unlock()
	if info != nil {
		a.logf("có bản mới %s", info.Version)
	}
	return info, nil
}

// ApplyUpdate tải bản mới, kiểm mã, thay exe rồi khởi động lại app.
func (a *App) ApplyUpdate() error {
	a.mu.Lock()
	info := a.upd
	busy := a.phase == PhaseCountdown || a.phase == PhaseStarting || a.phase == PhaseLive || a.phase == PhaseEnding
	if a.updating {
		a.mu.Unlock()
		return errors.New("đang cập nhật")
	}
	if busy {
		a.mu.Unlock()
		return errors.New("đang live, END xong rồi hãy cập nhật")
	}
	if info == nil {
		a.mu.Unlock()
		return errors.New("không có bản mới")
	}
	a.updating = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.updating = false
		a.mu.Unlock()
	}()

	a.logf("đang tải bản %s", info.Version)
	newPath, err := update.Download(a.ctx, info, func(done, total int64) {
		runtime.EventsEmit(a.ctx, "update-progress", map[string]int64{"done": done, "total": total})
	})
	if err != nil {
		a.logf("cập nhật lỗi: %v", err)
		return err
	}
	if err := update.Install(newPath); err != nil {
		a.logf("cập nhật lỗi: %v", err)
		return err
	}
	a.logf("đã cài bản %s, khởi động lại", info.Version)
	runtime.Quit(a.ctx)
	return nil
}
