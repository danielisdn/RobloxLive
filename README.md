# RobloxLive

App Windows phát live Roblox chỉ với 1 nút: tự soạn bài live tập kế tiếp, mở game, phát cùng lúc lên YouTube, Facebook Page và TikTok, bấm END thì kết thúc và đưa bản ghi lên công khai.

## Chạy
Để `RobloxLive.exe` và `ffmpeg.exe` chung một thư mục (`build\bin\`). Máy cần Windows 10/11, có cài Roblox (hoặc Bloxstrap).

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

## Phát triển
```
wails dev                         # chạy thử
wails build -clean -ldflags "-s -w"
go test ./internal/...
go run ./cmd/capturetest -t 8     # thử quay + mã hoá ra file test.flv
```
Cấu trúc: `internal/capture` (WASAPI + ffmpeg: mã hoá 1 lần rồi chia luồng cho từng đích, đích nào rớt thì tự nối lại), `internal/platform` (YouTube/Facebook API), `internal/episode`, `internal/thumb`, `internal/roblox`, `frontend/src/main.js`.
