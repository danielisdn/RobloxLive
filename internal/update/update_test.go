package update

import (
	"os"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		tag, cur string
		want     bool
	}{
		{"v0.2.0", "0.1.0", true},
		{"v0.1.1", "0.1.0", true},
		{"v1.0.0", "0.9.9", true},
		{"v0.1.0", "0.1.0", false},
		{"v0.1.0", "0.2.0", false},
		{"v0.10.0", "0.9.0", true},
		{"v0.2", "0.1.5", true},
		{"v0.2.0", "dev", false},
		{"latest", "0.1.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.tag, c.cur); got != c.want {
			t.Errorf("Newer(%q,%q)=%v want %v", c.tag, c.cur, got, c.want)
		}
	}
}

func TestTrustedURL(t *testing.T) {
	ok := "https://github.com/danielisdn/RobloxLive/releases/download/v0.2.0/RobloxLive.exe"
	bad := []string{
		"http://github.com/danielisdn/RobloxLive/releases/download/v0.2.0/RobloxLive.exe",
		"https://github.com/someone/RobloxLive/releases/download/v0.2.0/RobloxLive.exe",
		"https://evil.com/danielisdn/RobloxLive/releases/download/v0.2.0/RobloxLive.exe",
	}
	if !trustedURL(ok) {
		t.Fatal("ok url rejected")
	}
	for _, b := range bad {
		if trustedURL(b) {
			t.Errorf("accepted %s", b)
		}
	}
}

// Chạy tay: RELAUNCH_EXE=<đường dẫn exe> go test -run TestRelaunch ./internal/update
func TestRelaunch(t *testing.T) {
	exe := os.Getenv("RELAUNCH_EXE")
	if exe == "" {
		t.Skip("đặt RELAUNCH_EXE để thử")
	}
	if err := relaunchLater(exe); err != nil {
		t.Fatal(err)
	}
}
