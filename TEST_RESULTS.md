# Kết quả kiểm thử Crypto-Agile

Ngày 11/12/2026, trên Windows 11 x64 và WSL Ubuntu, Go 1.27.4. Bản đối chứng là croc v11.6.7 (`91f07e7`). Binary dùng cho kịch bản tấn công, soak, benchmark và demo được build từ commit `d4784ef` với `vcs.modified=false`. Các commit sau đó chỉ đổi script và tài liệu.

Tiêu chí lấy từ §6.2 (ma trận kiểm thử), §6.3 (benchmark) và §7.2 (kịch bản demo) trong tài liệu đề tài.

## Truy vết §6.2

| Kịch bản trong đề tài | Cách kiểm | Kết quả |
|---|---|---|
| AES → AES, AES → ChaCha20 | CLI, ma trận chính sách 3×3 (both/aes/chacha mỗi bên); unit `TestAgileTransfer` | **Đạt.** Cả 7 tổ hợp có suite chung: đổi khóa hoặc thuật toán đúng mốc, hai đầu cùng epoch và suite, SHA-256 khớp. |
| Peer không hỗ trợ, policy từ chối | CLI: AES × ChaCha; peer không bật `--agile`; client croc gốc, thử cả hai chiều | **Đạt.** Không truyền và không tạo tệp. Hai đầu báo `agile negotiation: no common agile suite`. Đầu bật agile hướng dẫn bật `--agile` ở cả hai bên. Code phrase sai vẫn báo `password mismatch`. |
| Relay sửa update, ACK hoặc header | **CLI qua relay độc hại** (D2–D4, D6) cộng unit test | **Đạt.** Bị từ chối ngay. 0 chunk giả mạo được ghi. Xem bảng bên dưới. |
| Replay frame hoặc update cũ | **CLI qua relay độc hại** (D5, D7) cộng unit test | **Đạt.** Frame phát lại bị loại vì sai sequence. CRYPTO_UPDATE phát lại bị loại vì sai số thứ tự bản ghi control, epoch không tăng hai lần. |
| ACK bị mất, ngắt mạng | **CLI qua relay độc hại** (D8, D9); resume thủ công khi kill sender hoặc receiver | **Đạt.** Mất ACK: sender báo timeout sau 15 giây, kết nối lại với PAKE và session mới, truyền xong với SHA khớp. Reset socket control hoặc data: tự kết nối lại. Resume chỉ yêu cầu lại phần thiếu, phiên mới bắt đầu từ epoch 1. |
| Chunk đến muộn, nhiều worker | Race detector; `netstat` khi đang truyền; test parser với epoch sai | **Đạt trong phạm vi MVP một luồng dữ liệu.** `-race` sạch 5/5 lượt trên Windows và Linux (xem mục hồi quy). Mỗi client có đúng 1 kết nối data. Đa luồng là phần mở rộng theo §6.1. |
| Lộ một khóa dữ liệu trong lab | Unit `TestAgileFrame` | **Đạt ở mức hàm.** Khóa epoch 2 không mở được ciphertext epoch 1 và ngược lại, kể cả khi giữ nguyên AAD và nonce. |

## Relay độc hại đầu-cuối

`croc/scripts/tamper_proxy.py` đứng giữa sender và relay croc gốc. `croc/scripts/agile_tamper_check.py` chạy từng kịch bản 3 lần bằng CLI thật, với tệp 4 MiB và `--agile both --agile-chunks 4`. Sau mỗi lượt, script đối chiếu từng chunk 32 KiB của tệp đích với tệp nguồn.

| ID | Relay làm gì | Kết quả quan sát (3/3 lượt) |
|---|---|---|
| D1 | Chuyển tiếp nguyên vẹn | SHA khớp. Proxy đọc được header rõ (suite đổi 1→2→1… đúng mốc) nhưng không đọc được nội dung. |
| D2 | Lật 1 bit ciphertext (epoch 2, seq 1) | Receiver: `chacha20poly1305: message authentication failed`, dừng sau khoảng 2 giây. Tệp đích có 5 chunk khớp nguồn, phần còn lại trống, **0 chunk giả mạo**. |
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

Tổng cộng 36/36 lượt cho đúng hành vi mong đợi. Trong 44 lượt passthrough (gồm các lượt chạy lặp riêng), 1 lượt hỏng ở bước bắt tay với relay, trước khi lớp agile chạy (`relay connection failed: EOF`), và không tái hiện trong 41 lượt sau đó.

## Demo §7.2

Chạy `croc/scripts/demo.ps1` trên Windows PowerShell 5.1, chế độ tự động. Đạt **3/3 lượt liên tiếp**, mỗi lượt khoảng 10 giây. Các bước:

- Đổi AES↔ChaCha qua 7 epoch, SHA khớp.
- Relay độc hại: receiver từ chối, tệp đích có 5 chunk khớp, 606 chunk trống, 0 chunk giả mạo.
- Ngắt giữa chừng rồi resume: yêu cầu lại 359–363/611 chunk, SHA khớp.

Xem [DEMO_RUNBOOK.md](DEMO_RUNBOOK.md).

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
- `go test -race` cho `TestAgile*` và `TestReconnect*` (`src/croc`, `src/crypt`, `src/comm`, `src/message`), 5/5 lượt, 0 data race. Trên Windows (GCC MSYS2 UCRT64) chạy ở commit cuối. Trên Ubuntu chạy ở `c68ca69`, chưa chạy lại sau thay đổi log timeout.
- Bộ test đầy đủ trên Ubuntu: không có test hỏng mới so với bản gốc. Những test hỏng ở cả hai bản (installer, IP của môi trường thử) giữ nguyên. Riêng `TestSenderAndReceiverPreferLocalRelayOverExternalRelay` thỉnh thoảng hỏng ở cả hai bản, chạy riêng thì 8/8 đạt.
- `TestWrongPassword` (`src/tcp`) hỏng chập chờn trên Windows: 4/30 lượt ở bản nhóm, 12/30 ở bản gốc. Đây là race thời gian vốn có của upstream, không do thay đổi của nhóm.
- Trên Windows chỉ chạy bộ test chọn lọc (agile, reconnect, các package lõi), vì bộ đầy đủ có test bind địa chỉ wildcard và dò mạng LAN.

## Giới hạn đã biết

- Chỉ một luồng dữ liệu TCP. Truyền song song nhiều worker là phần mở rộng.
- Khóa mọi epoch được dẫn xuất từ bí mật gốc của phiên. Lộ bí mật gốc thì lộ mọi epoch của phiên đó. Thiết kế không cung cấp forward secrecy.
- Relay thấy kích thước, thời điểm và metadata trong header (session ID, suite, epoch, offset), và có thể cắt kết nối.
- Số đo thông lượng chỉ phản ánh loopback trên một máy.

## Chạy lại

```powershell
cd croc
go build -tags croc_no_tailcat -o croc-agile.exe .
python -I .\scripts\agile_tamper_check.py --agile .\croc-agile.exe --evidence ..\tamper-evidence --rounds 3
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\demo.ps1 -Binary .\croc-agile.exe -Automatic
python -I .\scripts\agile_benchmark.py --baseline <croc-v11.6.7.exe> --agile .\croc-agile.exe --runs 5 --warmup --csv ..\benchmark-new.csv --log-dir ..\benchmark-logs
```
