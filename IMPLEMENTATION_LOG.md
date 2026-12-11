# Nhật ký triển khai croc

## Cách tiếp tục trên máy này

Mở PowerShell ở `D:\Code\Croc Group 5`, đọc mục cuối của nhật ký rồi chạy các lệnh dưới đây để dùng đúng toolchain và cache đã tải.

```powershell
$toolsDir = (Resolve-Path .local).Path
$env:PATH = "$toolsDir\go\bin;$env:PATH"
$env:GOCACHE = "$toolsDir\build-cache"
$env:GOMODCACHE = "$toolsDir\modules"
$env:GOPATH = "$toolsDir\gopath"
Set-Location croc
git status --short --branch
go version
go test -race -tags croc_no_tailcat ./src/crypt ./src/croc -run TestAgile -count=1 -timeout=2m
go build -tags croc_no_tailcat -o ../.local/croc-agile.exe .
```

Lệnh race cần GCC, hiện có ở `D:\msys2\ucrt64\bin`. Kịch bản ba terminal nằm trong `croc/AGILE_PROTOCOL.md`. Mỗi dòng dữ liệu ở `benchmark.csv` là một lần nhận đã đối chiếu SHA-256. Các file `.local/benchmark-*-attempt.csv` là lượt thử ban đầu.
## 2026-12-02 — Bắt đầu
Đã đọc Tóm tắt chi tiết.docx. MVP dùng relay tự quản và một luồng dữ liệu. Đang kiểm tra Git, Go và tag upstream trước khi lấy mã nguồn vào croc/. Bước kế tiếp là build và kiểm thử bản gốc.
git ls-remote trả về tag v11.6.7. Chọn tag này vì tài liệu chưa chỉ định phiên bản lớp. Go chưa có trên PATH. Đang clone và kiểm tra go.mod.
Đã clone v11.6.7 tại commit 91f07e7cecf0dce2951f3f58a5c6313f3b69ef8d. go.mod yêu cầu 1.27.4. Kiểm tra gói Go chính thức cho Windows.
Đã kiểm SHA-256 bộ Go 1.27.4 và chạy go version. Đang build baseline với tag croc_no_tailcat (relay TCP) và chạy TestCrocLocal cùng test package crypt. Cache và binary đặt ở .local/.
Baseline build thành công với go build -tags croc_no_tailcat. go test -tags croc_no_tailcat ./src/crypt ./src/croc -run "TestCrocLocal$|TestEncrypt" -count=1 -timeout 2m đạt, bao gồm truyền qua relay TCP cục bộ. Binary đối chứng .local/croc-baseline.exe. Đang thêm chế độ CLI opt-in, giới hạn một kênh và tắt bundle trong chế độ này.
Đã nối thương lượng sau PAKE, khóa control theo chiều và số thứ tự, frame có AAD, barrier sau WriteAt, xử lý update/ACK vào relay. Lần build đầu phát hiện parser CLI nội bộ chỉ hỗ trợ IntFlag. Đang sửa và chạy kiểm thử đầu cuối.
Build bản agile thành công. TestAgile tại src/croc và src/crypt đạt: SHA-256, đổi suite, đổi khóa cùng suite, tắt update, từ chối peer cũ hoặc không có suite chung, sửa từng byte frame và replay. Đang chạy race detector và regression.
go test -race -tags croc_no_tailcat ./src/croc ./src/crypt -run TestAgile đạt trên Windows amd64. Đã chạy thử cả 3 chế độ bằng CLI thật trên cùng relay loopback. Chọn --hash highway để baseline không dùng bundle (probe hardlink của croc gốc bị Windows sandbox từ chối). Đang đo file 100, 1000, 5000 MB, mỗi chế độ 3 lần. Từng phép đo ghi SHA-256, thời gian và thông lượng vào benchmark.csv.
Kiểm thử ngắt riêng kênh điều khiển và dữ liệu đã resume đúng nội dung, cả khi bật race detector. Đối chiếu regression với bản gốc cho thấy cùng tập lỗi Windows. Benchmark lượt đầu dừng sau 15 phép đo vì giới hạn lượt join của relay cục bộ. CSV lượt đầu ở .local/benchmark-first-attempt.csv. Chạy lại với relay chỉ bind loopback, giới hạn 256 lượt, ngưỡng 3000 chunk (~98,3 MB), bổ sung CPU và peak RAM từng đầu, ghi trực tiếp từng dòng vào benchmark.csv.
Đã tìm ra lý do dừng đúng lần thứ 16: harness dùng lại tiền tố room cố định. Đã đổi sang room ngẫu nhiên cho mỗi phiên. Bảo toàn CSV lượt hai trong .local/benchmark-second-attempt.csv. Đang đo lại toàn bộ trên binary đã tối ưu buffer. TestAgile cuối cùng gồm timeout ACK thật 15 giây và kiểm tra khóa epoch khác, đạt với -race.
Đã viết đặc tả AGILE_PROTOCOL.md và hướng dẫn demo. Đã sửa timeout ACK thành lỗi mất kết nối để dùng cơ chế reconnect hiện có. Đang kiểm tra thêm cấu hình build mặc định ngoài bản relay-only.
Build cấu hình mặc định (gồm Tailcat upstream) thành công. Chỉ chế độ TCP được chọn khi bật agile. Đã kiểm tra control record bị sửa, replay và sai khóa theo chiều. Đo riêng trên hai phiên mô phỏng reconnect có throttle: 30 lần chuyển, trung vị khoảng 0,889 ms, từ lúc bắt đầu đợi DRAINED tới khi cài khóa mới trên Sender. Log lọc tại .local/update-latency.log.
Bộ test bổ sung chuyển tiếp nhiều file và qua biên epoch đạt -race. Test reconnect cũng kiểm tra hai endpoint có cùng session ID mới và khác phiên ban đầu. Regression đã so khớp tên: 14 test cấp cao lỗi ở cả commit gốc lẫn bản sửa trên máy Windows này. Chi tiết .local/test-regression.log, .local/baseline-cli-check.log, .local/baseline-croc-regression.log.
Đã kiểm tra CLI đọc chính sách agile đã lưu bằng --remember và từ chối --agile với stored transfer. Build để nghiệm thu ở .local/croc-agile-verified.exe. Kiểm thử hồi quy CLI Remember/Stored đạt. Benchmark đang chạy trên binary .local/croc-agile.exe trước khi bổ sung log độ trễ, phân loại timeout và lựa chọn CLI đã lưu.
Checkpoint Git cục bộ 9efc68724443a76538e66a436dc79aedae3e26ff trên nhánh crypto-agile-mvp, gồm code, test, đặc tả và script benchmark. git status sạch. Để tiếp tục vào thư mục croc, kiểm tra git log -1 và đọc mục cuối ở file này.
Đã xác minh benchmark.csv có 27 dòng dữ liệu, mỗi tổ hợp dung lượng/chế độ có đủ lượt 1, 2, 3; cả 9 lượt của từng dung lượng có cùng SHA-256. Đang build lại từ checkpoint sạch và chạy smoke test CLI cuối.

