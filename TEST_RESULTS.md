# Kết quả kiểm thử Crypto-Agile

Ngày 11–12/12/2026, trên Windows 11 x64 và WSL Ubuntu, Go 1.27.4. Bản đối chứng là croc v11.6.7 (`91f07e7`). Kịch bản tấn công, demo, race detector và hồi quy đầy đủ chạy ở commit `596fc6f` trên `main-v2`, binary build với `vcs.modified=false`. Soak và benchmark dùng binary build từ mã nguồn của `096143a`. Commit sau đó chỉ thêm thông báo lỗi khi receiver từ chối frame, không đụng tới đường truyền dữ liệu bình thường.

Tiêu chí lấy từ §6.2 (ma trận kiểm thử), §6.3 (benchmark) và §7.2 (kịch bản demo) trong tài liệu đề tài.

## Truy vết §6.2

| Kịch bản trong đề tài | Cách kiểm | Kết quả |
|---|---|---|
| AES → AES, AES → ChaCha20 | CLI, ma trận chính sách 3×3 (both/aes/chacha mỗi bên); unit `TestAgileTransfer` | **Đạt.** Cả 7 tổ hợp có suite chung: đổi khóa hoặc thuật toán đúng mốc, hai đầu cùng epoch và suite, SHA-256 khớp. |
| Peer không hỗ trợ, policy từ chối | CLI: AES × ChaCha; peer không bật `--agile`; client croc gốc, thử cả hai chiều | **Đạt.** Không truyền và không tạo tệp. Hai đầu báo `agile negotiation: no common agile suite`. Đầu bật agile hướng dẫn bật `--agile` ở cả hai bên. Code phrase sai vẫn báo `password mismatch`. |
| Relay sửa update, ACK hoặc header | **CLI qua relay độc hại** (D2–D4, D6) cộng unit test | **Đạt.** Bị từ chối ngay. 0 chunk giả mạo được ghi. Sender nhận thông báo đã xác thực nêu lý do. Xem bảng bên dưới. |
| Replay frame hoặc update cũ | **CLI qua relay độc hại** (D5, D7) cộng unit test | **Đạt.** Frame phát lại bị loại vì sai sequence. CRYPTO_UPDATE phát lại bị loại vì sai số thứ tự bản ghi control, epoch không tăng hai lần. |
| ACK bị mất, ngắt mạng | **CLI qua relay độc hại** (D8, D9); resume thủ công khi kill sender hoặc receiver | **Đạt.** Mất ACK: sender báo timeout sau 15 giây, kết nối lại với PAKE và session mới, truyền xong với SHA khớp. Reset socket control hoặc data: tự kết nối lại. Resume chỉ yêu cầu lại phần thiếu, phiên mới bắt đầu từ epoch 1. |
| Chunk đến muộn, nhiều worker | Race detector; `netstat` khi đang truyền; test parser với epoch sai | **Đạt trong phạm vi MVP một luồng dữ liệu.** `-race` sạch 5/5 lượt trên Windows và Linux ở `596fc6f` (xem mục hồi quy). Mỗi client có đúng 1 kết nối data. Đa luồng là phần mở rộng theo §6.1. |
| Lộ một khóa dữ liệu trong lab | Unit `TestAgileFrame`; đếm bộ (session, epoch, seq) trên dây | **Đạt.** Khóa epoch 2 không mở được ciphertext epoch 1 và ngược lại, kể cả khi giữ nguyên AAD và nonce. Không có nonce nào lặp dưới cùng một khóa, kể cả qua reconnect (xem mục nonce). |

## Relay độc hại đầu-cuối

`croc/scripts/tamper_proxy.py` đứng giữa sender và relay croc gốc. `croc/scripts/agile_tamper_check.py` chạy từng kịch bản 3 lần bằng CLI thật, với tệp 4 MiB và `--agile both --agile-chunks 4`. Sau mỗi lượt, script đối chiếu từng chunk 32 KiB của tệp đích với tệp nguồn.

