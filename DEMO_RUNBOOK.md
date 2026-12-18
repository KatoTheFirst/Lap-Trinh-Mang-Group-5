# Hướng dẫn demo

Đề tài: hai máy gửi file bằng croc. **Trong lúc đang gửi**, hai máy đổi khóa và đổi thuật toán mã hóa (AES-256-GCM ↔ ChaCha20-Poly1305), rồi gửi tiếp mà không phải dừng. Phần 1 dưới đây là trọng tâm của đề tài. Các phần sau là những kiểm tra mà §7.2 của tài liệu đề tài yêu cầu demo.

| Phần | Cho thấy điều gì | Theo đề |
|---|---|---|
| 1. Gửi file, đổi thuật toán giữa chừng | **Trọng tâm.** Một lần gửi, thuật toán đổi qua lại 6 lần, file nhận đúng từng byte | §7.2 |
| 2. Relay độc hại sửa dữ liệu | Relay sửa 1 bit thì máy nhận phát hiện, từ chối, không ghi dữ liệu sai | §7.2 |
| 3. Ngắt rồi gửi tiếp | Mất kết nối giữa chừng, gửi lại thì chỉ gửi phần còn thiếu, với phiên và khóa mới | §7.2 |
| 4. Bảng benchmark | Tốc độ so với croc gốc | §7.2 |
| 5. Không có thuật toán chung (tùy chọn) | Cố ý cấu hình sai: hai máy từ chối thay vì hạ cấp | §6.2 |

Có hai cách demo: trên hai máy thật (mục A), hoặc trên một máy bằng script tự động (mục B).

## Cài đặt từ đầu

Làm trên cả hai máy. Hai máy có thể khác hệ điều hành, ví dụ Windows gửi và Linux nhận, vì giao thức giống nhau. Máy chỉ nhận thì không cần Python.

**Windows**, trong PowerShell. Nếu không có `winget`, tải bộ cài từ git-scm.com, go.dev/dl và python.org.

```powershell
winget install --id Git.Git -e
winget install --id GoLang.Go -e
winget install --id Python.Python.3.12 -e
```

Đóng PowerShell, mở cửa sổ mới, rồi kiểm tra bằng `git --version`, `go version` (từ 1.27.4 trở lên) và `python --version`. Nếu `python` mở Microsoft Store hoặc báo lỗi, dùng `py` thay cho `python` ở phần 2.

**Linux** (Ubuntu hoặc Debian). Gói `golang` của apt thường quá cũ, nên cài Go từ go.dev:

```bash
sudo apt update && sudo apt install -y git python3 curl
curl -LO https://go.dev/dl/go1.27.4.linux-amd64.tar.gz
sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf go1.27.4.linux-amd64.tar.gz
export PATH=$PATH:/usr/local/go/bin    # chỉ có tác dụng trong cửa sổ hiện tại
go version
```

**Tải mã nguồn và build.** Phải lấy nhánh `main-v2`, vì nhánh mặc định `main` là bản cũ.

```bash
git clone -b main-v2 https://github.com/KatoTheFirst/Lap-Trinh-Mang-Group-5.git
cd Lap-Trinh-Mang-Group-5/croc
go build -tags croc_no_tailcat -o croc-agile.exe .    # Windows
go build -tags croc_no_tailcat -o croc-agile .        # Linux
```

Lần build đầu tải thư viện từ mạng, mất khoảng một phút. Trên Windows PowerShell 5.1, các dòng `go: downloading …` có thể hiện màu đỏ, nhưng đó không phải lỗi. Nếu không có git, tải bản ZIP ở https://github.com/KatoTheFirst/Lap-Trinh-Mang-Group-5/archive/refs/heads/main-v2.zip.

Cũng có thể build một lần rồi chép file chạy sang máy kia. Máy kia khi đó không cần Go, nhưng vẫn cần thư mục `scripts` và Python nếu là máy gửi. Để build bản Linux ngay trên Windows:

```powershell
$env:GOOS='linux'; $env:GOARCH='amd64'; $env:CGO_ENABLED='0'; go build -tags croc_no_tailcat -o croc-agile .; Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED
```

Sau khi chép file sang Linux, chạy `chmod +x croc-agile`.

## Giao diện demo

Trên Windows, dùng hai lệnh sau trong thư mục `croc` để build và chạy giao diện.

```powershell
go build -tags croc_no_tailcat -o croc-agile-demo.exe ./cmd/croc-agile-demo
.\croc-agile-demo.exe
```

Ứng dụng mở bảng điều khiển tại địa chỉ `127.0.0.1` in trong cửa sổ lệnh. Trên Linux, bỏ đuôi `.exe` và chạy `./croc-agile-demo`.

