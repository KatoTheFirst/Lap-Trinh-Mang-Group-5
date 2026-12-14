# Truyền file với khóa luân chuyển

Đây là đặc tả của chế độ thử nghiệm `crypto-agile-v1` trên croc v11.6.7, commit `91f07e7cecf0dce2951f3f58a5c6313f3b69ef8d`. Cả hai đầu cuối bật `--agile`. MVP dùng một kết nối dữ liệu TCP, kênh điều khiển riêng và relay croc gốc. Client dùng đường truyền chunk thông thường cho từng file.

## Chạy demo trên Windows

Từ thư mục chứa go.mod, dùng Go 1.27.4 để build.

Trên Windows, thêm thư mục `bin` của Go 1.27.4 vào PATH của cửa sổ PowerShell. Nếu chạy `go test -race`, đặt `CGO_ENABLED=1` và `CC=C:\msys64\ucrt64\bin\gcc.exe` khi dùng MSYS2 UCRT64. Kiểm tra `gcc -dumpmachine` trả về `x86_64-w64-mingw32`.

```powershell
go build -tags croc_no_tailcat -o croc-agile.exe .
```

Mở ba cửa sổ PowerShell trong thư mục chứa binary. Chuẩn bị `sample.bin` lớn hơn 128 KiB để thấy nhiều epoch trong ví dụ có ngưỡng hai chunk. Trong cửa sổ đầu, khởi động relay loopback.

```powershell
.\croc-agile.exe relay --host 127.0.0.1 --ports 19009,19010
```

Trong cửa sổ thứ hai, chạy Sender và lấy code do croc hiển thị.

```powershell
.\croc-agile.exe --relay 127.0.0.1:19009 --relay6= --no-update-check --disable-clipboard --agile both --agile-chunks 2 send --no-local --transport relay sample.bin
```

Viết `--relay6=` (dính dấu bằng), không viết `--relay6 ""`. Windows PowerShell 5.1 bỏ mất tham số rỗng `""`, khiến `--relay6` lấy nhầm tham số kế tiếp làm giá trị.

Trong cửa sổ thứ ba, nhập code đó và nhận file vào thư mục riêng.

```powershell
New-Item -ItemType Directory -Force received | Out-Null
$env:CROC_SECRET = Read-Host 'Code tu Sender'
.\croc-agile.exe --relay 127.0.0.1:19009 --relay6= --ip 127.0.0.1:19009 --no-update-check --disable-clipboard --agile both --out received --yes
Remove-Item Env:CROC_SECRET
Get-FileHash -Algorithm SHA256 sample.bin, received/sample.bin
```

Chọn `aes` hoặc `chacha` để chỉ cho phép một thuật toán. Chọn `both` để cho phép cả hai. Sender đặt ngưỡng bằng `--agile-chunks` (mặc định 100, giá trị 0 dùng cho đối chứng). Với hai suite chung, hai bên bắt đầu bằng AES và luân phiên suite ở mỗi epoch. Với một suite chung, mỗi epoch chỉ thay khóa. Dòng `[agile]` in tên thuật toán. Dòng debug `agile epoch=… suite=…` dùng mã 1 cho AES-256-GCM và 2 cho ChaCha20-Poly1305, đúng với byte suite trong header frame.

Receiver cũng cần bật `--agile`. Các dòng `[agile]` hiển thị tên thuật toán, số epoch, ngưỡng chunk và trạng thái ACK ở mức log mặc định.

## Thương lượng và dẫn xuất khóa

Hai bên kiểm tra capability và xác nhận PAKE. Khóa đầu ra của PAKE gắn với room, transcript và salt mới. HKDF-SHA256 với miền `croc/agile/v1/` dẫn xuất session ID 16 byte, khóa điều khiển riêng cho mỗi chiều và khóa dữ liệu riêng theo session ID, epoch và suite.

Ba thông điệp offer, select và confirm được xác thực bằng khóa điều khiển đúng chiều. Payload dài 22 byte gồm session ID, mask của Sender, mask được chọn và ngưỡng chunk uint32 big-endian. Receiver chọn giao của hai mask. Sender xác nhận nguyên văn kết quả. Thiếu capability, giao rỗng hoặc transcript sai đều kết thúc phiên.