| ID | Relay làm gì | Kết quả quan sát (3/3 lượt) |
|---|---|---|
| D1 | Chuyển tiếp nguyên vẹn | SHA khớp. Proxy đọc được header rõ (suite đổi 1→2→1… đúng mốc) nhưng không đọc được nội dung. |
| D2 | Lật 1 bit ciphertext (epoch 2, seq 1) | Receiver: `chacha20poly1305: message authentication failed`, cả hai đầu dừng sau khoảng 0,1 giây. Tệp đích có 5 chunk khớp nguồn, phần còn lại trống, **0 chunk giả mạo**. |
| D3 | Lật byte suite trong header | `unexpected agile frame header`. 0 chunk giả mạo. |
| D3b | Lật trường epoch | `unexpected agile frame header`. 0 chunk giả mạo. |
| D4 | Lật trường offset (nằm trong AAD) | AEAD từ chối. 0 chunk giả mạo. |
| D4b | Lật trường length (nằm trong AAD) | AEAD từ chối. 0 chunk giả mạo. |
| D5 | Gửi lại một frame dữ liệu | `unexpected agile frame header` (sequence lệch). Không ghi trùng. |
| D6 | Lật 1 bit trong CRYPTO_UPDATE | `problem with decoding: … authentication failed`. Receiver không chuyển epoch. |
| D7 | Phát lại CRYPTO_UPDATE | Bị từ chối. Epoch không tăng hai lần. |
| D8 | Bỏ UPDATE_ACK, giữ TCP mở | `[agile] timeout waiting for agile-update-ack-v1 after 15s`. Kết nối lại với session mới, SHA khớp. Tổng khoảng 15,4 giây, không treo. |
| D9a | Reset kết nối control | Tự kết nối lại với session mới, SHA khớp. |
| D9b | Reset kết nối data | Tự kết nối lại với session mới, SHA khớp. |

Tổng cộng 36/36 lượt cho đúng hành vi mong đợi (chạy lại ở `596fc6f` ngày 12/12).

**Sender biết lý do bị từ chối.** Với D2–D5, trước khi đóng kết nối, receiver gửi một bản ghi điều khiển kiểu lỗi, được xác thực và đánh số như DRAINED hay ACK. Sender in `peer error: agile: receiver rejected data frame in epoch 2: chacha20poly1305: message authentication failed` (hoặc `unexpected agile frame header`) rồi dừng. Kết quả 18/18 lượt. Trước bản sửa, sender chỉ thấy `transfer disconnected: EOF`, thử reconnect vô ích rồi dừng sau khoảng 2,2 giây. Với D6–D7, sender in `peer error: refusing files` như trước.

**Nonce không lặp.** Trong log proxy của 36 lượt (1.688 frame dữ liệu, 9 lượt có reconnect), mỗi bộ (session, epoch, seq) chỉ xuất hiện một lần. Nonce là 4 byte 0 cộng seq, còn khóa riêng theo (session, epoch, suite). Như vậy không có nonce nào bị dùng lại dưới cùng một khóa, kể cả sau khi reconnect.

## Lỗi bắt tay relay hiếm gặp (có sẵn ở croc gốc)

Trong các lượt passthrough D1 với bản agile, 2/547 lượt hỏng ngay từ bước bắt tay với relay, trước khi lớp agile chạy: sender báo `relay connection failed: … EOF`. Để xác định nguồn gốc, nhóm chạy D1 xen kẽ 10 đợt × 50 lượt cho mỗi bản, cùng harness và proxy. Bản croc v11.6.7 dùng relay và client gốc, không bật agile.

| Bản | Số lượt | Hỏng |
|---|---:|---:|
| croc v11.6.7 | 500 | 0 |
| Agile (`a70adbf`) | 500 | 1 |

Chênh lệch 0/500 và 1/500 không có ý nghĩa thống kê. Log debug của relay ở lượt hỏng cho thấy nguyên nhân. Relay gốc chờ frame room tối đa 5 ms (`src/tcp/tcp.go`, đoạn `earlyRoom`). Nếu hết 5 ms sau khi đã đọc header 8 byte nhưng chưa đọc phần thân, lỗi timeout bị bỏ qua và buffer chưa đầy đủ vẫn được đem giải mã. Giải mã báo `cipher: message authentication failed`, relay đóng kết nối mà không trả lời. Lượt hỏng rơi đúng lúc máy đang chạy test nặng trong WSL, khi goroutine của relay dễ bị trễ quá 5 ms.

Một test tạm thời gửi header frame room, chờ 20 ms rồi mới gửi thân. Relay đóng kết nối 5/5 lần ở cả croc gốc lẫn bản agile. Khi không chờ thì 5/5 lần đều đạt. `src/tcp/tcp.go` và hàm đọc frame trong `src/comm/comm.go` giống hệt upstream. Đây là lỗi có sẵn của relay gốc, không do lớp agile. Vòng lặp 20.000 lần trao đổi PAKE với relay không có lần nào lệch khóa, nên PAKE cũng bị loại trừ.

