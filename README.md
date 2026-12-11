# Project-Lap-trinh-mang---Group-5
## Truyền file với mã hóa linh hoạt và luân chuyển khóa

MVP mở rộng croc v11.6.7, cho phép hai đầu cuối thương lượng AES-256-GCM hoặc ChaCha20-Poly1305 và luân chuyển khóa ngay trong phiên truyền qua relay TCP.

- [Đặc tả giao thức, lệnh build và demo ba terminal](croc/AGILE_PROTOCOL.md)
- [Hướng dẫn chạy demo](DEMO_RUNBOOK.md)
- [Kết quả kiểm thử, kịch bản relay độc hại và benchmark](TEST_RESULTS.md)
- [Số đo benchmark từng lượt](benchmark.csv)
- [Nhật ký triển khai](IMPLEMENTATION_LOG.md)

Mã nguồn Go nằm trong thư mục `croc/`, trên nền upstream `91f07e7cecf0dce2951f3f58a5c6313f3b69ef8d`.
