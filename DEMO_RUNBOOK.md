# Chạy demo Crypto-Agile trên Windows

Cần có Windows PowerShell 5.1 hoặc PowerShell 7, Python 3 (chỉ dùng thư viện chuẩn) và Go 1.27.4 để build. Mọi tiến trình chỉ lắng nghe trên loopback (127.0.0.1 và 127.0.0.2), nên không phải mở firewall.

## Build và chạy

Mở PowerShell trong thư mục `croc` của repo:

```powershell
go build -tags croc_no_tailcat -o croc-agile.exe .
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\demo.ps1 -Binary .\croc-agile.exe -Benchmark ..\benchmark.csv
```

Script dừng chờ Enter trước mỗi bước để người trình bày giải thích. Các tùy chọn:

- `-Automatic`: chạy một mạch, dùng khi tổng duyệt (khoảng 7–10 giây).
- `-Python <đường dẫn python.exe>`: dùng khi `python` không có trên PATH.

Nếu Windows hiện hộp thoại firewall, chọn **Cancel**.

## Các bước (theo §7.2 của tài liệu đề tài)

1. **Đổi thuật toán ngay trong phiên.** Tệp 20 MB, ngưỡng 100 chunk, nên có 7 epoch. Các dòng `[agile]` cho thấy epoch 1 dùng AES-256-GCM, epoch 2 dùng ChaCha20-Poly1305, rồi luân phiên. Mỗi lần đổi đều có `ACK OK`. Kết thúc bằng `SHA-256 khớp`.
2. **Relay độc hại.** Script dựng relay thật ở 127.0.0.2 và `scripts/tamper_proxy.py` ở 127.0.0.1. Sender đi qua proxy, receiver nối thẳng tới relay.
   - Proxy in header frame ở dạng rõ (epoch, suite, offset). Relay thấy metadata, còn nội dung là ciphertext.
   - Proxy lật 1 bit trong chunk seq=1 của epoch 2.
   - Receiver in `[agile] rejected frame in epoch=2: … message authentication failed` rồi dừng.
   - Trước khi đóng kết nối, receiver gửi lý do qua kênh điều khiển đã xác thực. Script in dòng của sender: `Sender: peer error: agile: receiver rejected data frame in epoch 2: chacha20poly1305: message authentication failed`.
   - Script kiểm tra từng chunk của tệp đích và in: `5 chunk khớp nguồn, 606 chunk chưa ghi, 0 chunk bị giả mạo`.
3. **Ngắt rồi resume.** Script dừng sender giữa chừng rồi gửi lại vào cùng thư mục. Phiên mới chạy PAKE lại, có session mới và bắt đầu từ epoch 1. Receiver chỉ yêu cầu lại khoảng 360/611 chunk. SHA-256 khớp.
4. **Bảng benchmark**: thông lượng trung vị lấy từ `benchmark.csv`.

## Bộ kịch bản tấn công đầy đủ

`scripts/agile_tamper_check.py` chạy 12 kịch bản: sửa ciphertext; sửa trường suite, epoch, offset hoặc length trong header; phát lại frame dữ liệu; sửa hoặc phát lại CRYPTO_UPDATE; bỏ ACK; reset kết nối control hoặc data.

```powershell
python -I .\scripts\agile_tamper_check.py --agile .\croc-agile.exe --evidence ..\tamper-evidence --rounds 3
```

## Khi gặp sự cố

- Lỗi `relay connection failed: … EOF` ngay lúc bắt đầu: hiếm gặp (2/547 lượt passthrough), dễ xảy ra hơn khi máy đang bận. Đây là lỗi có sẵn của relay croc gốc ở bước bắt tay, trước khi lớp agile chạy. Chạy lại là được. Nên đóng các tác vụ nặng trước khi demo. Chi tiết trong [TEST_RESULTS.md](TEST_RESULTS.md).
- Cổng 19009, 19010, 19019 hoặc 19020 đang bận: tắt tiến trình croc cũ bằng `Get-Process croc-agile | Stop-Process`.
- Có thể chạy tay bằng ba terminal theo [AGILE_PROTOCOL.md](croc/AGILE_PROTOCOL.md). Receiver cũng phải bật `--agile`.