- **Demo tại máy** tạo tệp ngẫu nhiên 20 MB rồi tự chạy cả máy gửi, relay và máy nhận. Chọn **Bắt đầu demo** để xem một lượt truyền thật với mức điều tiết 4 MiB/s. Tốc độ đo được có thể vượt mức này ở đầu lượt. Sau khi truyền xong, giao diện tự tính và đối chiếu SHA-256 của hai tệp.
- **Gửi tệp** chạy relay trên IPv4 đã chọn và gửi một tệp trên máy đó. Nếu dùng Radmin VPN, chọn IPv4 của adapter Radmin trên máy gửi. Giữ bảng điều khiển mở và chuyển địa chỉ relay, mã nhận và mật khẩu relay cho máy kia.
- **Nhận tệp** dùng cùng bản `croc-agile-demo.exe` trên máy kia. Nhập thông tin từ máy gửi rồi chọn **Bắt đầu nhận**. Ứng dụng tạo thư mục con riêng cho mỗi lượt và hiển thị SHA-256 của tệp nhận để đối chiếu với bên gửi.

Bộ đếm và biểu đồ đo byte nội dung tệp. Nhật ký ghi mỗi epoch sau khi thương lượng hoặc xác nhận cập nhật. Cột `ms` ở phía gửi đo thời gian chờ ranh giới epoch và ACK.

Khi chạy qua hai máy Windows, relay cần TCP `19009` và `19010` trên máy gửi (hoặc cổng bạn chọn và cổng kế tiếp). Nếu cần mở firewall, chạy lệnh dưới đây bằng PowerShell với quyền Administrator trong thư mục chứa `croc-agile-demo.exe`. Ví dụ sử dụng Radmin VPN với profile Public. Thay hai IP bằng địa chỉ thực của hai máy. Với mạng khác, thay tên adapter và profile tương ứng. Lệnh cũng cập nhật được rule đã tạo ở lần chạy trước.

```powershell
$senderIP = '26.113.130.156'
$receiverIP = '26.155.68.109'
$program = (Resolve-Path .\croc-agile-demo.exe).Path
$rule = @{
    Name = 'CrocAgileUIDemo'
    Direction = 'Inbound'
    Action = 'Allow'
    Enabled = 'True'
    Program = $program
    Protocol = 'TCP'
    LocalAddress = $senderIP
    RemoteAddress = $receiverIP
    LocalPort = @('19009', '19010')
    InterfaceAlias = 'Radmin VPN'
    Profile = 'Public'
}
if (Get-NetFirewallRule -Name $rule.Name -ErrorAction SilentlyContinue) {
    Set-NetFirewallRule @rule
} else {
    New-NetFirewallRule @rule -DisplayName 'Croc Agile UI demo'
}
```

Sau buổi demo, gỡ rule bằng `Remove-NetFirewallRule -Name 'CrocAgileUIDemo'`.

## A. Demo trên hai máy

### A.1 Vai trò của hai máy

