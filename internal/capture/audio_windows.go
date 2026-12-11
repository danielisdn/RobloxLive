package capture

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

// Định dạng PCM ghi ra cho ffmpeg: s16le 48 kHz stereo.
const (
	SampleRate = 48000
	Channels   = 2
	bytesPerFr = 4
)

const (
	autoConvertPCM        = 0x80000000
	srcDefaultQuality     = 0x08000000
	waveFormatIEEEFloat   = 3
	waveFormatExtensible  = 0xFFFE
	refTimesPerSec        = 10_000_000
	bufferDuration        = refTimesPerSec / 5 // 200 ms
	silentFlag            = wca.AUDCLNT_BUFFERFLAGS_SILENT
)

// AudioSource: "system" (âm thanh đang phát ra loa, loopback) hoặc "mic".
type AudioSource string

const (
	SystemAudio AudioSource = "system"
	MicAudio    AudioSource = "mic"
)

// CaptureAudio đọc thiết bị mặc định qua WASAPI và ghi PCM s16le 48k stereo vào w
// cho tới khi ctx bị huỷ. Loopback không phát gói khi máy im lặng, nên hàm tự chèn
// khoảng lặng theo đồng hồ để dòng âm thanh luôn liên tục (giữ đồng bộ với hình).
func CaptureAudio(ctx context.Context, src AudioSource, w io.Writer) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		if oe, ok := err.(*ole.OleError); !ok || oe.Code() != 1 { // S_FALSE = đã init
			return fmt.Errorf("CoInitializeEx: %w", err)
		}
	}
	defer ole.CoUninitialize()

	var mmde *wca.IMMDeviceEnumerator
	if err := wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, wca.CLSCTX_ALL, wca.IID_IMMDeviceEnumerator, &mmde); err != nil {
		return fmt.Errorf("MMDeviceEnumerator: %w", err)
	}
	defer mmde.Release()

	flow := uint32(wca.ERender)
	if src == MicAudio {
		flow = wca.ECapture
	}
	var mmd *wca.IMMDevice
	if err := mmde.GetDefaultAudioEndpoint(flow, wca.EConsole, &mmd); err != nil {
		return fmt.Errorf("không có thiết bị âm thanh mặc định (%s): %w", src, err)
	}
	defer mmd.Release()

	var ac *wca.IAudioClient
	if err := mmd.Activate(wca.IID_IAudioClient, wca.CLSCTX_ALL, nil, &ac); err != nil {
		return fmt.Errorf("IAudioClient: %w", err)
	}
	defer ac.Release()

	want := &wca.WAVEFORMATEX{
		WFormatTag:      wca.WAVE_FORMAT_PCM,
		NChannels:       Channels,
		NSamplesPerSec:  SampleRate,
		WBitsPerSample:  16,
		NBlockAlign:     bytesPerFr,
		NAvgBytesPerSec: SampleRate * bytesPerFr,
	}
	flags := uint32(autoConvertPCM | srcDefaultQuality)
	if src == SystemAudio {
		flags |= wca.AUDCLNT_STREAMFLAGS_LOOPBACK
	}
	if err := ac.Initialize(wca.AUDCLNT_SHAREMODE_SHARED, flags, bufferDuration, 0, want, nil); err != nil {
		return fmt.Errorf("khởi tạo âm thanh %s: %w", src, err)
	}

	var acc *wca.IAudioCaptureClient
	if err := ac.GetService(wca.IID_IAudioCaptureClient, &acc); err != nil {
		return fmt.Errorf("IAudioCaptureClient: %w", err)
	}
	defer acc.Release()

	if err := ac.Start(); err != nil {
		return fmt.Errorf("bắt đầu thu âm: %w", err)
	}
	defer ac.Stop()

	start := time.Now()
	var written int64 // số frame đã ghi
	silence := make([]byte, SampleRate/10*bytesPerFr)
	out := make([]byte, 0, SampleRate*bytesPerFr)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		out = out[:0]
		for {
			var next uint32
			if err := acc.GetNextPacketSize(&next); err != nil {
				return fmt.Errorf("đọc âm thanh: %w", err)
			}
			if next == 0 {
				break
			}
			var data *byte
			var frames, fl uint32
			var devPos, qpc uint64
			if err := acc.GetBuffer(&data, &frames, &fl, &devPos, &qpc); err != nil {
				return fmt.Errorf("GetBuffer: %w", err)
			}
			n := int(frames) * bytesPerFr
			if fl&silentFlag != 0 || data == nil {
				out = append(out, make([]byte, n)...)
			} else {
				out = append(out, unsafe.Slice(data, n)...)
			}
			if err := acc.ReleaseBuffer(frames); err != nil {
				return fmt.Errorf("ReleaseBuffer: %w", err)
			}
		}
		written += int64(len(out) / bytesPerFr)
		// Chèn khoảng lặng nếu thiết bị không gửi gì (chừa 50 ms trễ).
		expected := int64(time.Since(start).Seconds()*SampleRate) - SampleRate/20
		for written < expected {
			gap := expected - written
			if gap > int64(len(silence)/bytesPerFr) {
				gap = int64(len(silence) / bytesPerFr)
			}
			out = append(out, silence[:gap*bytesPerFr]...)
			written += gap
		}
		if len(out) > 0 {
			if _, err := w.Write(out); err != nil {
				return err
			}
		}
	}
}
