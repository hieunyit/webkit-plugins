# CronHub đợt thử: hướng dẫn trực (một trang)

[English](oncall.md) · **Tiếng Việt**

Dành cho người bị gọi lúc đêm mà không biết CronHub. Chi tiết đầy đủ: [sổ tay chạy thử](ch15-pilot-runbook.vi.md).
**Trước đợt thử, phải điền mọi chỗ `____` bên dưới.**

## 1. 5 phút đầu tiên

1. **Webkit đang chạy:** mở **Tổng quan** (Home) của CronHub (`/cronhub/dashboard`). Trang phải tải được. Nếu Webkit trả `503 plugin_unavailable` với `reason=concurrency`, xem dòng 7.
2. **Plugin đang hoạt động:** Admin > Plugins: CronHub đã được duyệt, không ở `pending_approval`.
3. **Sự cố nghiêm trọng:** **Sự cố** (Incidents), lọc mức độ **Nghiêm trọng** (`critical`), trạng thái **Đang mở** (`open`) hoặc **Đã xác nhận** (`acknowledged`).
4. **Lượt chạy đang bắt đầu:** **Lần thực thi** (Executions). Lượt theo lịch được nhận ngay trong phút của nó (D2 từ 99.5 % trở lên, Phụ lục A Q1).
5. **Cơ sở dữ liệu:** CPU DB (R3) dưới 79 %; từ 85 % trở lên, dừng triển khai ngay (dòng 7). R3 là trung bình 10 phút của mọi
   tiến trình postgres, tính theo % của **một** lõi (máy N lõi: chia N để so với dashboard của máy). Dashboard: ____

## 2. Làm gì trước

