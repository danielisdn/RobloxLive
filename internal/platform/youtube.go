package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	"google.golang.org/api/youtube/v3"

	"robloxlive/internal/config"
	"robloxlive/internal/episode"
)

var ytScopes = []string{youtube.YoutubeScope} // đủ cho live, thumbnail, playlist, đổi chế độ hiển thị

// YouTubeClientConfig đọc file client_secret*.json (loại "installed"/Desktop app).
func YouTubeClientConfig(file string) (*oauth2.Config, error) {
	if file == "" {
		return nil, errors.New("chưa chọn file client_secret.json của Google")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	c, err := google.ConfigFromJSON(b, ytScopes...)
	if err != nil {
		return nil, fmt.Errorf("file client_secret không hợp lệ: %w", err)
	}
	return c, nil
}

// ConnectYouTube: đăng nhập Google qua trình duyệt, lưu token vào keyring.
func ConnectYouTube(ctx context.Context, clientFile string, open func(string)) (id, title string, err error) {
	cfg, err := YouTubeClientConfig(clientFile)
	if err != nil {
		return "", "", err
	}
	verifier := oauth2.GenerateVerifier()
	code, redirect, err := LoopbackCode(ctx, "127.0.0.1:0", func(redirect, state string) string {
		cfg.RedirectURL = redirect
		return cfg.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.ApprovalForce,
			oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("prompt", "consent select_account"))
	}, open)
	if err != nil {
		return "", "", err
	}
	cfg.RedirectURL = redirect
	tok, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return "", "", fmt.Errorf("đổi mã đăng nhập: %w", err)
	}
	if tok.RefreshToken == "" {
		return "", "", errors.New("Google không trả refresh token; gỡ quyền app trong tài khoản Google rồi kết nối lại")
	}
	b, _ := json.Marshal(tok)
	if err := config.SetSecret(config.TokenName(config.YouTube), string(b)); err != nil {
		return "", "", err
	}
	yt := &YouTube{oauth: cfg, tok: tok}
	return yt.Channel(ctx)
}

type YouTube struct {
	pc    *config.PlatformCfg
	oauth *oauth2.Config
	tok   *oauth2.Token
	svc   *youtube.Service
}

// NewYouTube dựng client từ token đã lưu.
func NewYouTube(pc *config.PlatformCfg) (*YouTube, error) {
	cfg, err := YouTubeClientConfig(pc.ClientFile)
	if err != nil {
		return nil, err
	}
	raw, err := config.GetSecret(config.TokenName(config.YouTube))
	if err != nil {
		return nil, err
	}
	if raw == "" {
		return nil, errors.New("YouTube chưa đăng nhập")
	}
	var tok oauth2.Token
	if err := json.Unmarshal([]byte(raw), &tok); err != nil {
		return nil, err
	}
	return &YouTube{pc: pc, oauth: cfg, tok: &tok}, nil
}

func (y *YouTube) service(ctx context.Context) (*youtube.Service, error) {
	if y.svc != nil {
		return y.svc, nil
	}
	ts := y.oauth.TokenSource(context.Background(), y.tok)
	svc, err := youtube.NewService(ctx, option.WithTokenSource(ts))
	if err != nil {
		return nil, err
	}
	y.svc = svc
	return svc, nil
}

// Channel trả kênh đang đăng nhập.
func (y *YouTube) Channel(ctx context.Context) (string, string, error) {
	svc, err := y.service(ctx)
	if err != nil {
		return "", "", err
	}
	r, err := svc.Channels.List([]string{"snippet"}).Mine(true).Context(ctx).Do()
	if err != nil {
		return "", "", ytErr(err)
	}
	if len(r.Items) == 0 {
		return "", "", errors.New("tài khoản này chưa có kênh YouTube")
	}
	return r.Items[0].Id, r.Items[0].Snippet.Title, nil
}

