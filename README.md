# RobloxLive

App Windows phát live Roblox chỉ với 1 nút: tự soạn bài live tập kế tiếp, mở game, phát cùng lúc lên YouTube, Facebook Page và TikTok, bấm END thì kết thúc và đưa bản ghi lên công khai.

## Tải về & chạy
Vào mục **Releases** của repo, tải `RobloxLive.exe` rồi mở lên là chạy, không phải cài gì thêm (ffmpeg đã nằm sẵn trong file).
- Cần Windows 10/11 và đã cài Roblox (hoặc Bloxstrap).
- Lần mở đầu app bung ffmpeg ra `%LOCALAPPDATA%\RobloxLive` nên chậm vài giây.
- Windows SmartScreen có thể hiện "Windows protected your PC" vì file chưa ký số: bấm *More info → Run anyway*.

Lần đầu app mở màn **Cài đặt**:
1. **Nền tảng**: bật nơi muốn phát.
   - *Chỉ stream key*: dán server + key, app chỉ đẩy hình.
   - *Đăng nhập* (YouTube, Facebook): app tự tạo bài, đặt tiêu đề và thumbnail (thumbnail chỉ có ở YouTube), END xong tự đổi sang công khai.
2. **Game**: dán link `roblox.com/games/<id>/...`.
3. **Tiêu đề mẫu**: ví dụ `Roblox - tập 1`. Số cuối cùng trong tiêu đề là số tập, các lần sau app tự gợi ý tập 2, 3…
4. **Thumbnail**: chọn ảnh nền rồi bấm lên ảnh để đặt vị trí chữ `TẬP {n}`.
5. **Thông số live**: độ phân giải, FPS, bitrate, bộ mã hoá (tự dò NVENC/QSV/AMF/x264), âm thanh máy, mic, đếm ngược.
6. **Kiểm tra** rồi bấm **Lưu**.

## YouTube (chế độ đăng nhập)
Google Cloud Console → tạo OAuth client loại **Desktop app**, bật **YouTube Data API v3**, tải file `client_secret*.json` rồi chọn file đó trong app. Khi app OAuth còn ở chế độ *Testing*: tối đa 100 người dùng, phải thêm từng người vào Test users, và token hết hạn sau 7 ngày. Muốn phát app rộng rãi thì phải gửi Google xét duyệt (scope `youtube` là scope nhạy cảm).

## Facebook Page (chế độ đăng nhập)
Tạo Facebook App có Facebook Login, thêm `http://localhost:53682/` vào *Valid OAuth Redirect URIs*. Nhập App ID và App Secret vào app rồi chọn Page. Cũng có thể dán thẳng Page access token. Muốn người ngoài dùng được thì app phải qua App Review cho quyền `publish_video` và `pages_manage_posts`.

## Dữ liệu
- Cài đặt nằm ở `%APPDATA%\RobloxLive\config.json`.
- Key và token nằm trong Windows Credential Manager, với tên bắt đầu bằng `RobloxLive:`.
- `session.json` lưu buổi đang live, để nếu app bị tắt giữa chừng thì lần mở sau vẫn bấm END được.

## Build từ code
Cần cài: [Go](https://go.dev/dl/) 1.26+, [Node.js](https://nodejs.org/) 20+, Wails CLI:
```
go install github.com/wailsapp/wails/v2/cmd/wails@latest
```
Rồi:
```
wails dev                                   # chạy thử (cần ffmpeg trong PATH)
wails build                                 # ra build\bin\RobloxLive.exe, đặt ffmpeg.exe cạnh nó
powershell -ExecutionPolicy Bypass -File scripts\build-release.ps1   # 1 file exe có nhúng sẵn ffmpeg
go test ./internal/...
go run ./cmd/capturetest -t 8               # thử quay + mã hoá ra test.flv
```
Phải build bằng `wails build` chứ không dùng `go build` trực tiếp, vì thư mục `frontend/dist` do Wails tạo ra.

Cấu trúc: `internal/capture` (WASAPI + ffmpeg: mã hoá 1 lần rồi chia luồng cho từng đích, đích nào rớt thì tự nối lại; `bundle.go` nhúng ffmpeg), `internal/platform` (YouTube/Facebook API), `internal/episode`, `internal/thumb`, `internal/roblox`, `frontend/src/main.js`.

## Giấy phép ffmpeg
Bản phát hành nhúng ffmpeg build của gyan.dev (giấy phép GPL). Mã nguồn ffmpeg ở https://ffmpeg.org và https://www.gyan.dev/ffmpeg/builds/.
