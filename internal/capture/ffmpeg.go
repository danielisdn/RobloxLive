package capture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"robloxlive/internal/config"
)

const createNoWindow = 0x08000000

// FFmpeg tìm ffmpeg.exe: cạnh file app → bản nhúng sẵn trong app (bung ra lần đầu) → PATH.
func FFmpeg() (string, error) {
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for _, p := range []string{filepath.Join(dir, "ffmpeg.exe"), filepath.Join(dir, "bin", "ffmpeg.exe")} {
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
		}
	}
	if p, err := bundled(); p != "" || err != nil {
		return p, err
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p, nil
	}
	return "", errors.New("không tìm thấy ffmpeg.exe (đặt cạnh RobloxLive.exe)")
}

func command(ctx context.Context, bin string, args ...string) *exec.Cmd {
	var c *exec.Cmd
	if ctx != nil {
		c = exec.CommandContext(ctx, bin, args...)
	} else {
		c = exec.Command(bin, args...)
	}
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return c
}

// Encoder IDs.
var encoderOrder = []string{"nvenc", "qsv", "amf", "x264"}

var encoderCodec = map[string]string{
	"nvenc": "h264_nvenc", "qsv": "h264_qsv", "amf": "h264_amf", "x264": "libx264",
}

// DetectEncoders thử mã hoá vài khung để biết bộ mã hoá nào chạy được trên máy này.
func DetectEncoders(ctx context.Context) []string {
	bin, err := FFmpeg()
	if err != nil {
		return nil
	}
	var ok []string
	for _, e := range encoderOrder {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		c := command(cctx, bin, "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "color=c=black:s=1280x720:r=30", "-frames:v", "5",
			"-c:v", encoderCodec[e], "-f", "null", "-")
		if c.Run() == nil {
			ok = append(ok, e)
		}
		cancel()
	}
	return ok
}

// ResolveEncoder: "auto" → bộ mã hoá GPU đầu tiên chạy được.
func ResolveEncoder(want string, available []string) string {
	if want != "" && want != "auto" {
		for _, a := range available {
			if a == want {
				return want
			}
		}
	}
	if len(available) > 0 {
		return available[0]
	}
	return "x264"
}

func videoEncArgs(enc string, v config.Video) []string {
	b := strconv.Itoa(v.BitrateKbps) + "k"
	buf := strconv.Itoa(v.BitrateKbps*2) + "k"
	gop := strconv.Itoa(v.FPS * 2) // keyframe 2 giây (YouTube/Facebook yêu cầu)
	common := []string{"-b:v", b, "-maxrate", b, "-bufsize", buf, "-g", gop, "-keyint_min", gop}
	switch enc {
	case "nvenc":
		return append([]string{"-c:v", "h264_nvenc", "-preset", "p5", "-tune", "ll", "-rc", "cbr",
			"-profile:v", "high", "-bf", "2", "-forced-idr", "1"}, common...)
	case "qsv":
		return append([]string{"-c:v", "h264_qsv", "-preset", "faster", "-profile:v", "high"}, common...)
	case "amf":
		return append([]string{"-c:v", "h264_amf", "-usage", "lowlatency", "-rc", "cbr",
			"-quality", "balanced", "-profile:v", "high"}, common...)
	default:
		return append([]string{"-c:v", "libx264", "-preset", "veryfast", "-profile:v", "high",
			"-x264-params", "nal-hrd=cbr:force-cfr=1", "-sc_threshold", "0"}, common...)
	}
}

// videoInput: nguồn hình qua lavfi (gfxcapture = 1 cửa sổ, ddagrab = cả màn hình).
func videoInput(v config.Video, windowExe string) []string {
	var src string
	if v.Source == "screen" {
		src = fmt.Sprintf("ddagrab=output_idx=%d:framerate=%d:draw_mouse=0", v.MonitorIdx, v.FPS)
	} else {
		// window_exe khớp regex với tên exe (không phân biệt hoa thường).
		sel := "window_exe=(?i).*" + strings.ReplaceAll(regexp.QuoteMeta(windowExe), `\.`, ".") + "$"
		if strings.HasPrefix(windowExe, "hwnd:") {
			sel = "hwnd=" + strings.TrimPrefix(windowExe, "hwnd:")
		}
		src = fmt.Sprintf("gfxcapture=%s:max_framerate=%d:capture_cursor=0:resize_mode=scale_aspect", sel, v.FPS)
	}
	chain := fmt.Sprintf("%s,hwdownload,format=bgra,scale=%d:%d:force_original_aspect_ratio=decrease,"+
		"pad=%d:%d:-1:-1:color=black,fps=%d,format=yuv420p", src, v.Width, v.Height, v.Width, v.Height, v.FPS)
	return []string{"-thread_queue_size", "512", "-f", "lavfi", "-i", chain}
}

// EncoderArgs dựng lệnh ffmpeg mã hoá 1 lần ra MPEG-TS trên stdout.
// audioPipes: đường dẫn named pipe PCM theo thứ tự [system, mic]; vols tương ứng (%).
func EncoderArgs(v config.Video, enc, windowExe string, audioPipes []string, vols []int) []string {
	args := []string{"-hide_banner", "-loglevel", "warning", "-nostats", "-progress", "pipe:2", "-stats_period", "1"}
	args = append(args, videoInput(v, windowExe)...)
	for _, p := range audioPipes {
		args = append(args, "-thread_queue_size", "1024",
			"-f", "s16le", "-ar", strconv.Itoa(SampleRate), "-ac", strconv.Itoa(Channels), "-i", p)
	}
	var fc string
	switch len(audioPipes) {
	case 0:
		args = append(args, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo")
		fc = "[1:a]anull[aout]"
	case 1:
		fc = fmt.Sprintf("[1:a]volume=%.2f,aresample=async=1000[aout]", float64(vols[0])/100)
	default:
		fc = fmt.Sprintf("[1:a]volume=%.2f[a1];[2:a]volume=%.2f[a2];[a1][a2]amix=inputs=2:normalize=0:dropout_transition=0,aresample=async=1000[aout]",
			float64(vols[0])/100, float64(vols[1])/100)
	}
	args = append(args, "-filter_complex", fc, "-map", "0:v", "-map", "[aout]")
	args = append(args, videoEncArgs(enc, v)...)
	args = append(args, "-c:a", "aac", "-b:a", strconv.Itoa(v.AudioKbps)+"k", "-ar", "48000", "-ac", "2",
		"-f", "mpegts", "-muxdelay", "0", "-mpegts_flags", "+resend_headers", "pipe:1")
	return args
}

// PushArgs: chép nguyên luồng MPEG-TS từ stdin sang 1 đích RTMP(S).
func PushArgs(url string) []string {
	return []string{"-hide_banner", "-loglevel", "warning", "-nostats",
		"-f", "mpegts", "-i", "pipe:0", "-map", "0", "-c", "copy",
		"-f", "flv", "-flvflags", "no_duration_filesize", url}
}

// JoinURL ghép server + key thành URL RTMP.
func JoinURL(server, key string) string {
	if key == "" {
		return server
	}
	if strings.HasSuffix(server, "/") {
		return server + key
	}
	return server + "/" + key
}

// Probe kiểm tra nhanh lệnh ffmpeg: chạy args (thêm -t) và trả lỗi nếu có.
func Probe(ctx context.Context, args []string) error {
	bin, err := FFmpeg()
	if err != nil {
		return err
	}
	c := command(ctx, bin, args...)
	var stderr bytes.Buffer
	c.Stderr = &stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("%v: %s", err, tail(stderr.String(), 600))
	}
	return nil
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}