| | Máy gửi | Máy nhận |
|---|---|---|
| Chạy | Cửa sổ 1: relay. Cửa sổ 2: lệnh gửi. Cửa sổ 3: relay độc hại (chỉ ở phần 2) | Một cửa sổ: lệnh nhận |
| Cần có | Thư mục `croc` của repo có `croc-agile.exe` và `scripts\`. Python 3 (chỉ cho phần 2) | `croc-agile.exe` (chép từ máy build) |
| Cổng mở | TCP 19009 và 19010 (relay lắng nghe) | Không có. Máy nhận chỉ kết nối ra |
| Tường lửa | Phải cho phép (xem A.2) | Không cần chỉnh |

Hướng dẫn đặt relay trên máy gửi cho gọn. Relay có thể chạy trên bất kỳ máy nào mà hai máy đều kết nối tới được.

### A.2 Tường lửa trên máy gửi

Windows **không tự tạo rule cho phép**. Có hai cách:

- **Qua hộp thoại.** Lần đầu relay lắng nghe trên IP của máy, Windows hiện hộp thoại *Windows Defender Firewall has blocked some features of this app*. Đánh dấu loại mạng đang dùng (Private, hoặc Public nếu Wi-Fi đang để Public), rồi bấm **Allow access**. Bước này cần quyền Administrator. Windows tạo rule cho phép `croc-agile.exe`.
- **Chủ động trước buổi demo.** Mở PowerShell bằng quyền Administrator:

  ```powershell
  New-NetFirewallRule -DisplayName "croc-agile demo" -Direction Inbound -Protocol TCP -LocalPort 19009,19010 -Action Allow
  # Sau buổi demo:
  Remove-NetFirewallRule -DisplayName "croc-agile demo"
  ```

Nếu lỡ bấm **Cancel** ở hộp thoại, Windows tạo rule **chặn** `croc-agile.exe`, và rule chặn được ưu tiên hơn rule cho phép. Để gỡ, mở *Windows Defender Firewall with Advanced Security* → *Inbound Rules*, rồi xóa các rule mang tên `croc-agile.exe` có biểu tượng cấm.

Nếu máy gửi chạy Linux: Ubuntu thường tắt tường lửa (`ufw`). Kiểm tra bằng `sudo ufw status`. Nếu kết quả là `active`, chạy `sudo ufw allow 19009:19010/tcp`, rồi sau buổi demo chạy `sudo ufw delete allow 19009:19010/tcp`.

Máy nhận không cần chỉnh tường lửa. Lệnh nhận dùng `--ip`, nên croc bỏ bước dò tìm trong mạng LAN và chỉ mở kết nối ra tới relay. Lệnh gửi dùng `--no-local`, nên cũng chỉ kết nối ra.

### A.3 Chuẩn bị

1. Trên máy gửi, chạy `ipconfig` và lấy dòng `IPv4 Address` của card Wi-Fi hoặc Ethernet đang dùng.
2. **Ở mỗi cửa sổ PowerShell, trên cả hai máy**, chạy một lần dòng sau, thay `<ip-may-gui>` bằng IP vừa lấy (ví dụ `'192.168.1.10'`). Mọi lệnh bên dưới đều dùng biến `$ip` này.

   ```powershell
   $ip = '<ip-may-gui>'
   ```

3. Máy gửi: mở PowerShell ở thư mục `croc` của repo và tạo file thử 20 MB.

   ```powershell
   $b = New-Object byte[] (20MB); (New-Object Random).NextBytes($b); [IO.File]::WriteAllBytes("$PWD\test.bin", $b)
   ```

4. Máy nhận: mở PowerShell ở thư mục có `croc-agile.exe`.

Sau khi relay đã chạy (phần 1, bước 1), kiểm tra từ máy nhận bằng `Test-NetConnection $ip -Port 19009`. Kết quả phải có `TcpTestSucceeded : True`. Nếu ra `False` dù đã mở tường lửa, có thể Wi-Fi (thường gặp ở Wi-Fi trường học) chặn các máy kết nối với nhau. Khi đó cho hai máy cùng bắt điểm phát Wi-Fi từ điện thoại.

### A.4 Máy chạy Linux

Các lệnh từ đây trở xuống viết cho Windows PowerShell. Trên Linux, đổi như sau:

| Việc | Windows (PowerShell) | Linux (bash) |
|---|---|---|
| Xem IP máy gửi | `ipconfig` | `hostname -I` |
| Đặt IP, một lần mỗi cửa sổ | `$ip = '<ip-may-gui>'` | `ip=<ip-may-gui>` |
| Gọi chương trình | `.\croc-agile.exe …` | `./croc-agile …` |
| Viết IP kèm cổng trong lệnh | `${ip}:19009` | `$ip:19009` |
| Tạo file thử 20 MB | `$b = New-Object byte[] …` | `head -c 20M /dev/urandom > test.bin` |
| Tạo thư mục nhận | `New-Item -ItemType Directory -Force nhan \| Out-Null` | `mkdir -p nhan` |
| Đưa mã cho máy nhận | Đặt mã ở cuối lệnh nhận | Đặt mã vào biến `CROC_SECRET` ở đầu lệnh. Linux không cho truyền mã làm tham số |
| So SHA-256 | `(Get-FileHash .\test.bin).Hash` | `sha256sum test.bin` (in chữ thường, cùng giá trị) |
| Relay độc hại | `python -I .\scripts\tamper_proxy.py …` | `python3 -I scripts/tamper_proxy.py …` |
| Xóa thư mục nhận | `Remove-Item -Recurse -Force nhan` | `rm -rf nhan` |

Ví dụ đủ ba lệnh của phần 1 trên Linux:

```bash
# Máy gửi, cửa sổ 1
./croc-agile relay --host $ip --ports 19009,19010
# Máy gửi, cửa sổ 2
./croc-agile --relay $ip:19009 --relay6= --no-update-check --disable-clipboard --agile both --agile-chunks 100 send --no-local --transport relay test.bin
# Máy nhận
mkdir -p nhan
CROC_SECRET='<ma>' ./croc-agile --relay $ip:19009 --relay6= --ip $ip:19009 --no-update-check --disable-clipboard --agile both --yes --overwrite --out nhan
```

Output mẫu trong mục A lấy từ lần chạy thử đúng các lệnh này ngày 14/12/2026. Thanh tiến trình đã được bỏ bớt, và IP được thay bằng `<ip-may-gui>`.

### Phần 1. Gửi file, đổi thuật toán giữa chừng

**Bước 1. Máy gửi, cửa sổ 1: chạy relay.**

```powershell
.\croc-agile.exe relay --host $ip --ports 19009,19010
```

```text
[info]  2026/12/14 16:48:38 starting croc relay version 11.6.7
[info]  2026/12/14 16:48:38 starting TCP server on <ip-may-gui>:19009
[info]  2026/12/14 16:48:38 starting TCP server on <ip-may-gui>:19010
```

Cổng 19009 dùng để ghép phòng và bắt tay, cổng 19010 dùng cho dữ liệu. Để cửa sổ này chạy suốt buổi demo.

**Bước 2. Máy gửi, cửa sổ 2: gửi file.**

```powershell
.\croc-agile.exe --relay ${ip}:19009 --relay6= --no-update-check --disable-clipboard --agile both --agile-chunks 100 send --no-local --transport relay test.bin
```

```text
On the other computer, run:
  croc --relay <ip-may-gui>:19009 --agile both crust-silly-buggy
