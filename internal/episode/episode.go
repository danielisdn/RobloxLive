// Package episode xử lý tiêu đề mẫu có số tập.
//
// Người dùng gõ mẫu kiểu "Roblox - tập 1": số cuối cùng trong chuỗi được hiểu là
// vị trí số tập (thành {n}) và là tập bắt đầu. Có thể gõ thẳng {n}.
package episode

import (
	"regexp"
	"strconv"
	"strings"
)

const Placeholder = "{n}"

var lastNum = regexp.MustCompile(`(\d+)(\D*)$`)

// Normalize chuyển mẫu về dạng có {n}. start là số tập ghi trong mẫu (0 nếu mẫu đã có {n}).
// ok=false khi mẫu không có số lẫn {n}: khi đó {n} được thêm vào cuối.
func Normalize(tpl string) (norm string, start int, ok bool) {
	tpl = strings.TrimSpace(tpl)
	if strings.Contains(tpl, Placeholder) {
		return tpl, 0, true
	}
	m := lastNum.FindStringSubmatchIndex(tpl)
	if m == nil {
		if tpl == "" {
			return Placeholder, 0, false
		}
		return tpl + " " + Placeholder, 0, false
	}
	n, _ := strconv.Atoi(tpl[m[2]:m[3]])
	return tpl[:m[2]] + Placeholder + tpl[m[3]:], n, true
}

// Render thay {n}.
func Render(tpl string, n int) string {
	return strings.ReplaceAll(tpl, Placeholder, strconv.Itoa(n))
}

// Parse tìm số tập trong một tiêu đề đã có, theo mẫu. Nếu tiêu đề không khớp mẫu
// (người dùng đã sửa tay) thì lấy số đứng sau chữ tập/ep/#..., cuối cùng là số cuối chuỗi.
func Parse(tpl, title string) (int, bool) {
	if strings.Contains(tpl, Placeholder) {
		parts := strings.SplitN(tpl, Placeholder, 2)
		re := "(?i)^\\s*" + loose(parts[0]) + `(\d+)` + loose(parts[1]) + "\\s*$"
		if r, err := regexp.Compile(re); err == nil {
			if m := r.FindStringSubmatch(title); m != nil {
				n, _ := strconv.Atoi(m[1])
				return n, true
			}
		}
	}
	if m := marked.FindStringSubmatch(title); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n, true
	}
	if m := lastNum.FindStringSubmatch(title); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n, true
	}
	return 0, false
}

var marked = regexp.MustCompile(`(?i)(?:tập|tap|ep\.?|episode|part|phần|phan|#)\s*(\d+)`)

// loose: khớp chuỗi cố định nhưng khoảng trắng co giãn.
func loose(s string) string {
	fields := strings.Fields(s)
	for i, f := range fields {
		fields[i] = regexp.QuoteMeta(f)
	}
	out := strings.Join(fields, `\s*`)
	if strings.HasPrefix(s, " ") && out != "" {
		out = `\s*` + out
	}
	if strings.HasSuffix(s, " ") && out != "" {
		out += `\s*`
	}
	return out
}

// Next: tập kế tiếp = max(tập đã lưu, tập thấy trên kênh) + 1.
func Next(lastSaved, lastOnChannel int) int {
	if lastOnChannel > lastSaved {
		return lastOnChannel + 1
	}
	return lastSaved + 1
}
