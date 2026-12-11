package capture

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Microsoft/go-winio"

	"robloxlive/internal/config"
)

// Target là 1 đích phát.
type Target struct {
	Platform string
	URL      string
}

// TargetStatus báo trạng thái 1 đích.
type TargetStatus struct {
	Platform string `json:"platform"`
	State    string `json:"state"` // connecting | live | retrying | failed
	Kbps     int    `json:"kbps"`
	Retries  int    `json:"retries"`
	Error    string `json:"error,omitempty"`
}

// Stats báo trạng thái bộ mã hoá.
type Stats struct {
	Running   bool           `json:"running"`
	FPS       float64        `json:"fps"`
	Kbps      float64        `json:"kbps"`
	Dropped   int            `json:"dropped"`
	Speed     string         `json:"speed"`
	Restarts  int            `json:"restarts"`
	Error     string         `json:"error,omitempty"`
	AudioErr  string         `json:"audioError,omitempty"`
	Targets   []TargetStatus `json:"targets"`
	Encoder   string         `json:"encoder"`
	Stalled   bool           `json:"stalled"` // vài giây không có hình mới
	StartedAt time.Time      `json:"startedAt"`
}

type Options struct {
	Video     config.Video
	Encoder   string // đã resolve
	WindowExe string // vd RobloxPlayerBeta.exe
	Targets   []Target
	OnStats   func(Stats)
	Log       func(string)
}

// Pipeline: thu âm → mã hoá 1 lần → chia cho từng đích (mỗi đích 1 ffmpeg copy, tự nối lại).
type Pipeline struct {
	opt    Options
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu    sync.Mutex
	stats Stats
	push  []*pusher

	produced atomic.Int64 // tổng byte bộ mã hoá đã xuất
}

func Start(parent context.Context, opt Options) (*Pipeline, error) {
	if _, err := FFmpeg(); err != nil {
		return nil, err
	}
	if len(opt.Targets) == 0 {
		return nil, fmt.Errorf("chưa có nền tảng nào để phát")
	}
	if opt.Log == nil {
		opt.Log = func(string) {}
	}
	ctx, cancel := context.WithCancel(parent)
	p := &Pipeline{opt: opt, cancel: cancel}
	p.stats = Stats{Encoder: opt.Encoder, StartedAt: time.Now()}
	for _, t := range opt.Targets {
		ps := &pusher{t: t, in: make(chan []byte, 512), log: opt.Log}
		ps.st.Store(&TargetStatus{Platform: t.Platform, State: "connecting"})
		p.push = append(p.push, ps)
		p.wg.Add(1)
		go func() { defer p.wg.Done(); ps.run(ctx) }()
	}
	p.wg.Add(2)
	go func() { defer p.wg.Done(); p.encodeLoop(ctx) }()
	go func() { defer p.wg.Done(); p.report(ctx) }()
	return p, nil
}

// Stop dừng tất cả và chờ tiến trình con thoát.
func (p *Pipeline) Stop() {
	p.cancel()
	p.wg.Wait()
}

func (p *Pipeline) Stats() Stats {
	p.mu.Lock()
	s := p.stats
	p.mu.Unlock()
	s.Targets = nil
	for _, ps := range p.push {
		s.Targets = append(s.Targets, *ps.st.Load())
	}
	return s
}

func (p *Pipeline) report(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	var lastSent int64
	stall := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for _, ps := range p.push {
				ps.tick()
			}
			// Không có dữ liệu mới từ bộ mã hoá vài giây = mất hình (cửa sổ thu nhỏ, game treo...).
			sent := p.produced.Load()
			p.mu.Lock()
			if sent == lastSent && p.stats.Running {
				stall++
				if stall >= 4 {
					p.stats.Stalled = true
				}
			} else {
				stall = 0
				p.stats.Stalled = false
			}
			p.mu.Unlock()
			lastSent = sent
			if p.opt.OnStats != nil {
				p.opt.OnStats(p.Stats())
			}
		}
	}
}

func (p *Pipeline) setErr(err string) {
	p.mu.Lock()
	p.stats.Error = err
	p.mu.Unlock()
}

