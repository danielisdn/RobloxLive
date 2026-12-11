// Package thumb ghép chữ số tập lên ảnh nền thành thumbnail 1280x720 JPEG.
package thumb

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/fogleman/gg"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"robloxlive/internal/config"
)

const (
	W        = 1280
	H        = 720
	maxBytes = 2_000_000 // giới hạn thumbnail YouTube
)

// Render vẽ text (đã thay số tập) lên ảnh nền base. base rỗng = nền xám đậm.
func Render(base, text string, st config.ThumbStyle) ([]byte, error) {
	canvas := image.NewRGBA(image.Rect(0, 0, W, H))
	if base != "" {
		src, err := load(base)
		if err != nil {
			return nil, fmt.Errorf("đọc ảnh nền: %w", err)
		}
		cover(canvas, src)
	} else {
		draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.RGBA{30, 30, 40, 255}), image.Point{}, draw.Src)
	}

	dc := gg.NewContextForRGBA(canvas)
	if strings.TrimSpace(text) != "" {
		size := st.Size * H
		if size < 12 {
			size = 12
		}
		if err := loadFont(dc, st.FontFile, size); err != nil {
			return nil, err
		}
		// Thu nhỏ nếu chữ tràn ngang.
		if w, _ := dc.MeasureString(text); w > W*0.94 {
			size *= W * 0.94 / w
			if err := loadFont(dc, st.FontFile, size); err != nil {
				return nil, err
			}
		}
		x, y := st.X*W, st.Y*H
		stroke := st.Stroke * size
		if stroke > 0 {
			dc.SetColor(parseHex(st.StrokeColor, color.Black))
			// Viền: vẽ chữ lệch quanh một vòng tròn.
			steps := 24
			for i := 0; i < steps; i++ {
				ax, ay := circle(i, steps)
				dc.DrawStringAnchored(text, x+ax*stroke, y+ay*stroke, 0.5, 0.5)
			}
		}
		dc.SetColor(parseHex(st.Color, color.White))
		dc.DrawStringAnchored(text, x, y, 0.5, 0.5)
	}

	for q := 92; q >= 50; q -= 8 {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: q}); err != nil {
			return nil, err
		}
		if buf.Len() < maxBytes {
			return buf.Bytes(), nil
		}
	}
	return nil, errors.New("thumbnail vẫn quá 2MB")
}

func load(p string) (image.Image, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

// cover: phủ kín khung 16:9, cắt phần thừa ở giữa.
func cover(dst *image.RGBA, src image.Image) {
	sb := src.Bounds()
	sw, sh := float64(sb.Dx()), float64(sb.Dy())
	scale := max(W/sw, H/sh)
	cw, ch := W/scale, H/scale
	x0 := sb.Min.X + int((sw-cw)/2)
	y0 := sb.Min.Y + int((sh-ch)/2)
	crop := image.Rect(x0, y0, x0+int(cw), y0+int(ch))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)
}

// Font mặc định: font đậm có đủ dấu tiếng Việt, có sẵn trên mọi Windows.
var windowsFonts = []string{"segoeuib.ttf", "arialbd.ttf", "tahomabd.ttf", "verdanab.ttf"}

func loadFont(dc *gg.Context, file string, size float64) error {
	if file != "" {
		return dc.LoadFontFace(file, size)
	}
	dir := filepath.Join(os.Getenv("WINDIR"), "Fonts")
	for _, f := range windowsFonts {
		if err := dc.LoadFontFace(filepath.Join(dir, f), size); err == nil {
			return nil
		}
	}
	// Dự phòng: Go Bold (thiếu một số dấu tiếng Việt chồng).
	return loadGoBold(dc, size)
}

func parseHex(s string, def color.Color) color.Color {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return def
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return def
	}
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

