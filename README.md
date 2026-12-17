# STACloud Wings

STACloud Wings là bản phát triển riêng của STA Cloud dựa trên [Pterodactyl Wings](https://github.com/pterodactyl/wings). Daemon chạy trên Node Linux, quản lý container Docker và cung cấp API cho Panel.

Nhánh **1.13.6** giữ số phiên bản của Wings. Mã nền được nhập từ [develop tại 48247d78](https://github.com/pterodactyl/wings/commit/48247d7845c221c36f9fc4679b1efd4eedab90a3), sau tag v1.13.6 của upstream 23 commit. Khi báo lỗi, hãy ghi cả kết quả `wings version` và mã commit STACloud để phân biệt các bản cùng phiên bản.

## Nhận diện bản STACloud

Cả `GET /api/system` và `GET /api/system?v=2` đều trả các trường sau ở cấp ngoài cùng, cùng với thông tin hệ thống hiện có.

```json
{
  "version": "1.13.6-stacloud.1",
  "vendor": "STACloud",
  "upstream_version": "1.13.6",
  "revision": 1
}
```

Portal nên dùng `upstream_version` để so với Wings gốc và dùng `revision` để so các bản STACloud cùng phiên bản nền. Với Node cũ thiếu `upstream_version`, dùng `version`. CLI và tag giữ số phiên bản gốc. Khi phát hành bản vá riêng, tăng `Revision` trong [system/const.go](system/const.go).

## Giải nén trong File Manager

Wings nhận diện nội dung trước, chỉ thử tên file khi chưa nhận diện được. Ví dụ, một gói TAR.GZ bị đổi tên thành ZIP vẫn được đọc theo nội dung.

| Loại file | Hỗ trợ |
| --- | --- |
| ZIP | Giải nén thông thường và chọn bảng mã cho tên file cũ. ZIP mã hóa vẫn cần trình xử lý của Portal. |
| RAR và 7Z | Hỗ trợ mật khẩu qua thư viện Go. Chỉ dùng archive một phần. |
| TAR, TAR.GZ, TAR.XZ, TAR.BZ2, TAR.ZST | Dùng bộ giải nén tích hợp của Wings. |
| File nén đơn | Bỏ đuôi nén nếu khớp, nếu không thì thêm `.decompressed` để giữ file nguồn. |
| LZIP | Tiếp tục chặn. |

Không cần cài thêm chương trình 7-Zip hay UnRAR trên Node. Tính năng nâng cao cần Panel gửi các trường bên dưới. Bản này chưa có giao diện Portal mới, hàng đợi nền hay tiến độ trực tiếp.

## Tích hợp Portal

Gửi yêu cầu có xác thực từ backend Panel tới `POST /api/servers/{uuid}/files/decompress`. Giữ token Node ở backend và dùng HTTPS. Không ghi body chứa mật khẩu vào log.

Yêu cầu cũ chỉ gồm `root` và `file` vẫn cho phép ghi đè như trước và trả HTTP 204 khi thành công.

```json
{"root":"/uploads","file":"world.rar"}
```

Để xem trước, gửi yêu cầu sau. Đường dẫn đích tính từ thư mục gốc của server. Bỏ `destination` để dùng `root`.

```json
{
  "root": "/uploads",
  "file": "world.rar",
  "destination": "/world",
  "preview": true,
  "verify": true,
  "overwrite": false
}
```

1. HTTP 200 trả số mục `entries`, số byte `bytes`, danh sách `paths`, số xung đột `conflicts` và `conflict_paths`. Mỗi danh sách tối đa 100 đường dẫn. `truncated` báo danh sách mục bị rút gọn.
2. Đặt `preview` thành `false` và giữ `overwrite: false` để ghi file mới. Khi gặp HTTP 409, chỉ gửi lại với `overwrite: true` sau khi người dùng đồng ý.
3. Với RAR hoặc 7Z mã hóa, gửi thêm `password` trong JSON cho từng yêu cầu. Wings kiểm tra nội dung trước khi ghi nếu có mật khẩu hoặc bật `verify`. Việc này có thể làm tăng thời gian xử lý. Với file nén đơn, cần bật kiểm tra để biết dung lượng đầu ra khi xem trước.
4. Với ZIP có tên file sai bảng mã, chọn `encoding` theo máy tạo file. Các giá trị gồm `utf-8`, `gbk`, `gb18030`, `big5`, `shift_jis`, `euc-kr`, `windows-1258` và `cp437`.

### Giới hạn vận hành

- Mỗi server xử lý một yêu cầu giải nén tại một thời điểm. Mỗi tiến trình Wings nhận tối đa bốn yêu cầu đồng thời. Khi bận, API trả HTTP 429.
- Tối đa 100.000 mục mỗi archive. Thời hạn 15 phút được kiểm tra tại các điểm đọc và xử lý mục. Một thao tác đang chạy bên trong bộ giải mã có thể kết thúc muộn hơn.
- Chế độ nâng cao từ chối liên kết tượng trưng, hardlink TAR, đường dẫn vượt thư mục và các đích trùng nhau. File bị denylist loại trừ được bỏ qua. Quota được kiểm tra khi lập kế hoạch và khi ghi.
- Đặt `overwrite` rõ ràng trong mọi yêu cầu nâng cao. Quá trình giải nén không có rollback toàn bộ. Nếu gặp lỗi giữa chừng, kiểm tra thư mục đích trước khi thử lại. Nên dùng thư mục đích mới.
- HTTP 422 với `archive_incomplete` có thể do file bị thiếu, hỏng hoặc bộ giải mã chưa tương thích. Kiểm tra checksum bản tải lên và thử kiểm tra archive tại máy tạo file.

## Phát triển trên Linux

Dùng Go theo [go.mod](go.mod). Để chạy daemon cần Docker và cấu hình Node tương thích. Xem [hướng dẫn cài Wings](https://pterodactyl.io/wings/1.0/installing.html) cho các bước chuẩn bị máy chủ.

```sh
go mod download
go mod verify
go test ./internal/archiveinput ./server/filesystem ./router
go test ./...
go vet ./...
CGO_ENABLED=0 go build -trimpath -o build/wings .
./build/wings version
```

Kiểm thử trên Node riêng trước khi thay binary đang phục vụ khách. Giữ bản sao binary và cấu hình cũ để có thể quay lại. Không đưa `config.yml`, token hoặc archive của khách lên Git.

## Nguồn và giấy phép

Mã gốc thuộc Dane Everitt và các cộng tác viên Pterodactyl theo [giấy phép MIT](LICENSE). Tham khảo các đề xuất upstream [#346](https://github.com/pterodactyl/wings/pull/346), [#338](https://github.com/pterodactyl/wings/pull/338) và [#366](https://github.com/pterodactyl/wings/pull/366). API mở rộng trên nhánh này do STA Cloud triển khai riêng.