// encodeLoop chạy bộ mã hoá, chết thì khởi lại (tối đa 20 lần liên tiếp nhanh).
func (p *Pipeline) encodeLoop(ctx context.Context) {
	fails := 0
	for ctx.Err() == nil {
		start := time.Now()
		err := p.encodeOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > time.Minute {
			fails = 0
		}
		fails++
		p.mu.Lock()
		p.stats.Running = false
		p.stats.Restarts++
		p.mu.Unlock()
		msg := "bộ mã hoá dừng"
		if err != nil {
			msg = err.Error()
		}
		p.setErr(msg)
		p.opt.Log("encoder: " + msg)
		if fails >= 20 {
			p.setErr("bộ mã hoá lỗi liên tục, đã dừng: " + msg)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(min(fails, 5)) * time.Second):
		}
	}
}

var pipeSeq atomic.Int64

func (p *Pipeline) encodeOnce(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	v := p.opt.Video

	// Âm thanh: mỗi nguồn 1 named pipe, ffmpeg đọc như file.
	var pipes []string
	var vols []int
	var listeners []net.Listener
	type src struct {
		s   AudioSource
		vol int
	}
	var srcs []src
	if v.SystemAudio {
		srcs = append(srcs, src{SystemAudio, v.SystemVol})
	}
	if v.Mic {
		srcs = append(srcs, src{MicAudio, v.MicVol})
	}
	var audioWG sync.WaitGroup
	// Thứ tự khi thoát (LIFO): huỷ ctx → đóng pipe (gỡ Accept đang chờ) → chờ goroutine âm thanh.
	defer audioWG.Wait()
	defer func() {
		for _, l := range listeners {
			l.Close()
		}
	}()
	defer cancel()
	for _, s := range srcs {
		name := fmt.Sprintf(`\\.\pipe\robloxlive-%d-%d-%s`, os.Getpid(), pipeSeq.Add(1), s.s)
		l, err := winio.ListenPipe(name, &winio.PipeConfig{OutputBufferSize: 1 << 20})
		if err != nil {
			return fmt.Errorf("tạo pipe âm thanh: %w", err)
		}
		listeners = append(listeners, l)
		pipes = append(pipes, name)
		vols = append(vols, s.vol)
		audioWG.Add(1)
		go func(l net.Listener, s AudioSource) {
			defer audioWG.Done()
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() { <-ctx.Done(); conn.Close() }()
			if err := CaptureAudio(ctx, s, conn); err != nil && ctx.Err() == nil {
				p.mu.Lock()
				p.stats.AudioErr = string(s) + ": " + err.Error()
				p.mu.Unlock()
				p.opt.Log("audio " + string(s) + ": " + err.Error())
				// Giữ pipe sống bằng khoảng lặng để ffmpeg không kẹt.
				writeSilence(ctx, conn)
			}
		}(l, s.s)
	}

	bin, _ := FFmpeg()
	args := EncoderArgs(v, p.opt.Encoder, p.opt.WindowExe, pipes, vols)
	p.opt.Log("ffmpeg " + strings.Join(args, " "))
	cmd := command(ctx, bin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	p.mu.Lock()
	p.stats.Running = true
	p.stats.Error = ""
	p.mu.Unlock()

	lastErr := make(chan string, 1)
	go p.readProgress(stderr, lastErr)

	buf := make([]byte, 188*350)
	for {
		n, rerr := stdout.Read(buf)
		if n > 0 {
			p.produced.Add(int64(n))
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			for _, ps := range p.push {
				ps.feed(chunk)
			}
		}
		if rerr != nil {
			break
		}
	}
	werr := cmd.Wait()
	select {
	case m := <-lastErr:
		if m != "" {
			return fmt.Errorf("%s", m)
		}
	case <-time.After(500 * time.Millisecond):
	}
	return werr
}

// readProgress đọc -progress key=value và các dòng cảnh báo.
func (p *Pipeline) readProgress(r io.Reader, lastErr chan<- string) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	var last string
	for sc.Scan() {
		line := sc.Text()
		k, val, ok := strings.Cut(line, "=")
		if ok && !strings.Contains(k, " ") {
			p.mu.Lock()
			switch k {
			case "fps":
				p.stats.FPS, _ = strconv.ParseFloat(val, 64)
			case "bitrate":
				p.stats.Kbps, _ = strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(val), "kbits/s"), 64)
			case "drop_frames":
				p.stats.Dropped, _ = strconv.Atoi(val)
			case "speed":
				p.stats.Speed = strings.TrimSpace(val)
			}
			p.mu.Unlock()
			continue
		}
		if strings.TrimSpace(line) != "" {
			last = line
			p.opt.Log("ffmpeg: " + line)
		}
	}
	lastErr <- last
}