Sending 'test.bin' (20.0 MB)
```

Đọc mã ở dòng thứ hai (ở đây là `crust-silly-buggy`) cho người ở máy nhận. Mã này chỉ để hai máy gặp nhau trên relay và tạo bí mật chung. Nó không phải là khóa mã hóa, vì khóa luôn được tự sinh. Máy nhận dùng lệnh ở bước 3 chứ không dùng nguyên dòng gợi ý này.

| Cờ | Ý nghĩa |
|---|---|
| `--relay ${ip}:19009` | Relay mà hai máy dùng chung |
| `--relay6=` | Tắt relay IPv6 công cộng mặc định của croc. Phải viết liền dấu `=`, vì PowerShell 5.1 bỏ mất tham số rỗng `""` |
| `--agile both` | Bật chế độ của nhóm, cho phép cả hai thuật toán. Dùng `aes` hoặc `chacha` để chỉ cho phép một thuật toán |
| `--agile-chunks 100` | Số chunk mỗi epoch (một chunk 32 KiB). Chỉ máy gửi đặt |
| `send --no-local --transport relay` | Bắt buộc đi qua relay, không dùng relay cục bộ hay đường truyền khác của croc gốc |
| `--no-update-check --disable-clipboard` | Không kiểm tra bản mới trên mạng, không chép mã vào clipboard |

**Bước 3. Máy nhận: nhận file.** Thay `<ma>` bằng mã máy gửi vừa đọc.

```powershell
New-Item -ItemType Directory -Force nhan | Out-Null
.\croc-agile.exe --relay ${ip}:19009 --relay6= --ip ${ip}:19009 --no-update-check --disable-clipboard --agile both --yes --overwrite --out nhan <ma>
```

`--ip` cho máy nhận nối thẳng tới relay. `--yes --overwrite --out nhan` tự nhận file vào thư mục `nhan`, và thư mục này phải được tạo trước.

Máy nhận in ra:

```text
connecting...
waiting for sender...
authenticating code...
[agile] session=7afaac77 epoch=1 suite=AES-256-GCM allowed=AES-256-GCM+ChaCha20-Poly1305 interval=100 chunks
opening transfer channels...
waiting for file list...
Receiving 'test.bin' (20.0 MB)
[agile] agile-crypto-update-v1 verified epoch=2 suite=ChaCha20-Poly1305 chunks=100 ACK sent
[agile] agile-crypto-update-v1 verified epoch=3 suite=AES-256-GCM chunks=100 ACK sent
[agile] agile-crypto-update-v1 verified epoch=4 suite=ChaCha20-Poly1305 chunks=100 ACK sent
[agile] agile-crypto-update-v1 verified epoch=5 suite=AES-256-GCM chunks=100 ACK sent
[agile] agile-crypto-update-v1 verified epoch=6 suite=ChaCha20-Poly1305 chunks=100 ACK sent
[agile] agile-crypto-update-v1 verified epoch=7 suite=AES-256-GCM chunks=100 ACK sent
 test.bin 100% |████████████████████| (21/21 MB, 470 MB/s)
