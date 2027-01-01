# Runner Linux của CronHub

[English](README.md) · **Tiếng Việt**

Runner cần một host Webkit đã bật các route máy của CronHub và một
runner đã được đăng ký trong CronHub (chỉ cần tên và môi trường; không dùng service account). Sau khi ghi danh, nó nối thẳng tới
origin HTTPS đã cấu hình bằng TLS 1.3 và TLS hai chiều.
Dùng chứng chỉ server mà Linux tin cậy, hoặc đặt `ca_file` tới một gói PEM được bảo
vệ. Client không đi theo chuyển hướng và không dùng cấu hình proxy HTTP.

## Build và cấu hình

Từ thư mục plugin CronHub:

```sh
CGO_ENABLED=0 go build -trimpath -o /tmp/webkit-runner ./cmd/webkit-runner
go test -race -count=1 ./cmd/webkit-runner
```

Khi máy không có Go: runner không có phụ thuộc ngoài, nên có thể kiểm
trong một container Go riêng:

```sh
docker run --rm -v "$PWD/cmd/webkit-runner:/runner" -w /runner \
  -e GO111MODULE=off golang:1.26 sh -c 'go test -race -count=1 . && go vet .'
```

Để cài từ gói deb hoặc rpm, xem "Gói cài đặt" bên dưới. Cài bằng tay thì đặt
file thực thi vào `/usr/local/bin/webkit-runner`, unit vào
`/etc/systemd/system/`, và cấu hình vào
`/etc/webkit-runner/runner.json`. Các file này và thư mục
cha phải thuộc root và không cho người dùng khác sửa. Tạo
thư mục trạng thái thuộc root với mode `0700` trước khi ghi danh. Thay
các chỗ trống trong [runner.example.json](runner.example.json) bằng
UUID runner, UUID nhóm CronHub, môi trường và origin HTTPS thật.

Mỗi task phải được cài trên máy. Ví dụ một mục catalog cho chương trình
báo cáo đã cài:

```json
{
  "id": "report.nightly",
  "version": "1.0.0",
  "policy_id": "report-policy",
  "policy_version": "1.0.0",
  "executable": "/usr/local/bin/generate-report",
  "args": ["--format", "json"],
  "working_directory": "/var/lib/report-jobs",
  "uid": 1901,
  "gid": 1901,
  "timeout_seconds": 30,
  "capture_output": false
}
```

[report-v1](catalog/report-v1) đi kèm là task thử vòng đời vô
hại: nó không nhận tham số và in ra một báo cáo sức khoẻ JSON cố
định. Cài nó thuộc root, mode `0755`, tại
`/usr/local/libexec/cronhub/report-v1`; image container đã có sẵn.
Cấu hình mẫu ghim `report.health@1.0.0` và
`report-readonly@1.0.0`, chạy với UID/GID 65534 trong `/`, giới hạn năm
giây. Cấu hình đúng bốn tham chiếu catalog đó trên server.

Tạo tài khoản task riêng, không đặc quyền, và thư mục làm việc cho
máy của bạn. File thực thi phải là đường dẫn chuẩn, thuộc root,
nằm dưới các thư mục được bảo vệ. Unit đặt hệ thống file ở chế độ
chỉ đọc, trừ thư mục trạng thái riêng của runner. Nếu một
task đã duyệt cần ghi file, cấp cho tài khoản task quyền vào
thư mục làm việc và thêm thư mục đó vào `ReadWritePaths` trong
phần ghi đè unit. Bộ giám sát khởi động file thực thi với UID và GID đã cấu
hình, không có nhóm phụ, môi trường cố định và không
nhận thêm đặc quyền. Chỉ dùng các chương trình mà bạn tin cả hành vi lẫn
phụ thuộc của chúng. Heartbeat chỉ công bố ID và version.

Unit cũng che các endpoint quản lý unit của systemd. systemd cho mọi
process uid 0 khởi động, dừng hay thay unit, bất kể tập capability, nên
nếu không che, runner chạy root có thể điều khiển mọi dịch vụ trên máy. Unit
dùng `InaccessiblePaths=/run/dbus` cho bus hệ thống, và
`TemporaryFileSystem=/run/systemd:ro` cho socket riêng và các socket varlink
của systemd. Sau đó unit gắn lại, ở chế độ chỉ đọc, các thư mục
`/run/systemd/journal` và, nếu có, `/run/systemd/userdb` cùng
`/run/systemd/resolve`, với mọi socket bên trong. Trong đó có
socket varlink của journal (`io.systemd.journal`) và
`io.systemd.Resolve.Monitor` của resolved, vốn nhận một số lời gọi từ uid 0. Tài
liệu kiến trúc (`managed-scripts.md`, T25) có ghi phần còn hở này. Unit che
cả thư mục, không che từng file socket: lớp che trên một file socket mất đi khi
daemon tạo lại file, ví dụ lúc `systemctl daemon-reexec`.
`SystemCallFilter=~ptrace process_vm_readv process_vm_writev pidfd_getfd
setfsuid setfsgid setfsuid32 setfsgid32` với `SystemCallErrorNumber=EPERM`
cấm truy cập kiểu ptrace vào process khác và cấm chỉ đổi riêng danh tính truy cập
file (kernel kiểm `/proc/<pid>/root` bằng fsuid và fsgid).
Việc hạ uid của chính runner chỉ dùng `setgroups`, `setgid` và `setuid`. Lệnh
cấm `setfs*` chỉ là **một phần**: có `CAP_SETUID`, runner vẫn đổi được
uid hiệu lực (và giữ, chẳng hạn, một descriptor `O_PATH` mở lúc đó),
nên lệnh cấm chỉ bỏ đường đơn giản nhất. Đây là phần còn mở của T25 trong
tài liệu kiến trúc.

Runner kiểm rằng nó không nối được tới `/run/dbus/system_bus_socket` hay
`/run/systemd/private`, và ghi log lý do nếu nối được:

* **Lúc khởi động**, nó thoát với mã 7. Namespace vừa được dựng, nên nguyên nhân là
  unit không che các endpoint, thường vì một phần ghi đè đã bỏ các
  dòng này. Unit liệt kê 7 trong `RestartPreventExitStatus=`, nên systemd không
  khởi động lại; sửa unit rồi khởi động runner.
* **Mỗi 30 giây sau đó**, nó thoát với mã 6: một đường dẫn đã che xuất hiện trở
  lại trong namespace. Các task đang chạy kết thúc như ở mọi lần thoát khác, và
  `Restart=on-failure` khởi động lại runner trong namespace mới dựng.

Hệ quả:

* Runner và mọi task catalog không dùng được `systemctl`, `busctl`,
  `loginctl`, `hostnamectl` hay client D-Bus hoặc varlink nào khác, kể
  cả truy vấn chỉ đọc như `systemctl is-active`; chúng lỗi với
  "Failed to connect to bus" hoặc "System has not been booted with systemd". Không
  hỗ trợ task catalog cần tới bus.
* `/run/systemd/system` cũng bị che, nên công cụ kiểm đường dẫn này báo
  "System has not been booted with systemd" bên trong unit.
* Task catalog không dùng được `strace`, `gdb` hay công cụ dựa trên ptrace; các
  lời gọi lỗi `EPERM`. Chương trình catalog gọi `setfsuid` hoặc
  `setfsgid` (một số file server làm vậy) cũng nhận `EPERM`.
* Ghi log vào journal vẫn chạy: output chuẩn, `logger` và `systemd-cat`.
  Tra người dùng và host vẫn chạy qua file và DNS, và qua
  `systemd-resolved`, `systemd-userdb` ở nơi có chúng. Module NSS
  cần bus trả UNAVAIL, nên nguồn kế tiếp trong `nsswitch.conf` được
  dùng.
* Unit không khởi động (`status=226/NAMESPACE`) trên máy không có
  `/run/dbus`. Mọi bản phân phối được hỗ trợ đều cài dbus mặc định; kiểm
  bằng `test -d /run/dbus` trước khi cài.
* Đừng bỏ các dòng này trong phần ghi đè. Chúng chỉ che đường dẫn trong góc nhìn
  của chính runner. Một process vẫn thấy bus là đường vòng
  qua `/proc/<pid>/root` khi capability của nó là tập con của
  runner (`SETUID`, `SETGID`, `KILL`, hoặc không có gì) và nó không tự đặt mình là
  không dump được. Vì runner giữ `CAP_SETUID` và `CAP_SETGID`, điều này
  không giới hạn ở process root: process thường, không root, của bất kỳ
  tài khoản nào cũng thoả. Các unit task không root của CronHub che bus như
  runner, nhưng dịch vụ khác và phiên người dùng trên máy thì không. Đây là
  phần còn mở của T25 trong tài liệu kiến trúc; cách sửa dứt điểm, một
  runner không có capability setuid, được theo dõi trong ADR riêng (chờ chủ dự án
  duyệt). Trong lúc chờ: cấp cho các dịch vụ root một capability ngoài tập đó
  (ví dụ `CAP_WAKE_ALARM`) thay vì
  `CapabilityBoundingSet=` rỗng, và thêm `InaccessiblePaths=/run/dbus` cho dịch vụ
  không cần bus.

Khi triển khai bằng container, đừng mount `/run/dbus` hay
`/run/systemd` của máy vào container runner.

## Gói cài đặt

Có thể build gói deb và rpm từ repository, cho amd64 và arm64. Chúng **chưa được ký và chưa được phát hành**: không có
kho gói và không có bản release nào, và ngoài người build ra chúng thì không ai bảo đảm cho chúng. Version của gói là
tham số của lệnh build; bản thân file thực thi không báo version. Repository không có file LICENSE, và các gói ghi rõ
điều đó (`LicenseRef-NoLicenseDeclared`).

### Build và kiểm tra

Từ thư mục gốc của repository (cần Go và Go module proxy, nơi cung cấp `nfpm` đã ghim version):

```sh
scripts/build-runner-packages.sh 0.7.0 dist/runner    # deb, rpm and SHA256SUMS
scripts/test-runner-packages.sh                       # needs Docker; the systemd suites run privileged containers
```

Bản checkout sạch của cùng commit, với cùng version và toolchain Go, cho ra cùng các byte (`SOURCE_DATE_EPOCH` mặc định là thời điểm commit). Job CI
`runner-packages` build và kiểm chúng, rồi giữ lại dưới dạng workflow artifact với version
`0.0.0~ci.<run number>`. Sau khi chép một gói sang máy, kiểm nó trong thư mục chứa gói và `SHA256SUMS`:

```sh
sha256sum --check --ignore-missing SHA256SUMS
```

`SHA256SUMS` chỉ phát hiện được file hỏng hoặc bị tráo khi các tổng đến máy qua một đường mà bạn tin.

### Gói chứa những gì

| Đường dẫn | Ghi chú |
| --- | --- |
| `/usr/local/bin/webkit-runner` | file thực thi tĩnh; các unit, `setup` và các drop-in của nó dùng đúng đường dẫn này |
| `/usr/lib/systemd/system/webkit-runner.service` | bản chép trong `/etc/systemd/system/` ghi đè nó |
| `/usr/lib/webkit-runner/postinst` | script sau cài đặt, để chạy lại bằng tay |
| `/etc/needrestart/conf.d/webkit-runner.conf` | file cấu hình (conffile; rpm `noreplace`): không cho `needrestart` khởi động lại runner và các unit task đang chạy, xem "Sổ tay drain và nâng cấp"; không có `needrestart` thì không có tác dụng |
| `/usr/share/doc/webkit-runner/` | README này, `copyright`, và `examples/`: `runner.example.json`, `catalog-concurrency.conf` (máy loại bỏ tài liệu khi cài sẽ không có) |
| `/usr/share/webkit-runner/examples/` | `report-v1`, task smoke mà `install.sh --smoke-task` cài (không nằm dưới `/usr/share/doc`, nơi image tối giản và container loại bỏ) |

Dưới `/etc`, gói chỉ sở hữu quy tắc `needrestart` ở trên, và không có gì dưới `/var`. Script sau cài đặt tạo `/etc/webkit-runner` (root, `0755`) và
`/var/lib/webkit-runner` (root, `0700`) khi chúng chưa có và không bao giờ đổi thư mục đã có. `webkit-runner setup`
ghi các unit launcher của task. Phụ thuộc: systemd 239 trở lên, dbus, công cụ quản lý tài khoản (`passwd` hoặc
`shadow-utils`), chứng chỉ CA, và trên rpm thêm `findutils`, `grep` và `sed`.

### Cài

```sh
sudo apt install ./webkit-runner_0.7.0-1_amd64.deb        # Debian, Ubuntu
sudo dnf install ./webkit-runner-0.7.0-1.x86_64.rpm       # Rocky, RHEL, Alma
```

Lần cài đầu không cấu hình, không bật và không khởi động gì. Viết `/etc/webkit-runner/runner.json` (bắt đầu từ file
mẫu), rồi:

```sh
sudo /usr/local/bin/webkit-runner setup --config /etc/webkit-runner/runner.json
sudo /usr/local/bin/webkit-runner setup --catalog-launcher --config /etc/webkit-runner/runner.json
sudo /usr/local/bin/webkit-runner enroll --token-file /run/webkit-runner.enrollment
sudo systemctl enable --now webkit-runner.service
```

Trên máy không phải container và `runner.json` có mục catalog, lệnh `setup` đầu tiên cài task launcher rồi **thoát 9**:
đây là điều dự kiến, và `setup --catalog-launcher` sau đó thực hiện bước chuyển. Đừng bỏ qua: runner sẽ từ chối khởi
động (mã thoát 8). Trong container, hoặc khi không có mục catalog, `setup` thoát 0; bỏ qua lệnh thứ hai.

### Nâng cấp

Cài gói mới hơn theo cùng cách đó. Không có gì dừng runner trong lúc nâng cấp; script sau cài đặt chỉ khởi động lại nó
khi lần dò drain báo không còn gì đang chạy (xem "Sổ tay drain và nâng cấp"). Cài đè lên bản cài bằng tay, hoặc lên
các gói lab làm thủ công, cũng hoạt động như vậy:

* Unit **chép bằng tay** tới `/etc/systemd/system/webkit-runner.service` được giữ lại và tiếp tục ghi đè unit của gói.
  Quá trình cài báo điều đó. Các lần nâng cấp không cập nhật unit đang dùng cho tới khi bạn xoá bản chép.
* Unit mà một gói lab trước đây cài vào `/etc/systemd/system/` mất đi cùng gói đó, và runner đang được bật vẫn được
  bật trên unit của gói. Với rpm, lần khởi động lại trong lúc nâng cấp còn dùng unit cũ; unit của gói áp dụng từ lần
  khởi động kế tiếp.

**Khi script sau cài đặt lỗi** (`runner.json` không hợp lệ, xem "Nếu `setup` lỗi" bên dưới), không có gì được khởi động
lại:

* deb: lệnh thất bại và gói ở trạng thái `half-configured`. Sửa nguyên nhân rồi chạy `sudo dpkg --configure -a`.
  Cho tới lúc đó, apt và unattended upgrades báo lỗi ở mỗi lần chạy. Đây là chủ ý: file thực thi trên đĩa không chấp
  nhận file cấu hình, nên lần khởi động lại máy kế tiếp sẽ làm runner ngừng, và một lần cài báo thành công sẽ che mất
  điều đó. Hãy xem lại việc này nếu gói được phân phối từ một repository có nâng cấp tự động.
* rpm: **giao dịch báo thành công.** Thông báo của script và dòng kết "THE INSTALL IS NOT COMPLETE" nằm trong output,
  và journal có một lỗi `webkit-runner`. Sửa nguyên nhân rồi chạy
  `sudo /usr/lib/webkit-runner/postinst`. Công cụ tự động phải kiểm output hoặc journal, không dựa vào mã thoát.