## Demo §7.2

Chạy `croc/scripts/demo.ps1` trên Windows PowerShell 5.1, chế độ tự động, binary `596fc6f`. Đạt **3/3 lượt liên tiếp**, mỗi lượt khoảng 6,5 giây. Các bước:

- Đổi AES↔ChaCha qua 7 epoch, SHA khớp.
- Relay độc hại: receiver từ chối, sender in lý do bị từ chối, tệp đích có 5 chunk khớp, 606 chunk trống, 0 chunk giả mạo.
- Ngắt giữa chừng rồi resume: yêu cầu lại 360–365/611 chunk, SHA khớp.

Xem [DEMO_RUNBOOK.md](DEMO_RUNBOOK.md).

## Bắt gói Wireshark

Bắt bằng `dumpcap` trên adapter Npcap loopback trong một lượt truyền 16 chunk với `--agile both --agile-chunks 4`. Trên cổng data, byte suite trong header 45 byte đổi `01` → `02` → `01` → `02` đúng ở seq 0 của epoch 1–4. Phần sau header là ciphertext, và 16 byte đầu của tệp nguồn không xuất hiện trong payload bắt được. SHA-256 tệp nhận khớp. Trong Wireshark, lọc `tcp.dstport == <cổng data> && tcp.len > 0`; byte suite là byte thứ 25 tính từ chữ `croc` của mỗi frame.

## Độ bền đổi epoch (soak)

3 lượt × 1 GB với `--agile-chunks 8`, tức 3.814 lần đổi epoch mỗi lượt, tổng **11.442 lần**. Kết quả: 0 timeout, 0 reconnect, SHA khớp. Thời gian dừng mỗi lần đổi epoch có trung vị 0,59–1,08 ms, p95 1,26–1,72 ms, cao nhất 16,9 ms.

## Benchmark §6.3

Đo trên Windows loopback, một relay, một luồng dữ liệu TCP, tắt nén. Mỗi tổ hợp có 1 lượt khởi động rồi 5 lượt đo, chạy xen kẽ ba chế độ. Baseline là croc v11.6.7 chạy `--no-multi`, tức cũng một kết nối data, để so công bằng. Rotate dùng `--agile-chunks 3000`, tức đổi epoch khoảng mỗi 98 MB.

Cả 45/45 lượt có SHA-256 khớp, 0 reconnect, 0 timeout. Thời gian đo gồm cả khởi động tiến trình và handshake. Dữ liệu từng lượt nằm trong [benchmark.csv](benchmark.csv).

| Tệp | Chế độ | Trung vị giây | Trung vị MB/s | Min–max MB/s | CPU gửi/nhận (s) | RAM đỉnh gửi/nhận (MiB) | Số epoch |
|---|---|---:|---:|---:|---:|---:|---:|
| 100 MB | croc gốc | 0,44 | 228,9 | 209,0–279,6 | 0,34 / 0,30 | 16,5 / 16,5 | – |
| 100 MB | Agile giữ epoch | 0,48 | 207,5 | 192,7–261,2 | 0,31 / 0,27 | 17,1 / 16,9 | 1 |
| 100 MB | Agile đổi epoch | 0,48 | 209,1 | 197,9–254,1 | 0,33 / 0,27 | 17,1 / 17,0 | 2 |
| 1 GB | croc gốc | 3,22 | 310,8 | 253,0–323,9 | 2,31 / 2,05 | 18,1 / 16,5 | – |
| 1 GB | Agile giữ epoch | 3,73 | 268,1 | 260,3–285,5 | 2,31 / 2,11 | 18,4 / 18,0 | 1 |
| 1 GB | Agile đổi epoch | 3,79 | 263,7 | 251,2–314,2 | 2,44 / 2,14 | 18,7 / 18,4 | 11 |
| 5 GB | croc gốc | 18,27 | 273,7 | 229,1–320,7 | 12,77 / 11,25 | 19,1 / 16,8 | – |
| 5 GB | Agile giữ epoch | 20,95 | 238,7 | 235,8–268,5 | 12,41 / 11,22 | 19,4 / 19,2 | 1 |
| 5 GB | Agile đổi epoch | 17,11 | 292,2 | 235,5–304,7 | 13,75 / 11,70 | 19,5 / 19,3 | 51 |