```

Cùng lúc đó, máy gửi in ra:

```text
[agile] session=7afaac77 epoch=1 suite=AES-256-GCM allowed=AES-256-GCM+ChaCha20-Poly1305 interval=100 chunks
[agile] agile-crypto-update-v1 ACK OK epoch=2 suite=ChaCha20-Poly1305 chunks=100 pause_us=574
[agile] agile-crypto-update-v1 ACK OK epoch=3 suite=AES-256-GCM chunks=100 pause_us=1093
[agile] agile-crypto-update-v1 ACK OK epoch=4 suite=ChaCha20-Poly1305 chunks=100 pause_us=1158
[agile] agile-crypto-update-v1 ACK OK epoch=5 suite=AES-256-GCM chunks=100 pause_us=2087
[agile] agile-crypto-update-v1 ACK OK epoch=6 suite=ChaCha20-Poly1305 chunks=100 pause_us=532
[agile] agile-crypto-update-v1 ACK OK epoch=7 suite=AES-256-GCM chunks=100 pause_us=1124
test.bin 100% |████████████████████| (21/21 MB, 516 MB/s)
```

Đây là điều đề tài yêu cầu: chỉ **một lần gửi**, file 20 MB chia thành 7 epoch, và thuật toán đổi qua lại AES ↔ ChaCha20 sáu lần mà file vẫn chạy liên tục. Mỗi lần đổi diễn ra như sau:

```mermaid
sequenceDiagram
    participant G as Máy gửi
    participant N as Máy nhận
    G->>N: Chunk 0–99 của epoch 1 (AES, khóa K1)
    N->>G: DRAINED: đã ghi đủ 100 chunk của epoch 1
    G->>N: CRYPTO_UPDATE: sang epoch 2, dùng ChaCha20
    N->>N: Tự tính khóa K2, chuẩn bị bộ giải mã
    N->>G: UPDATE_ACK: sẵn sàng epoch 2
    G->>N: Chunk 100–199 của epoch 2 (ChaCha20, khóa K2)