Để lùi một version, dùng `apt install --allow-downgrades` hoặc `dnf downgrade`, sau khi làm các bước hạ cấp trong
README này áp dụng cho máy đó (chúng liên quan tới `runner.json` và các drop-in đặc quyền).

### Gỡ

Drain trước:

```sh
sudo /usr/local/bin/webkit-runner drain --wait --config /etc/webkit-runner/runner.json
sudo apt remove webkit-runner       # or: sudo dnf remove webkit-runner
```

Khi runner đang chạy và còn attempt đang chạy (hoặc lần dò lỗi), việc gỡ **bị từ chối** và không có gì thay đổi. Lần dò
và lần dừng là hai lệnh: việc được nhận xen giữa chúng kết thúc `unknown`, nên dù vậy vẫn hãy drain trước. Việc gỡ
dừng và tắt tự khởi động của runner cùng task launcher, và xoá các unit launcher mà `setup` đã ghi.

| Được giữ | Khi `remove` (deb và rpm) | Khi `apt purge` |
| --- | --- | --- |
| `/etc/webkit-runner` (`runner.json`, CA, kill switch) | giữ | giữ |
| `/var/lib/webkit-runner` (khoá, thông tin đăng nhập, kết quả lượt chạy chưa gửi được) | giữ | giữ |
| người dùng và nhóm `webkit-runner` | giữ | giữ |
| drop-in do `setup` ghi (Phase 2, Phase 3, dấu container) và `/etc/tmpfiles.d/webkit-runner.conf` | giữ | xoá; giữ nếu còn `/usr/local/bin/webkit-runner` hoặc `/etc/systemd/system/webkit-runner.service` (bản cài bằng tay) |
| `/etc/needrestart/conf.d/webkit-runner.conf` | deb: giữ; rpm: xoá (bản đã sửa được lưu thành `.rpmsave`) | xoá, kể cả trên máy sau đó đã cài bằng tay: thêm lại ở đó |
| drop-in của riêng bạn và unit chép bằng tay | giữ | giữ |

rpm không có purge. Sau khi cài lại, hãy bật lại runner. Trên máy Phase 3, **purge** xoá drop-in chạy runner bằng
`webkit-runner` nhưng để thư mục trạng thái thuộc người dùng đó: sau khi cài lại, hoặc chạy
`webkit-runner setup --catalog-launcher` rồi `webkit-runner setup --runner-user`, hoặc, khi runner đã dừng,
`webkit-runner migrate-state --to-root`. Chỉ xoá tay các thư mục được giữ khi máy bị loại bỏ, và thu hồi bản gắn của
nó trong CronHub.

### Những gì đã được kiểm

| Ở đâu | Kiểm gì |
| --- | --- |
| container `ubuntu:24.04` với systemd làm PID 1, apt, `needrestart`, runner thật (không nối được tới trung tâm) | cài kèm phụ thuộc, không bật hay khởi động, cài lại và khởi động lại khi nâng cấp, nâng cấp và gỡ khi còn việc đang chạy, `needrestart` không đụng tới runner và một unit task đang chạy `task-exec`, gỡ, purge, nâng cấp từ bố cục lab |
| cùng image đó, được làm cho giống máy thật chứ không phải container | các lệnh ở mục "Cài" kết thúc với runner đang chạy |
| container `ubuntu:24.04`, dpkg với `systemctl` giả | danh sách file và mode, cài lại, nâng cấp, `abort-upgrade`, half-configured và khôi phục, gỡ, purge, unit chép bằng tay |
| container `rockylinux:9`, `rpm --nodeps` với cùng bản giả đó | các trường hợp rpm: số lần scriptlet chạy, `%post` lỗi, gỡ bị từ chối, gỡ, bố cục lab |
| container `rockylinux:9` với systemd là PID 1 (privileged), `rpm` thật | các bước của bộ systemd Ubuntu trên gói rpm: cài, cài lại và nâng cấp khởi động lại runner rảnh đúng một lần, drain và gỡ bị từ chối khi có attempt đang chạy, gỡ (rpm không có purge), bố cục lab, kiểm tra tiến trình Phase 3 (đạt, và lỗi với nhóm `disk`); không có needrestart (chỉ có trong EPEL) và không chạy kiểu máy thật. Suite `systemd-rpm` |
| arm64 | chỉ build và kiểm nội dung; **chưa bao giờ chạy** |

**Chưa kiểm:** máy ảo hay máy vật lý bất kỳ, Rocky hoặc RHEL trên máy thật, và mọi chính sách SELinux (container không áp dụng nó), Debian, Ubuntu 20.04 và 22.04,
Rocky 8, và các bước chuyển Phase 2 và Phase 3 qua các gói này (các bộ kiểm trong container bỏ qua chúng; các lab máy ảo
đã chạy script sau cài đặt của một commit trước đó trong các gói làm thủ công).

## Cài đặt một dòng lệnh

Máy chủ CronHub tự phục vụ bộ cài và các gói, khi các endpoint cài đặt được thêm vào (một thay đổi sau; cho đến lúc đó
script chỉ tồn tại dưới dạng mẫu `packaging/install.sh` và chưa có gì phục vụ nó). Sau **Register runner** hoặc
**Re-enroll**, hộp thoại sẽ hiển thị một lệnh để chạy trên máy runner:

```sh
s=$(mktemp) && curl -fsSL https://cronhub.example.com/api/v1/cronhub/install.sh -o "$s" && sudo sh "$s" --url https://cronhub.example.com --token wken_... --runner RUNNER_UUID --group WORKSPACE_UUID --env prod
```

Bộ cài là `sh` POSIX và cần root, systemd, `/run/dbus`, curl hoặc wget, và apt-get hoặc dnf. Nó hỗ trợ Ubuntu
20.04/22.04/24.04, Debian 11/12 và Rocky 8/9 trên x86_64 và aarch64, và từ chối mọi hệ khác (không có `--force`).

* Nó tải gói mà máy chủ này nhúng sẵn, kiểm tra SHA-256 (được ghi vào script), ghi
  `/etc/webkit-runner/runner.json` (chỉ chế độ Central, `"execution": {"catalog_exec": "launcher"}` để cài unit task launcher cho các bước chuyển Phase 2/3, `"tasks": []`; chế độ Local vẫn là việc sửa `runner.json`), cài
  gói, ghi danh bằng token dùng một lần, rồi chạy `systemctl enable --now webkit-runner.service`.
* Với chứng chỉ tự ký hoặc CA riêng, thêm `--ca-sha256 HEX` (SHA-256 của DER chứng chỉ CA). Bộ cài tải `ca.pem`,
  kiểm tra dấu vân tay, lưu thành `/etc/webkit-runner/server-ca.pem` và dùng nó cho mọi lần tải sau, cho việc ghi danh
  và cho mTLS của runner (`ca_file`).
* Token có hiệu lực 10 phút. Nó không bao giờ xuất hiện trong đầu ra và không nằm trong môi trường của tiến trình con:
  nó chỉ đến `webkit-runner enroll` qua đầu vào chuẩn. Nó hiện trong `ps` và lịch sử shell khi lệnh đang chạy.
* Máy mới (gói chưa cài, không có `/var/lib/webkit-runner`, `/etc/webkit-runner` không có hoặc rỗng) được đặt dấu
  `/etc/webkit-runner/fresh-install` trong lúc cài gói, và bộ cài xóa nó khi kết thúc. Sau lần khởi động đầu, bộ cài
  kiểm tra runner Phase 3 thực sự chạy bằng người dùng `webkit-runner` và không có capability nào, nếu không thì dừng nó.
* Nếu chính việc cài gói thất bại, lần thử lại không còn là máy mới (gói hoặc thư mục cấu hình có thể đã tồn tại), nên
  mỗi bản phát hành chỉ qua một phase đặc quyền thay vì đi thẳng tới phase cuối.
* Chạy lại trên máy đã có credential của cùng runner thì thoát với mã 0 và không dùng token. Máy đã cấu hình cho runner,
  workspace hoặc môi trường khác bị từ chối, và thông báo từ chối in ra các bước đặt lại.
* `--reenroll` (lệnh Re-enroll) chạy thăm dò `drain --wait --timeout 0`, cảnh báo khi còn attempt đang chạy (các lần chạy
  đó kết thúc `unknown`: credential cũ đã bị thu hồi, và một attempt `unknown` chặn runner cho đến khi người quản lý
  đối soát), dừng dịch vụ rồi ghi danh lại.
* `--smoke-task` thêm task `report.health` đi kèm và cài `report-v1`.
* `--upgrade --url ...` (không có token) cài phiên bản mà máy chủ này phục vụ; script post-install sau đó chỉ khởi động
  lại runner khi không có gì đang chạy. Gỡ cài đặt là các bước "Gỡ" ở trên.
* Khi ghi danh thất bại, gói và `runner.json` được giữ lại và dịch vụ không được khởi động. Nguyên nhân có thể là token
  hết hạn hoặc đã dùng, binding bị thu hồi hoặc ghi danh lại hoặc workspace đã bị xóa, plugin bị tắt hoặc chưa được
  duyệt, hoặc `--url` không phải endpoint TLS của Webkit. Hãy Re-enroll trong CronHub và chạy lệnh mới.

## Ghi danh và chạy

Tạo bản gắn runner trong Webkit và lấy token ghi danh ngắn hạn cho đúng
runner này. Trên máy runner, dùng file token chỉ root đọc được,
hoặc truyền token qua đầu vào chuẩn để nó không nằm trong
tham số process.

```sh
sudo install -d -m 0700 /var/lib/webkit-runner
sudo systemctl daemon-reload
sudo /usr/local/bin/webkit-runner setup --config /etc/webkit-runner/runner.json
sudo /usr/local/bin/webkit-runner setup --catalog-launcher --config /etc/webkit-runner/runner.json
sudo /usr/local/bin/webkit-runner enroll --token-file /run/webkit-runner.enrollment
sudo systemctl enable --now webkit-runner.service
```

Như ở "Gói cài đặt", mục "Cài": có mục catalog và không phải container thì lệnh `setup` đầu thoát 9 (dự kiến) và lệnh thứ
hai là bắt buộc; nếu không, `setup` thoát 0 và bạn bỏ qua lệnh đó.

Xoá file token dùng một lần sau khi ghi danh. Runner tự tạo
khoá riêng P-256 và lưu chứng chỉ client cùng
bearer riêng được cấp với khoá đó trong một file chỉ root đọc được ở thư mục
trạng thái.

### Gia hạn thông tin đăng nhập

Server chỉ nhận gia hạn khi thông tin đăng nhập hết hạn trong vòng 12
giờ theo đồng hồ server. Để chịu lệch đồng hồ, runner bắt đầu gia hạn
khi còn 11 giờ của thời hạn 24 giờ theo đồng hồ của nó, tức chừa 1 giờ
cho trường hợp đồng hồ runner nhanh hơn server tới 1 giờ cộng độ trễ
của lượt hỏi và jitter. Trước tiên nó ghi dấu `renewal_pending`, rồi xin một thế hệ mới với
khoá mới sinh tại chỗ. Thông tin đăng nhập cũ còn hiệu lực tới khi server commit
việc đổi, nên lặp lại request luôn an toàn:

| Kết quả của lời gọi gia hạn | Runner làm gì |
| --- | --- |
| Thành công | Cài thế hệ mới và xoá dấu. |
| Lỗi kết nối, hết thời gian, mất kết nối, 408, 429, mọi 5xx, body không dùng được | Thử lại tối đa 5 lần với giãn cách luỹ thừa (2 giây gấp đôi tới 30 giây, có jitter). Nếu vẫn lỗi, nó tiếp tục dùng thông tin cũ và thử lại sau 1 tới 15 phút. |
| 401 khi còn ít nhất 15 phút hiệu lực và heartbeat với cùng thông tin đó vẫn được nhận | Chưa có gì được commit: server thay thông tin đăng nhập tại chỗ khi commit, nên thông tin hiện tại còn được nhận là bằng chứng. Điều này đúng cả sau khi mất phản hồi, hết thời gian hay còn dấu của process trước. Thường là đồng hồ runner nhanh hơn server quá 1 giờ. Runner xoá dấu `renewal_pending`, ghi log `WARNING` nêu lệch đồng hồ, giữ thông tin đăng nhập và thử lại sau 1 tới 15 phút. Không cần ghi danh lại. Nếu lặp lại, hãy sửa NTP. Heartbeat lỗi tạm thời cũng được coi là hoãn (giữ dấu). |
| Mọi 401 khác, 403, 409 hoặc 4xx khác | Từ chối dứt khoát. Runner lưu `reenroll_required`, ghi log lý do và thoát với mã 3. |
| Thông tin đăng nhập hết hạn trước khi gia hạn thành công | Runner thoát (mã 1) và khi khởi động lại thử lần nữa với thông tin cũ. |

Heartbeat với thông tin hiện tại quyết định mọi trường hợp 401 (khi còn từ 15 phút
hiệu lực). Được nhận nghĩa là hoãn; bị từ chối nghĩa là thông tin đăng nhập đã bị
thu hồi hoặc đã bị một lần gia hạn thay thế, và phải ghi danh lại. Khi còn
dưới 15 phút hiệu lực, 401 là kết quả cuối, không thử heartbeat.

Khởi động lại khi còn dấu thì trước tiên thử gia hạn bằng thông tin
cũ. Nếu phản hồi trước đó bị mất sau khi server đã
commit, cặp cũ đã bị bỏ, lần thử lại bị từ chối với
401 và heartbeat cũng bị từ chối; runner báo "probably lost" với mã thoát 3. Chỉ
khi đó mới cần khôi phục bằng tay: thu hồi thông tin đăng nhập của bản gắn, cấp token
ghi danh mới, dừng dịch vụ và chạy `enroll` lần nữa. Unit đặt
`RestartPreventExitStatus=3 7 8`, nên systemd không khởi động lại một runner mà chỉ
ghi danh lại (3), sửa unit (7, xem "Build và cấu hình") hoặc sửa `runner.json` hay unit (8, `catalog_exec:
"in_process"` mà không có `CAP_SETUID`, xem "Chuyển sang Phase 2") mới giải quyết được; áp dụng cùng quy tắc cho chính sách khởi động lại của container.
Giữ thư mục trạng thái và bản ghi attempt trong khi khôi phục. Mất
phản hồi của lần ghi danh đầu tiên thì không có thông tin cũ để thử lại, và luôn
cần token mới.

Để build container, dùng `docker build -t webkit-runner ./cmd/webkit-runner`
từ thư mục plugin. Mount cấu hình được bảo vệ và thư mục trạng thái
lâu dài, bật `no-new-privileges`, giới hạn capability Linux ở
`SETUID`, `SETGID` và `KILL`, và cài các chương trình catalog
vào image runner. Container chạy mục catalog trong process: không có `SETUID`, runner sẽ chọn
mô hình launcher, thứ container không có, và giữ lại catalog; đặt `execution.catalog_exec:
"in_process"` ở đó khiến việc thiếu capability thành lỗi từ chối khởi động (mã thoát 8). Giới hạn egress mạng của bộ giám sát ở DNS và
endpoint HTTPS của Webkit đã cấu hình, tuỳ theo cách triển khai của bạn.

