package episode

import "testing"

func TestNormalize(t *testing.T) {
	cases := []struct {
		in, out string
		start   int
		ok      bool
	}{
		{"Roblox - tập 1", "Roblox - tập {n}", 1, true},
		{"Roblox tập 12 | Blox Fruits", "Roblox tập {n} | Blox Fruits", 12, true},
		{"Roblox 2025 - tập 3", "Roblox 2025 - tập {n}", 3, true},
		{"Live {n} nè", "Live {n} nè", 0, true},
		{"Roblox vui", "Roblox vui {n}", 0, false},
	}
	for _, c := range cases {
		out, start, ok := Normalize(c.in)
		if out != c.out || start != c.start || ok != c.ok {
			t.Errorf("Normalize(%q) = %q,%d,%v want %q,%d,%v", c.in, out, start, ok, c.out, c.start, c.ok)
		}
	}
}

func TestParse(t *testing.T) {
	tpl := "Roblox - tập {n}"
	cases := []struct {
		title string
		n     int
		ok    bool
	}{
		{"Roblox - tập 12", 12, true},
		{"roblox -  TẬP 7", 7, true},
		{"Roblox Ep.12 | xx", 12, true},
		{"Hôm nay chơi Roblox tap 9 cùng bạn", 9, true},
		{"Không có số", 0, false},
	}
	for _, c := range cases {
		n, ok := Parse(tpl, c.title)
		if n != c.n || ok != c.ok {
			t.Errorf("Parse(%q) = %d,%v want %d,%v", c.title, n, ok, c.n, c.ok)
		}
	}
}

func TestRenderNext(t *testing.T) {
	if got := Render("Roblox - tập {n}", Next(12, 3)); got != "Roblox - tập 13" {
		t.Fatal(got)
	}
	if Next(2, 10) != 11 {
		t.Fatal("next")
	}
}
