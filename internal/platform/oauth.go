package platform

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// LoopbackCode mở trình duyệt tới authURL(redirect) và chờ trình duyệt quay về
// http://<addr>/?code=...&state=... Trả về code và redirect URI đã dùng.
// addr "127.0.0.1:0" = cổng ngẫu nhiên.
func LoopbackCode(ctx context.Context, addr string, authURL func(redirect, state string) string,
	open func(string)) (code, redirect string, err error) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return "", "", fmt.Errorf("mở cổng đăng nhập: %w", err)
	}
	host := "127.0.0.1"
	if h, _, _ := net.SplitHostPort(addr); h == "localhost" {
		host = "localhost"
	}
	redirect = fmt.Sprintf("http://%s:%d/", host, l.Addr().(*net.TCPAddr).Port)
	b := make([]byte, 16)
	rand.Read(b)
	state := hex.EncodeToString(b)

	type res struct {
		code string
		err  error
	}
	ch := make(chan res, 1)
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("state") == "" && q.Get("code") == "" && q.Get("error") == "" {
			http.NotFound(w, r) // favicon...
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if q.Get("state") != state {
			fmt.Fprint(w, page("Sai phiên đăng nhập, hãy thử lại trong app."))
			select {
			case ch <- res{err: errors.New("sai state")}:
			default:
			}
			return
		}
		if e := q.Get("error"); e != "" {
			fmt.Fprint(w, page("Đăng nhập bị huỷ. Bạn có thể đóng tab này."))
			select {
			case ch <- res{err: fmt.Errorf("đăng nhập bị huỷ: %s %s", e, q.Get("error_description"))}:
			default:
			}
			return
		}
		fmt.Fprint(w, page("Đã kết nối xong. Đóng tab này và quay lại RobloxLive."))
		select {
		case ch <- res{code: q.Get("code")}:
		default:
		}
	})}
	go srv.Serve(l)
	defer srv.Close()

	open(authURL(redirect, state))
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	select {
	case <-ctx.Done():
		return "", "", errors.New("hết thời gian chờ đăng nhập")
	case r := <-ch:
		return r.code, redirect, r.err
	}
}

func page(msg string) string {
	return `<!doctype html><meta charset="utf-8"><title>RobloxLive</title>
<body style="font-family:Segoe UI,sans-serif;background:#111;color:#eee;display:grid;place-items:center;height:100vh;margin:0">
<h2>` + msg + `</h2></body>`
}