## Bàn giao MVP ngày 02/12/2026

Nhánh crypto-agile-mvp ở commit 9efc687. Binary nghiệm thu .local/croc-agile-verified.exe có vcs.modified=false và đúng revision. Đã chạy lại TestAgile với -race ở checkpoint này, cả hai package đạt. Smoke test CLI 101 MB ở cả ba chế độ đều trả cùng SHA-256; ngưỡng 3000 chunk đủ để phát sinh một lần đổi suite.

Thông lượng trung vị của ba lượt, đơn vị MB/s thập phân, trên relay loopback Windows x64 với một luồng, tắt nén. CSV gốc cũng chứa thời gian, CPU và peak working set riêng của Sender và Receiver.

| Dung lượng | croc gốc | Agile giữ epoch | Agile đổi epoch |
|---|---:|---:|---:|
| 100 MB | 232,48 | 238,88 | 235,84 |
| 1 GB | 318,61 | 311,50 | 176,55 |
| 5 GB | 57,21 | 51,61 | 64,62 |

Kết quả hiệu năng chỉ mô tả máy lab. Một số lượt trùng thời gian build/test. Benchmark 27 lượt dùng bản trước các chỉnh sửa log độ trễ, timeout và CLI được ghi ở trên. Để trích dẫn số liệu chính thức cho bản nộp, chạy lại script trên máy rảnh với binary nghiệm thu và lưu một CSV mới. Khi tiếp tục phần trình bày, dùng sơ đồ trong croc/AGILE_PROTOCOL.md, chạy demo ba terminal, quay video và tổng hợp báo cáo cuối kỳ.
Đang xuất bản snapshot commit 9efc687 vào thư mục croc/ trên repo GitHub của nhóm, kèm nhật ký và benchmark.csv. Repo đích bắt đầu ở commit 8bcf3c8.

## Cập nhật ngày 11/12/2026

- Sửa các lỗi sau: thông báo không có suite chung bị báo nhầm thành `password mismatch`; lệnh nhận in ra thiếu `--agile`; mất socket hoặc chờ ACK quá hạn trong lúc đổi epoch nay dẫn tới reconnect với session mới. Thêm các dòng log `[agile]` (epoch, thuật toán, ACK, từ chối, timeout).
- Thêm `croc/scripts/tamper_proxy.py` (relay độc hại) và `croc/scripts/agile_tamper_check.py` (12 kịch bản đầu-cuối).
- `croc/scripts/demo.ps1` nay có bước relay độc hại và chạy được trên Windows PowerShell 5.1.
- Benchmark mới đo đủ 100 MB, 1 GB và 5 GB, mỗi tổ hợp 5 lượt, có lưu log. Kết quả ở `benchmark.csv`. Bảng số ngày 02/12 ở trên không còn dùng; CSV cũ được giữ ở `benchmark-2026-12-02-superseded.csv`.
- Kết quả đầy đủ xem ở `TEST_RESULTS.md`.
