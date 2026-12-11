// capturetest: chạy thử pipeline vài giây, ghi ra file FLV (không lên mạng).
package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"robloxlive/internal/capture"
	"robloxlive/internal/config"
)

func main() {
	src := flag.String("src", "screen", "screen|window")
	exe := flag.String("exe", "RobloxPlayerBeta.exe", "window exe")
	out := flag.String("out", "test.flv", "output file")
	secs := flag.Int("t", 8, "seconds")
	mic := flag.Bool("mic", false, "mic")
	noaudio := flag.Bool("noaudio", false, "no system audio")
	flag.Parse()
	encs := capture.DetectEncoders(context.Background())
	fmt.Println("encoders:", encs)
	v := config.Default().Video
	v.Source = *src
	v.Mic = *mic
	v.SystemAudio = !*noaudio
	p, err := capture.Start(context.Background(), capture.Options{
		Video: v, Encoder: capture.ResolveEncoder("auto", encs), WindowExe: *exe,
		Targets: []capture.Target{{Platform: "file", URL: *out}},
		OnStats: func(s capture.Stats) { fmt.Printf("%+v\n", s) },
		Log:     func(s string) { fmt.Println("LOG", s) },
	})
	if err != nil {
		panic(err)
	}
	time.Sleep(time.Duration(*secs) * time.Second)
	p.Stop()
}