```

Các thông điệp đều đi qua relay, nhưng được mã hóa và đánh số thứ tự. Hai máy tự tính khóa K1, K2, … từ bí mật chung nên không có khóa nào bị gửi qua mạng.

Cách đọc các dòng `[agile]`:

| Trường | Ý nghĩa |
|---|---|
| `session=7afaac77` | Mã phiên. Hai máy in cùng giá trị nghĩa là đã có chung bí mật |
| `allowed=AES-256-GCM+ChaCha20-Poly1305` | Kết quả thương lượng: phần chung của hai máy |
| `interval=100 chunks` | Cứ 100 chunk thì đổi epoch một lần |
| `verified … ACK sent` (máy nhận) | Máy nhận đã kiểm tra thông điệp CRYPTO_UPDATE và gửi ACK |
| `ACK OK epoch=2 suite=ChaCha20-Poly1305` (máy gửi) | Máy gửi nhận ACK hợp lệ và chuyển sang epoch 2 với ChaCha20 |
| `pause_us=574` | Thời gian dừng để đổi epoch, tính bằng micro giây (khoảng 0,5–2 ms) |

Log không bao giờ in khóa.

**Bước 4. Hai máy: so SHA-256.**

```powershell
(Get-FileHash .\test.bin).Hash        # máy gửi
(Get-FileHash .\nhan\test.bin).Hash   # máy nhận
```

```text
78D41135E92C41F571EEF2B73901AB5C13F2975F868BE90B85DD489553A7BDCE
```

Hai máy phải in ra cùng một chuỗi. Mỗi lần tạo lại `test.bin` thì chuỗi này khác đi.

### Phần 2. Relay độc hại sửa dữ liệu

**Relay độc hại là gì.** Trong croc, mọi byte giữa hai máy đều đi qua relay, và relay có thể do người khác vận hành (ví dụ relay công cộng của croc). Mục §2.3 của tài liệu đề tài giả định relay có thể đọc, sửa, phát lại hoặc bỏ dữ liệu. Để chứng minh hệ thống chống được điều này, nhóm đóng giả một relay bị kẻ xấu kiểm soát. Chương trình `scripts\tamper_proxy.py` đứng giữa máy gửi và relay thật, rồi cố ý lật 1 bit trong chunk thứ hai của epoch 2. Kết quả mong đợi: máy nhận phát hiện, từ chối và không ghi dữ liệu sai.

```
Máy gửi ──► relay độc hại (127.0.0.1, trên máy gửi) ──► relay thật ($ip) ◄── Máy nhận
```

1. Máy nhận xóa file đã nhận ở phần 1: `Remove-Item -Recurse -Force nhan`
2. Máy gửi, cửa sổ 3 (nhớ chạy `$ip = '<ip-may-gui>'` trước):

   ```powershell
   python -I .\scripts\tamper_proxy.py --listen 127.0.0.1 --target $ip --ports 19009,19010 --rule action=flip,channel=data,direction=c2s,epoch=2,seq=1
   ```

3. Máy gửi, cửa sổ 2: gửi qua relay độc hại. Điểm khác duy nhất so với phần 1 là `--relay 127.0.0.1:19009`.

   ```powershell
   .\croc-agile.exe --relay 127.0.0.1:19009 --relay6= --no-update-check --disable-clipboard --agile both --agile-chunks 100 send --no-local --transport relay test.bin
   ```

4. Máy nhận: chạy đúng hai lệnh ở bước 3 của phần 1 với mã mới. Máy nhận vẫn nối thẳng tới relay thật.

Cửa sổ relay độc hại cho thấy nó đọc được header (epoch, thuật toán, vị trí) nhưng nội dung chỉ là bản mã, rồi lật 1 bit:

```text
[relay-mitm] listening on 127.0.0.1:19009,19010 -> <ip-may-gui>
[relay-mitm] data header in clear: session=11a2398c.. epoch=1 suite=AES-256-GCM seq=0 offset=0 (payload 32792 bytes ciphertext+tag)
[relay-mitm] data header in clear: session=11a2398c.. epoch=2 suite=ChaCha20-Poly1305 seq=0 offset=3276800 (payload 32792 bytes ciphertext+tag)
[relay-mitm] FLIP byte 32836 of data frame c2s epoch=2 seq=1
```

Máy nhận từ chối chunk bị sửa và dừng:

```text
[agile] agile-crypto-update-v1 verified epoch=2 suite=ChaCha20-Poly1305 chunks=100 ACK sent
[agile] rejected frame in epoch=2: chacha20poly1305: message authentication failed
```

Máy gửi nhận được lý do từ máy nhận qua kênh điều khiển đã xác thực, rồi dừng:

```text
peer error: agile: receiver rejected data frame in epoch 2: chacha20poly1305: message authentication failed
```

File trên máy nhận chỉ có 101 chunk đầu (100 chunk của epoch 1 và chunk đầu của epoch 2), khớp với file nguồn. Không có byte bị sửa nào được ghi xuống. Bấm Ctrl+C ở cửa sổ 3 để tắt relay độc hại.

### Phần 3. Ngắt rồi gửi tiếp

**Mục đích.** Mất kết nối giữa chừng, ở đây giả lập bằng Ctrl+C. Khi gửi lại, máy nhận giữ phần đã có và chỉ nhận phần còn thiếu. Hai máy làm lại bước tạo bí mật chung nên có phiên mới và khóa mới (đề yêu cầu không dùng lại khóa hay nonce cũ). Phần này không đổi thuật toán theo kiểu "chạy lại với thuật toán khác": lần gửi lại vẫn luân phiên AES ↔ ChaCha20 như phần 1. Máy nhận chỉ cần nhập **mã mới** mà máy gửi in ra. Không ai phải nhập khóa.

1. Máy nhận xóa file cũ: `Remove-Item -Recurse -Force nhan`
2. Máy gửi, cửa sổ 2: gửi chậm lại để kịp ngắt, bằng cách thêm `--throttleUpload 2M` (2 MB/s).

   ```powershell
   .\croc-agile.exe --relay ${ip}:19009 --relay6= --no-update-check --disable-clipboard --agile both --agile-chunks 100 --throttleUpload 2M send --no-local --transport relay test.bin
   ```

3. Máy nhận: chạy hai lệnh nhận như phần 1, với mã mới.
4. Khi thanh tiến trình tới khoảng 40–50%, bấm **Ctrl+C ở máy gửi**. Máy nhận thấy mất kết nối, tự kết nối lại vào relay và chờ:

   ```text
    test.bin  51% |██████████          | (11/21 MB, 2.6 MB/s) [4s:3s]
   Receiver detected a transfer interruption. Retrying securely...
   connecting...
   waiting for sender...
   ```

5. Máy gửi đã thoát hẳn nên không quay lại phiên cũ được. Bấm **Ctrl+C ở máy nhận**. File nhận dở vẫn được giữ. Lúc này `(Get-FileHash .\nhan\test.bin).Hash` khác với máy gửi.
6. Máy gửi chạy lại lệnh gửi của phần 1 (không có `--throttleUpload`). Máy nhận chạy lại lệnh nhận với mã mới. **Không xóa** thư mục `nhan`.

Máy nhận kiểm tra phần đã có, rồi chỉ nhận phần còn thiếu:

```text
[agile] session=8c7e2734 epoch=1 suite=AES-256-GCM allowed=AES-256-GCM+ChaCha20-Poly1305 interval=100 chunks
Receiving 'test.bin' (20.0 MB)
Checking C:\Users\...   0% |                    | ( 0 B/21 MB) [0s:0s]
[agile] agile-crypto-update-v1 verified epoch=2 suite=ChaCha20-Poly1305 chunks=100 ACK sent
[agile] agile-crypto-update-v1 verified epoch=3 suite=AES-256-GCM chunks=100 ACK sent
 test.bin 100% |████████████████████| (21/21 MB, 481 MB/s)