type Playlist struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (y *YouTube) Playlists(ctx context.Context) ([]Playlist, error) {
	svc, err := y.service(ctx)
	if err != nil {
		return nil, err
	}
	var out []Playlist
	err = svc.Playlists.List([]string{"snippet"}).Mine(true).MaxResults(50).Context(ctx).
		Pages(ctx, func(r *youtube.PlaylistListResponse) error {
			for _, p := range r.Items {
				out = append(out, Playlist{p.Id, p.Snippet.Title})
			}
			return nil
		})
	return out, ytErr(err)
}

// LastThumbnailURL: ảnh bìa bài live gần nhất (để làm ảnh nền mẫu).
func (y *YouTube) LastThumbnailURL(ctx context.Context) (string, error) {
	b, err := y.recent(ctx)
	if err != nil || len(b) == 0 {
		return "", err
	}
	t := b[0].Snippet.Thumbnails
	for _, th := range []*youtube.Thumbnail{t.Maxres, t.Standard, t.High, t.Medium, t.Default} {
		if th != nil && th.Url != "" {
			return th.Url, nil
		}
	}
	return "", nil
}

func (y *YouTube) recent(ctx context.Context) ([]*youtube.LiveBroadcast, error) {
	svc, err := y.service(ctx)
	if err != nil {
		return nil, err
	}
	r, err := svc.LiveBroadcasts.List([]string{"snippet"}).BroadcastStatus("completed").
		BroadcastType("all").MaxResults(25).Context(ctx).Do()
	if err != nil {
		return nil, ytErr(err)
	}
	items := r.Items
	// Mới nhất trước.
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && startOf(items[j]) > startOf(items[j-1]); j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
	return items, nil
}

func startOf(b *youtube.LiveBroadcast) string {
	if b.Snippet.ActualStartTime != "" {
		return b.Snippet.ActualStartTime
	}
	return b.Snippet.ScheduledStartTime
}

func (y *YouTube) LastEpisode(ctx context.Context, tpl string) (int, error) {
	items, err := y.recent(ctx)
	if err != nil {
		return 0, err
	}
	best := 0
	for _, b := range items {
		if n, ok := episode.Parse(tpl, b.Snippet.Title); ok && n > best && n < 100000 {
			best = n
		}
	}
	return best, nil
}

func (y *YouTube) Create(ctx context.Context, p Post) (*Session, error) {
	svc, err := y.service(ctx)
	if err != nil {
		return nil, err
	}
	privacy := y.pc.Privacy
	if privacy == "" {
		privacy = "public"
	}
	latency := y.pc.Latency
	if latency == "" {
		latency = "low"
	}
	title := p.Title
	if r := []rune(title); len(r) > 100 {
		title = string(r[:100])
	}
	bc := &youtube.LiveBroadcast{
		Snippet: &youtube.LiveBroadcastSnippet{
			Title:              title,
			Description:        p.Description,
			ScheduledStartTime: time.Now().UTC().Format(time.RFC3339),
		},
		Status: &youtube.LiveBroadcastStatus{
			PrivacyStatus:           privacy,
			SelfDeclaredMadeForKids: y.pc.MadeForKids,
			ForceSendFields:         []string{"SelfDeclaredMadeForKids"},
		},
		ContentDetails: &youtube.LiveBroadcastContentDetails{
			EnableAutoStart:   true,
			EnableAutoStop:    false, // app tự kết thúc; tránh YouTube tự cắt khi mạng chập chờn
			EnableDvr:         y.pc.EnableDvr,
			RecordFromStart:   true,
			LatencyPreference: latency,
			MonitorStream:     &youtube.MonitorStreamInfo{EnableMonitorStream: googleapi.Bool(false)},
			ForceSendFields:   []string{"EnableAutoStop", "EnableDvr"},
		},
	}
	bc, err = svc.LiveBroadcasts.Insert([]string{"snippet", "status", "contentDetails"}, bc).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("tạo bài live: %w", ytErr(err))
	}
	s := &Session{Platform: config.YouTube, Mode: config.ModeAPI, ID: bc.Id,
		WatchURL: "https://www.youtube.com/watch?v=" + bc.Id}

	stream, err := y.stream(ctx, svc)
	if err != nil {
		return s, err
	}
	if _, err := svc.LiveBroadcasts.Bind(bc.Id, []string{"id", "contentDetails"}).StreamId(stream.Id).Context(ctx).Do(); err != nil {
		return s, fmt.Errorf("gắn luồng: %w", ytErr(err))
	}
	ing := stream.Cdn.IngestionInfo
	addr := ing.RtmpsIngestionAddress
	if addr == "" {
		addr = ing.IngestionAddress
	}
	s.StreamURL = strings.TrimRight(addr, "/") + "/" + ing.StreamName

	// Thẻ, danh mục (Gaming = 20). Bài live chính là 1 video cùng id.
	cat := y.pc.CategoryID
	if cat == "" {
		cat = "20"
	}
	if _, err := svc.Videos.Update([]string{"snippet"}, &youtube.Video{Id: bc.Id, Snippet: &youtube.VideoSnippet{
		Title: title, Description: p.Description, Tags: p.Tags, CategoryId: cat,
	}}).Context(ctx).Do(); err != nil {
		s.Error = "không đặt được thẻ/danh mục: " + ytErr(err).Error()
	}
	if len(p.Thumb) > 0 {
		if _, err := svc.Thumbnails.Set(bc.Id).Media(bytes.NewReader(p.Thumb), googleapi.ContentType("image/jpeg")).Context(ctx).Do(); err != nil {
			s.Error = "không đặt được thumbnail (kênh cần xác minh số điện thoại): " + ytErr(err).Error()
		}
	}
	return s, nil
}

