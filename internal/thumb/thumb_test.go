package thumb

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"robloxlive/internal/config"
)

func TestRender(t *testing.T) {
	// Ảnh nền 4:3 để kiểm tra cắt phủ 16:9.
	src := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			src.Set(x, y, color.RGBA{uint8(x), uint8(y), 120, 255})
		}
	}
	p := filepath.Join(t.TempDir(), "base.png")
	f, _ := os.Create(p)
	png.Encode(f, src)
	f.Close()

	st := config.Default().ThumbStyle
	out, err := Render(p, "TẬP 13", st)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) >= maxBytes {
		t.Fatalf("size %d", len(out))
	}
	img, format, err := image.Decode(bytes.NewReader(out))
	if err != nil || format != "jpeg" {
		t.Fatal(err, format)
	}
	if b := img.Bounds(); b.Dx() != W || b.Dy() != H {
		t.Fatalf("bounds %v", b)
	}
	if os.Getenv("THUMB_OUT") != "" {
		os.WriteFile(os.Getenv("THUMB_OUT"), out, 0o644)
	}
}