```

Cần chỉ ra hai điểm:

- `session` khác lần gửi đầu và epoch bắt đầu lại từ 1: đây là phiên mới với khóa mới.
- Lần này chỉ có 3 epoch thay vì 7, vì máy gửi chỉ gửi phần còn thiếu chứ không gửi lại cả 640 chunk.

Cuối cùng, so SHA-256 như bước 4 của phần 1. Hai máy phải khớp.

### Phần 4. Bảng benchmark

Mở mục *Benchmark §6.3* trong [TEST_RESULTS.md](TEST_RESULTS.md). Bảng so sánh croc gốc, bản agile giữ nguyên epoch và bản agile đổi epoch, với file 100 MB, 1 GB và 5 GB, mỗi loại đo 5 lượt. Thông lượng ba chế độ nằm trong cùng khoảng dao động. Số byte truyền tăng 0,10%, và mỗi lần đổi epoch mất khoảng 1 ms. Script ở mục B cũng in bảng này ở cuối.

### Phần 5 (tùy chọn). Không có thuật toán chung

Phần này **cố ý gây lỗi** để cho thấy hệ thống từ chối thay vì tự hạ cấp: máy gửi chỉ cho phép AES, máy nhận chỉ cho phép ChaCha20.

```powershell
# Máy gửi
.\croc-agile.exe --relay ${ip}:19009 --relay6= --no-update-check --disable-clipboard --agile aes --agile-chunks 100 send --no-local --transport relay test.bin
# Máy nhận (mã mới)
.\croc-agile.exe --relay ${ip}:19009 --relay6= --ip ${ip}:19009 --no-update-check --disable-clipboard --agile chacha --yes --overwrite --out nhan <ma>
```

Cả hai máy dừng ngay sau khi xác thực mã và in cùng một dòng. Không có byte dữ liệu nào được gửi.

```text
agile negotiation: no common agile suite
```

### Kết thúc

Bấm Ctrl+C ở cửa sổ relay. Nếu đã tạo rule tường lửa ở A.2 thì xóa rule đó.

## B. Demo trên một máy bằng script

`croc/scripts/demo.ps1` tự dựng relay, máy gửi, máy nhận và relay độc hại trên loopback (127.0.0.1 và 127.0.0.2) của một máy Windows. Script chạy phần 1–4 ở trên. Script chỉ lắng nghe trên loopback nên không phải mở tường lửa, và thường không có hộp thoại tường lửa. Nếu hộp thoại vẫn hiện trên máy sẽ làm máy gửi ở mục A, đừng bấm Cancel, vì Cancel tạo rule chặn `croc-agile.exe` (xem A.2).

Cần Windows PowerShell 5.1 (hoặc PowerShell 7), Python 3 và `croc-agile.exe`. Mở PowerShell trong thư mục `croc` của repo:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\demo.ps1 -Binary .\croc-agile.exe -Benchmark ..\benchmark.csv
```

Script dừng chờ Enter trước mỗi bước để người trình bày giải thích. Các tùy chọn:

- `-Automatic`: chạy một mạch, dùng khi tổng duyệt (khoảng 7–10 giây).
- `-Python <đường dẫn python.exe>`: dùng khi `python` không có trên PATH.

Output một lượt chạy ngày 14/12/2026:

```text
Relay loopback đã sẵn sàng. Bắt đầu demo AES-GCM → ChaCha20-Poly1305.
[agile] session=00ba3592 epoch=1 suite=AES-256-GCM allowed=AES-256-GCM+ChaCha20-Poly1305 interval=100 chunks
[agile] agile-crypto-update-v1 ACK OK epoch=2 suite=ChaCha20-Poly1305 chunks=100 pause_us=2348
[agile] agile-crypto-update-v1 ACK OK epoch=3 suite=AES-256-GCM chunks=100 pause_us=1220
[agile] agile-crypto-update-v1 ACK OK epoch=4 suite=ChaCha20-Poly1305 chunks=100 pause_us=1674
[agile] agile-crypto-update-v1 ACK OK epoch=5 suite=AES-256-GCM chunks=100 pause_us=542
[agile] agile-crypto-update-v1 ACK OK epoch=6 suite=ChaCha20-Poly1305 chunks=100 pause_us=544
[agile] agile-crypto-update-v1 ACK OK epoch=7 suite=AES-256-GCM chunks=100 pause_us=589
SHA-256 khớp 70147A50031F08D727ED51CDD06C99508C248FC41016819B169A3183D516534C
Relay độc hại: proxy đứng giữa sender và relay, lật 1 bit trong chunk seq=1 của epoch 2.
[relay-mitm] data header in clear: session=d16597d3.. epoch=1 suite=AES-256-GCM seq=0 offset=0 (payload 32792 bytes ciphertext+tag)
[relay-mitm] data header in clear: session=d16597d3.. epoch=2 suite=ChaCha20-Poly1305 seq=0 offset=131072 (payload 32792 bytes ciphertext+tag)
[relay-mitm] FLIP byte 32836 of data frame c2s epoch=2 seq=1
[agile] rejected frame in epoch=2: chacha20poly1305: message authentication failed
Sender: peer error: agile: receiver rejected data frame in epoch 2: chacha20poly1305: message authentication failed
Receiver từ chối (exit 1). Tệp đích: 5 chunk khớp nguồn, 606 chunk chưa ghi, 0 chunk bị giả mạo.
Dừng sender giữa chừng, sau đó thử lại trên tệp nhận dở.
Yêu cầu lại 365/611 chunk
[agile] session=57c1fda6 epoch=1 suite=AES-256-GCM allowed=AES-256-GCM+ChaCha20-Poly1305 interval=100 chunks
[agile] agile-crypto-update-v1 ACK OK epoch=2 suite=ChaCha20-Poly1305 chunks=100 pause_us=1866
[agile] agile-crypto-update-v1 ACK OK epoch=3 suite=AES-256-GCM chunks=100 pause_us=1837
[agile] agile-crypto-update-v1 ACK OK epoch=4 suite=ChaCha20-Poly1305 chunks=100 pause_us=1674
SHA-256 khớp 70147A50031F08D727ED51CDD06C99508C248FC41016819B169A3183D516534C
Thông lượng trung vị, đơn vị MB/s

Case            Runs Median
----            ---- ------
100, baseline      5 228.91
100, no_update     5  207.5
100, rotate        5  209.1
1000, baseline     5 310.75
1000, no_update    5 268.09
1000, rotate       5 263.66
5000, baseline     5 273.68
5000, no_update    5 238.69
5000, rotate       5 292.24
```

Ở bước relay độc hại, script dùng ngưỡng 4 chunk nên epoch 2 bắt đầu sớm, và chỉ có 5 chunk (4 + 1) được ghi. Script tự đối chiếu từng chunk của file đích với file nguồn.

## Bộ kịch bản tấn công đầy đủ

`scripts/agile_tamper_check.py` chạy 12 kịch bản: sửa ciphertext; sửa trường suite, epoch, offset hoặc length trong header; phát lại frame dữ liệu; sửa hoặc phát lại CRYPTO_UPDATE; bỏ ACK; reset kết nối control hoặc data.

```powershell
python -I .\scripts\agile_tamper_check.py --agile .\croc-agile.exe --evidence ..\tamper-evidence --rounds 3
```

## Khi gặp sự cố

| Hiện tượng | Cách xử lý |
|---|---|
| Có dòng `A newer croc version is available`, hoặc lệnh chạy sai lạ | Kiểm tra đã viết `--relay6=` (liền dấu bằng), không phải `--relay6 ""` |
| `chdir nhan: The system cannot find the file specified` | Chưa tạo thư mục nhận. Chạy `New-Item -ItemType Directory -Force nhan` |
| Máy nhận đứng ở `connecting...` hoặc `Test-NetConnection` báo `False` | Kiểm tra relay còn chạy, `$ip` đúng, tường lửa máy gửi (A.2), và Wi-Fi có chặn các máy với nhau không |
| `password mismatch` | Nhập sai mã, hoặc mã cũ. Mỗi lần gửi có một mã mới |
| `relay connection failed: … EOF` ngay lúc bắt đầu | Lỗi hiếm (2/547 lượt) của relay croc gốc khi máy đang bận, xảy ra trước khi lớp agile chạy. Chạy lại là được. Nên đóng các tác vụ nặng trước khi demo. Chi tiết trong [TEST_RESULTS.md](TEST_RESULTS.md) |
| Cổng 19009, 19010, 19019 hoặc 19020 đang bận | Tắt tiến trình croc cũ: `Get-Process croc-agile \| Stop-Process` |