Sau confirm, mỗi bản ghi điều khiển dùng khóa dẫn xuất từ khóa điều khiển theo chiều và số thứ tự bắt đầu từ 1. Sender cấp thứ tự trong cùng vùng khóa với thao tác gửi. Receiver dùng thứ tự kế tiếp để xác thực. Bản ghi phát lại hoặc bị sửa làm phiên kết thúc.

## Chuyển epoch

```mermaid
sequenceDiagram
    participant S as Sender
    participant R as Receiver
    S->>R: Các chunk của epoch E trên kênh dữ liệu
    R->>R: Kiểm tra AEAD, vị trí, độ dài và ghi chunk cuối ở ngưỡng
    R->>S: DRAINED cho E và số chunk đã ghi
    S->>R: KEY_UPDATE hoặc CRYPTO_UPDATE cho E+1
    R->>R: Kiểm tra mốc và chuẩn bị khóa E+1
    R->>S: UPDATE_ACK chứa SHA-256 của yêu cầu
    S->>R: Chunk kế tiếp ở E+1
```

Mốc gồm session ID, epoch cũ, số chunk trong epoch cũ, epoch mới và suite mới. Mọi số nguyên của mốc dùng big-endian. Sender chỉ yêu cầu đổi khi còn chunk cần gửi. Cả DRAINED và UPDATE_ACK phải khớp. Mỗi lần chờ có timeout 15 giây. Receiver lỗi xác thực sẽ dừng. Khi mất kết nối đủ điều kiện reconnect, hai bên chạy PAKE lại, tạo session ID và khóa mới, rồi dùng cơ chế resume của croc.

## Frame dữ liệu

| Trường theo thứ tự trên dây | Byte |
|---|---:|
| Session ID | 16 |
| Suite | 1 |
| Epoch | 4 |
| Sequence trong epoch, bắt đầu từ 0 | 8 |
| File ID theo chỉ mục manifest | 4 |
| Offset chưa nén | 8 |
| Độ dài dữ liệu file chưa nén | 4 |

Header 45 byte là AAD. Nonce 12 byte gồm bốn byte 0 và sequence big-endian. Sau header là payload croc (có thể nén) và tag 16 byte. Receiver giới hạn kích thước frame trước khi cấp phát, xác thực sequence và AEAD, kiểm tra offset, độ dài và phạm vi file trước khi ghi. Khi từ chối một frame, receiver gửi cho sender một bản ghi điều khiển kiểu lỗi nêu epoch và lý do, rồi mới đóng kết nối. Bản ghi này được xác thực và đánh số như mọi bản ghi điều khiển khác. Mỗi khóa được phép tối đa 2²⁴ frame trong bản thử nghiệm. Phần bao mật mã tăng 33 byte mỗi frame so với baseline (45 byte header thay cho 12 byte nonce, cùng tag 16 byte). Chi phí này chưa gồm lưu lượng điều khiển hoặc TCP.

## Phạm vi đánh giá

Các test `TestAgile` bao phủ luân chuyển suite, đổi khóa cùng suite, từ chối chính sách không tương thích, sửa frame, phát lại, ACK sai/mất và reconnect qua relay tự quản.

`scripts/tamper_proxy.py` đóng vai relay độc hại, đứng giữa client và relay croc gốc. Nó đọc header frame dữ liệu ở dạng rõ, và có thể sửa, phát lại, bỏ hoặc reset từng frame. `scripts/agile_tamper_check.py` dùng proxy này chạy 12 kịch bản đầu-cuối bằng CLI thật. Sau mỗi kịch bản, script kiểm tra từng chunk của tệp đích: mỗi chunk phải khớp nguồn hoặc còn trống. Khi chờ ACK quá 15 giây, sender in `[agile] timeout waiting for …` rồi kết nối lại với session mới.

Script `scripts/agile_benchmark.py` so sánh các CLI trên cùng relay với SHA-256 độc lập. CPU và peak working set trên Windows được lấy riêng cho Sender và Receiver. Phép đo thời gian bao gồm khởi động tiến trình và handshake.

Giới hạn bảo mật chính là bí mật gốc của phiên. Người có bí mật này có thể dẫn xuất mọi khóa epoch của phiên. Relay vẫn quan sát được kích thước và thời điểm, có thể ngắt truyền. Giao thức đang ở mức thử nghiệm học thuật.
