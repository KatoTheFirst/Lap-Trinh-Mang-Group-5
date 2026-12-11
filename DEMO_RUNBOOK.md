# Chạy thử Crypto-Agile trên Windows

Mở PowerShell 7 trong thư mục `croc` của repo. Dùng Go 1.27.4 để build.

```powershell
go build -tags croc_no_tailcat -o croc-agile.exe .
pwsh -NoProfile -File .\scripts\demo.ps1 -Binary .\croc-agile.exe
```

Script chạy qua relay loopback 127.0.0.1 với cổng control 19009 và cổng data 19010. Nếu Windows hiện hộp thoại firewall, chọn **Cancel**. Dùng `-Automatic` khi tổng duyệt và `-Benchmark <đường-dẫn-CSV>` để in kết quả đo. Kiểm tra cột `Runs` trước khi trích dẫn số liệu.

1. Nhấn Enter để gửi tệp 20 MB. Dòng `[agile]` phải cho thấy epoch 1 dùng AES-256-GCM, epoch 2 dùng ChaCha20-Poly1305 và sender nhận ACK. Kiểm tra SHA-256 đã khớp.
2. Nhấn Enter để dừng sender giữa chừng và gửi lại vào cùng thư mục. Kiểm tra phiên mới bắt đầu ở epoch 1, bên nhận yêu cầu lại ít hơn 611 chunk và SHA-256 khớp.
3. Chạy các kiểm thử xác thực bằng dữ liệu tổng hợp bên dưới để trình bày việc từ chối bản ghi hay frame không hợp lệ. Đây là kiểm thử mức hàm. Kịch bản relay sửa thông điệp trong §7.2 cần bằng chứng CLI riêng.

```powershell
go test -tags croc_no_tailcat ./src/crypt ./src/croc -run 'TestAgileFrame|TestAgileControlRecordAuthentication|TestAgileRejectsInvalidUpdateAndAcknowledgement|TestAgileLostACKTimesOut' -count=1 -v
```

Nếu script dừng, đọc thư mục log được in trong lỗi. Khi hai cổng đã có tiến trình dùng, chọn cặp cổng loopback khác và chạy ba terminal theo [đặc tả và lệnh mẫu](croc/AGILE_PROTOCOL.md). Bên nhận cần bật `--agile`; hai bên cần ít nhất một thuật toán chung.
