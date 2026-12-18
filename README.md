# Croc Crypto-Agile

Đề tài cuối kỳ môn Lập trình mạng, nhóm 5. Nhóm cải tiến [croc](https://github.com/schollz/croc) v11.6.7 để hai máy **đổi khóa và đổi thuật toán mã hóa ngay trong lúc gửi file**, rồi gửi tiếp mà không phải dừng.

## Ý tưởng

croc gửi file giữa hai máy qua một relay trung gian. Hai máy dùng chung một mã (code phrase) để gặp nhau trên relay và tạo khóa bí mật chung. Relay chỉ chuyển tiếp dữ liệu đã mã hóa. croc gốc mã hóa cả file bằng **một thuật toán cố định (AES-256-GCM) và một khóa duy nhất**.

Bản của nhóm, bật bằng cờ `--agile`:

- **Hai thuật toán:** AES-256-GCM và ChaCha20-Poly1305. Hai máy thương lượng trước khi gửi. Không có thuật toán chung thì từ chối, không hạ cấp.
- **Đổi giữa chừng:** file được chia thành các epoch, mặc định 100 chunk (khoảng 3,2 MB). Hết mỗi epoch, máy gửi đề nghị đổi, máy nhận xác nhận bằng ACK, rồi cả hai cùng chuyển sang khóa mới và thuật toán kế tiếp. File vẫn được gửi liên tục.

  ```
  epoch 1: AES, khóa K1 → epoch 2: ChaCha20, khóa K2 → epoch 3: AES, khóa K3 → …
  ```

- **Khóa không đi qua mạng:** khóa của mỗi epoch do hai máy tự tính từ bí mật chung (HKDF-SHA256).
- **Chống relay gian lận:** mỗi chunk mang header (phiên, epoch, thuật toán, vị trí) được xác thực cùng dữ liệu. Relay sửa hoặc phát lại dữ liệu thì máy nhận phát hiện và từ chối.
- **Giữ nguyên** relay và cơ chế gửi tiếp (resume) của croc gốc.

## Chạy thử

Lấy nhánh `main-v2` (nhánh `main` là bản cũ), rồi build bằng Go 1.27.4. Có thể build một lần rồi chép `croc-agile.exe` sang máy kia, khi đó máy kia không cần cài Go.

```powershell
git clone -b main-v2 https://github.com/KatoTheFirst/Lap-Trinh-Mang-Group-5.git
cd Lap-Trinh-Mang-Group-5/croc
go build -tags croc_no_tailcat -o croc-agile.exe .
```

Cách cài Git, Go, Python từ đầu, và các lệnh tương ứng trên Linux, có trong [DEMO_RUNBOOK.md](DEMO_RUNBOOK.md).

Relay chạy trên máy gửi. Thay `<ip-may-gui>` bằng IP của máy gửi (xem bằng `ipconfig`), và `<ma>` bằng mã mà máy gửi in ra.

```powershell
# Máy gửi, cửa sổ 1: relay
.\croc-agile.exe relay --host <ip-may-gui> --ports 19009,19010

# Máy gửi, cửa sổ 2: gửi file
.\croc-agile.exe --relay <ip-may-gui>:19009 --relay6= --no-update-check --disable-clipboard --agile both --agile-chunks 100 send --no-local --transport relay test.bin

# Máy nhận
New-Item -ItemType Directory -Force nhan | Out-Null
.\croc-agile.exe --relay <ip-may-gui>:19009 --relay6= --ip <ip-may-gui>:19009 --no-update-check --disable-clipboard --agile both --yes --overwrite --out nhan <ma>
```

Relay mở cổng TCP 19009 và 19010 trên máy gửi, nên máy gửi phải cho phép qua tường lửa. Máy nhận chỉ kết nối ra, không cần chỉnh gì.

Hướng dẫn demo đầy đủ, có output mẫu và các kịch bản kiểm tra: [DEMO_RUNBOOK.md](DEMO_RUNBOOK.md).

## Kết quả

Đạt các mục nghiệm thu §6.2, §6.3 và §7.2 của tài liệu đề tài:

- 12 kiểu relay gian lận, mỗi kiểu chạy 3 lượt, đều bị từ chối. Không có chunk giả mạo nào được ghi.
- Benchmark từ 100 MB đến 5 GB: thông lượng ngang croc gốc (khác biệt nằm trong độ dao động của phép đo). Số byte truyền tăng thêm 0,10%.

Chi tiết ở [TEST_RESULTS.md](TEST_RESULTS.md).

## Tài liệu

- [DEMO_RUNBOOK.md](DEMO_RUNBOOK.md): hướng dẫn demo trên hai máy và trên một máy
- [Giao diện demo](DEMO_RUNBOOK.md#giao-diện-demo): chạy thử và xem tốc độ, tiến độ, epoch, ACK và SHA-256 trong trình duyệt
- [croc/AGILE_PROTOCOL.md](croc/AGILE_PROTOCOL.md): đặc tả giao thức
- [TEST_RESULTS.md](TEST_RESULTS.md): kết quả kiểm thử
- [benchmark.csv](benchmark.csv): số đo từng lượt benchmark
- [IMPLEMENTATION_LOG.md](IMPLEMENTATION_LOG.md): nhật ký triển khai