Khoảng min–max của ba chế độ chồng lên nhau ở mọi dung lượng, nên không kết luận được chế độ nào nhanh hơn. Khác biệt nằm trong độ dao động của phép đo loopback. CPU và RAM gần như không đổi.

- **Overhead byte trên đường truyền** (đếm bằng proxy passthrough, tệp 100 MB, 3.053 frame): Agile tăng đúng **33 byte mỗi frame** so với croc gốc (header 45 byte thay cho nonce 12 byte, tag giữ nguyên). Tổng cộng +100.865 byte, tức **+0,10%**. Mỗi lần đổi epoch tốn thêm khoảng 350 byte điều khiển (DRAINED, UPDATE, ACK).
- **Độ trễ chuyển epoch**: trong benchmark, trung vị 0,58–1,36 ms. Trong soak, p95 dưới 1,8 ms.

Bộ số đo ngày 02/12/2026 (lúc đó máy đang build và test song song) được giữ ở [benchmark-2026-12-02-superseded.csv](benchmark-2026-12-02-superseded.csv) và không còn dùng.

## Hồi quy và race detector

- `go vet -tags croc_no_tailcat ./...`: sạch trên Windows và Ubuntu, cho cả bản nhóm lẫn bản gốc.
- `go test -race` cho `TestAgile*` và `TestReconnect*` (`src/croc`, `src/crypt`, `src/comm`, `src/message`), 5/5 lượt, 0 data race, chạy ở `596fc6f` trên cả Windows (GCC MSYS2 UCRT64) và Ubuntu. Ubuntu cũng đạt 5/5 ở `a70adbf`.
- Bộ test đầy đủ trên Ubuntu ở `596fc6f`: 1.363 đạt, 10 hỏng. Bản gốc: 1.342 đạt, 10 hỏng. Hai tập test hỏng trùng nhau, đều thuộc `src/install` (cần mạng và công cụ tải).
- Bộ test đầy đủ trên Windows ở `596fc6f`: 1.326 đạt, 29 hỏng. Bản gốc: 1.304 đạt, 30 hỏng. Không có test nào chỉ hỏng ở bản nhóm. 29 test hỏng chung đều do giả định Unix: installer gọi `/bin/bash`, test kiểm quyền tệp 600/640 trong khi Windows báo 666, test đổi tên thư mục đang mở, thông điệp SSH dành cho UNIX, và updater. Bản gốc hỏng thêm `TestWrongPassword`.
- `TestWrongPassword` (`src/tcp`) hỏng chập chờn trên Windows: 4/30 lượt ở bản nhóm, 12/30 ở bản gốc. Đây là race thời gian vốn có của upstream, không do thay đổi của nhóm.
- Bộ đầy đủ trên Windows có test mở cổng trên mọi địa chỉ, nên Windows hiện hộp thoại firewall cho `croc.test.exe` và `tcp.test.exe`. Chọn Cancel không ảnh hưởng kết quả, vì các test chỉ kết nối qua loopback.

## Giới hạn đã biết

- Chỉ một luồng dữ liệu TCP. Truyền song song nhiều worker là phần mở rộng.
- Khóa mọi epoch được dẫn xuất từ bí mật gốc của phiên. Lộ bí mật gốc thì lộ mọi epoch của phiên đó. Thiết kế không cung cấp forward secrecy.
- Relay thấy kích thước, thời điểm và metadata trong header (session ID, suite, epoch, offset), và có thể cắt kết nối.
- Số đo thông lượng chỉ phản ánh loopback trên một máy.
- Relay croc gốc thỉnh thoảng đóng kết nối ở bước bắt tay khi máy bận (xem mục lỗi bắt tay relay). Client báo `relay connection failed: … EOF`, chạy lại là được. Nhóm không sửa phần relay vì nằm ngoài phạm vi đề tài.

## Chạy lại

```powershell
cd croc
go build -tags croc_no_tailcat -o croc-agile.exe .
python -I .\scripts\agile_tamper_check.py --agile .\croc-agile.exe --evidence ..\tamper-evidence --rounds 3
python -I .\scripts\agile_tamper_check.py --agile <croc-v11.6.7.exe> --no-agile --only D1 --rounds 50 --evidence ..\passthrough-upstream
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\demo.ps1 -Binary .\croc-agile.exe -Automatic
python -I .\scripts\agile_benchmark.py --baseline <croc-v11.6.7.exe> --agile .\croc-agile.exe --runs 5 --warmup --csv ..\benchmark-new.csv --log-dir ..\benchmark-logs
```