Image khởi động runner dưới [tini](https://github.com/krallin/tini)
v0.19.0 (file tĩnh, ghim bằng SHA-256 theo từng kiến trúc trong
Dockerfile), là PID 1. Nếu bạn thay entrypoint, dùng
`docker run --init` hoặc tương đương để PID 1 vẫn chuyển tín hiệu.
Runner cũng tự đánh dấu là subreaper (`PR_SET_CHILD_SUBREAPER`)
và thu dọn process mồ côi được giao cho nó, ví dụ task đã gọi `setsid` và
sống lâu hơn process cha, kể cả dưới systemd. Nó chỉ thu process con zombie
mà nó không tự khởi động, nên mã thoát của task không bị ảnh hưởng.

## Chạy và khôi phục

Runner hỏi các việc được giao có version, lưu bản ghi attempt
(`<state_dir>/attempts/<attempt_id>.json`) và nhận cho phép bắt đầu rõ
ràng trước khi khởi động chương trình trên máy. Mỗi attempt đã nhận
chạy trong một worker riêng, nên vòng lặp chính vẫn gửi heartbeat,
gia hạn thông tin đăng nhập, báo attempt đã xong và nhận thêm việc
trong khi một task chạy hàng giờ. Việc được giao không chứa lệnh, tham số hay
môi trường. Runner kiểm quyền trong khi process còn chạy
và kết thúc nhóm process khi có lệnh huỷ, hết thời gian, mất
lease (xem Gia hạn lease), khi đã chạy hết mức tối đa của nó hoặc chạm
trần lease của server (xem Giới hạn thời gian chạy). Chạy bộ giám sát trong control group của systemd để khi dừng dịch vụ
các process con cũng dừng. Runner không dùng bộ lên lịch cron trên máy trừ khi bật chế độ Local (mục sau).

Lưu output mặc định tắt. Với task đã bật, stdout và
stderr được gộp, mặc định giới hạn 16 KiB và tối đa 64 KiB,
và được che trước khi lưu hoặc báo. Runner che các mẫu
thông tin đăng nhập nhận ra được và áp dụng từng dòng các biểu thức chính quy Go cấu hình ở
`redact`. Dòng quá dài bị bỏ. Chỉ bật lưu output
cho task đã duyệt có output an toàn với những người vận hành xem được
nó. Với output chứa bí mật, hãy để tắt.

### Gia hạn lease

Nhận việc được cấp lease 2 phút. Trong khi task chạy, runner gia hạn
(`POST .../attempts/{id}/renew`) khi đã qua một phần ba lease, tức
khoảng mỗi 40 giây, nên một task chạy được tới hết `timeout_seconds` của nó (tối
đa 21600, xem Giới hạn thời gian chạy).
Mỗi request mang số gia hạn kế tiếp (hàng rào) và một ID sự kiện
giữ nguyên khi thử lại số đó; request lặp được trả lời
giống hệt, runner cũ hoặc trùng bị từ chối. Runner đo
lease theo số giây còn lại mà server báo, tính từ trước lúc gửi
request, nên đồng hồ runner và server không cần khớp nhau.

| Kết quả gia hạn | Runner làm gì |
| --- | --- |
| Được nhận | Lease trở lại 2 phút theo đồng hồ server; lần gia hạn kế tiếp sau một phần ba khoảng đó. |
| Lỗi mạng, hết thời gian, 408, 429, 5xx, 401, body không dùng được | Thử lại với cùng sự kiện và số, sớm hơn nhịp thường (1 giây tăng dần tới 15 giây) nhưng không bao giờ muộn hơn nửa lease còn lại. Nếu lease hết trước thì attempt bị mất. |
| 409 `lease_lost`, `lease_expired`, `lease_limit_reached`, `lease_revoked`, `renewal_out_of_order`, hoặc 4xx dứt khoát khác | Attempt bị mất: runner kill nhóm process của task và báo `unknown` (xem dưới cho ngoại lệ duy nhất, lệnh huỷ của người vận hành). Kết quả ở lại hàng chờ theo quy tắc thường, nên kết quả tới muộn vẫn giải quyết được attempt. |
| 404 hoặc 405 không có mã `not_found` (server không có route) | Không gia hạn; attempt giữ lease 2 phút ban đầu, như trước khi có tính năng này. |

Lệnh huỷ của người vận hành là ngoại lệ duy nhất: nó để attempt ở
`cancel_requested`, khi đó gia hạn trả 409 `lease_lost` nhưng check trả
`canceled`. Sau `lease_lost`, runner check một lần trước khi kill
task. Runner công bố `cancel_signal/1`, và server thêm
`cancel_requested` vào phản hồi check: chỉ true khi người vận hành huỷ rõ
ràng. Khi đó attempt kết thúc `cancelled`; nếu `cancel_requested` là false (attempt
đã bị đối soát thành `unknown`, bị thu hồi, lease hết hạn)
hoặc check lỗi thì kết thúc `unknown`. `lease_expired`,
`lease_revoked` và các từ chối khác không bao giờ hỏi check. Check
định kỳ không đổi: nó dừng lượt chạy khi có `canceled`, dù nguyên nhân nào.

Nâng server trước: runner có task dài hơn 120 giây
cần server có gia hạn. Runner cũ không bị ảnh hưởng.

Gia hạn thông tin đăng nhập giữa lúc chạy không đụng tới lượt chạy: server
chuyển các attempt đang chạy sang thế hệ thông tin mới, và mọi
worker đọc client hiện tại cho từng request. Ghi danh lại thì vẫn kết thúc
chúng (`unknown`).

Attempt bị gián đoạn mà không có kết quả lưu bền được báo là `unknown`.
Kết quả chưa được xác nhận được gửi lại với cùng ID sự kiện. Bản ghi còn
chờ báo giữ slot của nó, nên runner một slot Central
chờ xác nhận rồi mới nhận thêm việc.

### Slot và pool

| `runner.json` | Ý nghĩa | Mặc định |
| --- | --- | --- |
| `execution.central_slots` | Số attempt Central và Manual giữ cùng lúc (1 tới 16). Công bố cho trung tâm trong profile của heartbeat (`slots`) với năng lực `slots/1`. | 1 |
| `execution.local_slots` | Số lượt Local cùng lúc (1 tới 64). Lượt Local không giữ lease ở trung tâm và không được công bố. | 8 |
| `execution.max_tasks` | Một giới hạn cho cả máy về số task đang chạy, dùng chung cho hai pool (1 tới 128). | `central_slots + local_slots` |
| `execution.max_run_seconds` | Thời gian dài nhất một lượt được chạy ở đây (60 tới 21600). Công bố trong profile của heartbeat; trung tâm từ chối revision vượt mức này. | 21600 |

Một task lấy một suất từ pool của nó và một suất từ `max_tasks`; tick Local
không còn suất là `skipped_overlap` (tick Local `queue` đang chờ sẽ đợi suất tới hạn chót của nó). Với mặc định, không gì đổi
so với các bản trước. Lượt nhận việc mang `held_attempt_ids` (các bản ghi attempt
của runner, tối đa một mỗi slot) để server không bao giờ gửi lại attempt
mà runner đã giữ, và một request nhận tối đa một attempt.

Nhiều hơn một slot Central, hoặc task catalog có `timeout_seconds` trên
3600, nghĩa là các task catalog dùng chung cgroup của runner (`MemoryMax=256M`,
`TasksMax=64` trong unit đi kèm). Cài drop-in
[packaging/catalog-concurrency.conf](packaging/catalog-concurrency.conf) vào
`/etc/systemd/system/webkit-runner.service.d/catalog-concurrency.conf`, chọn kích thước
theo số task có thể chạy cùng lúc, `systemctl daemon-reload` rồi khởi động lại.
Runner đọc giới hạn cgroup của chính nó lúc khởi động và từ chối các cấu hình này khi
giới hạn đi kèm vẫn còn hiệu lực. Container hoặc máy không đọc được
giới hạn thì không bị kiểm. Unit đặt `OOMPolicy=continue`, nên một task
bị OOM killer không làm dừng runner; thiết lập này có từ
systemd 243, còn systemd 239 (RHEL 8) bỏ qua kèm cảnh báo, nên ở đó một lần OOM
vẫn dừng runner. Các bản trước đặt dòng này trong drop-in; bản sao
còn giữ dòng đó cũng vô hại.

### Giới hạn thời gian chạy

`timeout_seconds` của mục catalog tối đa bằng `execution.max_run_seconds`
(mặc định và tối đa 21600, 6 giờ). Runner dừng task ở mốc sớm nhất
trong: thời gian tối đa ở catalog, `max_run_seconds` của revision (gửi khi nhận việc),
giới hạn của máy, và trần lease của server trừ một phút. Server
cho runner biết trần còn bao nhiêu (`ceiling_remaining_seconds`
trong phản hồi nhận việc, bắt đầu và check, đo như lease nên đồng hồ
không cần khớp). Trần tính từ lúc nhận việc còn đồng hồ đếm tính từ lúc
bắt đầu, nên bắt đầu chậm làm ngắn lượt chạy thay vì biến hết giờ thành
`unknown`: kết quả là `timed_out`, được báo trong 120 giây ân hạn. Lượt nhận việc
không có mức tối đa bị từ chối là không hợp lệ.

Các attempt đang chạy được kiểm chung bằng một request (`POST
.../attempts/check`): mỗi 2 giây khi có lượt chạy dưới 10 phút, mỗi
10 giây sau đó. Check lỗi (mạng, 5xx, 429, lỗi thông tin đăng nhập) không
dừng task; gia hạn lease mới là nơi quyết định, và nó dừng lượt chạy đã mất
lease. Nếu lô bị từ chối hoặc không dùng được phản hồi, vòng đó check từng attempt
riêng; vòng sau lại hỏi theo lô.

## Sổ tay drain và nâng cấp

Khởi động lại biến mọi lượt đang chạy thành `unknown`, nên hãy nâng cấp qua drain (chờ chạy hết).

**`needrestart` (Debian, Ubuntu).** Nó chạy sau các giao dịch apt (Ubuntu 24.04 cài sẵn) và khởi động lại service có file
thực thi đã bị thay, bất kể còn attempt đang chạy hay không. Gói deb và rpm kèm
`/etc/needrestart/conf.d/webkit-runner.conf`, giữ nó không đụng tới `webkit-runner.service` và các unit task
`cronhub-task-<uuid>.service`, có tiến trình chính là `webkit-runner task-exec`: khởi động lại một unit như vậy sẽ giết
task đang chạy. Task launcher được phép khởi động lại: nó không giữ lượt chạy nào. **Máy cài bằng tay không có quy tắc
này**: bất kỳ lần chạy apt nào sau đó, kể cả unattended upgrades, có thể khởi động lại runner và các unit task đang chạy
một khi file thực thi đã bị thay. Thêm quy tắc trước khi thay file:

```sh
sudo install -d /etc/needrestart/conf.d
sudo tee /etc/needrestart/conf.d/webkit-runner.conf >/dev/null <<'EOF'
$nrconf{override_rc}{qr(^webkit-runner\.service$)} = 0;
$nrconf{override_rc}{qr(^cronhub-task-[0-9a-f]{8}-)} = 0;
EOF
```

File phải chứa đúng hai dòng này, không thêm gì (không có tiêu đề kiểu "managed by"): gói kèm đúng file đó dưới dạng
conffile. Nếu file có sẵn khác dù chỉ một byte, dpkg hỏi giữ bản nào; khi không có ai trả lời (cài không tương tác),
lần cài đầu sẽ lỗi và để gói ở trạng thái chưa cấu hình. Muốn giữ file của mình (vẫn phải có đủ cả hai dòng) thì cài
với `-o Dpkg::Options::=--force-confold`:
`sudo apt install -o Dpkg::Options::=--force-confold ./webkit-runner_0.7.0-1_amd64.deb`. Nếu đã lỗi như vậy, chạy
`sudo dpkg --force-confold --configure -a`.

Task launcher (`cronhub-task-launcher.service`) là một process riêng và giữ file thực thi cũ cho tới khi
được khởi động lại. Script postinst của gói chạy `systemctl try-restart cronhub-task-launcher.service` ở mọi lần nâng cấp, không
cần drain: launcher không giữ lượt chạy nào (unit task là unit tạm riêng và sống qua lần khởi động lại của nó; một lần bắt đầu trùng đúng lúc
khởi động lại có thể kết thúc `failed` hoặc `launcher_unavailable`, còn task đang chạy không bị ảnh hưởng). Nếu nâng cấp bằng tay, bạn tự chạy lệnh đó. Tới khi launcher chạy
file mới, nó chưa áp dụng mặc định 80% RAM và chính sách swap, cũng chưa nhận giới hạn bộ nhớ theo job, và runner
không công bố `memory_max/1` (nó hỏi launcher, `features`, ở mỗi lần dò), nên trung tâm không gửi cho nó revision
có giới hạn.
`SIGUSR1`, hoặc file `<state_dir>/drain`, đưa runner vào trạng thái drain: nó ngừng
nhận việc Central và ngừng bắt đầu tick Local (chúng được báo
`skipped_overlap`; log ghi lý do), tiếp tục gia hạn và báo những gì đang
chạy, rồi **thoát với mã 0 khi không còn gì**. Với `Restart=on-failure`, unit
sau đó ở trạng thái dừng.

```sh
sudo webkit-runner drain --wait --config /etc/webkit-runner/runner.json   # yêu cầu drain, chờ tới khi không còn gì đang chạy
# cài gói hoặc file thực thi mới
sudo systemctl start webkit-runner
```

| Lệnh | Tác dụng |
| --- | --- |
| `webkit-runner drain` | Tạo file drain rồi trả về (mã thoát 0). |
| `webkit-runner drain --wait` | Tạo file và chờ, không giới hạn, tới khi hết bản ghi attempt và lượt Local. |
| `webkit-runner drain --wait --timeout 5m` | Như trên, tối đa 5 phút; mã thoát 4 nếu còn attempt. |
| `webkit-runner drain --wait --timeout 0` | Không yêu cầu gì: chỉ báo cáo và thoát 0 (không có gì đang chạy) hoặc 4 (có attempt đang chạy). |

`drain --wait` trả về khi các bản ghi đã hết **và** process runner đã thoát (nó đọc khoá của thư mục
trạng thái), nên lần cài tiếp theo không bao giờ thay file thực thi dưới một runner còn đang tắt.

Nếu runner không chạy mà còn bản ghi, `drain --wait` báo như vậy và thoát
4 thay vì chờ: hãy khởi động runner để nó báo các bản ghi đó. Runner khi khởi động
xoá file drain còn sót. Trong lúc runner dừng, các attempt Central dành cho
nó thành `missed` khi tới hạn chót và tick Local được báo `missed` sau khi
khởi động lại (không chạy bù).

Script sau cài đặt của gói ([packaging/postinst](packaging/postinst)) làm các bước sau, theo thứ tự này
(`docs/architecture/runner-privilege.md` 3.3, Q9), và cài bằng tay thì lặp lại đúng các bước đó:

1. `webkit-runner setup --config /etc/webkit-runner/runner.json`: kiểm `runner.json` bằng file thực thi **mới** và
   cài, cập nhật hoặc gỡ các unit của task launcher (chạy lại không đổi gì). Bước này bị bỏ qua, có ghi chú, khi `runner.json`
   chưa có (lần cài đầu).
2. `systemctl try-restart cronhub-task-launcher.service` (không cần drain).
3. Chuyển sang Phase 2 (xem dưới).
4. Dò drain, và chỉ `systemctl try-restart webkit-runner` khi `drain --wait --timeout 0` báo không còn gì
   đang chạy; nếu không, nó để file cũ chạy tiếp và in các lệnh drain ở trên. Không có `ExecReload` kiểu chặn.
   Dò và khởi động lại là hai lệnh: runner nhận việc giữa hai lệnh sẽ để attempt đó thành `unknown`. Drain runner
   trước (như trên) để đóng khoảng hở này.
   Trên máy có drop-in Phase 3 `20-runner-user.conf`, mỗi lần khởi động lại như vậy được theo sau bởi bước kiểm tra tiến trình
   chính mới (`MainPID`, rồi `/proc/<pid>/status`): cả bốn uid là của người dùng `webkit-runner`, `CapEff` bằng 0 và nhóm duy nhất
   được phép là nhóm của chính nó. Nếu lệch (ví dụ sssd hoặc LDAP đã thêm nhóm) hoặc runner không chạy, `postinst` in điều sai,
   chạy `systemctl stop webkit-runner`, để lại dấu lỗi và thoát 1.

**Máy sẽ rơi vào mô hình chạy trong process** (có mục catalog, không đặt `catalog_exec`, unit còn giữ `CAP_SETUID`, không có
drop-in Phase 2: bản cài mới có sẵn mục trong `runner.json`, hoặc máy Phase 1 lên thẳng bản này) bị `setup` thường từ chối,
với mã thoát **9** sau khi đã cài và bật các unit launcher, không khởi động lại gì. Các unit đó là thứ
`setup --catalog-launcher` kiểm đầu tiên, nên lệnh mà lời từ chối nêu ra chạy được. Script sau cài đặt coi mã 9 là "chưa
xong": nó làm tiếp bước khởi động lại launcher và chuyển sang Phase 2 (bước 3), và **lỗi sau bước chuyển, trước mọi lần khởi động lại,** nếu
bước chuyển không đổi được máy (một kiểm tra trượt, bản phân phối ngoài danh sách lab, hoặc `in_process` bị ghim). Làm bằng tay trên máy như vậy:

    webkit-runner setup --config /etc/webkit-runner/runner.json    # cài các unit launcher; thoát 9
    systemctl restart cronhub-task-launcher.service                # chỉ khi launcher đã chạy từ trước (kiểm tra cần file thực thi của bản này)
    webkit-runner setup --catalog-launcher                         # chuyển sang Phase 2 (khởi động lại runner qua dò drain)

rồi, cho Phase 3 ở lần nâng cấp sau hoặc ngay lập tức, `webkit-runner setup --runner-user` (xem "Phase 3"). Máy này chỉ nhận Phase 2
từ một lần chạy script sau cài đặt; Phase 3 tới ở lần nâng cấp kế tiếp (nhưng xem "Chạy lại script" bên dưới).

**Nếu `setup` lỗi** (file không hợp lệ với bản mới, hoặc một bước systemctl lỗi), các bước 2 tới 4 không chạy
và script thoát 1: file thực thi đã được thay, nên khởi động lại launcher hay runner sẽ nạp bản mới với một
file cấu hình nó từ chối, làm runner ngừng hẳn. Runner và launcher đang chạy tiếp tục dùng file cũ với
cấu hình lúc khởi động; runner đang dừng thì vẫn dừng, và script nói rõ trường hợp nào. Sửa `runner.json` (hoặc quay
lui, bên dưới) rồi chạy lại script: nó làm nốt mọi việc còn dở. Trong lúc đó, khởi động lại vì lý do khác
(crash, khởi động lại máy) sẽ chạy bản mới với file không hợp lệ.
Gói deb vẫn giữ `exit 1` này dù nó để gói ở trạng thái cấu hình dở (xem "Gói cài đặt", "Nâng cấp").

**Khi `runner.json` bỏ phần bật tính năng trong cùng lần nâng cấp** (không còn mục catalog, không script hay root, `catalog_exec`
khác `launcher`), `setup` chạy `disable --now` với launcher và gỡ các unit của nó trong khi process runner cũ
còn chạy. Unit task đang chạy vẫn sống (chúng là unit riêng), nhưng tới khi khởi động lại, runner không còn dừng được
chúng qua launcher.

Ở lần nâng cấp đầu tiên có đổi unit launcher, launcher được khởi động lại hai lần (bởi `setup`, rồi bởi
script); lần thứ hai vô hại.

`setup` cũng cảnh báo khi `webkit-runner.service` có `ReadWritePaths=` hiệu lực (từ drop-in, file unit hoặc
`ReadWriteDirectories=`) hoặc `BindPaths=` và máy có mục catalog: unit task catalog không thừa hưởng nó, nên hãy chuyển các đường dẫn vào `read_write_paths` của từng mục.
`webkit-runner setup --catalog-launcher --check` là bước chuẩn bị chỉ đọc cho việc chuyển mục catalog
sang unit task: nó báo unit launcher có khớp bản này không, socket có được bật và hoạt động không, process launcher
đang chạy có dùng file đã cài không (nó không hỏi launcher, vì launcher chỉ phục vụ cgroup của runner; việc hỗ trợ `launcher/2`
thể hiện ở `task_launcher/1` mà runner công bố), còn `ReadWritePaths=` hiệu lực nào không, mọi mục catalog có hợp lệ cho unit task không,
và `runner.json` có ghim `catalog_exec: "in_process"` không; nó thoát khác 0 khi một kiểm tra trượt và không đổi gì.
`webkit-runner setup --catalog-launcher` (không có `--check`) chính là bước chuyển: xem "Chuyển sang Phase 2" bên dưới. **Từ
bản này, script sau cài đặt chạy lệnh đó** (bước 3 dưới đây; `docs/architecture/runner-privilege.md` Q9, Q11).

**Bước 3, việc chuyển:** `webkit-runner setup --catalog-launcher --no-restart --config /etc/webkit-runner/runner.json`,
nằm giữa lần khởi động lại launcher và lần dò drain; lần khởi động lại runner ở bước sau áp dụng luôn drop-in, chỉ với
một lần khởi động lại. Bước này làm được thì làm: khi một kiểm tra trượt, nó in lý do, không đổi gì, để máy ở
`in_process` và việc cài gói vẫn tiếp tục (mã thoát 0). Nó bị bỏ qua, có lý do trên stderr, khi `runner.json`
chưa có, ghim `execution.catalog_exec` là `"in_process"`, script chạy trong container, bản phân phối
(`ID` và `VERSION_ID` trong `/etc/os-release`) không phải Ubuntu 20.04, 22.04 hoặc 24.04, Debian 11 hoặc 12, hay Rocky Linux 8 hoặc 9
(các máy đã qua cổng độ trễ Q11), hoặc systemd cũ hơn 239. Chạy lại bước này không đổi gì thêm.
Cài bằng tay thì lặp lại đúng lệnh trên rồi làm bước 4.

**Không tham gia và quay lui việc chuyển mặc định.** Để giữ một máy ở mô hình chạy trong process, đặt
`"execution": { "catalog_exec": "in_process" }` trong `runner.json` **trước** khi nâng cấp: bước chuyển bị bỏ qua (image
container cũng giữ `in_process`). Trên máy đã chuyển, trước tiên chạy `webkit-runner setup
--catalog-launcher --undo` (gỡ drop-in, nạp lại systemd và khởi động lại runner qua dò drain), rồi ghim
`in_process`; `setup` thường không chịu qua khi có ghim mà drop-in còn đó, nên runner không bao giờ bị khởi động lại
vào lỗi từ chối mã 8. Chỉ `--undo` thì không bền: không có ghim, lần nâng cấp sau lại chuyển máy. Trên máy
còn chạy bản chưa có `execution.catalog_exec` (có từ Phase 1, bản có `launcher/2`; bộ giải mã cũ
từ chối trường này), thêm ghim ngay trước khi cài gói mới, hoặc nâng cấp trước rồi chạy `--undo` và thêm
ghim. Ở
Phase 2, việc không tham gia chỉ là tạm thời: Phase 3 (bản sau Phase 2) bỏ `in_process` dưới systemd với
runner có mục catalog; image container và system container (LXC, LXD, Proxmox, nspawn) vẫn giữ. Trong bản build có
Phase 3, ghim này làm `setup` thường lỗi với runner như vậy (không khởi động lại gì), nên đừng dựa vào nó.

### Ghi chú nâng cấp

* **Catalog qua launcher (tự chọn bật).** Không gì đổi trừ khi `runner.json` đặt `execution.catalog_exec` là
  `"launcher"` (xem "Task catalog qua launcher"). Trường đó và `read_write_paths` của mục catalog khiến
  runner và launcher cũ từ chối cả file: trước khi hạ cấp, hãy bỏ chúng khỏi `runner.json`.
* **Siết sandbox của runner (2026-12-24).** Trước khi cài, kiểm
  cấu hình theo các quy tắc tài khoản mới ở mục "Script quản lý và task
  root". Đường dẫn ghi được nằm trên một cây thuộc root làm cấu hình không
  hợp lệ, như các lỗi kiểm tra khác. Các kiểm tra trên máy (nhóm, nơi
  đường dẫn ghi được trỏ tới, thư mục làm việc của root) chỉ tắt phần trượt,
  kèm một dòng log lúc runner khởi động: tài khoản, mục catalog hoặc script
  root; mọi thứ khác vẫn chạy, và `drain`, `enroll`, `setup`
  không bao giờ chạy các kiểm tra này.
  Script quản lý không root mất bus (như task catalog trước đó); tìm
  `systemctl` và các client bus khác trong script bằng lệnh grep bên dưới. Chạy lại
  `webkit-runner setup` sau khi nâng cấp để unit launcher có các
  dòng mới (setup tự nạp lại systemd và khởi động lại launcher).
* **Server trước.** Runner luôn gửi heartbeat đầy đủ và không bao giờ lùi mức. Heartbeat mang `profile`,
  các năng lực (trong đó có `catalog_root/1`, `catalog_digest/1` và `root_withheld/1`), `root: true` cho mỗi mục
  catalog chạy với uid 0, và `sha256` cho mỗi mục catalog (SHA-256 của file thực thi, tối đa 256 MiB, có cache theo
  dấu file); khi root đang bị giữ lại, nó thêm `profile.root_withheld` và `profile.root_withheld_tasks`. Khi nhận việc
  runner gửi `held_attempt_ids` và check theo lô. Báo cáo Local của một tick catalog đã bắt đầu mang `run_as` (`root`
  hoặc `catalog`, năng lực `local_run_as/1`). Server từ chối heartbeat (bất kỳ mã nào) là một lỗi: mỗi lần thử ghi dòng
  `runner will retry: heartbeat: …` và runner thử lại theo lịch thường với cùng nội dung. Chỉ 422 mới có thêm dòng
  nêu tên các trường bị từ chối, tối đa mỗi 10 phút. Nâng server trước runner, lên cùng bản hoặc mới hơn: server coi tham chiếu
  đầu tiên có digest của một mục root đã từng chạy là mốc nền, không báo gì.
* **Huỷ qua check định kỳ.** Lượt chạy bị huỷ dừng ở lần check định kỳ kế tiếp (khi gặp `canceled`; phản hồi cũng
  mang `cancel_requested`, chỉ lần check sau `lease_lost` dùng tới). Phản hồi check theo lô mà runner không đọc được
  được ghi log, tối đa mỗi 10 phút một lần.
* **Bus bị che.** Unit đi kèm nay che các endpoint quản lý unit của systemd
  và cấm các syscall kiểu ptrace (xem "Build và cấu hình").
  Trước khi nâng cấp:
  1. Kiểm rằng `test -d /run/dbus` thành công. Nếu không, cài
     gói dbus của bản phân phối trước; nếu không runner sẽ không khởi động.
  2. Tìm các file thực thi catalog dùng bus, và các script chúng gọi:

     ```sh
     grep -lE 'systemctl|busctl|dbus-send|gdbus|loginctl|hostnamectl|timedatectl|journalctl +--rotate|(^|[^a-z])service +[a-z]|invoke-rc\.d|needrestart|strace|gdb' <executables>
     ```

     Có kết quả không phải lúc nào cũng nghĩa là hỏng, và không có kết quả cũng không chứng minh
     là an toàn: chương trình có thể tới bus qua một thư viện.
  3. Để chạy thử, khởi động mỗi file thực thi catalog một lần trong sandbox mới với
     tài khoản task của nó, và tìm "Failed to connect to bus" hoặc "not been
     booted with systemd":

     ```sh
     systemd-run --wait --pipe \
       -p InaccessiblePaths=/run/dbus -p TemporaryFileSystem=/run/systemd:ro \
       -p BindReadOnlyPaths=/run/systemd/journal \
       -p 'SystemCallFilter=~ptrace process_vm_readv process_vm_writev pidfd_getfd setfsuid setfsgid setfsuid32 setfsgid32' \
       -p SystemCallErrorNumber=EPERM \
       -p User=<task-user> <executable> <args>
     ```

  Unit runner cài bằng tay hoặc bằng công cụ quản lý cấu hình không được
  thay khi nâng cấp (unit của gói thì được thay, trừ khi một bản chép như vậy ghi đè nó), nên hãy thay nó bằng bản của lần phát hành này và chạy
  `systemctl daemon-reload` như một phần của trình tự drain, cài và khởi động thường lệ. Bản
  cũ dưới `/etc/systemd/system/` cần thêm các dòng bằng tay. Thiếu chúng, runner từ chối khởi động (mã 7).

Dàn đều tải. Chu kỳ đầu của một process chờ một phần ngẫu nhiên của `poll_seconds` (phân bố đều trong [0, poll)), và mỗi
lượt hỏi thường chờ `poll_seconds` rút ngắn tối đa 20 %, nên các máy khởi động cùng lúc sẽ lệch dần nhau thay vì
nhận việc trong cùng một giây sau mỗi tick; việc không bao giờ trễ quá một chu kỳ hỏi. 429 hoặc 503 có
`Retry-After` (số giây hoặc ngày HTTP) khiến chu kỳ kế tiếp, lần thử lại gia hạn thông tin đăng nhập và lần thử lại gia hạn lease chờ
ít nhất chừng đó, giới hạn 30 giây và rải thêm tối đa 25 %. Gia hạn lease vẫn được thử lại không muộn hơn nửa
lease còn lại, nên `Retry-After` không thể đẩy một lần gia hạn quá hạn lease; check huỷ cũng tạm dừng cùng khoảng
có giới hạn đó (gia hạn lease, không phải check, mới kết thúc lượt chạy đã mất lease). Vì mỗi lượt hỏi được rút ngắn trung bình
10 %, một đội máy ổn định gửi nhiều hơn khoảng 11 % lượt nhận việc so với chu kỳ cố định.

Việc báo kết quả chỉ thử lại những lỗi có thể thành công về sau: lỗi mạng,
401 (vấn đề thông tin đăng nhập, không phải phán quyết về attempt), 408, 429 và 5xx,
với khoảng chờ tăng dần giữa các chu kỳ (tối đa hai phút). 409 cho kết quả
`unknown`, có thể gặp khi khởi động lại nhanh trong lúc server còn giữ
lease, được giữ và thử lại tới 30 giây sau khi lượt giao hết hạn, để
bằng chứng vẫn giải quyết được attempt như một kết quả tới muộn. Mọi phản hồi 4xx
khác, như 409 cho kết quả muộn khác sau khi huỷ hoặc
đối soát, 404 hay 412, là cuối cùng. Runner ghi log, chuyển mục hàng chờ vào
`rejected/` trong thư mục trạng thái làm bản sao kiểm toán kèm mã HTTP,
rồi tiếp tục nhận việc. Giữ 50 bản mới nhất trong 30 ngày gần nhất.
Hãy xem chúng khi bộ điều khiển hiện một attempt mà runner đã
làm xong. Dùng lưu trữ bền cho thư mục trạng thái riêng.

## Lịch Local (ngoại tuyến)

Đặt `"local_schedule": true` trong cấu hình runner để cho phép trung tâm giao cho máy này lịch của các job Local
(mặc định tắt). Nâng server trước: server chưa có chế độ Local từ chối phần `capabilities` trong heartbeat (heartbeat bị từ chối và ghi log, chế độ Local không khởi động).

- Trung tâm gửi một snapshot (lịch, múi giờ, tham chiếu task và policy trong catalog, thời hạn ngoại tuyến, digest).
  Runner kiểm digest, cú pháp lịch và việc task cùng policy có trong catalog của chính nó, lưu bền snapshot
  rồi mới giữ nó; trung tâm bắt đầu quyền sở hữu sau khi thấy đúng snapshot đó đã được giữ. Không có lệnh, tham số hay
  môi trường nào tới từ trung tâm.
- Tick phát từ bản sao quy tắc lịch của chính runner (image không import được bộ lịch của plugin; một test
  so hai bản qua các lần đổi giờ mùa hè). Mỗi tick được báo sau đó với ID sự kiện ổn định; báo cáo chờ trong
  `<state_dir>/local/spool/` (tối đa 100, sau đó không bắt đầu lượt mới) và được thử lại; báo cáo bị server từ chối
  vĩnh viễn được giữ làm bản sao kiểm toán trong `local/rejected/`.
- Cửa sổ là thời hạn ngoại tuyến tính từ lần liên lạc cuối. Quá cửa sổ, hoặc trong một phút sát hai đầu, không bắt đầu lượt mới;
  process đang chạy không bị kill. Khởi động lại không bao giờ kéo dài cửa sổ. Phút bị lỡ (runner không chạy) được báo `missed`, không bao giờ
  chạy bù; lượt đang chạy khi khởi động lại được báo `unknown` một lần.
- Chính sách chồng lượt (năng lực `local_overlap/1`, công bố cùng `local_schedule/1`). Lần giao ở định dạng
  snapshot 3 mang `concurrency_policy`, `max_parallel` và `max_run_seconds` của revision (nằm trong digest;
  runner từ chối lần giao có trường ngoài khoảng hoặc digest không khớp). `skip`: tick gặp
  job đang chạy là `skipped_overlap`. `queue`: tick đầu tiên như vậy được giữ làm tick chờ duy nhất tới hạn chót
  (tick + `max_run_seconds` + 300 giây) và bắt đầu khi lượt trước kết thúc, chỉ trong cửa sổ ngoại tuyến; các tick sau
  là `skipped_overlap`. `parallel`: tối đa `max_parallel` lượt của job cùng lúc, trong phạm vi các pool `local_slots` và
  `max_tasks`. Tick chờ không bắt đầu được (hạn chót, hết cửa sổ, dừng, tạm dừng, giữ, drain, lượt
  `unknown`, khởi động lại) được báo `missed`, với ID sự kiện riêng, và không bao giờ chạy. Lượt kết thúc `unknown` đưa
  job vào trạng thái giữ tới khi trung tâm trả lời `run`, nên không gì bắt đầu sau nó, với mọi chính sách. Lượt chạy bị kill ở
  thời điểm bắt đầu + giá trị nhỏ nhất trong `timeout_seconds` của task, `max_run_seconds` của lần giao và `execution.max_run_seconds`
  (báo `timed_out`); hết cửa sổ không bao giờ kill nó. Lần giao không có các trường này (định dạng 1) là `skip` với
  thời gian tối đa của task giới hạn ở 3600 giây. File trạng thái giữ `runs` và `pending` theo job; runner cũ không đọc được nó, nên
  chỉ hạ cấp từ trạng thái đã drain (`webkit-runner drain --wait`).
- Nếu đồng hồ lệch server quá một phút, hoặc lùi lại, việc lên lịch tạm ngưng tới khi một lần
  đồng bộ cho thấy đồng hồ bình thường. Job tạm dừng không phát tick và không chạy bù khi tiếp tục. Tối đa `execution.local_slots`
  (mặc định 8) lượt Local cùng lúc, và không lượt nào bắt đầu khi runner đang drain.

## Script quản lý và task root

Script quản lý và task root đều tắt trừ khi máy này tự bật. Tài liệu kiến trúc
(`docs/architecture/managed-scripts.md`, mục 4 và 6) giải thích thiết kế; mục này là góc nhìn của người vận hành.

### Bật trên máy

Thêm vào khối `execution` của `runner.json`. Chỉ máy này đặt các giá trị đó; trung tâm chỉ được chọn trong số chúng:

```json
"execution": {
  "max_run_seconds": 21600,
  "managed_scripts": true,
  "interpreters": { "bash": "/usr/bin/bash", "sh": "/usr/bin/dash", "python3": "/usr/bin/python3.12" },
  "accounts": [
    { "name": "backup", "uid": 1901, "gid": 1901, "working_directory": "/var/lib/backup",
      "home": "/var/lib/backup", "read_write_paths": ["/var/backups/db"] }
  ],
  "limits": { "non_root": { "tasks_max": 256 }, "root": { "tasks_max": 1024 } },
  "allow_root": { "scope_ids": ["<cronhub-group-uuid>"], "environments": ["prod"], "job_ids": [], "working_directory": "/root" },
  "capture_script_output": false
}
```

* Đường dẫn trình thông dịch phải là đường dẫn chuẩn (`readlink -f`), thuộc root, người khác không ghi được và không setuid; đường dẫn
  không đạt thì không được công bố lẫn sử dụng. Cờ cố định: bash `--noprofile --norc`, sh không có, python3 `-I -B`.
* Tài khoản không bao giờ là root. Đường dẫn ghi được của script đúng bằng `working_directory` và
  `read_write_paths` của tài khoản (tối đa 16). Đường dẫn dưới `/tmp` hoặc `/var/tmp` (unit task có `/tmp` riêng) và dưới
  `/home`, `/root` hoặc `/run/user` (bị `ProtectHome=yes` che) bị từ chối khi nạp cấu hình.
* Đường dẫn ghi được không được nằm tại, dưới hoặc trên một nơi mà ghi vào đó là có quyền root: `/etc` (nên cả `/etc/webkit-runner`),
  `/usr` (nên cả `/usr/local/bin`), `/bin`, `/sbin`, `/lib*`, `/boot`, `/proc`, `/sys`, `/dev`, `/run/systemd`,
  `/run/dbus`, `/run/webkit-runner`, socket của launcher, `/var/lib/systemd`, `/var/lib/dpkg`, `/var/lib/rpm`,
  `/var/spool/cron`, `state_dir` của runner, một trình thông dịch, thư mục làm việc của root, hoặc thư mục làm việc
  hay file thực thi của mục catalog root. Vì vậy `/`, `/run`, `/var` và `/var/lib` cũng bị từ chối (chúng chứa các nơi đó). Cấu hình
  như vậy là không hợp lệ. Đường dẫn `/run/<app>` khác được phép kèm cảnh báo.

Các kiểm tra tiếp theo đọc máy (`/etc/group`, `/etc/passwd`, `/etc/os-release`, cây thư mục). Runner chạy
chúng lúc khởi động, launcher chạy ở mỗi yêu cầu bắt đầu, chỉ cho tài khoản hoặc thư mục root được yêu cầu. Kiểm tra trượt
chỉ tắt phần liên quan, ghi log dạng `runner configuration: account "x" is disabled on this machine: …`:
tài khoản rời profile của heartbeat, root thành false, hoặc mục catalog không còn được công bố. Lượt chạy vẫn
nêu tên nó bị từ chối trước khi bắt đầu, là `policy_denied` (hoặc `failed` với attempt Central đã bắt đầu) kèm
dòng log `not started: … (config_refused): <why>`. Server (migration 00030) còn nhận lý do
`config_refused` (Central hiện nó trên attempt); dòng log cũng mang lời giải thích. Attempt bị từ chối mà ở trung tâm đã bắt đầu thì kết thúc `failed` và không mang lý do.

* Mỗi đường dẫn ghi được cũng được kiểm ở nơi nó thật sự trỏ tới, vì systemd đi theo liên kết trong `ReadWritePaths=`.
* Tài khoản, hoặc mục catalog không root, không được thuộc nhóm tương đương root, dù là nhóm chính hay
  nhóm phụ trong `/etc/group` (hoặc nhóm chính của uid đó trong `/etc/passwd`): `root`, `disk`, `kmem`,
  `shadow`, `docker`, `lxd`, `incus-admin`, `libvirt`, `libvirtd`, `microk8s`, `sudo`, `wheel`. Bản thân task chỉ nhận
  nhóm chính, nhưng các process khác cùng uid có các nhóm còn lại và task chạm tới được chúng. `adm` và
  `systemd-journal` (đọc được mọi log) làm tắt khi là nhóm chính và chỉ cảnh báo khi là nhóm phụ.
  `staff` chỉ làm tắt ở nơi `/usr/local` hoặc `/usr/local/bin` cho nhóm này ghi (Debian cũ), còn `admin` chỉ
  trên Ubuntu; ở nơi khác cả hai là cảnh báo. Nhóm chỉ có từ LDAP hoặc SSSD thì không thấy được: hãy tự kiểm.
* Thư mục làm việc của root (`allow_root.working_directory`, mặc định `/root`) và thư mục làm việc của mục catalog
  root phải tồn tại và, cùng mọi thư mục phía trên, phải thuộc root và nhóm hay người khác không ghi được.
  Đường dẫn được phân giải từng thành phần và mọi thư mục đi qua, kể cả
  thư mục chứa từng liên kết và thư mục mà liên kết trỏ vào, đều được kiểm, nên liên kết nằm trong thư mục
  của người dùng bị từ chối dù đích an toàn. Việc kiểm chạy lúc runner khởi động và trước mỗi lần bắt đầu
  mục catalog root; thay đổi xảy ra giữa lúc kiểm và lúc task bắt đầu thì không ngăn được.
  Dưới `/home` hoặc `/run/user` thì luôn bị từ chối. `/root` và các đường dẫn dưới nó không được kiểm (runner và
  launcher không nhìn vào đó được).
* **Mỗi miền tin cậy một tài khoản.** Các task cùng tài khoản không được cách ly khỏi nhau hay khỏi các
  process khác của uid đó: chúng thấy nhau trong `/proc` (dòng lệnh, và môi trường mà chúng đọc được, gồm cả
  tham số), gửi được tín hiệu cho nhau, chạm tới `/tmp` riêng của nhau qua `/proc/<pid>/root`, và khi
  `ptrace_scope` của Yama là 0 thì đọc ghi được bộ nhớ của nhau. Hãy cấp tài khoản riêng cho mỗi nhóm, bộ dữ liệu hay mức nhạy cảm.
* Root cần `allow_root`, và `scope_ids` cùng `environments` trong đó phải nêu đúng scope và môi trường của runner này:
  nếu không runner từ chối khởi động, nên một file chép sang máy khác không bao giờ cấp root. `job_ids` không rỗng chỉ cho root với
  các job đó. Mục catalog chỉ được có `uid: 0` và `gid: 0` khi có `allow_root`; khi đó nó chạy qua launcher.
* `limits` đặt `MemoryMax=` và `TasksMax=` cho mỗi unit task. `memory_max` là một kích thước (`512M`, `4G`) hoặc tỷ lệ phần trăm
  RAM của máy (`50%`). Không đặt thì unit có **80 % RAM của máy**, đọc ở mỗi lần bắt đầu; swap được phép
  (không đặt `MemorySwapMax=`). `memory_max` của chính job (đặt trong revision và được duyệt cùng nó) có thể hạ
  giới hạn của unit nhưng không bao giờ nâng: unit nhận giá trị nhỏ hơn. `tasks_max` mặc định 256 với không root và
  1024 với root. Bỏ `memory_max` để theo RAM, như ví dụ trên.
  Runner công bố `memory_max/1`, nên trung tâm gửi giới hạn theo job cho nó và không gửi cho runner cũ hơn.
  Nếu launcher không xác định được RAM của máy, hoặc mức mặc định hay phần trăm ra dưới 64 MiB, nó từ chối
  bắt đầu với `memory_cap_unknown`; runner báo là `config_refused` như các từ chối do kiểm máy khác (hãy đặt
  `memory_max` cố định trong `runner.json`). Phản hồi `features` của launcher cũng liệt kê `memory_cap_unknown` khi nó không
  tính được mức này (launcher cũ không bao giờ liệt kê, và runner hiểu là "ổn"). Trừ khi `runner.json` đặt `memory_max` cố định
  theo byte cho các lớp đang dùng, runner khi đó ngừng công bố `task_launcher/1`, `managed_script/1`,
  `memory_max/1` (`catalog_launcher/1` vẫn giữ, như với launcher ngừng chạy, để sự cố launcher không sẵn sàng
  vẫn được báo), từ chối bắt đầu script quản lý và catalog qua launcher, và ghi một dòng log bảo đặt
  `memory_max` cố định hoặc sửa việc đọc bộ nhớ của máy. Mục catalog chạy trong process không bị ảnh hưởng. Lần dò kế tiếp khôi phục
  các năng lực khi tính được mức này.
  Nếu chỉ lớp root không tính được (có `allow_root`, lớp không root có mức cố định hoặc tính được, root thì không),
  launcher gửi thêm `memory_cap_unknown_root` (runner cũ đọc `memory_cap_unknown` và rút hết, runner
  mới thu hẹp phạm vi). Runner khi đó giữ `task_launcher/1`, `managed_script/1`, `memory_max/1` và công việc quản lý
  lẫn catalog không root, và giữ lại root: `root: false` trong profile, mục catalog root bị bỏ khỏi
  `tasks[]`, việc bắt đầu root bị từ chối là `config_refused` (hãy đặt `execution.limits.root.memory_max`), một dòng log khi thay đổi.
  Sự cố launcher không sẵn sàng không phát, vì launcher vẫn chạy. Thay vào đó heartbeat nói vì sao root bị giữ lại (`profile.root_withheld`, năng lực `root_withheld/1`: `memory_cap_unknown`, `deny_root` hoặc `root_dir_refused`) và trung tâm mở `runner_root_withheld` khi có job root nhắm tới runner này.
* `capture_script_output` giữ output của script trong log của attempt (cùng giới hạn và che dữ liệu như task catalog). Với lượt
  có thể kéo dài hơn một giờ, log giữ nửa đầu và nửa cuối của giới hạn, có dấu
  `[… truncated …]` ở giữa.

Sau đó cài launcher:

```sh
webkit-runner setup --config /etc/webkit-runner/runner.json
systemctl restart webkit-runner
```

`setup` cài và bật `cronhub-task-launcher.socket` (cùng service của nó) khi file có mục catalog, bật
script quản lý hoặc root, hoặc đặt `catalog_exec` là `"launcher"`, và tắt rồi gỡ chúng khi không có gì trong số
đó. Chạy lại lệnh này sau mỗi lần đổi các
thiết lập trên. Các unit nằm trong `packaging/`.

### Task chạy thế nào

Mỗi script quản lý và mỗi task root chạy trong unit tạm riêng `cronhub-task-<attempt or event id>.service`,
do `cronhub-task-launcher` khởi động, process duy nhất của CronHub nói chuyện với systemd (unit runner không tới được
bus). Launcher xác thực runner (uid 0 trong cgroup của `webkit-runner.service`), đọc lại `runner.json` và
các file kill switch ở mỗi request, rồi dựng mọi thuộc tính unit từ đó: uid và gid của tài khoản, `ReadWritePaths=`,
giới hạn, `RuntimeMaxSec=` (giới hạn lượt chạy cộng 60 giây), `OOMPolicy=continue` trên systemd 243 trở lên, `Type=exec` trên 240 trở
lên (`simple` trên 239). Unit task không root cũng che bus đúng như `webkit-runner.service` (xem
"Build và cấu hình"): script không root không dùng được `systemctl`, `busctl` hay client D-Bus hoặc varlink nào khác, và
thấy "Failed to connect to bus" hoặc "not been booted with systemd"; ghi journal và tra người dùng, host vẫn
chạy, và unit không khởi động trên máy không có `/run/dbus`. Đây là đánh đổi đã chấp nhận cho
runner và các task catalog. Script cần bus phải chạy bằng root; unit task root vẫn có bus, và
process mà script root khởi động dưới người dùng khác (`runuser -u`) cũng vậy, runner chạm tới được process đó (T25). Process của unit là `webkit-runner task-exec`; nó nối tới socket exec của runner
`/run/webkit-runner/exec.sock`, nhận script trong một file bộ nhớ đã niêm phong và ống output, hạ xuống tài khoản
rồi chạy trình thông dịch trên `/dev/fd/3`. Môi trường của script chỉ có `PATH`, `LANG`, `HOME`, `CRONHUB_JOB_ID`,
`CRONHUB_EXECUTION_ID`, `CRONHUB_ATTEMPT_ID`, `CRONHUB_SCHEDULED_FOR` (những giá trị biết được cho lượt đó) và một
`CRONHUB_PARAM_<NAME>` cho mỗi tham số; tham số không bao giờ vào argv.

Script được tải từ trung tâm và đối chiếu SHA-256 trong lượt nhận việc hoặc lần giao trước khi lưu cache vào
`<state_dir>/scripts/` (root, 0600, tối đa 64 MiB, loại mục ít dùng nhất và mục quá 30 ngày) và được băm lại
trước mỗi lượt chạy; không khớp thì không bao giờ chạy và attempt là `policy_denied`. Job Local chỉ được giữ sau khi script
đã vào cache và được xác minh.

Dừng task (huỷ, hết thời gian, mất lease, kill switch) là một thông điệp trên socket exec; việc launcher dừng unit là
dự phòng sau 10 giây. Nếu runner chết, tiến trình hỗ trợ thấy socket đóng và kill task; lần khởi động sau, runner
yêu cầu launcher dừng mọi unit `cronhub-task-*` trước khi nhận script hay việc root, và về sau nó cũng dừng
mọi unit task không thuộc task nào đang chạy.

### Launcher không sẵn sàng

Khi launcher không trả lời (thiếu socket, đã dừng, khác version schema, một lần quét lỗi), runner
công bố `launcher: false`, ngừng công bố `managed_script/1` và root, báo tick Local của script và root là
`policy_denied` với lý do `launcher_unavailable`, và kiểm lại mỗi 30 giây. Task catalog không bị ảnh hưởng khi runner
tự khởi chạy chúng; với mô hình launcher (`catalog_exec: "launcher"` hoặc bước chuyển Phase 2, xem dưới) chúng cũng bị rút lại, và task đang chạy vẫn dừng được qua socket exec. Trung tâm hiện sự cố `runner_launcher_unavailable`
khi runner như vậy là đích của một revision script đang hoạt động, hoặc, với mô hình launcher, của một revision catalog đang hoạt động. Launcher có thể khởi động lại hoặc nâng cấp mà không cần
drain: unit task đang chạy là unit riêng do runner giữ.

### Task catalog qua launcher (tự chọn bật)

(Từ bản Phase 3, `in_process` dưới systemd bị từ chối với runner có mục catalog; xem "Phase 3".) Mặc định
runner tự khởi động các mục catalog: nó hạ xuống uid và gid của mục trong cây process của chính nó,
đó là lý do `webkit-runner.service` giữ `CAP_SETUID` và `CAP_SETGID` (`docs/architecture/runner-privilege.md`
giải thích vì sao phải chấm dứt điều này). Máy chạy thử có thể chuyển sang chạy mỗi mục catalog trong unit `cronhub-task-<id>`
riêng, đúng như mục root và script:

```json
"execution": { "catalog_exec": "launcher" },
"tasks": [
  { "id": "report.health", "version": "1.0.0", "policy_id": "report-readonly", "policy_version": "1.0.0",
    "executable": "/usr/local/libexec/cronhub/report-v1", "working_directory": "/var/lib/report-jobs",
    "uid": 1901, "gid": 1901, "timeout_seconds": 30, "read_write_paths": ["/var/lib/report-jobs/out"] }
]
```

* `catalog_exec` là `"in_process"` hoặc `"launcher"`. Runner đọc nó lúc khởi động. Khi không đặt, runner chọn
  theo tập capability: `"in_process"` khi còn giữ `CAP_SETUID` (unit đi kèm), `"launcher"` khi không có (sau
  khi chuyển sang Phase 2 bên dưới). Mục không root không cần `managed_scripts` hay `allow_root`.
* Chạy `webkit-runner setup` sau khi đặt: setup cài launcher khi `catalog_exec` là `"launcher"`, như
  với script và root. Khởi động lại launcher sau mỗi lần nâng cấp gói
  (`systemctl try-restart cronhub-task-launcher.service`): process launcher cũ trả lời `unsupported_version` cho
  lần dò theo giao thức mới của runner, và runner coi đó là "launcher không sẵn sàng". Nếu launcher bị thay
  bằng bản cũ giữa một lần dò thành công và một lần bắt đầu (hạ cấp giữa chừng), bản cũ đó trả lời lần bắt đầu là
  `malformed` (nó không biết trường `task`) và lượt chạy được báo `failed`; runner lập tức đánh dấu launcher không sẵn sàng và kiểm
  lại, và lần dò đó nhận `unsupported_version`. Giảm `timeout_seconds` của một mục cần khởi động lại runner: trước
  lúc đó các lượt chạy của nó lỗi với `deadline`.
* Ngay sau mỗi lần runner khởi động ở mô hình này, tới khi lần dò đầu tiên theo giao thức mới thành công (thường một
  hai giây), runner giữ lại catalog và trung tâm có thể hiện `runner_launcher_unavailable` trong chốc lát.
* Runner yêu cầu launcher chỉ bằng khoá catalog (ID và version của task và policy). Launcher tra
  mục đó trong bản `runner.json` do chính nó đọc và lấy uid, gid, cờ root, đường dẫn ghi được và giới hạn từ đó;
  tiến trình hỗ trợ trong unit đọc lại mục này trước khi hạ danh tính rồi chạy file thực thi,
  tham số và thư mục làm việc của mục với `PATH` và `LANG` cố định. Runner yêu cầu gì khác đều bị từ chối,
  nên runner bị chiếm chỉ khởi động được các mục đã cấu hình, đúng như cấu hình. Trên máy như vậy launcher cũng từ chối
  kiểu bắt đầu catalog cũ, trong đó runner nêu tên file thực thi (`config_refused`), kể cả mục root. Vì thế
  runner chạy trong process còn đang drain khi bật `catalog_exec` sẽ bị từ chối các lần bắt đầu catalog root
  tới khi khởi động lại, điều mà việc chuyển dù sao cũng cần.
* `runner.json` được launcher đọc rồi tiến trình hỗ trợ đọc lại. Giữa hai lần đọc, file thuộc root và không do
  kẻ tấn công kiểm soát; tiến trình hỗ trợ kiểm lại uid, gid và file thực thi của mục, không kiểm lại thư mục và nhóm mà
  launcher vừa kiểm trước đó một chút.
* **Đường dẫn ghi được.** Unit task có `ProtectSystem=strict`, `/tmp` riêng và `ProtectHome=yes`, và phần
  ghi đè `ReadWritePaths=` trên `webkit-runner.service` **không** tới được nó. Cho mỗi mục không root cần ghi
  file một `read_write_paths` riêng (tối đa 16; thư mục làm việc không ghi được nếu không liệt kê). Chúng được kiểm
  như của tài khoản: không có đường dẫn dưới `/tmp`, `/var/tmp`, `/home`, `/root` hay `/run/user`, không nằm tại, dưới hay trên một
  cây được bảo vệ (xem "Bật trên máy"), và cùng phép kiểm nơi mỗi đường dẫn trỏ tới lúc runner khởi động và ở mỗi lần chạy. Mục
  root không được có `read_write_paths` (unit root ghi được khắp nơi). Với `in_process`, trường này được chấp nhận
  và không có tác dụng (runner ghi log cảnh báo).
* Mục có thư mục làm việc dưới `/tmp`, `/var/tmp` hoặc thư mục home không chạy được trong unit và bị
  tắt lúc khởi động (`config_refused`), cũng như mục có uid hoặc gid của người dùng hay nhóm `webkit-runner`, nếu
  máy có (dành riêng cho runner), hoặc có nhóm tương đương root (như với tài khoản).
* **Giới hạn.** Mỗi lượt chạy có `MemoryMax=` và `TasksMax=` riêng từ `execution.limits` (`non_root` hoặc `root`): mặc định 80 %
  RAM của máy, cho phép swap, 256 task không root và 1024 task root. Các lượt catalog không còn dùng chung cgroup của
  runner, nên không cần `catalog-concurrency.conf` và bỏ qua phép kiểm nó lúc khởi động. Revision catalog chưa mang
  `memory_max` theo job.
* **Mục root** (`uid: 0`) vẫn cần `allow_root` và ID job, và tuân theo `deny-root` cùng `allow_root.job_ids`;
  `deny-scripts` không đụng mục catalog nào. Mục không root được che bus như script không root.
* Lưu output, kill, hết thời gian và `RuntimeMaxSec=` giống script (giữ đầu và cuối với lượt trên một giờ).
  Khi không có launcher (hoặc launcher cũ), runner bỏ mọi mục catalog khỏi heartbeat, báo tick Local
  catalog là `policy_denied` với lý do `launcher_unavailable`, và không chạy gì trong process.
* Heartbeat mang `catalog_launcher/1` khi chọn mô hình này, dù launcher có chạy hay không, và
  `task_launcher/1` khi launcher trả lời theo giao thức mới; máy không bật script hay root
  không gửi trường profile nào ngoài `slots` và `max_run_seconds`.

**Quay lui.** Runner và launcher cũ từ chối `runner.json` có `catalog_exec` hoặc có
`read_write_paths` trong mục catalog. Quay lui theo thứ tự: drain; **bỏ các trường đó khỏi `runner.json`
trước**; cài file thực thi cũ; khởi động lại launcher, rồi runner. Chuyển đường dẫn ghi được về phần ghi đè
`ReadWritePaths=` của `webkit-runner.service` nếu các mục vẫn cần chúng khi chạy trong process. Nếu lần nâng cấp gói
dừng vì `setup` lỗi thì cũng làm vậy: runner cũ vẫn đang chạy, nên khôi phục `runner.json`, cài
file cũ và khởi động lại như trên. Postinst của bản cũ hơn không chạy `setup`; các unit launcher mà `setup`
đã cài vẫn ở lại và vô hại.

### Chuyển sang Phase 2

`webkit-runner setup --catalog-launcher` chuyển một máy sang mô hình launcher mà không cần trường nào trong `runner.json`
(`docs/architecture/runner-privilege.md` 3.1, 3.3). Script sau cài đặt chạy lệnh này ở mỗi lần nâng cấp
(`--no-restart`, xem "Sổ tay drain và nâng cấp") trên bảy bản phân phối đã qua cổng độ trễ Q11, và
người vận hành chạy tay được trên bất kỳ máy nào.

1. Nó chạy mọi kiểm tra của `--check` và in ra. **Nếu một kiểm tra trượt, nó không đổi gì** và thoát khác 0:
   runner giữ `CAP_SETUID CAP_SETGID CAP_KILL` và mô hình catalog hiện có.
2. Nó cài `/etc/systemd/system/webkit-runner.service.d/10-catalog-launcher.conf`, trong đó
   `CapabilityBoundingSet=` (và `AmbientCapabilities=`) rỗng lấy hết capability của runner, rồi chạy
   `systemctl daemon-reload`.
3. Nó đọc `CapabilityBoundingSet=` hiệu lực của `webkit-runner.service`. Nếu vẫn còn `CAP_SETUID` (một drop-in
   xếp sau thêm lại) hoặc không đọc được (giá trị không nêu capability nào được coi là còn giữ), nó gỡ
   drop-in, nạp lại và báo lỗi.
4. Nó chỉ khởi động lại runner qua cách dò drain của script sau cài đặt: `drain --wait --timeout 0`, rồi
   `systemctl try-restart webkit-runner` khi không có gì đang chạy. Khi có attempt đang chạy, nó không khởi động lại gì, giữ
   drop-in (runner nhận ở lần khởi động kế tiếp), in các lệnh drain và thoát 4. Runner đang dừng không được khởi động. `--no-restart` dừng sau bước 3 và để việc khởi động lại cho bên gọi.
   Sau khi khởi động lại, nó đọc `CapEff` của process chính mới: chỉ báo "restarted with the new capability set"
   khi khớp, và cảnh báo nếu không.

**Giữa lúc chuyển và lúc khởi động lại** (mã thoát 4, hoặc `--no-restart`), runner cũ tiếp tục chạy trong process với
các capability của nó, nhưng drop-in đã được cài, nên launcher từ chối các lần bắt đầu catalog root của runner đó (
kiểu cũ, trong đó runner nêu tên file thực thi) với `config_refused`: các attempt ấy được báo `policy_denied` (attempt Central đã bắt đầu kết thúc `failed`) tới khi
khởi động lại. Mục catalog không root (chạy trong process) và script không bị ảnh hưởng. Hãy sớm drain và khởi động lại, hoặc
tạm dừng các job catalog root của máy trước.

Chạy lại lệnh không gây thay đổi thừa: drop-in giống hệt không bị ghi lại, systemd chỉ được nạp lại khi có thay đổi hoặc
`NeedDaemonReload` báo cần, và runner đang chạy đã không còn `CAP_SETUID` thì không bị khởi động lại. Chạy lần nữa
sau mã thoát 4 sẽ làm nốt việc khởi động lại.

Lúc khởi động, runner xác định mô hình catalog theo thứ tự: `execution.catalog_exec` nếu có đặt; nếu không thì `launcher`
khi tập hiệu lực của process không có `CAP_SETUID`; còn lại là `in_process`. Nó ghi log kết quả (`catalog model:
launcher (...)`). Với `catalog_exec: "in_process"` mà không có `CAP_SETUID`, nó từ chối khởi động với **mã thoát 8**,
mã mà unit liệt kê trong `RestartPreventExitStatus=` (khởi động lại vẫn nhận đúng tập capability đó); thông báo nêu
nguyên nhân và cách gỡ (bỏ trường này, hoặc hoàn tác việc chuyển; hoặc, trong trường hợp systemd 255 bên dưới, bỏ `User=`/`Group=`
khỏi unit). `webkit-runner setup` thường cũng lỗi với cùng các tổ hợp đó (drop-in, hoặc `User=` trên unit runner,
kèm ghim `in_process`), nên script sau cài đặt không bao giờ khởi động lại runner vào lỗi từ chối đó.

**Unit có `User=` trên systemd 255** (xem "Ghi chú về systemd 255" bên dưới) khởi động runner không có `CAP_SETUID` trong
tập hiệu lực, dù tập bounding vẫn còn. Khi đó catalog không chạy trong process được, nên runner
không đặt `catalog_exec` cũng chọn mô hình launcher ở đó, nhưng ghi log ở mỗi lần khởi động:
`WARNING: ... the unit sets User= with NoNewPrivileges and a seccomp filter; systemd 255 drops CAP_SETUID; remove User=/Group= from webkit-runner.service ...; running the catalog through the launcher meanwhile`. Cách sửa nằm trong ghi chú đó.

Sau khi chuyển, không còn cần `catalog-concurrency.conf`. Launcher cũng từ chối kiểu bắt đầu catalog cũ, trong đó
runner nêu tên file thực thi (`config_refused`), trên máy như vậy: khi drop-in còn đó, hoặc khi
process runner gửi yêu cầu không có `CAP_SETUID` (hoặc không kiểm được một trong hai), chứ không chỉ khi `runner.json` đặt
`catalog_exec: "launcher"`.

**Quay lui** việc chuyển (trong bản Phase 3, `--undo` **bị từ chối** với runner có mục catalog ngoài
container, trừ khi chạy với `--no-restart` hoặc `runner.json` ghim `"launcher"`: lần khởi động lại sẽ chạy `in_process`, thứ
bản đó từ chối với mã thoát 8; hãy dùng thứ tự hạ cấp bên dưới): `webkit-runner setup --catalog-launcher --undo` gỡ drop-in, nạp lại systemd và
khởi động lại runner qua cùng cách dò drain (chạy lại được; nó không chạy kiểm tra nào, nên dùng được dù máy đang
ở trạng thái gì). Nó cảnh báo khi một drop-in khác vẫn làm rỗng tập bounding, và khi `runner.json` đặt `catalog_exec:
"launcher"` (runner khi đó giữ mô hình launcher). Để hạ cấp về bản trước khi có việc chuyển, thứ tự là
(`docs/architecture/runner-privilege.md` 3.3, "Rollback"):

1. drain: `webkit-runner drain --wait --config /etc/webkit-runner/runner.json`;
2. đưa `runner.json` về các trường mà bản cũ biết (bỏ `catalog_exec` và `read_write_paths` của mọi
   mục), nếu đã thêm các trường của Phase 1;
3. `webkit-runner setup --catalog-launcher --undo --no-restart` (bằng file thực thi đang được cài);
4. xoá `/etc/systemd/system/webkit-runner.service.d/05-record-container.conf` và chạy `systemctl daemon-reload` (drop-in
   đánh dấu container của bản Phase 3; file thực thi cũ lỗi vì không biết cờ `--record-container`, chỉ thêm nhiễu
   vào journal nhờ tiền tố `-`, nhưng file này không nên tồn tại lâu hơn bản phát hành của nó; `/etc/webkit-runner/container` vô hại và cũng xoá được);
5. cài file thực thi cũ;
6. `systemctl try-restart cronhub-task-launcher.service`, rồi `systemctl start webkit-runner`.

Khi không hạ cấp, `--undo` khôi phục các capability, nhưng **không bền**: lần nâng cấp gói kế tiếp lại chuyển máy
trừ khi `runner.json` ghim `"execution": { "catalog_exec": "in_process" }`. Ghim cần bản biết
`execution.catalog_exec` (Phase 1, bản có `launcher/2`; bộ giải mã cấu hình từ chối trường lạ, nên
runner và launcher cũ hơn từ chối `runner.json` có ghim). Trên máy còn chạy bản cũ hơn, thêm ghim ngay trước khi cài gói mới, hoặc nâng cấp trước, rồi chạy `--undo` và thêm ghim. Đường dẫn ghi được mà các mục cần khi chạy trong process thì đưa về
phần ghi đè `ReadWritePaths=` của `webkit-runner.service`.

### Phase 3: runner chạy bằng người dùng `webkit-runner`

`webkit-runner setup --runner-user` cho runner chạy bằng người dùng hệ thống không đặc quyền `webkit-runner`, không có capability
(`docs/architecture/runner-privilege.md` 2.3, 3.5). Trên bản build trước Phase 3, việc này phải tự bật bằng tay; **bản
Phase 3 (sub-PR 3D) chạy nó từ `postinst`** (xem "Nâng cấp lên Phase 3" bên dưới). Bản đó chưa được phát hành
(chủ dự án bỏ cổng OQ2 ngày 2026-12-25; chỉ phát hành khi chủ dự án quyết định).

#### Nâng cấp lên Phase 3 (bản có bước trong `postinst`)

1. **Server trước runner.** Triển khai và duyệt bản server (plugin) trước, rồi mới nâng cấp runner.
2. Mọi runner phải đã ở Phase 2 (drop-in `10-catalog-launcher.conf`; `catalog_launcher/1` trong trang đội máy). Máy
   có mục catalog mà vẫn `in_process` (máy Phase 1, có ghim trong `runner.json`, bản phân phối ngoài danh sách) làm `setup` thường
   thoát 9 (sau khi cài các unit launcher): gói khi đó thử chuyển sang Phase 2, và nếu máy không chuyển được thì
   in lý do rồi dừng trước mọi lần khởi động lại, nên runner cũ vẫn chạy. Hãy sửa trước: bỏ `catalog_exec` hoặc đặt
   `"launcher"` rồi chạy `webkit-runner setup --catalog-launcher` (các unit launcher đã được cài; xem "Máy sẽ rơi vào mô hình chạy trong process"). Runner giữ `in_process` dưới systemd từ chối
   khởi động với mã thoát 8 (có trong `RestartPreventExitStatus=`). Chỉ container giữ `in_process`: image và system container (theo cách `setup` nhận ra: `/run/systemd/container`, `/.dockerenv`, môi trường của PID 1; chủ dự án quyết định ngày 2026-12-25).
   Runner không có mục catalog không bị ảnh hưởng. Nhận biết container: `setup` thường ghi kết luận vào
   `/etc/webkit-runner/container` (thuộc root, 0644; loại container và `/etc/machine-id`; bị xoá trên máy không phải
   container) và cài drop-in `webkit-runner.service.d/05-record-container.conf`, có `ExecStartPre=-+... setup
   --record-container` làm mới file đó bằng root ở mỗi lần runner khởi động. Nhờ vậy container được nhân bản hoặc dựng lại từ mẫu không cần bước tay nào
   (làm mới lỗi không bao giờ chặn khởi động; dấu cũ của máy khác bị bỏ qua). Runner chỉ tin file đó (và
   `/.dockerenv` với image). `postinst` quyết định "là container" từ chính dấu mà `setup` vừa ghi
   (không từ `systemd-detect-virt`), nên gói, `setup` và runner luôn thống nhất.
3. Cài gói. Sau khi chuyển Phase 2, `postinst` tạo nhóm và người dùng `webkit-runner` nếu thiếu (uid
   hệ thống, không shell đăng nhập, không home, không nhóm khác; tài khoản trùng tên có sẵn chỉ được dùng nếu `setup --runner-user`
   thấy đó là tài khoản hệ thống thường, đã khoá) và chạy `webkit-runner setup --runner-user --no-restart`, rồi khởi động lại
   runner một lần qua dò drain. Việc này làm trong một lần chạy riêng: máy vừa được cài drop-in Phase 2 trong lần chạy này
   nhận Phase 3 ở lần nâng cấp kế tiếp. Nó in "runner-user flip skipped" kèm lý do khi drop-in Phase 2
   chưa có hoặc vừa mới cài, hoặc khi máy không thuộc bản phân phối nào của lab, có systemd cũ hơn 239, là container (theo dấu), không có
   mục catalog mà ghim `in_process`, hoặc **người vận hành đã quay lui Phase 3** (dấu
   `/etc/webkit-runner/runner-user.disabled`, bên dưới); máy khi đó ở lại Phase 2. Máy sẽ vẫn `in_process` mà có mục
   catalog (setup thoát 9, rồi không chuyển được Phase 2) làm việc cài dừng sau bước 3: `postinst` thoát 1 trước mọi lần khởi động lại và
   không có gì được khởi động lại. Nếu tạo người dùng lỗi, thông báo nêu công cụ và mã thoát của nó (`useradd failed with exit status N`). Chuyển lỗi không làm việc cài lỗi ("runner-user flip did not happen"); hãy sửa nguyên nhân, kiểm
   bằng `webkit-runner setup --runner-user --check`, và chạy bước chuyển bằng tay. Vì `postinst` tự khởi động lại runner
   (`--no-restart`), nó cũng làm phần việc mà bước kiểm tra sau khởi động lại của `setup` sẽ làm: kiểm tra tiến trình đang chạy
   (uid của `webkit-runner`, `CapEff` 0, không có nhóm phụ) và nếu sai thì dừng runner và thoát 1.
   **Máy mới (ngoại lệ của "mỗi bản một phase").** Trình cài một dòng (`runner-oneline-install.md` 6.1) ghi
   `/etc/webkit-runner/fresh-install` (thuộc root, 0644, nội dung là `/etc/machine-id`) chỉ trên máy chưa từng cài. `postinst`
   chấp nhận dấu này một lần rồi đi thẳng tới Phase 3 ngay trong lần chạy đó. Nó từ chối dấu, kèm thông báo ("the fresh-host marker
   ... is ignored"), và quay về mỗi bản một phase, khi dấu là liên kết hoặc không phải file của root mà chỉ root ghi được, khi
   machine id không phải của máy này, khi đã có credential hoặc thư mục `attempts/` trong thư mục state, hoặc khi unit đã được
   enable hoặc đang chạy. Mỗi lần chạy đều xoá dấu. Việc bỏ qua với container, `runner-user.disabled` và mọi kiểm tra khác vẫn
   áp dụng. Trên máy như vậy unit chưa chạy, nên `postinst` không khởi động lại và không kiểm tra tiến trình; lần khởi động đầu
   tiên, sau khi đăng ký, đã là khởi động ở Phase 3, và `install.sh` kiểm tra tiến trình sau đó (uid, `CapEff`, `Groups`). Một lần
   chạy `postinst` bị lỗi cũng tiêu thụ dấu, nên `dpkg --configure -a` về sau quay về mỗi bản một phase; hoàn tất bằng tay với
   `webkit-runner setup --runner-user --config /etc/webkit-runner/runner.json` (sau `setup --catalog-launcher` nếu thiếu drop-in
   Phase 2). Unit bị mask cũng không được coi là mới.
4. Khi có attempt đang chạy, drop-in được cài và runner không bị khởi động lại; hãy drain và khởi động lại nó như trong
   ghi chú Phase 2. Kiểm kết quả bằng dòng P13 của sổ tay chạy thử.
5. **Quay lui:** `webkit-runner setup --runner-user --undo` (drain, `migrate-state --to-root`, gỡ drop-in, file
   tmpfiles, drop-in nhóm của launcher và biến thể socket, khởi động runner bằng root). Người dùng được giữ lại.
   **Việc quay lui có hiệu lực bền:** `--undo` để lại dấu `/etc/webkit-runner/runner-user.disabled` (thuộc root, 0644), và
   `postinst` bỏ qua bước chuyển Phase 3 khi dấu còn đó ("the operator rolled Phase 3 back"), nên nâng cấp gói không chuyển
   máy trở lại. Chạy rõ `webkit-runner setup --runner-user` (không phải `--check`) sẽ xoá dấu và chuyển máy lần nữa;
   `--check` chỉ nhắc tới dấu. postinst đọc dấu này như dấu container (file thường, không phải liên kết, thuộc root, người khác không ghi được); bất cứ gì khác ở
   đường dẫn đó được báo ("IGNORED") và không giữ Phase 3 lại. Để về dưới Phase 3
   nữa, sau đó chạy thêm `webkit-runner setup --catalog-launcher --undo` (bị từ chối khi drop-in Phase 3 còn đó), rồi
   theo phần quay lui của Phase 2. Khi hạ cấp, cũng xoá `/etc/systemd/system/webkit-runner.service.d/05-record-container.conf`
   và chạy `systemctl daemon-reload` (`--undo` để lại file này: nó thuộc `setup` thường, không thuộc bước chuyển Phase 3).

Điều kiện trước: đã chuyển Phase 2 (bắt buộc mô hình launcher), và bạn đã tự tạo người dùng (setup không bao giờ
tạo): `useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin webkit-runner`.
Đừng bao giờ thêm người dùng này vào nhóm khác (`docker`, `libvirt`, `lxd`, `adm`, `sudo`, `systemd-journal`...).

**`/proc` và `hidepid`.** Runner nhận ra các tiến trình hỗ trợ task qua `/proc/<pid>`, và launcher nhận ra runner
theo cùng cách. Ở Phase 3, cách được hỗ trợ để dùng `hidepid` là **ngoại lệ `gid=`**: mount `/proc` với
`hidepid=2,gid=<ID nhóm webkit-runner>`. Runner ở trong nhóm đó (nhóm chính của nó), và `setup --runner-user` cài
drop-in của launcher `cronhub-task-launcher.service.d/20-runner-group.conf` (`SupplementaryGroups=webkit-runner`, gỡ bởi
`--undo`), nên launcher cũng ở trong nhóm; thiếu nó, launcher không đọc được `/proc/<runner pid>/cgroup` và sẽ từ chối mọi
kết nối với `peer_refused` (lab VM Phase 3, F1). Drop-in này không nằm trong unit gốc vì trước Phase 3 nhóm chưa
tồn tại. Runner có `/proc` được mount với `hidepid` mà **không** có ngoại lệ cho nhóm của nó thì lỗi rõ ràng: nó ghi log `proc_hidepid: ...`,
vẫn chạy (thấy được heartbeat và sự cố) nhưng giữ lại catalog và script, và `setup --runner-user --check` trượt
(`[FAIL] /proc`). Điều quyết định là `/proc` mà **các unit nhìn thấy**, không phải shell của người vận hành: `ProtectKernelTunables=yes` và
`ProtectControlGroups=yes` cho cả hai unit một procfs riêng, không có `hidepid=` của máy, trên systemd 247 trở lên với
kernel 5.8 trở lên (đã thấy trên Rocky 9 và Ubuntu 22.04: `hidepid=2` trơn trên máy không tới được chúng), còn trên kernel
cũ hơn 5.8 (đã thấy trên Rocky 8, kernel 4.18, và Ubuntu 20.04 với kernel GA 5.4; kernel HWE mới hơn) chúng thấy mount của
máy và cần `gid=`. Góc nhìn của máy là bảng mount của PID 1 (`/proc/1/mountinfo`, namespace mà unit xuất phát; chỉ dùng của shell
khi không đọc được nó). Phép kiểm đọc
`/proc/$(systemctl show -p MainPID --value webkit-runner)/mountinfo` khi runner đang chạy file thực thi của nó (không phải tiến trình hỗ trợ của systemd
trong những khoảnh khắc đầu sau khi khởi động, lúc `/proc` chưa phải của unit), với nhóm của runner bất kể process đang chạy
là gì, và đọc của launcher theo cùng cách (với root và nhóm `webkit-runner`) khi nó chạy. Đọc thấy bị che thì trượt. Đọc thấy
không bị che chỉ tự quyết định khi `/proc` của máy không có `hidepid` và unit không đặt `ProtectProc=` hay
`ProcSubset=`; nếu không, phép thử với thiết lập hiện tại của unit cũng phải qua (drop-in như `ProtectKernelTunables=no`
thêm sau khi khởi động mà chỉ `daemon-reload` thì tới lần khởi động lại của việc chuyển mới thể hiện trong process). Khi runner
không chạy và máy có `hidepid`, riêng phép thử quyết định: `systemd-run --wait --pipe --collect
--uid=webkit-runner --gid=webkit-runner -p ...` với các giá trị hiệu lực của unit runner cho `ProtectKernelTunables=`,
`ProtectControlGroups=`, `ProtectProc=`, `ProcSubset=` và `MountAPIVFS=`, chạy `<file thực thi của unit> probe-proc`, lệnh này phải
đọc được `/proc/1/status` và `/proc/1/cgroup`. Phép thử không chạy được thì kiểm tra trượt (sửa rồi kiểm lại, hoặc dùng
`gid=`). Không có systemd thì bảng mount của máy quyết định, như trước. Dòng kết quả nói rõ đã đo góc nhìn nào. Nếu launcher vẫn từ chối runner, runner ghi log `launcher_peer_refused: ...` một lần cho mỗi chuỗi lỗi, kèm
gợi ý này; journal của launcher có chi tiết. Áp dụng thay đổi `gid=` bằng `systemctl restart cronhub-task-launcher.service webkit-runner.service`.

    webkit-runner setup --runner-user --check      # chỉ báo cáo: PASS hoặc FAIL cho từng kiểm tra, không đổi gì
    webkit-runner setup --runner-user [--no-restart]

1. **Kiểm tra (chạy tất cả, trượt một là không ghi gì):** người dùng tồn tại, không phải uid 0, có nhóm riêng và không có
   nhóm đặc quyền; drop-in Phase 2 đã cài và có hiệu lực; unit launcher khớp; `runner.json` không ghim
   `in_process`; không có phần ghi đè `ReadWritePaths=` nào ngoài `-/run/webkit-runner` do drop-in Phase 3 đặt; không mục
   catalog hay tài khoản nào dùng danh tính dành riêng; thư mục trạng thái thuộc runner và không có gì lạ bên trong, được kiểm bằng cách
   duyệt descriptor, không bao giờ đi theo hay mở thứ runner đã cài vào (hoặc là thư mục mặc định khi
   `StateDirectory=` hiệu lực là `webkit-runner`, khi đó systemd giao nó ở lần khởi động kế tiếp; mọi thư mục khác thuộc root cần
   `migrate-state --to-user` trước); `/proc` không bị che trong namespace của runner và launcher (xem "`/proc` và `hidepid`"); và một **phép thử chạy bằng người dùng runner** đọc được `runner.json`, file CA và mọi file thực thi
   catalog (đọc bằng root sẽ qua cả với file runner không mở được). Phép kiểm file thực thi chỉ **stat** file (tìm thấy, thuộc root,
   được bảo vệ, thực thi được, trong thư mục tin cậy); nó không mở file. Vì vậy file chỉ root đọc được (`0711`, `0700`) vẫn qua,
   nhưng người dùng runner không đọc được để tính digest catalog (D3): mục như vậy chạy bình thường và được công bố **không có digest**.
   Xem "Giới hạn đã biết của Phase 3".
2. Nó cài `/etc/tmpfiles.d/webkit-runner.conf`, chạy `systemd-tmpfiles --create` và xác minh
   `/run/webkit-runner` là `2750`, thuộc `webkit-runner`, nhóm `root`.
3. Nó cài biến thể socket launcher cho nhóm runner (`SocketGroup=webkit-runner`, `SocketMode=0660`) và
   khởi động lại socket, trước khi đổi runner, để runner root đang drain vẫn có launcher. Nó cũng cài drop-in của launcher
   `cronhub-task-launcher.service.d/20-runner-group.conf` (`SupplementaryGroups=webkit-runner`, xem "`/proc` và `hidepid`") và
   khởi động lại launcher nếu đang chạy (launcher không giữ lượt nào).
4. Nó cài `webkit-runner.service.d/20-runner-user.conf` (`User=`, `Group=`, `CapabilityBoundingSet=` và
   `AmbientCapabilities=` rỗng, `RuntimeDirectory=` đặt lại, `ReadWritePaths=-/run/webkit-runner`; không có `ProtectProc=`), nạp lại
   systemd và xác minh unit hiệu lực (User, Group, tập bounding rỗng, `RuntimeDirectory=` và `SupplementaryGroups=`,
   thư mục runtime trong `ReadWritePaths=`). Nếu có gì lỗi ở bước 2 tới 4, mọi thứ lần chạy này đã ghi được thu lại (
   drop-in, biến thể socket kèm khởi động lại socket, file tmpfiles, chủ sở hữu và mode của `/run/webkit-runner`).
5. Nó chỉ khởi động lại runner qua dò drain (thoát 4 khi có attempt đang chạy), rồi
   đọc process chính mới: chỉ thành công khi đúng uid của runner, `CapEff` rỗng và không có nhóm phụ nào
   ngoài nhóm chính của runner (`Groups:` rỗng, hoặc chỉ có gid `webkit-runner` do `initgroups` thêm; nhóm
   khác, kể cả từ NSS, là lỗi), và **nếu không thì thoát khác 0**. Nhóm thêm cho launcher là của launcher: unit của
   runner vẫn có `SupplementaryGroups=` rỗng. Nó xoá dấu `runner-user.disabled` khi drop-in đã được cài.
   `--no-restart` dừng sau bước 4.
   `webkit-runner setup` thường giữ socket cho nhóm runner khi drop-in còn đó, nên nâng cấp không đảo ngược nó.

Chạy lại lệnh không gây thay đổi thừa. Trên systemd 255, `User=` cùng `NoNewPrivileges=yes` và seccomp làm mất `CAP_SETUID`; ở đây điều đó
không quan trọng vì runner không giữ capability nào.

`webkit-runner migrate-state --to-user|--to-root [--config PATH]` giao thư mục trạng thái cho người dùng runner hoặc trả về
root. Đây là process root duy nhất ghi vào cây thư mục do runner sở hữu, nên nó từ chối trừ khi unit runner
không hoạt động, không có process nào của uid runner (hoặc của chủ thư mục khi người dùng không còn) và `runner.lock` đang trống (nó giữ khoá trong suốt lần chạy); thư mục trên cùng phải là 0700 và thuộc root hoặc runner; nó duyệt bằng `openat(O_NOFOLLOW)` và từ chối
symlink, FIFO, socket, thiết bị, file có hard link, file setuid hoặc setgid và mục nằm trên hệ thống file khác (từ chối thì không đổi gì). Mục cho nhóm hay người khác ghi và ACL POSIX
(`system.posix_acl_access`, `system.posix_acl_default`) được **sửa, không từ chối**: lượt kiểm ghi nhận chúng và lượt thứ hai, khi đang giữ khoá và không có process nào của uid runner, khoá chặt từng thư mục (chủ sở hữu, `fchmod` về 0700/0600, gỡ ACL qua `/proc/self/fd/N`) trước khi liệt kê nó. Nhờ vậy người vận hành không bao giờ phải chạy `chmod -R go-w` hay `setfacl -bR` trên cây thư mục do runner sở hữu. Mỗi chỗ sửa được in ra (`repaired PATH: chmod 0666 -> 0600 ...`, `repaired PATH: removed the POSIX ACL (...)`) và đếm trong dòng tổng kết. `setup --runner-user` và `--check` chạy khi runner có thể đang chạy, nên phép kiểm thư mục trạng thái của chúng vẫn **từ chối** các mục như vậy và bảo: dừng runner, rồi chạy `migrate-state --to-user`. Lệnh
đặt thư mục về 0700 và file về 0600, in từng thay đổi, và chạy lại không đổi gì thêm. Nó cũng dùng được cho thư mục mặc định, như một
công cụ sửa chữa.

**Quay lui:** `webkit-runner setup --runner-user --undo` drain, dừng runner, chạy `migrate-state --to-root`, ghi dấu
`/etc/webkit-runner/runner-user.disabled` (để nâng cấp gói không chuyển máy trở lại), gỡ
drop-in, drop-in nhóm của launcher, file tmpfiles và biến thể socket (ghi lại socket 0600 chỉ cho root), nạp lại và khởi động runner
bằng root. Khi có attempt đang chạy, nó không đổi gì và thoát 4. Với `--no-restart`, runner đang chạy được để yên, và socket cho nhóm cũng vậy (khởi động lại với bản chỉ cho root sẽ cắt nó ra): dừng runner, chạy `migrate-state --to-root`, chạy `webkit-runner setup` (lệnh này cũng gỡ drop-in nhóm của launcher) và khởi động lại socket, rồi khởi động runner. `setup --catalog-launcher --undo` **bị từ chối** khi drop-in Phase 3 còn đó
(runner không root không chạy catalog trong process được): hoàn tác Phase 3 trước.

#### Giới hạn đã biết của Phase 3

* **Chạy lại script.** `apt --reinstall webkit-runner` hoặc `dpkg --configure -a` chạy lại `postinst` trong cùng một bản. Máy
  đã có drop-in Phase 2 (từ lần chạy trước, hoặc từ lần chạy lỗi giữa chừng) khi đó nhận Phase 3 **ngay trong lần chạy ấy**: quy tắc
  "mỗi bản một phase" chỉ đúng với lần chạy cài drop-in Phase 2. Đặt sẵn dấu `runner-user.disabled`
  (hoặc ghim `catalog_exec` là `"in_process"` trước bản Phase 2) để ngăn việc này.
* **Digest catalog (D3) với file thực thi chỉ root đọc được.** Người dùng runner tính digest bằng cách đọc file thực thi. File
  chỉ root đọc được (mode `0711` hoặc `0700`) vẫn chạy, nhưng **không có digest** ở Phase 3, nên các tín hiệu `root_new_digest` và
  đổi digest của server không bao phủ nó; kiểm tra Phase 3 không cảnh báo điều này (nó chỉ stat file). Cho mọi người đọc file thực thi
  (`0755`, thuộc root, người khác không ghi được) để giữ digest.
* **Thư mục làm việc của root nằm dưới thư mục cha chỉ dành cho root.** `allow_root.working_dir` tuỳ chỉnh, hoặc `working_dir` của mục catalog
  root, có thư mục cha là `0700` và chỉ dành cho root thì người dùng runner không kiểm được: các kiểm tra trên máy của runner báo
  sai `root_dir_refused` (script) hoặc `config_refused` (mục catalog) ở Phase 3, dù launcher (root) dùng được thư mục đó.
  `setup --runner-user --check` không xem các đường dẫn này. Đặt các thư mục đó dưới thư mục cha mà mọi người đi qua được (`0755`), hoặc để máy đó
  ở lại Phase 2.

### Kill switch

Tạo `/etc/webkit-runner/deny-scripts` hoặc `/etc/webkit-runner/deny-root` (nội dung, chủ sở hữu, mode bất kỳ; file
không kiểm được coi như có mặt). Trong vòng hai giây, không cần mạng: các script đang chạy (hoặc task root) bị
kill và báo `failed` với lý do `kill_switch`, không gì thuộc loại đó bắt đầu được (`policy_denied`, lý do
`kill_switch`), heartbeat báo `managed_scripts: false` hoặc `root: false`, và launcher cũng từ chối các lần bắt đầu
như vậy. Xoá file để bật lại. Bỏ `allow_root` khỏi `runner.json` cần khởi động lại runner (launcher thấy
ngay lập tức).

Kill switch chặn việc mới và kill các unit đang chạy; nó không khống chế được một script root đã chạy. Trong
tối đa hai giây trước khi bị kill, script đó có toàn quyền root và có thể cài thứ tồn tại lâu dài (một unit, một mục cron, một
file thực thi bị sửa) mà kill switch không gỡ được. Dùng `allow_root.job_ids` và luồng phê duyệt để script root không tin cậy
không bắt đầu được.

Script gửi được tín hiệu cho tiến trình hỗ trợ của chính nó (chúng chạy cùng tài khoản sau khi tiến trình này hạ danh tính). Việc đó chỉ kết thúc
attempt của nó là `failed`, `killed` hoặc `unknown`; nó không bao giờ báo được một thành công không có thật.

### Máy được hỗ trợ

systemd 239 trở lên. Đã chứng minh trong container trên Ubuntu 20.04/22.04/24.04, Debian 11/12 và Rocky 8/9 với cgroup v2
(`docs/lab/r3r4-lab-2026-12-24.md`); máy cgroup v1 hoặc hybrid (mặc định của Rocky 8, mặc định của Ubuntu 20.04) và SELinux
enforcing còn cần chứng minh trên VM. Máy không có systemd (container) chỉ chạy task catalog.

### Ghi chú về systemd 255 (Ubuntu 24.04)

Các unit đi kèm không được đặt `User=` hay `Group=` (`webkit-runner.service`, `cronhub-task-launcher.service`). Trên systemd 255
(Ubuntu 24.04), `User=`, kể cả `User=root`, cùng `NoNewPrivileges=yes` và bất kỳ thiết lập nào dựa trên seccomp làm mất `CAP_SETUID`
khỏi tập permitted của runner, và việc hạ uid cho catalog lỗi với `setresuid failed: Operation not permitted`. Dịch vụ
hệ thống vốn chạy bằng root mà không cần dòng này. Nếu bạn giữ bản unit hoặc drop-in riêng, đừng thêm `User=`. Kiểm runner đang
chạy (bit 7, `CAP_SETUID`, phải được đặt; `...e0` với tập bounding đi kèm):

```sh
grep CapPrm /proc/$(systemctl show -p MainPID --value webkit-runner)/status
```

Trên máy đã chuyển sang Phase 2 (có drop-in `10-catalog-launcher.conf`), `CapPrm` và `CapEff` bằng 0 là đúng thiết kế: phép kiểm trên dành cho máy ở lại `in_process`; với máy đã chuyển, xem kiểm tra P11 trong sổ tay chạy thử.

Máy có unit cũ: điều quan trọng là unit runner, và không bước sau cài đặt nào thay nó (nó được cài bằng tay hoặc bằng công cụ quản lý cấu hình của bạn dưới `/etc/systemd/system/`). Thay `/etc/systemd/system/webkit-runner.service` bằng bản của lần phát hành này, chạy `systemctl daemon-reload`, rồi khởi động lại runner qua drain (Sổ tay drain và nâng cấp). Các unit launcher được `webkit-runner setup --config /etc/webkit-runner/runner.json` ghi lại, và script sau cài đặt của gói chạy lệnh này; `webkit-runner setup --catalog-launcher --check` báo unit launcher nào khác với bản này. Sau đó kiểm `CapPrm` như trên. `setup` thường cũng cảnh báo khi unit runner đặt `User=`.

### Giới hạn đã biết trên cgroup v1 và kernel cũ

* **Giới hạn bộ nhớ và swap.** Swap mặc định được phép trên mọi máy (chủ dự án quyết định ngày 2026-12-24): task vượt
  `MemoryMax=` bị đẩy ra swap trước khi bị kill, nên giới hạn này chặn bộ nhớ thường trú. Trên máy cgroup v1 và hybrid
  (Rocky 8, Ubuntu 20.04), `MemoryLimit=` được đặt kèm và vốn chưa bao giờ giới hạn swap (lab VM 2026-12-24: cấp phát 300 MiB
  dưới giới hạn 64M vẫn sống khi bật swap); launcher không ghi `memory.memsw.limit_in_bytes`. Để
  giới hạn thành cứng trên một máy, tắt swap (`swapoff -a`, và bỏ nó khỏi `/etc/fstab`) hoặc đặt mức thấp hơn; runner không báo điều này cho trung tâm (năng lực và profile của heartbeat được
  server kiểm, nên thêm trường mới là một thay đổi API).
* **PID bị dùng lại trên kernel không có `SO_PEERPIDFD`** (trước Linux 6.5: mọi máy được hỗ trợ trừ Ubuntu 24.04, tức
  RHEL, Rocky và Alma 8 và 9, Ubuntu 20.04 và 22.04, Debian 11 và 12). Cgroup của phía bên kia được đọc hai lần thay vì
  qua pidfd, nên còn một khoảng hở nhỏ; xem T26 trong `docs/architecture/managed-scripts.md`. Kernel 6.5 trở
  lên đóng khoảng hở này.
* **Kiểm lại trạng thái trên các kernel đó.** Tiến trình hỗ trợ task ở lại một lúc sau trạng thái cuối để lần đọc
  cgroup thứ hai của runner thấy nó trong unit của nó. Điều này mới chỉ có unit test bao phủ; chưa kiểm lại trên kernel
  4.18 thật (đang chờ kiểm trên VM).