// stream: dùng lại luồng cố định (stream key không đổi), chưa có thì tạo.
func (y *YouTube) stream(ctx context.Context, svc *youtube.Service) (*youtube.LiveStream, error) {
	if y.pc.StreamID != "" {
		r, err := svc.LiveStreams.List([]string{"id", "cdn", "status"}).Id(y.pc.StreamID).Context(ctx).Do()
		if err == nil && len(r.Items) > 0 {
			return r.Items[0], nil
		}
	}
	ls, err := svc.LiveStreams.Insert([]string{"snippet", "cdn", "contentDetails", "status"}, &youtube.LiveStream{
		Snippet:        &youtube.LiveStreamSnippet{Title: "RobloxLive"},
		Cdn:            &youtube.CdnSettings{IngestionType: "rtmp", Resolution: "variable", FrameRate: "variable"},
		ContentDetails: &youtube.LiveStreamContentDetails{IsReusable: true},
	}).Context(ctx).Do()
	if err != nil {
		return nil, fmt.Errorf("tạo luồng: %w", ytErr(err))
	}
	y.pc.StreamID = ls.Id // app sẽ lưu config
	return ls, nil
}

// GoLive: chờ YouTube nhận hình rồi chuyển bài sang LIVE (autoStart thường tự làm).
func (y *YouTube) GoLive(ctx context.Context, s *Session) error {
	svc, err := y.service(ctx)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	for {
		b, err := svc.LiveBroadcasts.List([]string{"status", "contentDetails"}).Id(s.ID).Context(ctx).Do()
		if err == nil && len(b.Items) > 0 {
			st := b.Items[0].Status.LifeCycleStatus
			switch st {
			case "live":
				s.Live = true
				return nil
			case "complete", "revoked":
				return fmt.Errorf("bài live đã ở trạng thái %s", st)
			case "ready", "testing":
				if active(ctx, svc, b.Items[0].ContentDetails.BoundStreamId) {
					svc.LiveBroadcasts.Transition("live", s.ID, []string{"status"}).Context(ctx).Do()
				}
			}
		}
		select {
		case <-ctx.Done():
			return errors.New("YouTube chưa nhận được hình sau 3 phút")
		case <-time.After(3 * time.Second):
		}
	}
}