| Bạn thấy gì | Ý nghĩa | Làm điều này trước | Đừng | Chi tiết |
|---|---|---|---|---|
| `tick_missed` (cảnh báo), D2 dưới 99.5 % | Lượt theo lịch không được nhận trong phút của nó: dispatch trễ, lệch đồng hồ, hoặc runner đã dừng | Kiểm đồng hồ: độ lệch NTP dưới 100 ms trên server ứng dụng và DB | Đừng chạy lại các phút đã lỡ (không chạy bù) | [Kịch bản 1](ch15-pilot-runbook.vi.md#kịch-bản-1-task-theo-lịch-bị-missed-tick_missed-d2-giảm) |
| Plugin `pending_approval`, runner bị từ chối | Một lần triển khai đã đổi hash phê duyệt và CronHub bị tắt | Một super admin duyệt lại CronHub trong Admin > Plugins, ngay bây giờ | Đừng chờ: attempt mà sau 120 s vẫn chưa được duyệt sẽ kết thúc `unknown` | [Kịch bản 2](ch15-pilot-runbook.vi.md#kịch-bản-2-cronhub-ở-pending_approval-sau-khi-triển-khai) |
| `attempt_unknown` (nghiêm trọng) | Runner mất một attempt; runner đó bị chặn và không nhận việc gì | Đọc `attempts/` trong `<state_dir>` (`/var/lib/webkit-runner`) và `sudo journalctl -u webkit-runner -u cronhub-task-launcher --since -1h` | Đừng đối soát khi chưa có bằng chứng đó | [Kịch bản 3](ch15-pilot-runbook.vi.md#kịch-bản-3-attempt_unknown-một-runner-bị-chặn) |
| `runner_launcher_unavailable` (cảnh báo) | Việc script và root trên runner đó bị rút lại; trên máy đã chuyển sang launcher (mặc định ở bản này), task catalog cũng vậy | `sudo systemctl restart cronhub-task-launcher.service` (không cần drain) | Đừng khởi động lại `webkit-runner` khi chưa drain | [Kịch bản 4](ch15-pilot-runbook.vi.md#kịch-bản-4-runner_launcher_unavailable) |
| `runner_root_withheld` (cảnh báo) | Runner không nhận việc root trong khi một job root nhắm tới nó | Đọc nguyên nhân nêu trong chi tiết sự cố | Đừng xoá `/etc/webkit-runner/deny-root` trước khi việc rà soát root xong | [Kịch bản 4b](ch15-pilot-runbook.vi.md#kịch-bản-4b-runner_root_withheld) |
| `root_new_digest` (nghiêm trọng, luôn được thông báo) | Một lượt chạy root dùng mã, tham số hoặc tài khoản chưa từng thấy trên runner đó | Tìm job, revision, người duyệt, `approval_kind` trong audit. Không ai xác nhận là dự kiến: ngay lập tức `sudo touch /etc/webkit-runner/deny-root` trên máy đó, thu hồi version (mục catalog: kịch bản 5), tạm dừng job, gọi đầu mối bảo mật | Đừng xác nhận hay đóng nó như việc thường lệ | [Kịch bản 5](ch15-pilot-runbook.vi.md#kịch-bản-5-root_new_digest-nghiêm-trọng) |
| CPU DB trên 79 %, hoặc `503 plugin_unavailable` `reason=concurrency`, hoặc thao tác trên giao diện lỗi | Cơ sở dữ liệu bão hoà, hoặc đã chạm trần 64 request đang xử lý của plugin | Ở 85 % CPU DB: dừng triển khai và không thêm máy | Đừng thêm máy khi CPU DB trên 79 % | [Kịch bản 6](ch15-pilot-runbook.vi.md#kịch-bản-6-db-bão-hoà-hoặc-503-r3-d5-d6) |

## 3. Dừng an toàn

- **Việc script hoặc root trên máy:** tạo `/etc/webkit-runner/deny-scripts` (script) hoặc `/etc/webkit-runner/deny-root`
  (task root), ví dụ `sudo touch /etc/webkit-runner/deny-scripts`. Trong vòng 2 s, việc đang chạy bị kill (`failed`,
  `kill_switch`) và việc mới bị từ chối. Dùng công cụ quản lý cấu hình trên mọi máy của đợt thử. Script root đang chạy
  vẫn giữ toàn quyền root tối đa 2 s. Xoá file để chạy lại.
- **Một job:** **Công việc** (Jobs) > job đó > **Tạm dừng** (Pause) (cần `cronhub:manage` và phiên nâng quyền). Các lượt
  theo lịch dừng. Lượt đã được nhận vẫn chạy tới giới hạn của nó.
- **Một version script (không hoàn tác được):** **Script** (Scripts) > script đó > dòng version > **Thu hồi phiên bản**
  (Revoke version), kèm lý do. Các attempt Central đang chạy bị kill. Runner Local đang ngoại tuyến vẫn tiếp tục chạy
  tới khi hết cửa sổ của chúng: với các máy đó, dùng file trên máy.
- **Một runner:** `sudo /usr/local/bin/webkit-runner drain --wait --config /etc/webkit-runner/runner.json`. Lệnh không có giới
  hạn thời gian (một lượt có thể chạy tới 6 giờ). Ctrl-C không huỷ drain: runner không nhận việc, thoát khi các lượt đã
  được báo cáo và ở trạng thái dừng. Chạy lại bằng `sudo systemctl start webkit-runner`. Muốn loại nó ra: sau khi drain,
  **Runner** (Runners) > thao tác của dòng > **Tắt** (Disable). Tắt thu hồi thông tin đăng nhập (chỉ **Đăng ký lại**
  (Re-enroll) mới đưa runner trở lại) và kill mọi lượt còn chạy trong khoảng 2 phút; lượt đó kết thúc `unknown`.

## 4. Không bao giờ làm

- Đừng xoá `<state_dir>/attempts/` hay `rejected/`: chúng là bằng chứng để đối soát.
- Đừng khởi động lại `webkit-runner` khi chưa drain: mọi lượt đang chạy sẽ thành `unknown`.
- Đừng gửi `SIGUSR1` cho runner cũ hơn 0.6.
- Đừng **Tắt** (Disable) hay **Đăng ký lại** (Re-enroll) một runner còn đang chạy việc: drain, dừng nó, rồi mới thao tác.
- Đừng đối soát, đóng sự cố hay xác nhận khi chưa có bằng chứng và lý do bằng văn bản.
- Đừng đối soát, thu hồi hay ghi danh lại bằng API token: các việc này cần phiên trình duyệt.
- Đừng chạy phần Down của migration, hay quay lui về 0.5.x khi đã có revision script.
- Đừng đặt `offline_max_seconds` cho workspace: Local giữ tắt trong suốt đợt thử.

## 5. Khi nào báo lên, và báo ai (điền trước đợt thử)

- Chủ đợt thử, quyết định dừng và đi tiếp hay không: ____ · kênh ____
- Super admin, duyệt lại plugin: ____ · kênh ____
- Người trực lõi Webkit, dispatch trễ sau khi ghim bản sửa G1 là lỗi quay lại: ____ · kênh ____
- Chủ cơ sở dữ liệu, CPU DB và kết nối: ____ · kênh ____
- Quản trị máy chạy runner, drain và file deny: ____ · kênh ____
- Đầu mối bảo mật, `root_new_digest` ngoài dự kiến: ____ · kênh ____

Báo lên ngay khi: có `root_new_digest` ngoài dự kiến; CPU DB từ 85 % trở lên; có bất kỳ 5xx, 401 hay 403 nào (D5 và D6
phải bằng 0); một `attempt_unknown` mở quá 15 phút; D2 dưới 99.5 %.

## 6. Cần ghi lại gì để bàn giao

- Thời điểm, loại và đối tượng của sự cố, và ai đã xác nhận (kèm lý do).
- Mọi file deny, lần tạm dừng hay thu hồi: máy, job hoặc version nào, lý do, thời điểm, và khi nào được gỡ.
- Mọi quyết định đối soát: kết quả và bằng chứng.
- Trạng thái drain của từng máy, và runner nào đã bị tắt hoặc ghi danh lại.
- Các attempt `unknown` còn mở và các sự cố nghiêm trọng đang mở (Phụ lục A, Q3 và Q4), D2 và CPU DB lúc bàn giao.
- Những gì còn đang chờ: phê duyệt, đợt triển khai đang dở.
