package main

import (
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

// Version được gắn lúc build bản phát hành: -ldflags "-X main.Version=0.2.0".
// "dev" = bản tự build, không tự kiểm tra cập nhật.
var Version = "dev"

func main() {
	app := NewApp()
	err := wails.Run(&options.App{
		Title:     "RobloxLive " + Version,
		Width:     1100,
		Height:    780,
		MinWidth:  900,
		MinHeight: 640,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour:   &options.RGBA{R: 16, G: 17, B: 22, A: 1},
		OnStartup:          app.startup,
		OnShutdown:         app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: "robloxlive-6c1e2f"},
		Windows:            &windows.Options{Theme: windows.Dark},
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