func active(ctx context.Context, svc *youtube.Service, id string) bool {
	r, err := svc.LiveStreams.List([]string{"status"}).Id(id).Context(ctx).Do()
	return err == nil && len(r.Items) > 0 && r.Items[0].Status.StreamStatus == "active"
}

// End: kết thúc bài live, đổi bản ghi sang công khai nếu cài đặt bật, thêm vào playlist.
func (y *YouTube) End(ctx context.Context, s *Session) error {
	svc, err := y.service(ctx)
	if err != nil {
		return err
	}
	var errs []string
	if _, err := svc.LiveBroadcasts.Transition("complete", s.ID, []string{"status"}).Context(ctx).Do(); err != nil {
		// Chưa từng lên live (ready) thì không complete được: xoá bài rỗng thay vì để rác.
		if b, e2 := svc.LiveBroadcasts.List([]string{"status"}).Id(s.ID).Context(ctx).Do(); e2 == nil && len(b.Items) > 0 {
			switch b.Items[0].Status.LifeCycleStatus {
			case "complete":
			case "ready", "created", "testing":
				if svc.LiveBroadcasts.Delete(s.ID).Context(ctx).Do() == nil {
					s.Ended = true
					return nil
				}
				errs = append(errs, "kết thúc: "+ytErr(err).Error())
			default:
				errs = append(errs, "kết thúc: "+ytErr(err).Error())
			}
		} else {
			errs = append(errs, "kết thúc: "+ytErr(err).Error())
		}
	}
	if y.pc.PublicAfter && y.pc.Privacy != "public" {
		v, err := svc.Videos.List([]string{"status"}).Id(s.ID).Context(ctx).Do()
		if err == nil && len(v.Items) > 0 {
			st := v.Items[0].Status
			st.PrivacyStatus = "public"
			st.PublishAt = ""
			if _, err := svc.Videos.Update([]string{"status"}, &youtube.Video{Id: s.ID, Status: st}).Context(ctx).Do(); err != nil {
				errs = append(errs, "đổi công khai: "+ytErr(err).Error())
			}
		} else if err != nil {
			errs = append(errs, "đọc video: "+ytErr(err).Error())
		}
	}
	if y.pc.PlaylistID != "" {
		_, err := svc.PlaylistItems.Insert([]string{"snippet"}, &youtube.PlaylistItem{Snippet: &youtube.PlaylistItemSnippet{
			PlaylistId: y.pc.PlaylistID,
			ResourceId: &youtube.ResourceId{Kind: "youtube#video", VideoId: s.ID},
		}}).Context(ctx).Do()
		if err != nil {
			errs = append(errs, "thêm playlist: "+ytErr(err).Error())
		}
	}
	s.Ended = true
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// ytErr rút gọn lỗi API thành câu dễ hiểu.
func ytErr(err error) error {
	var ge *googleapi.Error
	if errors.As(err, &ge) {
		reason := ""
		if len(ge.Errors) > 0 {
			reason = ge.Errors[0].Reason
		}
		switch reason {
		case "liveStreamingNotEnabled":
			return errors.New("kênh chưa bật tính năng phát trực tiếp (bật trong YouTube Studio, chờ tối đa 24 giờ)")
		case "quotaExceeded":
			return errors.New("đã hết hạn mức API YouTube hôm nay")
		case "insufficientPermissions", "forbidden":
			return fmt.Errorf("không đủ quyền (%s); kết nối lại YouTube", reason)
		}
		return fmt.Errorf("YouTube %d %s: %s", ge.Code, reason, ge.Message)
	}
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		return errors.New("phiên đăng nhập YouTube hết hạn; vào Cài đặt bấm Kết nối lại")
	}
	return err
}

// Discard xoá bài live chưa phát (khi người dùng huỷ đếm ngược / lỗi trước khi lên sóng).
func (y *YouTube) Discard(ctx context.Context, s *Session) error {
	svc, err := y.service(ctx)
	if err != nil {
		return err
	}
	return ytErr(svc.LiveBroadcasts.Delete(s.ID).Context(ctx).Do())
}
