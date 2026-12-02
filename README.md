# Project-Lap-trinh-mang---Group-5
## Truyền file với mã hóa linh hoạt và luân chuyển khóa

MVP mở rộng croc v11.6.7 để hai đầu cuối thương lượng AES-256-GCM hoặc ChaCha20-Poly1305 và luân chuyển khóa giữa phiên truyền qua relay TCP.

- [Đặc tả giao thức, lệnh build và demo ba terminal](croc/AGILE_PROTOCOL.md)
- [Nhật ký triển khai và kết quả kiểm thử](IMPLEMENTATION_LOG.md)
- [27 lượt benchmark qua relay cục bộ](benchmark.csv)

Mã nguồn Go nằm trong thư mục `croc/`. Snapshot triển khai lấy từ commit cục bộ `9efc68724443a76538e66a436dc79aedae3e26ff` trên nền upstream `91f07e7cecf0dce2951f3f58a5c6313f3b69ef8d`.
