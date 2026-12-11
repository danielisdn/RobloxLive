//go:build bundle

package capture

import _ "embed"

// Tạo bởi scripts/build-release.ps1 (không đưa lên git).
//
//go:embed ffbin/ffmpeg.exe.gz
var embedded []byte

func init() { ffmpegGz = embedded }