func writeSilence(ctx context.Context, w io.Writer) {
	buf := make([]byte, SampleRate/50*bytesPerFr) // 20 ms
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := w.Write(buf); err != nil {
				return
			}
		}
	}
}

// pusher: 1 ffmpeg chép luồng tới 1 đích, tự nối lại.
type pusher struct {
	t       Target
	in      chan []byte
	st      atomic.Pointer[TargetStatus]
	bytes   atomic.Int64
	log     func(string)
	retries int
}

func (ps *pusher) feed(b []byte) {
	select {
	case ps.in <- b:
	default: // đích chậm: bỏ gói còn hơn kéo chậm cả nhóm
	}
}

func (ps *pusher) set(state, errMsg string) {
	cur := *ps.st.Load()
	cur.State, cur.Error, cur.Retries = state, errMsg, ps.retries
	ps.st.Store(&cur)
}

func (ps *pusher) tick() {
	cur := *ps.st.Load()
	cur.Kbps = int(ps.bytes.Swap(0) * 8 / 1000)
	ps.st.Store(&cur)
}

func (ps *pusher) run(ctx context.Context) {
	bin, _ := FFmpeg()
	for ctx.Err() == nil {
		start := time.Now()
		err := ps.once(ctx, bin)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > 2*time.Minute {
			ps.retries = 0
		}
		ps.retries++
		msg := "mất kết nối"
		if err != nil {
			msg = err.Error()
		}
		ps.log(ps.t.Platform + ": " + msg)
		if ps.retries > 30 {
			ps.set("failed", msg)
			for ctx.Err() == nil { // xả dữ liệu để không giữ bộ nhớ
				select {
				case <-ctx.Done():
				case <-ps.in:
				}
			}
			return
		}
		ps.set("retrying", msg)
		wait := time.Duration(min(ps.retries, 10)) * time.Second
		deadline := time.After(wait)
	drain:
		for {
			select {
			case <-ctx.Done():
				return
			case <-ps.in:
			case <-deadline:
				break drain
			}
		}
	}
}

func (ps *pusher) once(parent context.Context, bin string) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	cmd := command(ctx, bin, PushArgs(ps.t.URL)...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	ps.set("connecting", "")
	errc := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stderr)
		var last string
		for sc.Scan() {
			if l := strings.TrimSpace(sc.Text()); l != "" {
				last = redact(l, ps.t.URL)
			}
		}
		errc <- last
	}()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	started := time.Now()
	live := false
	for {
		select {
		case <-ctx.Done():
			stdin.Close()
			<-done
			return nil
		case werr := <-done:
			msg := <-errc
			if msg != "" {
				return fmt.Errorf("%s", msg)
			}
			return werr
		case b := <-ps.in:
			if _, err := stdin.Write(b); err != nil {
				cancel()
				<-done
				return fmt.Errorf("%s", <-errc)
			}
			ps.bytes.Add(int64(len(b)))
			if !live && time.Since(started) > 4*time.Second {
				live = true
				ps.set("live", "")
			}
		}
	}
}

// redact: không để stream key lọt vào log / giao diện.
func redact(s, url string) string {
	if i := strings.LastIndex(url, "/"); i >= 0 && i < len(url)-1 {
		if key := url[i+1:]; len(key) > 4 {
			s = strings.ReplaceAll(s, key, "****")
		}
	}
	return s
}
