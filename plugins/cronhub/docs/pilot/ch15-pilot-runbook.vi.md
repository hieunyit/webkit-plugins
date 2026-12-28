# Chạy thử CronHub CH15: sổ tay vận hành

[English](ch15-pilot-runbook.md) · **Tiếng Việt**

**Trạng thái: bản nháp chờ chủ dự án duyệt.** Người đọc: người vận hành triển khai và chạy đợt thử CronHub. Ngày: 2026-12-25.
Nền: CronHub `origin/master` `96a6df1` (plugin 0.6.0, `limits.job_workers: 3`).

Các nội dung kỹ thuật lấy từ file trong repo này, có link tại chỗ. Các quyết định về đợt thử là của chủ dự án và được đánh dấu
**chủ dự án quyết định 2026-12-24/25**: trần 300 máy và poll 5 giây, việc chấp nhận R3, các đợt và vạch dừng 85 %, tắt
Local, 2 bản chạy, dùng bằng chứng Rocky cho RHEL và Alma, và các mặc định hạ tầng ở mục 2 (phê duyệt, cơ sở dữ liệu, sao lưu,
phân phối, cách đo, NTP). Việc merge Webkit PR #178 (G1) là thông tin từ người điều phối, không nằm trong repo này. Chỗ nào
không có nguồn nào nói thì ghi **cần xác nhận** và gom ở mục 10. Không có gì ở đây là số đo của chính đợt
thử: các con số là số đo lab từ [report-2026-12-25-rerun4.md](../load/report-2026-12-25-rerun4.md) và
[report-2026-12-25-recheck-c20e969.md](../load/report-2026-12-25-recheck-c20e969.md), và các cổng từ
[thresholds.md](../load/thresholds.md).

**Đang trực?** Bắt đầu với [hướng dẫn trực một trang](oncall.vi.md).

Nguồn: [README của plugin](../../README.vi.md) · [README của runner](../../cmd/webkit-runner/README.vi.md) ·
[managed-scripts.md](../architecture/managed-scripts.md) · [runner-privilege.md](../architecture/runner-privilege.md) ·
[local-mode.md](../architecture/local-mode.md) · [CH12-incidents.md](../architecture/CH12-incidents.md) ·
[thresholds.md](../load/thresholds.md) · [báo cáo rerun4](../load/report-2026-12-25-rerun4.md) ·
các lab: [r3r4](../lab/r3r4-lab-2026-12-24.md), [launcher](../lab/launcher-lab-2026-12-24.md),
[vm](../lab/vm-lab-2026-12-24.md), [chặn bus](../lab/runner-dbus-deny-2026-12-24.md).

## 1. Mục đích, phạm vi và điều kiện đi tiếp hay dừng

**Mục đích.** Chạy CronHub trên một đội máy thật tối đa **300 máy với `poll_seconds: 5`**, qua bốn đợt, và thu thập dữ liệu
để quyết định có tiến tới 1 000 máy không (mục 9).

**Trong phạm vi.** Job Central và Manual trên catalog có sẵn ở máy chạy runner; script quản lý và task root chỉ trên máy tự bật
(mục 4); sự cố và thông báo của CH12. Bản phân phối: Ubuntu 20.04, 22.04, 24.04; Debian 11, 12; RHEL, Rocky và
Alma 8 và 9 (systemd 239 trở lên; xem 4.1 để biết điều gì đã chứng minh ở đâu).

**Ngoài phạm vi.** Hơn 300 máy; `poll_seconds` khác 5; job Local (ngoại tuyến): **chế độ Local KHÔNG được bật trong đợt thử, đợt thử chỉ có Central** (chủ dự án quyết định 2026-12-25; cách giữ
nó tắt ở 4.7); runner chạy trong container (chỉ có task catalog, không có launcher).

### 1.1 Đi tiếp hay dừng: đợt thử BỊ CHẶN tới khi mọi điều sau đều đạt

| # | Điều kiện | Bằng chứng cần có trước đợt 1 |
|---|---|---|
| G1 | Bản sửa hàng đợi job của Webkit, **Webkit PR #178**, đã merge: xong, Webkit master `c20e9696dc9c`. Nó khiến worker nhận job theo ID chờ khoá dòng (`FOR UPDATE` không có `SKIP LOCKED`, kiểm lại sau khi chờ), và đưa `redis_published_at` của mục mà worker không nhận được về now - redispatch + 1 s (chỉ sớm hơn, không muộn hơn), nên mục đó được phát lại sau khoảng 1 giây cộng một lượt hỏi của bộ phát, thay vì 60 giây. | Mã merge `c20e9696dc9c` (thông tin từ chủ dự án/người điều phối; PR không nằm trong repo này). |
| G2 | Plugin ghim Webkit `c20e969` trở lên (`go.mod`; bộ chạy test checkout đúng commit đó). **Đạt:** ghim `c20e9696dc9c` bằng plugin PR #49 (merge `bcbbb18`). | Một commit của plugin trên `master` có ghim mới, và bản build của nó. |
| G3 | Một lần chạy lại ở **300 máy, poll 5 giây** cho thấy **D2 từ 99.5 % trở lên** (cổng trong `thresholds.md`; D2 là tỷ lệ attempt Central của các máy nhanh được nhận ngay trong phút của chúng; rerun4 đo 52.25 % và 96.04 % ở 300 máy). | Thư mục kết quả và báo cáo theo kiểu báo cáo rerun4, có bản dump `core.jobs` để đếm được các lần `cronhub.dispatch` bắt đầu trễ. **Đạt:** [report-2026-12-25-recheck-c20e969.md](../load/report-2026-12-25-recheck-c20e969.md): D2 **100.00 %** ở 300 máy (1091/1091) và 100 máy, 0 lần job bắt đầu trễ. |
| G4 | Đã lên lịch phê duyệt lúc triển khai (mục 2.2): một super admin duyệt lại bằng tay trong Admin > Plugins ngay sau khi triển khai (chủ dự án quyết định 2026-12-25; đợt thử không dùng snapshot phê duyệt kiểu git). | Tên người duyệt và khung giờ. |
| G5 | Đã xác nhận NTP trên mọi server ứng dụng và trên PostgreSQL, lệch dưới 100 ms (mục 2.5). | Output của `chronyc tracking` hoặc `timedatectl timesync-status` theo từng máy. |
| G6 | **Đã có một bản sao lưu đầy đủ PostgreSQL và một lần thử khôi phục thành công** (chủ dự án quyết định 2026-12-25, mục 2.6). | Mã bản sao lưu, ngày khôi phục và kết quả. |
| G7 | Danh sách kiểm trước đợt thử ở 1.2 đã hoàn tất. | Danh sách đã điền. |

Hai ghi chú về G3:

- Giá trị D2 là cổng trong [thresholds.md](../load/thresholds.md), >= 99.5 %, dùng cho G3 và cho các đợt (diễn tập HA: H6; con số "99 %" trước đây chỉ
  là gần đúng). Lần kiểm lại 300 máy trên `c20e969` đo 100.00 % (đạt G3).
- Rerun4 chưa qua hết các cổng ở 300 máy: R3 trượt cổng 60 % và D2 trượt. Chủ dự án đã chấp nhận R3 ở mức
  **73-79 % tại 300 máy** cho đợt thử, có giám sát (mục 5). Việc chấp nhận này chỉ áp dụng cho R3. Mọi cổng khác trong
  thresholds.md vẫn áp dụng.

### 1.2 Danh sách kiểm trước đợt thử (người vận hành kiểm, không cần quyết định của chủ dự án)

| # | Kiểm tra | Cách làm | Giá trị ghi nhận |
|---|---|---|---|
| P1 | Số CPU, RAM và `max_connections` của PostgreSQL production | `nproc`, `free -g` trên máy DB; `SHOW max_connections;`. So với DB lab: **12 CPU / 6 GB, `max_connections` 200** (rerun4 mục 2; máy lab có 16 vCPU / 31 GB và chạy cả bộ sinh tải) | |
| P2 | Cách đo R3 | R3 là **trung bình 10 phút** CPU của **tất cả process postgres cộng lại**, tính theo phần trăm của một nhân (100 % = một nhân), lấy từ **giám sát CPU của chính máy DB**; lab dùng trung bình của docker-stats, cùng đơn vị | |
| P3 | `jobs.concurrency` ở production từ 3 trở lên | Cấu hình lõi Webkit (`job_workers: 3` của plugin bị giới hạn theo giá trị này) | |
| P4 | Bậc plugin và các giới hạn của Webkit | Mong đợi bậc `standard` với `limits.db_pool: 8` của manifest (CH14 E1, chỉ có hiệu lực 8 khi `plugins.max_db_pool` từ 8 trở lên; mặc định 8): pool DB 8 (7 slot cổng mỗi bản chạy), concurrency 64, giới hạn tần suất 500 req/s, burst 1 000 ([thresholds.md](../load/thresholds.md)). Trong Admin > Plugins, giới hạn của CronHub phải hiện `db_pool` 8 và `webkit_plugin_db_pool_max{plugin="cronhub"}` bằng 8 trên mọi bản chạy; nếu là 4 thì hoặc bản chạy chưa được khởi động lại từ khi duyệt (duyệt không đổi kích thước pool đang chạy, 2.2), hoặc plugin còn chờ duyệt, hoặc trần `plugins.max_db_pool` thấp hơn. Ghi lại mọi giá trị khác | |
| P5 | Đã cấp phê duyệt `notify` và `group_members_public` cho CronHub | Admin > Plugins (thiếu chúng, sự cố chỉ nằm trong ứng dụng và không ai được báo) | |
| P6 | Đang chạy 2 bản Webkit | chủ dự án quyết định 2026-12-25 | |
| P7 | Đã bật `pg_stat_statements` | `SELECT count(*) FROM pg_stat_statements;` | |
| P8 | Đã tạo role giám sát ở Phụ lục A và các truy vấn của nó chạy được | bước của người vận hành, cần superuser của DB, xem Phụ lục A | |
| P9 | File thực thi runner, `runner.json` và các file kill switch đã sẵn sàng trong công cụ quản lý cấu hình của tổ chức (4.2) | | |
| P10 | Máy Ubuntu 24.04 (systemd 255) chạy bản runner có unit không đặt `User=` hay `Group=` | Trên systemd 255, `User=` (kể cả `User=root`) cùng `NoNewPrivileges=yes` và seccomp làm mất `CAP_SETUID`, nên việc hạ uid cho catalog lỗi (`setresuid failed: Operation not permitted`). Máy có unit cũ phải thay `/etc/systemd/system/webkit-runner.service` bằng bản của lần phát hành này (postinst không cài nó), chạy `systemctl daemon-reload` và khởi động lại qua drain (6.3); các unit launcher do `webkit-runner setup` lo, lệnh mà postinst chạy. Kiểm tra này chỉ áp dụng cho máy **chưa** chuyển (`in_process`); máy đã chuyển có `CapPrm` và `CapEff` bằng 0, nên ở đó kiểm P11. Xác minh: `grep CapPrm /proc/$(systemctl show -p MainPID --value webkit-runner)/status` phải có bit 7 (`...e0` với tập bounding đi kèm; `...60` là lỗi này). Xem "Ghi chú về systemd 255" trong README của runner | |
| P11 | Việc chuyển mặc định của Phase 2 đã có hiệu lực trên mọi máy đã chuyển (Ubuntu 20.04/22.04/24.04, Debian 11/12, Rocky 8/9, systemd 239 trở lên, không phải container, `catalog_exec` không ghim `in_process`) | `test -f /etc/systemd/system/webkit-runner.service.d/10-catalog-launcher.conf` (có drop-in) và `grep CapEff /proc/$(systemctl show -p MainPID --value webkit-runner)/status`: `cap_setuid` (bit 7) phải tắt (với drop-in, giá trị là `0000000000000000`). Log runner lúc khởi động ghi `catalog model: launcher (...)`. Còn ba kết quả khác nằm trong dự kiến: (a) postinst **bỏ qua** máy (bản phân phối khác, container, ghim `in_process`, systemd dưới 239): không có drop-in, CapPrm như P10, và output của postinst nêu lý do; runner chỉ ghi `catalog model: in_process` khi máy có mục catalog; (b) việc chuyển **đã chạy nhưng một kiểm tra từ chối** (postinst in "flip did not happen"; ví dụ máy không có mục catalog và không bật script quản lý hay root thì không có launcher, nên không chuyển gì): không có drop-in, capability không đổi, và thông báo lặp lại ở mỗi lần nâng cấp; đây là điều dự kiến, không phải lỗi; (c) drop-in đã cài nhưng runner **chưa được khởi động lại** (có attempt đang chạy): nó có hiệu lực ở lần khởi động kế tiếp, nên hãy drain rồi khởi động lại (README "Chuyển sang Phase 2") | |
| P12 | `plugins.breaker.cooldown` của Webkit là `1m` (CH14 E4, chủ dự án quyết định 2026-12-25) | Cấu hình lõi Webkit, biến môi trường `WEBKIT_PLUGINS_BREAKER_COOLDOWN=1m`. Mặc định của Webkit, để ghi nhận: `plugins.breaker.threshold` 20 lỗi, `window` 1m, `cooldown` 5m (tăng gấp đôi), `max_cooldown` 1h, `reset_after` 30m. Đợt thử chỉ đổi `cooldown`. Lý do: máy hoặc cơ sở dữ liệu khựng 10-20 giây làm cầu dao ngắt và, với mặc định, từ chối mọi request của runner trong 5 phút (rerun5 mục 7) | |
| P13 | **Máy Phase 3** (chỉ sau bản Phase 3, chưa phát hành; bỏ qua trên máy Phase 2): runner chạy bằng người dùng `webkit-runner`, không có capability | `MAIN=$(systemctl show -p MainPID --value webkit-runner)`; `ps -o user= -p $MAIN` phải in `webkit-runner`; `grep -E 'CapEff|CapPrm|CapBnd|Groups' /proc/$MAIN/status` phải cho cả ba tập capability là `0000000000000000` và `Groups:` rỗng hoặc chỉ có gid `webkit-runner` (nhóm chính do `initgroups` thêm; gid khác là trượt); `stat -c '%a %U:%G' /run/webkit-runner` phải in `2750 webkit-runner:root`; `test -f /etc/systemd/system/webkit-runner.service.d/20-runner-user.conf`. Log runner lúc khởi động ghi `catalog model: launcher (...)`, và trang đội máy hiện `catalog_launcher/1` (không có runner `in_process` nào có mục catalog ngoài container; container giữ `in_process` và không tính). Ngoại lệ dự kiến: postinst in "runner-user flip skipped" (drop-in Phase 2 chưa có hoặc vừa được chính lần chạy đó cài, nên Phase 3 tới ở lần nâng cấp kế tiếp; system container hoặc image; máy không có mục catalog, hoặc máy ở bản phân phối ngoài danh sách hay systemd dưới 239 đã được chuyển sang Phase 2 bằng tay) hoặc "did not happen": máy ở lại Phase 2 với P11, và `webkit-runner setup --runner-user --check` nêu kiểm tra bị trượt. Khi `/proc` được mount `hidepid=2,gid=<gid của webkit-runner>`, launcher cần `cronhub-task-launcher.service.d/20-runner-group.conf` (do `setup --runner-user` cài); dòng log `launcher_peer_refused` của runner nghĩa là thiếu file đó hoặc launcher chưa được khởi động lại. Quay lui: `webkit-runner setup --runner-user --undo`, lệnh này để lại `/etc/webkit-runner/runner-user.disabled`: các lần nâng cấp sau khi đó in "runner-user flip skipped: the operator rolled Phase 3 back" và giữ máy ở Phase 2 tới khi chạy `webkit-runner setup --runner-user` (lệnh này xoá file). | |

Nếu PostgreSQL production có **ít CPU hoặc ít RAM hơn DB lab** (P1), đợt 1 dừng ở 10 máy và R3 được đo rồi
so với ước tính ở 3.3 trước khi sang đợt 2 (chủ dự án quyết định 2026-12-25).

### 1.3 Thao tác ghi của người vận hành làm trên giao diện (chủ dự án quyết định 2026-12-25)

Các route ghi của CronHub đi qua `humanChange` (`backend/control.go`): bên gọi phải là **người dùng** có phiên (chủ thể không
phải người dùng, hoặc không có phiên, nhận `permission_denied`), và phần cấp quyền của host (`RequireInTx` với
`RequireElevated: true`, Webkit `go/internal/core/auth/human_tx.go`) chỉ nhận **phiên trình duyệt đã đăng nhập (cookie)**
đã **xác thực nâng quyền (step-up)**, có bảo vệ CSRF; phiên chưa nâng quyền nhận lỗi yêu cầu xác thực lại.
**API token bị từ chối.** Vì vậy đối soát, tắt, thu hồi, ghi danh lại, xác nhận/giải quyết sự cố và thu hồi version script được
làm **trong giao diện CronHub**, bởi người dùng có `cronhub:manage` và vừa xác thực lại. Phần mô tả API ở mục 6
chỉ để tham khảo.

## 2. Điều kiện phía server

### 2.1 Ghim Webkit và build plugin

- Lõi Webkit: commit được ghim trong `go.mod` sau G2. Cấp quyền cho máy cần `machine_tx` (Webkit PR #89), đã có trong
  nhánh được ghim ([README](../../README.vi.md) "Giới hạn hiện tại").
- Server trước, runner sau, ở mọi lần nâng cấp: giao thức runner chỉ thêm chứ không bỏ, và runner tự lùi mức khi gặp
  server cũ hơn ([README của runner](../../cmd/webkit-runner/README.vi.md) "Ghi chú nâng cấp"). **Nâng cấp mọi bản chạy** của server
  trước bất kỳ runner hay tính năng mới nào (nhiều ghi chú nâng cấp trong README dựa vào điều này).
- Server Webkit chạy **2 bản** (chủ dự án quyết định 2026-12-25), vì HA (H1-H4) chỉ được chứng minh với 2 bản ở 300
  máy (rerun4, `ha300`). Một bản chưa được đo và không dùng trong đợt thử.

### 2.2 Phê duyệt và phê duyệt lại plugin

`limits.job_workers: 3` và `limits.db_pool: 8` (CH14 E1) nằm trong hash phê duyệt capability ([README](../../README.vi.md) phần job worker và pool DB, [plugin.yaml](../../plugin.yaml)).
Mọi thay đổi capability trong manifest cũng vậy (ghi chú M1: công cụ MCP).

- Sau khi triển khai, CronHub ở **`pending_approval`** và bị tắt tới khi một **super admin duyệt lại trong Admin >
  Plugins**. Chủ dự án quyết định 2026-12-25: đợt thử duyệt lại **bằng tay, ngay sau khi triển khai**; cách dùng snapshot phê duyệt
  trong README (snapshot triển khai mang hash mới) **không dùng trong đợt thử**.
- Triển khai khi **không có lượt chạy dài nào đang chạy** (chủ dự án quyết định). Trong lúc chờ duyệt, API runner và job bị chặn: **runner không
  gia hạn được lease 120 giây**, và attempt còn chạy lúc triển khai sẽ kết thúc `unknown` rồi chặn runner của nó tới khi được đối soát
  nếu việc duyệt lâu hơn lease.
- **Bước vận hành E1:** bản build thêm `limits.db_pool: 8` đổi hash phê duyệt, nên lần triển khai này cũng cần duyệt tay như vậy. **Duyệt không đổi kích thước pool đang chạy:** Webkit chỉ tính lại giới hạn (`ApplyApproval`) lúc khởi động và dựng pool một lần, và cổng của CronHub lấy kích thước từ pool đang sống, nên các pod đang chạy vẫn ở pool DB 4 và 3 slot cổng (Admin hiện `db_pool` 4) tới khi khởi động lại. Sau khi duyệt, **khởi động lại từng bản Webkit một (cuốn chiếu)**, rồi xác nhận `webkit_plugin_db_pool_max{plugin="cronhub"}` bằng 8 trên mọi bản chạy trước đợt dồn 5 phút đầu tiên. (Lần triển khai có snapshot phê duyệt mang sẵn hash mới sẽ khởi động pod ở 8 mà không cần khởi động lại, nhưng đợt thử không dùng snapshot, G4.) Lab khởi động pod ở pool 8 sẵn, nên chưa thử đường này.
- **Thứ tự khi `plugins.provisioning: external`:** lúc migrate, Webkit tính kích thước role của plugin theo giá trị 8 trong manifest dù trạng thái duyệt là gì, và `server migrate` lỗi (`CONNECTION LIMIT 42, want at least 82`) khi role còn ở 42. Chạy theo thứ tự: `server migrate --plugin-sql` (sinh lại script), DBA chạy script role mới sinh (`CONNECTION LIMIT` bằng pool x `plugins.max_pods` + 2: 82 với pool 8 và 10 pod, trước là 42), `server migrate`, triển khai, duyệt, khởi động lại cuốn chiếu.
- **Ngân sách kết nối:** tăng 4 cho mỗi pod Webkit (pool từ 4 lên 8; CronHub dùng 8 mỗi pod; lab: 43 trên 200 ở 1 000 máy). `serve` từ chối khởi động khi ngân sách dự kiến (`db.expected_replicas` x số kết nối mỗi pod + `db.reserved_conns`, so với `max_connections` hoặc giới hạn của role ứng dụng) vượt 100 %; dòng log khởi động `db connection budget` cho thấy kế hoạch.
- Vì vậy: triển khai trong khung giờ không có lượt chạy dài, duyệt ngay, rồi đối soát mọi attempt `unknown` (6.1). Lên kế hoạch duyệt
  tương tự cho mọi lần quay lui plugin (6.7).

### 2.3 Job worker

- `jobs.concurrency` (lõi Webkit) phải **từ 3 trở lên**. Webkit giới hạn `job_workers` theo trần này (mặc định 4), nên giá trị
  thấp hơn lặng lẽ cho plugin ít worker hơn. `cronhub.dispatch` và `cronhub.incidents` chạy mỗi phút, còn
  `cronhub.archive_reconcile` chạy mỗi 5 phút; với ít hơn 3 worker, một job tới hạn có thể bị bỏ qua mà vẫn được xác nhận, rồi phải chờ
  lần phát lại kế tiếp.
- `job_workers: 3` chỉ loại các lần bỏ qua do chạm trần. Cuộc đua giữa `SKIP LOCKED` và lúc xác nhận là lỗi hàng đợi Webkit mà PR #178
  xử lý (rerun4 mục 7). Đó là lý do có G1-G3.

### 2.4 Kích thước cơ sở dữ liệu và pool

Những gì repo cung cấp:

| Mục | Giá trị | Nguồn |
|---|---|---|
| Bậc plugin | `standard`: concurrency 64 mỗi bản chạy, giới hạn tần suất 500 req/s, burst 1 000; pool DB 4 theo bậc, **8 theo manifest** (`limits.db_pool: 8`, CH14 E1: 7 slot cổng mỗi bản chạy, 16 kết nối plugin cho 2 bản) | phần mở đầu [thresholds.md](../load/thresholds.md), [plugin.yaml](../../plugin.yaml) |
| Tần suất request của đợt thử | khoảng 84-87 req/s ở 300 máy, poll 5 giây (chu kỳ poll được rút ngắn tối đa 20 %, nên nhiều hơn khoảng 11 % lượt nhận việc so với chu kỳ cố định) | rerun4 mục 6; README của runner "Dàn đều tải" |
| Chi phí DB ở 300 máy | 0.72-0.77 nhân (8.6-8.8 ms mỗi request); R3 theo trung bình docker-stats **73-79 %** | rerun4 mục 3, 6 |
| Kết nối | với pool 4: 33 backend ở 1 000 máy (khoảng 21 của pool lõi, 8 của pool CronHub, 4 listener); với `db_pool: 8` (E1): 43 trên 200 ở 1 000 máy, 35-42 ở 300 (2 bản chạy); cổng: <= 80 % của `max_connections` | [db-profile](../load/db-profile-2026-12-24.md), [báo cáo E1](../load/report-2026-12-27-e1-dbpool.md), R3 |
| DB lab | PostgreSQL 16, 12 CPU / 6 GB, `max_connections` 200, bật `pg_stat_statements` | rerun4 mục 2 |

Quy tắc cho đợt thử:

- Chi phí lab ở 300 máy là 0.72-0.77 nhân CPU PostgreSQL trên DB lab 12 CPU / 6 GB. Ghi lại CPU, RAM và
  `max_connections` của DB production (mục kiểm P1). Nếu production yếu hơn DB lab, đợt 1 dừng ở 10 máy và đo R3 trước khi
  đi tiếp (chủ dự án quyết định 2026-12-25). Lab là một máy chạy cả bộ sinh tải, nên các số này **không phải kích thước cho
  production** ([thresholds.md](../load/thresholds.md)).
- R3 được đo từ giám sát CPU của máy DB (P2); các truy vấn cho production ở Phụ lục A.
- Bật `pg_stat_statements` trên cơ sở dữ liệu của đợt thử: cổng R5, R6 và phần chẩn đoán ở mục 7 (kịch bản 6) dùng nó.
- Giữ cho log PostgreSQL về `deadlock detected` và hết thời gian chờ khoá xem được (cổng R4).
- Migration: các migration của 0.6 chỉ thêm. 00020, 00023, 00025 và 00027 dựng index `CONCURRENTLY` (không có giao dịch).
  00024 (và 00026) khoá bảng trong chốc lát trên `cronhub.incidents` và `cronhub.incident_notify_state` để thêm lại các ràng buộc
  CHECK. Chạy migration ngoài phút dồn tải.
  Với `plugins.provisioning: external`, script role của plugin chạy trước (2.2, phần thứ tự).

### 2.5 Đồng hồ (NTP)

- Server ứng dụng **và** PostgreSQL phải đồng bộ NTP. Bộ lên lịch đọc phút từ đồng hồ cơ sở dữ liệu; Webkit
  chạy `cronhub.dispatch` ở đầu phút cộng 250 ms theo đồng hồ của server ứng dụng. Dispatch chịu được lệch **3 giây**
  (`dispatchSkewTolerance`, #40). Đồng hồ ứng dụng nhanh hơn cơ sở dữ liệu quá khoảng 3 giây khiến tick được ghi trễ và
  kết thúc `missed` (`tick_missed`). Hãy sửa đồng hồ, đừng nới khoảng này ([README](../../README.vi.md) "Lệch đồng hồ").
- **Độ lệch chấp nhận được (chủ dự án quyết định 2026-12-25): dưới 100 ms**, trên mọi server ứng dụng và trên PostgreSQL, kiểm bằng
  `chronyc tracking` hoặc `timedatectl timesync-status`.
- Máy chạy runner: việc gia hạn thông tin đăng nhập chịu được đồng hồ runner nhanh hơn server tới 1 giờ (401 kèm cảnh báo nêu lệch
  đồng hồ; runner giữ thông tin đăng nhập). Chế độ Local ngừng lên lịch nếu đồng hồ lệch quá một phút. Hãy giữ
  NTP trên cả máy chạy runner ([README của runner](../../cmd/webkit-runner/README.vi.md) "Gia hạn thông tin đăng nhập").

### 2.6 Sao lưu

**Chủ dự án quyết định 2026-12-25 và điều kiện G6:** trước đợt thử, tạo **một bản sao lưu đầy đủ PostgreSQL** (cơ sở dữ liệu chứa
schema `cronhub` và chuỗi audit của lõi Webkit) và chạy **một lần thử khôi phục thành công**. Sao lưu lại trước lần triển khai của mỗi
đợt. Quy tắc quay lui ở B3 trong thresholds.md ("không mất dữ liệu trong sổ, audit và log") **chưa được đo**: rerun4 không chạy
diễn tập quay lui. Hãy coi việc quay lui ứng dụng ở 6.7 là chưa được thử.

## 3. Các đợt triển khai ra đội máy

Các đợt: **10, 50, 150, 300 máy**, đều ở `poll_seconds: 5`. Chọn 10 máy đầu sao cho có mọi họ bản phân phối ở mục 4 và
ít nhất một máy cgroup v1 (RHEL/Rocky 8, Ubuntu 20.04) nếu đội máy có.

### 3.1 Các cổng sử dụng

Lấy từ [thresholds.md](../load/thresholds.md), không đổi. Chủ dự án quyết định các lần chạy 300 máy dùng **cổng của 100 máy**;
không có ngưỡng riêng cho đợt thử. Độ trễ trong lab đo ở phía client. Ở production, lấy phân vị của lượt nhận việc và heartbeat từ access log của Webkit hoặc giám sát ở lớp biên hiện có (CronHub không cung cấp truy vấn độ trễ); D2 và độ trễ dispatch lấy từ Phụ lục A.

| Cổng | Giá trị | Ghi chú |
|---|---|---|
| C1-C6 | không có dung sai: không chạy trùng, không hai chủ lease, không sai đích; attempt bị mất kết thúc `unknown`, không bao giờ `succeeded` | kiểm bằng danh sách Lần thực thi và sự cố |
| D2 | >= 99.5 % attempt Central được nhận ngay trong phút của chúng; phần còn lại là `missed` / `skipped_overlap`, không bao giờ mất | production: Phụ lục A Q1 (ghi chú ở đó: production tính cả attempt trên máy đã dừng hoặc đang drain) |
| D1 | từ tick tới lượt nhận việc cuối của máy không chậm: p95 <= 30 s ở 100-300 máy | rerun4: 18.6-21.5 s ở 300 |
| D3 | attempt bị mất đọc là `unknown` trong vòng lease 120 s + 90 s | |
| D4 | số lần client hết thời gian (8 s) = 0 | |
| D5 | HTTP 5xx = 0 lúc thường và lúc dồn tải; 429 = 0 ở poll 5 | rerun4 ở 300: 0 |
| D6 | 401/403 = 0 ngoài các phép thử có chủ ý; 0 request giao diện lỗi vì thiếu slot DB | |
| Độ trễ | nhận việc và heartbeat p95 <= 250 ms lúc thường, <= 1 000 ms lúc dồn tải, <= 2 000 ms lúc hồi phục; bắt đầu/gia hạn/check và kết quả <= 300 ms lúc thường | rerun4 ở 300: <= 79 ms |
| R1 | CPU trung bình của bản Webkit <= 50 % một nhân ở cổng 100 máy (1 000 máy: trung bình <= 150 %, p95 <= 300 %) | rerun4: R1 đạt ở mọi cỡ (1 000 máy: trung bình 88-93 %) |
| R2 | RSS của bản Webkit <= 1 GiB; tăng từ cuối giai đoạn khởi động <= 25 % | rerun4 ở 1 000 máy: <= 114 MiB; mức tăng CHƯA ĐO |
| D7 | liệt kê các lần từ chối theo mã; mã không giải thích được làm lần chạy trượt | liệt kê `lease_revoked`, `conflict`, `not_found`, các mã giới hạn tần suất từ access log của Webkit |
| H1-H6 | diễn tập HA với 2 bản: C1-C6 giữ vững, bản còn lại tiếp quản trong 30 s, chỉ một chủ của bộ lên lịch và lượt quét sự cố, lease gia hạn ở bản A được bản B chấp nhận, attempt đang chạy kết thúc bởi máy của nó hoặc `unknown` trong lease + 90 s; mỗi lần kill mất tối đa một phút tick Central, tất cả được ghi `missed` (H6, chủ dự án quyết định 2026-12-25) | chạy một lần ở đợt 4 (3.2) |
| R3 | CPU DB trung bình <= 60 % (cổng 100 máy). **Chấp nhận cho đợt thử ở 300 máy: 73-79 %** (trên 79 %: điều tra và không thêm máy; **85 %: dừng triển khai ngay**) | giám sát, mục 5; giá trị mong đợi theo đợt ở 3.3 |
| R3 kết nối | <= 80 % của `max_connections` | |
| R4 | không có bản chạy nào khởi động lại ngoài yêu cầu, không `deadlock detected`, không hết thời gian chờ khoá | |
| R5 | câu lệnh trên đường request (API máy, route giao diện và API): 8 câu đứng đầu theo tổng thời gian, trung bình <= 50 ms; loại trừ câu lệnh của job nền (các lô dọn dữ liệu, phần dọn của lượt quét sự cố) và của bộ lấy mẫu/thu thập; câu lệnh dùng chung với một request vẫn tính (chủ dự án quyết định 2026-12-27) | |
| R6 | dọn dữ liệu cũ (`cronhub.archive_reconcile`): mỗi lượt <= 10.5 s (ngân sách 10 s cộng một lô), không có lượt lỗi, bị huỷ hay thử lại (`attempt` > 1 trong `core.jobs`), cả hai trên toàn khoảng quan sát, và số attempt cũ hơn 30 ngày giảm (hoặc hết) giữa đầu và cuối khoảng; không đo khi chưa có lịch sử cũ (chủ dự án quyết định 2026-12-27) | thời lượng và trạng thái trong `core.jobs`; số dòng `cronhub.execution_attempts` có `finished_at` cũ hơn 30 ngày lúc đầu và lúc cuối |
| I1, I3, I4 | lượt quét sự cố p95 <= 5 s, không seq scan trên `execution_attempts`, dispatch p95 <= 10 s | rerun4 ở 1 000 máy: đạt |

### 3.2 Bảng các đợt

Thời gian quan sát (24 h / 24 h / 48 h / 72 h) và vạch dừng R3 (85 %) là **quyết định của chủ dự án ngày 2026-12-25**, đã duyệt; bản thân
repo chỉ cố định chỉ số và ngưỡng, không cố định thời gian chạy thử.

| Đợt | Số máy | Điều kiện vào | Quan sát (chủ dự án duyệt) | Điều kiện ra |
|---|---|---|---|---|
| 0 | 0 | Đạt G1-G7; đã sao lưu; một super admin trực để duyệt; đã tập kill switch và lệnh drain trên một máy | - | - |
| 1 | 10 | Đợt 0. Nhiều bản phân phối. Ban đầu chỉ task catalog; bật script hoặc root trên tối đa 2 máy | 24 h, gồm ít nhất một khung 5 phút có tick đồng loạt và một lần gia hạn thông tin đăng nhập runner (thời hạn 24 h, gia hạn từ khi còn 11 h) | Mọi cổng ở 3.1 đạt; R3 <= 60 %; 0 `attempt_unknown` mở quá 15 phút; 0 `runner_offline` không giải thích được; mọi `tick_missed` đều có lời giải thích (đồng hồ, triển khai, dừng có kế hoạch) |
| 2 | 50 | Ra khỏi đợt 1; không có sự cố nghiêm trọng đang mở | 24 h | Như trên; R3 <= 60 %; D2 >= 99.5 %; nhận việc p95 lúc thường <= 250 ms |
| 3 | 150 | Ra khỏi đợt 2; đã xác nhận DB còn dư (mục 2.4) | 48 h, gồm một lần drain và nâng cấp có kế hoạch cho một nhóm máy (6.3) và một lần khởi động lại một bản chạy | Như trên; R3 so với ước tính ở 3.3 (60 % là cổng; đợt thử chỉ chấp nhận 73-79 % ở 300); D5 = 0, D6 = 0 |
| 4 | 300 | Ra khỏi đợt 3; đã báo chủ dự án rằng R3 sẽ ở 73-79 % | 72 h, gồm diễn tập HA (kill một bản chạy, [thresholds.md](../load/thresholds.md) H1-H6; đợt thử có 2 bản) | Như trên, với R3 **<= 79 %** (chủ dự án chấp nhận, rerun4 đo 73 và 79 %), không có dấu hiệu trễ hay lỗi, D2 >= 99.5 % (lặp lại G3 trên tải thật) ngoài lúc diễn tập HA; trong lúc diễn tập áp dụng H6 |

**Quy tắc R3 (chủ dự án quyết định 2026-12-25), một quy tắc cho cả tài liệu này:**

| CPU DB (R3) | Hành động |
|---|---|
| tới 60 % | bình thường tới hết đợt 3 |
| 73-79 % ở 300 máy | chấp nhận, có giám sát |
| trên 79 % | điều tra (kịch bản 6) và **không thêm máy** |
| **chạm 85 %** (trung bình 10 phút, đánh giá liên tục) | **dừng triển khai ngay** |

Cũng ngừng thêm máy và mở các kịch bản ở mục 7 nếu gặp bất kỳ điều nào: D5 > 0 hoặc D6 > 0 trong một phút thường hoặc dồn tải; D2 dưới
99.5 % trên cả đợt; bất kỳ vi phạm C1-C6 nào.

**Đưa máy ra khỏi đợt:** không bao giờ dừng dịch vụ ngay (việc đó biến lượt đang chạy thành `unknown`). Drain máy (6.3), rồi
tắt bản gắn của nó (6.5). Tắt sẽ thu hồi ngay thông tin đăng nhập của runner: từ lúc đó server từ chối mọi request của runner ấy. CronHub không huỷ các attempt đang chạy vào lúc đó, nhưng runner không gia hạn được lease của chúng nữa. Trong vòng một lease (khoảng 2 phút) nó kill từng task đang chạy, và attempt kết thúc `unknown`, phải đối soát. Vì vậy việc tắt làm gián đoạn công việc đang chạy, đúng như hộp thoại xác nhận trên giao diện cũng nêu. Luôn drain máy trước (6.3) và chỉ tắt runner đã dừng, đã drain. Đưa nó trở lại cần Đăng ký lại (6.5). Cả hai đều không xoá dữ liệu.

### 3.3 R3 mong đợi theo đợt (ước tính, không phải số đo)

Phương pháp. Rerun4 đo trung bình docker-stats của CPU PostgreSQL (100 % = một nhân) ở hai cỡ: **100 máy: 39 %** (29.5 req/s,
12.9 ms CPU DB mỗi request, 0.38 nhân) và **300 máy: 73 % (`run300`) và 79 % (`ha300`)** (84.2-87.3 req/s, 8.6-8.8 ms mỗi
request, 0.72-0.77 nhân). Tần suất request tỷ lệ với số máy (khoảng 0.28-0.30 req/s mỗi máy ở poll 5 giây). Chi phí mỗi
request giảm theo cỡ, nên có hai ước tính: nội suy tuyến tính chi phí mỗi request giữa 100 và 300 máy rồi
nhân với tần suất request, và nội suy tuyến tính R3 giữa hai điểm đo. Dưới 100 máy, chi phí mỗi request được
giữ ở giá trị của 100 máy (12.9 ms). Đó là **cận dưới**, không phải trần: chi phí mỗi request tăng ở cỡ nhỏ và phần nền cố định (dispatch, lượt quét sự cố, giao diện hỏi định kỳ) không nằm trong tích tần suất request, nên các giá trị ở 10 và 50 máy là **mức sàn**.

| Số máy | R3 ước tính (trung bình docker-stats, % của một nhân) | Cơ sở |
|---|---|---|
| 10 | ít nhất khoảng 4 % (sàn; chưa đo phần nền lúc nhàn rỗi) | 0.295 req/s mỗi máy x 10 x 12.9 ms |
| 50 | ít nhất khoảng 19 % (sàn) | 0.295 x 50 x 12.9 ms |
| 150 | **47-51 %** | tuyến tính theo R3: 39 + 0.25 x (73 tới 79 - 39) = 47.5 tới 49; cách tần suất request: 43 req/s x 11.8 ms = 51 |
| 300 | 73-79 % (đã đo) | rerun4 `run300`, `ha300` |

Cách dùng: ở mỗi đợt, so R3 quan sát được với ước tính. Từ đợt 3 trở đi, giá trị quan sát cao hơn ước tính quá 10 điểm
phần trăm là một phát hiện phải giải thích trước đợt kế tiếp (đợt 1 và 2 được miễn quy tắc này vì giá trị của chúng là mức sàn; nguyên nhân có thể là DB production, tải khác trên máy DB, chu kỳ poll). Ước tính
chỉ có hai điểm đo; nó không phải cổng và được thay bằng số đo thật đầu tiên (đợt 1 trên DB yếu hơn DB lab,
mục kiểm P1).

## 4. Cài máy theo họ bản phân phối

### 4.1 Điều gì đã được chứng minh ở đâu

| Họ | Phiên bản | Bằng chứng | Còn mở |
|---|---|---|---|
| Ubuntu | 20.04 (systemd 245, cgroup hybrid, kernel 5.4), 22.04 (249), 24.04 (255, kernel 6.8) | lab container 19/19 mỗi bản ([r3r4](../lab/r3r4-lab-2026-12-24.md)); lab VM trên 20.04 (hybrid); lab VM trên 22.04.5 (cgroup v2, apt): cài mới, nâng cấp, quay lui, khởi động lại máy, gia hạn và phần thử khác version với trung tâm giả lập đều PASS, backend thật NOT-RUN ([lab 29/12](../lab/phase3-vm-lab-2026-12-29-rocky9-jammy.md)) | 24.04 chưa chạy trong VM; 22.04 không có SELinux (AppArmor: không thấy lần từ chối nào, CronHub không có profile); 20.04 là cgroup hybrid: giới hạn bộ nhớ không chặn swap (4.6) |
| Debian | 11 (247), 12 (252) | lab container 19/19 mỗi bản | chưa chạy VM cho Debian 11 hoặc 12 |
| Rocky | 8 (systemd 239, cgroup v1, SELinux enforcing, kernel 4.18), 9 (252, dbus-broker) | lab container 19/19; lab VM trên Rocky 8 sau bản sửa PR #29: 18/19 (R13 chỉ trượt tiêu chí độ bao phủ; 0 lần được phép) ([vm](../lab/vm-lab-2026-12-24.md)); lab VM trên Rocky 8.10 với SELinux enforcing: chuyển sang người dùng runner, các lượt chạy, nhãn và không có AVC nào của CronHub đều PASS ([lab 28/12](../lab/phase3-vm-lab-2026-12-28.md)); lab VM trên Rocky 9.9 với SELinux enforcing và cgroup v2: cùng các phép chứng minh đó PASS, thêm khởi động lại máy và phần thử khác version với trung tâm giả lập ([lab 29/12](../lab/phase3-vm-lab-2026-12-29-rocky9-jammy.md)) | SELinux mới chỉ có policy targeted với boolean mặc định (lab tắt dontaudit), miền dịch vụ unconfined (sản phẩm không kèm module SELinux); Rocky 9 với backend thật NOT-RUN trong VM |
| RHEL, Alma | 8, 9 | **chưa thử trực tiếp**; tài liệu xếp chúng cùng Rocky ([managed-scripts.md](../architecture/managed-scripts.md) bảng máy) | Chủ dự án quyết định 2026-12-25: **kết quả lab Rocky được chấp nhận làm bằng chứng cho RHEL và Alma.** Lưu ý: mới chỉ Rocky 8.10 và Rocky 9.9 được thử trong VM với SELinux enforcing (targeted, boolean mặc định); Debian 11 chưa chạy VM |

Mọi máy cần systemd 239 trở lên và `/run/dbus` (thiếu nó unit không khởi động, `status=226/NAMESPACE`). Máy
không có systemd (container) chỉ chạy task catalog.

### 4.2 Các bước chung (mọi họ)

**Phân phối (chủ dự án quyết định 2026-12-25):** file thực thi runner, `runner.json` và các file kill switch được đưa ra bằng
công cụ quản lý cấu hình sẵn có của tổ chức. Các file và điều README của runner nói về chúng:

| File | Chủ sở hữu và mode |
|---|---|
| `/usr/local/bin/webkit-runner` | thuộc root, người dùng khác không sửa được (cùng các thư mục cha); không nêu mode |
| `/etc/systemd/system/webkit-runner.service` | như trên (unit được chép tới đây ghi đè unit của gói và phải có các dòng che bus, nếu không runner thoát 7) |
| `/etc/webkit-runner/runner.json` | như trên |
| `/var/lib/webkit-runner` (thư mục trạng thái) | thuộc root, mode `0700`, tạo trước khi ghi danh, lưu bền |
| `/usr/local/libexec/cronhub/report-v1` (task thử) | thuộc root, mode `0755` |
| `/etc/webkit-runner/deny-scripts`, `/etc/webkit-runner/deny-root` | **nội dung, chủ sở hữu, mode bất kỳ** (file không kiểm được coi như có mặt); quản lý trong công cụ dưới dạng có hoặc không có file |
| file token ghi danh, ví dụ `/run/webkit-runner.enrollment` | chỉ root; không bao giờ để công cụ quản lý; xoá sau khi ghi danh |

Có thể build gói deb và rpm, nhưng chúng chưa được ký và chưa được phát hành
([README của runner](../../cmd/webkit-runner/README.vi.md) "Gói cài đặt", ở đó cũng liệt kê những gì chưa được kiểm); các bước tay dưới đây là
cách cài bằng tay của README. Trên
RHEL, Rocky và Alma, `secure_path` của `sudo` không có `/usr/local/bin`, nên mọi lệnh dưới đây dùng đường dẫn đầy đủ
`/usr/local/bin/webkit-runner`.

1. **Kiểm trước.** `test -d /run/dbus` phải thành công; nếu không, cài gói dbus của bản phân phối trước. Tìm
   client bus trong các file thực thi catalog và script chúng gọi (lệnh `grep -lE` trong README của runner, "Ghi chú nâng cấp",
   "Bus bị che"). Chạy thử mỗi file thực thi catalog một lần trong sandbox mới bằng lệnh `systemd-run` nêu ở đó.
2. **File thực thi và các file.** Cài `/usr/local/bin/webkit-runner`, unit
   `/etc/systemd/system/webkit-runner.service`, và `/etc/webkit-runner/runner.json`, tất cả thuộc root và được bảo vệ, cùng
   các thư mục cha. Build: `CGO_ENABLED=0 go build -trimpath -o /tmp/webkit-runner ./cmd/webkit-runner` từ
   thư mục plugin ([README của runner](../../cmd/webkit-runner/README.vi.md) "Build và cấu hình"). Tạo thư mục trạng thái:
   `sudo install -d -m 0700 /var/lib/webkit-runner`. Trên Debian và Ubuntu thêm cả quy tắc `needrestart` (6.3).
3. **Bản gắn và token.** Trong CronHub, gắn tên runner và môi trường với một service account Webkit riêng; phản hồi
   có token ghi danh dùng một lần, thời hạn ngắn. Đặt token vào file chỉ root đọc được (hoặc đầu vào chuẩn), không bao giờ đưa vào
   tham số.
4. **Ghi danh và khởi động.**
   ```sh
   sudo systemctl daemon-reload
   sudo /usr/local/bin/webkit-runner setup --config /etc/webkit-runner/runner.json
   sudo /usr/local/bin/webkit-runner setup --catalog-launcher --config /etc/webkit-runner/runner.json
   sudo /usr/local/bin/webkit-runner enroll --token-file /run/webkit-runner.enrollment
   sudo systemctl enable --now webkit-runner.service
   ```
   Có mục catalog và không phải container thì lệnh `setup` đầu thoát 9 (dự kiến) và lệnh thứ hai là bắt buộc: thiếu nó,
   runner từ chối khởi động (mã thoát 8). Nếu không, `setup` thoát 0; bỏ qua lệnh thứ hai.
   Xoá file token sau đó.
5. **Xác minh.** Runner hiện `online` trong danh sách Runner trong vòng một heartbeat (15 s); năng lực và profile của nó nằm trong
   bản ghi runner. Chạy job thử vô hại `report.health` (catalog `report-v1`, cài thuộc root `0755` tại
   `/usr/local/libexec/cronhub/report-v1`) trước các job thật.

### 4.3 Phần cốt lõi của `runner.json`

Mẫu: [runner.example.json](../../cmd/webkit-runner/runner.example.json) (lưu ý: `poll_seconds` trong mẫu là 2; **đợt thử
đặt 5**, khoảng cho phép là 1-30).

| Khoá | Giá trị / quy tắc cho đợt thử |
|---|---|
| `server`, `runner_id`, `scope_id`, `environment` | origin HTTPS, UUID runner, UUID nhóm CronHub và môi trường của bản gắn; `allow_root` phải nêu đúng scope và môi trường này, nếu không runner từ chối khởi động |
| `state_dir` | `/var/lib/webkit-runner`, lưu bền |
| `poll_seconds` | **5** |
| `execution.central_slots` | mặc định 1 (1-16). Nhiều hơn một, hoặc task catalog trên 3 600 s, cần drop-in [catalog-concurrency.conf](../../cmd/webkit-runner/packaging/catalog-concurrency.conf) |
| `execution.max_run_seconds` | mặc định và tối đa 21 600 |
| `tasks[]` (catalog) | `id`, `version`, `policy_id`, `policy_version`, `executable` (đường dẫn chuẩn, thuộc root, dưới thư mục được bảo vệ), `working_directory`, `uid`, `gid`, `timeout_seconds`, `capture_output` (mặc định tắt) |
| `execution.managed_scripts` + `interpreters` | chỉ khi tự bật; đường dẫn trình thông dịch chuẩn, thuộc root |
| `execution.accounts[]` | tên, uid, gid, `working_directory`, `home`, `read_write_paths` (<= 16); không bao giờ là root. **Mỗi miền tin cậy một tài khoản** |
| `execution.limits` | `non_root` / `root`: `tasks_max` (mặc định 256 / 1 024), `memory_max` (kích thước hoặc `%`); bỏ `memory_max` để theo mặc định 80 % (4.6) |
| `execution.allow_root` | `scope_ids`, `environments`, `job_ids`, `working_directory` (mặc định `/root`). Không có nghĩa là không có root |
| `execution.capture_script_output` | mặc định false |
| `local_schedule` | **không có hoặc `false`** (mặc định tắt); xem 4.7 |

Các kiểm tra trên máy từ chối tài khoản và đường dẫn nguy hiểm **theo từng danh tính** và chỉ tắt phần bị trượt, kèm một dòng log
(`runner configuration: account "x" is disabled on this machine: ...`): nhóm tương đương root (`root`, `disk`, `kmem`,
`shadow`, `docker`, `lxd`, `incus-admin`, `libvirt`, `libvirtd`, `microk8s`, `sudo`, `wheel`), `adm` và `systemd-journal` khi là
nhóm chính, `staff` ở nơi `/usr/local` cho nhóm này ghi (Debian cũ), `admin` trên Ubuntu, đường dẫn ghi được nằm trên
cây thuộc root (`/etc`, `/usr`, `/var`, `/run`, `/tmp`, `/var/tmp`, `/home`, ...), và thư mục làm việc của root không
thuộc root suốt các cấp trên. Nhóm chỉ có từ LDAP hoặc SSSD thì **không thấy được**: hãy kiểm bằng tay
([README của runner](../../cmd/webkit-runner/README.vi.md) "Bật trên máy").

### 4.4 Launcher: mục catalog, script hoặc root

- Máy không có mục catalog, không có phần tự bật và `catalog_exec` không là `launcher`: không có launcher.
- Máy có mục catalog, `managed_scripts` hoặc `allow_root`. Trên máy mà runner **đang chạy**, không
  bao giờ khởi động lại trơn (việc đó biến lượt đang chạy thành `unknown`): hoặc là không có gì đang chạy, hoặc drain.
  Trên máy **chưa chạy runner**, chạy cùng các lệnh đó, bỏ dòng `drain`:
  ```sh
  sudo /usr/local/bin/webkit-runner setup --config /etc/webkit-runner/runner.json
  sudo /usr/local/bin/webkit-runner drain --wait --config /etc/webkit-runner/runner.json
  sudo systemctl try-restart cronhub-task-launcher.service
  sudo /usr/local/bin/webkit-runner setup --catalog-launcher --no-restart --config /etc/webkit-runner/runner.json
  sudo systemctl start webkit-runner
  ```
  Máy có mục catalog, không phải container và chưa chuyển thì lệnh `setup` đầu **thoát 9** (dự kiến): dòng
  `setup --catalog-launcher` khi đó thực hiện bước chuyển, thiếu nó thì runner không khởi động được (mã thoát 8). Bỏ dòng
  đó khi lệnh `setup` đầu thoát 0: container, không có mục catalog (chỉ script hoặc root), hoặc máy đã chuyển.
  `setup` chỉ cài và bật `cronhub-task-launcher.socket` (cùng service của nó) khi file cần đến nó, và gỡ
  chúng khi không còn; nó cũng nạp và kiểm file (file không hợp lệ lỗi ở đây, trước khi runner khởi động).
  Chạy lại sau mỗi lần đổi các thiết lập đó và sau mỗi lần nâng cấp runner (để lấy các dòng mới của unit).
- Unit task không root **che D-Bus**: script và task catalog không dùng được `systemctl`, `busctl`, `loginctl` hay client
  bus nào ("Failed to connect to bus" là điều dự kiến). Script cần bus phải chạy bằng root. Báo cho người viết script trước
  đợt 1.
- Root: cần `allow_root` trên máy, chạy qua `cronhub-task-launcher`, và lần đầu chạy mã mới hoặc tham số
  mới bằng root sẽ mở sự cố **nghiêm trọng `root_new_digest`**, sự cố luôn được thông báo (#36).

### 4.5 Kill switch (cài từ ngày đầu)

`/etc/webkit-runner/deny-scripts` và `/etc/webkit-runner/deny-root`: nội dung, chủ sở hữu, mode bất kỳ (file không
kiểm được coi như có mặt). Trong 2 giây và không cần mạng: script hoặc task root đang chạy bị kill
(`failed`, lý do `kill_switch`), không gì thuộc loại đó bắt đầu được (`policy_denied`), heartbeat báo `managed_scripts: false` hoặc
`root: false`. Xoá file để bật lại. Bỏ `allow_root` khỏi `runner.json` có hiệu lực ngay ở launcher, còn ở runner chỉ sau khi khởi động lại (qua drain, 6.7). Giới hạn:
kill switch không khống chế được script root đã chạy; trong tối đa 2 s nó có toàn quyền root (phần còn lại của T1/T10).

### 4.6 Chính sách bộ nhớ của unit task (#39) và cgroup v1

- `MemoryMax=` mặc định của unit task là **80 % RAM của máy**, đọc ở mỗi lần bắt đầu. Swap **được phép** (không đặt
  `MemorySwapMax=`), nên giới hạn này chặn bộ nhớ thường trú và task vượt mức bị đẩy ra swap trước khi bị kill.
- `memory_max` của job (chỉ revision script, 64 MiB tới 1 TiB) có thể hạ giới hạn của unit, không bao giờ nâng. Nó cần
  năng lực runner **`memory_max/1`**, thứ runner **chỉ công bố sau khi launcher xác nhận** (lần dò `features`).
  Vì lý do này, `postinst` của gói chạy `systemctl try-restart cronhub-task-launcher.service` ở mỗi lần nâng cấp.
  Tới khi launcher chạy file mới, trung tâm không gửi revision có giới hạn cho runner đó.
- Trên **cgroup v1 hoặc hybrid** (Rocky/RHEL 8, Ubuntu 20.04), swap **không bị chặn** (lab VM: 300 MiB vẫn sống dưới giới hạn 64M khi
  bật swap). Để giới hạn thành cứng, tắt swap trên máy đó hoặc đặt mức thấp hơn. Runner không báo điều này cho trung tâm.
- **Task catalog là unit task trên máy chạy chúng qua launcher** (`catalog_exec: "launcher"`, hoặc đã chuyển bằng
  `setup --catalog-launcher`, 4.4): mỗi task chạy trong `cronhub-task-<uuid>.service` riêng, với cùng trần của máy (mặc
  định 80 % hoặc `execution.limits`) và chính sách swap như script. Chỉ nơi runner còn tự chạy chúng (`in_process`, ví dụ
  runner trong container) thì chúng nằm trong `webkit-runner.service`, chịu `MemoryMax=256M` và `TasksMax=64` của nó (hoặc
  drop-in `catalog-concurrency.conf`). `memory_max` theo job chỉ áp dụng cho revision script.
- Nhiều task chạy cùng lúc thì mỗi task có trần 80 %, không phải tổng của chúng. `execution.max_tasks` và giới hạn theo job là cách kiểm soát.

### 4.7 Giữ chế độ Local tắt (đợt thử chỉ có Central)

Theo [README của runner](../../cmd/webkit-runner/README.vi.md) "Lịch Local (ngoại tuyến)" và [README](../../README.vi.md) "Giới hạn hiện tại":

- Trên mọi máy của đợt thử, bỏ `local_schedule` khỏi `runner.json` (hoặc đặt `false`; mặc định tắt). Khi đó runner không nhận lần
  giao Local.
- Trên server, không đặt `offline_max_seconds` của workspace: Local tắt theo từng workspace tới khi người vận hành đặt giá trị trên 0.
  Đừng đặt nó trong đợt thử.
- Runner không có năng lực `local_schedule/1` bị từ chối làm đích Local, nên không thể ghi job Local cho nó. Kiểm
  danh sách Runner và danh sách job (chế độ `local`: `GET /cronhub/jobs?mode=local`) không có mục nào.

## 5. Giám sát trong đợt thử

### 5.1 Chỉ số và cổng

| Theo dõi | Nguồn | Bình thường | Hành động khi |
|---|---|---|---|
| **R3** CPU DB | giám sát CPU của máy DB: trung bình 10 phút của mọi process postgres, theo % của một nhân (P2) | tới 60 % cho tới hết đợt 3; **mong đợi 73-79 % ở 300**; xem 3.3 theo đợt | trên 79 %: điều tra, không thêm máy; **85 %: dừng triển khai ngay** (mục 7, kịch bản 6) |
| **D2** nhận việc trong phút | truy vấn Q1 (tỷ lệ nhận trong phút) và Q2 (độ trễ bắt đầu của `cronhub.dispatch` trong `core.jobs`) ở Phụ lục A | >= 99.5 % | dưới 99.5 %: kịch bản 1 (ngoài diễn tập HA; trong lúc diễn tập áp dụng H6 ([thresholds.md](../load/thresholds.md) §6)) |
| **D5** 5xx | access log của Webkit; rerun4 ghi 503 `plugin_unavailable` với `reason=concurrency` (trần 64 request đang xử lý) | 0 | bất kỳ lần nào lúc thường hoặc dồn tải: kịch bản 6 |
| **D6** 401/403, 503 của giao diện | như trên | 0 | bất kỳ lần nào |
| **D1** thời gian nhận hết việc | từ tick tới lượt nhận việc cuối | <= 30 s | trên 30 s |
| Nhận việc p95 | phân vị từ access log của Webkit hoặc lớp biên (giám sát hiện có; không có trong Phụ lục A) | <= 250 ms lúc thường, <= 1 000 ms lúc dồn tải | vượt mức dồn tải |
| Heartbeat của runner | danh sách Runner (online trong 90 s) | mọi máy của đợt thử online | `runner_offline` (5 phút) |
| Lượt quét sự cố | thời gian chạy `cronhub.incidents` (lượt chạy job) | p95 <= 5 s | trên 15 s |

### 5.2 Các loại sự cố cần theo dõi

`cronhub.incidents` suy ra chúng mỗi phút ([CH12-incidents.md](../architecture/CH12-incidents.md) mục 1); liệt kê bằng
`GET /cronhub/incidents` (bộ lọc `status`, `severity`, `kind`, `env`, `job_id`, `runner_id`) hoặc ở tab Tổng quan và trang
Sự cố. Thông báo là một tin cho mỗi cặp (scope, loại), tối đa mỗi 15 phút, gửi cho thành viên nhóm workspace có
`cronhub:read`; nó cần phê duyệt `notify` và `group_members_public` (thiếu chúng, sự cố chỉ nằm trong ứng dụng).

| Loại | Mức độ | Ý nghĩa trong đợt thử | Kịch bản |
|---|---|---|---|
| `tick_missed` | cảnh báo | có attempt `missed` trong 24 h sau lần thành công cuối: dispatch trễ, lệch đồng hồ, runner đã dừng | 1 |
| `attempt_unknown` | nghiêm trọng | attempt mất lease hoặc runner khởi động lại; runner **bị chặn** tới khi đối soát | 3 |
| `runner_launcher_unavailable` | cảnh báo | launcher không trả lời trên một runner là đích của revision script hoặc root đang hoạt động, hoặc, với mô hình launcher, của revision catalog | 4 |
| `runner_root_withheld` | cảnh báo | runner không nhận việc root (deny-root, thư mục root bị từ chối, không biết trần bộ nhớ root) trong khi một job root đang hoạt động nhắm tới nó; nguyên nhân nằm trong sự cố | 4b |
| `root_new_digest` | nghiêm trọng | lần đầu chạy root với mã mới, tham số mới, hoặc mã được chuyển sang root; **luôn được thông báo**, không gộp | 5 |
| `attempt_failed` | nghiêm trọng | `failed` hoặc `timed_out` sau lần thành công cuối | chủ job |
| `runner_offline` | cảnh báo | runner đang bật mà 5 phút không thấy | mục 7, "Tra nhanh khác" |
| `runner_reenroll_required` | cảnh báo | bản gắn bị thu hồi trong khi một job đang hoạt động nhắm tới nó | 6.5 |

### 5.3 Xem ở đâu

- **Giao diện:** Tổng quan (các bộ đếm, năm sự cố chưa giải quyết mới nhất, runner online/offline, năm lỗi mới nhất), Sự cố,
  Lần thực thi (chi tiết attempt có `reason`: `kill_switch`, `launcher_unavailable`, `draining`), Runner.
- **Máy chạy runner:** journal của `webkit-runner.service` và `cronhub-task-launcher.service` (ghi journal vẫn chạy; bản thân lệnh
  `journalctl` là của systemd chuẩn). Các cụm cần tìm:
  - `runner configuration: account "x" is disabled on this machine: ...` và `catalog entry "x" is disabled`: một kiểm tra trên máy
    từ chối gì đó lúc khởi động.
  - `launcher_peer_refused: ...`: launcher từ chối kết nối của runner (`peer_refused`); khi `/proc` dùng `hidepid=2,gid=...`,
    launcher cần drop-in `20-runner-group.conf` do `setup --runner-user` cài (khởi động lại launcher sau đó).
  - `not started: ... (config_refused): <why>`: lượt chạy nêu tên thứ đã bị tắt; attempt là `policy_denied`. Server không nhận được nguyên nhân: hiện `config_refused` **không** được gửi cho server, giao diện hiện `policy_denied` và nguyên nhân chỉ có trong log runner (một PR khác đang đưa nó thành lý do phía server).
  - log nêu mức giao thức mà runner dừng lại sau một 422, và cảnh báo `WARNING ... clock skew` khi lần thử gia hạn nhận 401.
  - `<state_dir>/attempts/` (bản ghi đang chạy), `<state_dir>/rejected/` (bản sao kiểm toán của 4xx cuối cùng, 50 bản mới nhất trong 30 ngày),
    `<state_dir>/scripts/` (cache script).
- **Khoá log của server** (plugin, theo danh sách cho phép): `reason`, `method`, `err`, `count`, với `msg` bắt đầu bằng `cronhub:`. Các giá trị đã biết:
  `reason=dependency_unavailable` (503 của plugin, ghi log tối đa một lần mỗi giây), `reconcile_failed`, `state_drift` (trạng thái sự
  cố đã được sửa), `not_readable` (từ chối một lần tải script, có `actor` và `target_id`). 503 `plugin_unavailable` của chính
  host Webkit với `reason=concurrency` hoặc trần tần suất được ghi log bởi host, không phải plugin.
- **Mã thoát của runner:** 3 cần ghi danh lại, 6 bus xuất hiện trở lại trong namespace của runner (systemd khởi động lại nó),
  7 unit không che bus (không khởi động lại, hãy sửa unit), 8 mô hình catalog chạy trong process bị từ chối (không khởi động lại, hãy chuyển như ở 4.4), 1 thông tin đăng nhập hết hạn trước khi gia hạn; `drain --wait
  --timeout`: 4 còn attempt, 5 còn attempt trong runner trước 0.6.

## 6. Vận hành

### 6.1 Đối soát attempt unknown

Attempt `unknown` chặn runner của nó: không nhận việc mới và không thử lại gì (tick mới là `skipped_overlap`).
Đối soát từ danh sách Lần thực thi hoặc trang lần thực thi, hoặc bằng API. Cần `cronhub:manage`, phiên vừa nâng quyền, một
`Idempotency-Key`, `If-Match` với version của **attempt** (`"v<n>"`, từ `GET /api/v1/cronhub/executions/{id}?scope_id=...`,
`attempts[].version`) và body có quyết định cùng lý do:

**Trên giao diện** (cần `cronhub:manage` và phiên vừa nâng quyền):

1. Mở **Lần thực thi** (Executions), rồi lượt chạy chứa attempt đó (sự cố `attempt_unknown` nêu tên job).
2. Trong bảng attempt, ở dòng có trạng thái `unknown`, mở thao tác của dòng và chọn **Đối soát** (Reconcile).
3. Chọn **Kết quả** (Outcome) và ghi **Lý do** (Reason: bằng chứng bạn đã kiểm, ví dụ log của máy); nội dung được ghi vào audit log.
4. Xác nhận **Ghi nhận quyết định** (Record decision). Quyết định là cuối cùng.

Chỉ để tham khảo (cần phiên trình duyệt; API token bị từ chối): `POST /api/v1/cronhub/attempts/{id}/reconcile?scope_id=...`
với `Idempotency-Key`, `If-Match "v<version của attempt>"` (`version` của attempt trong chi tiết lượt chạy) và body
`{"outcome": "...", "reason": "..."}`.

Kết quả là `succeeded`, `failed`, `timed_out` hoặc `cancelled` (chỉ `cancelled` với attempt chưa từng bắt đầu). Quyết định giữ nguyên lịch sử và giải phóng runner. Trước hết hãy kiểm điều gì đã chạy trên máy (journal
của runner và bản ghi attempt trong `<state_dir>/attempts/`); một kết quả tới muộn từ runner cũng có thể tự giải quyết nó. Làm
việc này sau mỗi lần triển khai có qua `pending_approval` (2.2).

### 6.2 Kill switch

Mục 4.5. Để dừng việc script hoặc root trên cả đội máy, thêm file đó trên mọi máy của đợt thử bằng công cụ quản lý cấu hình (4.2). Thu hồi version script (6.4) là cách tương đương ở trung tâm cho một version.

### 6.3 Drain

Khởi động lại biến mọi lượt đang chạy thành `unknown`, nên hãy nâng cấp qua drain.

```sh
sudo /usr/local/bin/webkit-runner drain --wait --config /etc/webkit-runner/runner.json   # ngừng nhận việc, chờ tới khi không còn gì đang chạy
# cài gói hoặc file thực thi mới
sudo systemctl daemon-reload
sudo systemctl start webkit-runner
```

`drain` tạo `<state_dir>/drain`; `drain --wait --timeout 5m` thoát 4 nếu còn attempt; `drain --wait --timeout 0` chỉ
báo cáo (0 không có gì đang chạy, 4 drain được, 5 runner trước 0.6: không bao giờ gửi `SIGUSR1` cho nó). **Sau khi `--timeout` hết với mã thoát 4,
yêu cầu drain vẫn còn hiệu lực**: runner không nhận gì, nên các tick Central của nó thành `missed`, và nó thoát 0 rồi ở trạng thái dừng
khi đã hết việc. Chỉ có hai cách ra: để nó chạy xong rồi `systemctl start webkit-runner`, hoặc khởi động lại, làm mất
các lượt đang chạy (`unknown`). Tick Local trong lúc drain là `skipped_overlap`. Khi runner dừng, attempt Central dành cho
nó thành `missed` khi tới hạn chót. `postinst` của gói chỉ khởi động lại runner nếu lần dò báo không có gì đang chạy,
nếu không nó in các lệnh drain.

**`needrestart` (Debian, Ubuntu)** khởi động lại service có file thực thi bị thay sau các giao dịch apt, bất kể còn attempt
đang chạy. Gói deb và rpm kèm quy tắc giữ nó không đụng tới `webkit-runner.service` và các unit task
`cronhub-task-<uuid>.service` (tiến trình chính của chúng là `webkit-runner task-exec`, nên khởi động lại sẽ giết task
đang chạy); **máy cài bằng tay không có quy tắc đó**. Thêm quy tắc ở các máy này, bằng công cụ quản lý cấu hình, trước
khi thay file thực thi:

```sh
sudo install -d /etc/needrestart/conf.d
sudo tee /etc/needrestart/conf.d/webkit-runner.conf >/dev/null <<'EOF'
$nrconf{override_rc}{qr(^webkit-runner\.service$)} = 0;
$nrconf{override_rc}{qr(^cronhub-task-[0-9a-f]{8}-)} = 0;
EOF
```

File phải chứa đúng hai dòng này (không có tiêu đề do công cụ quản lý cấu hình thêm vào): gói deb kèm đúng file đó, và
nếu file có sẵn khác dù một byte thì lần cài đầu không tương tác sẽ lỗi ở câu hỏi conffile và để gói chưa cấu hình. Nếu
không thì cài với `-o Dpkg::Options::=--force-confold` (file của bạn được giữ và phải có đủ cả hai dòng). Để khôi phục:
`sudo dpkg --force-confold --configure -a`.

### 6.4 Thu hồi một version script

**Trên giao diện:** **Script** (Scripts), mở script, ở dòng version mở thao tác của dòng và chọn **Thu hồi phiên bản** (Revoke version; chỉ hiện với
`cronhub:manage` và chỉ khi version chưa bị thu hồi), ghi lý do rồi xác nhận. Chỉ để tham khảo (cần phiên trình duyệt,
API token bị từ chối): `POST /api/v1/cronhub/scripts/{id}/versions/{version}/revoke?scope_id=...` với `Idempotency-Key`
và body `{"reason": "..."}`.

Việc này cần `cronhub:manage`, phiên nâng quyền và lý do, không đảo ngược được và không phải là một phê duyệt. Lượt nhận việc và tải mới dừng lại, attempt Central đang chạy nhận `lease_revoked` và bị kill, lần giao Local đang giữ nhận
`stop` ở lần đồng bộ kế tiếp, xuất bản revision ghim version đó bị từ chối (`409 script_revoked`). **Runner Local đang ngoại tuyến vẫn
chạy nó tới khi hết cửa sổ** (T14); với các máy đó, dùng kill switch trên máy.

### 6.5 Ghi danh lại, tắt

Khi runner thoát 3 (`reenroll_required`), hoặc thông tin đăng nhập bị thu hồi, hoặc phản hồi gia hạn bị mất ("probably lost"):
dừng dịch vụ, quản trị viên ghi danh lại bản gắn để lấy token mới, chạy lại `webkit-runner enroll --token-file ...`,
rồi khởi động dịch vụ. Giữ thư mục trạng thái và các bản ghi attempt. Ghi danh lại kết thúc các attempt đang chạy
(`unknown`) và xoá năng lực cùng profile đã lưu tới khi có heartbeat mới. **Giao diện chỉ cho **Đăng ký lại** với runner đã tắt hoặc đã thu hồi.** Với runner còn khoẻ mà phải ghi danh lại (ví dụ thoát 3 sau khi mất phản hồi gia hạn): dừng dịch vụ, **Tắt** nó, rồi **Đăng ký lại**. Unit không khởi động lại runner
đã thoát 3, 7 hoặc 8 (`RestartPreventExitStatus=3 7 8`).

**Trên giao diện** (`cronhub:manage`, phiên nâng quyền): mở **Runner** (Runners), tìm runner, mở thao tác của dòng và chọn
**Đăng ký lại** (Re-enroll), **Tắt** (Disable) hoặc **Thu hồi** (Revoke), ghi lý do rồi xác nhận.

- **Đăng ký lại** cấp token ghi danh dùng một lần mới và làm token trước mất hiệu lực. Token **chỉ hiện một lần** trong hộp thoại;
  chép nó vào file chỉ root đọc được trên máy trước khi đóng hộp thoại.
- **Tắt** đưa runner ra khỏi đợt và thu hồi thông tin đăng nhập ngay (xem hành vi bên dưới). Drain máy, dừng dịch vụ, rồi mới tắt.
- **Thu hồi** làm thông tin đăng nhập mất hiệu lực vĩnh viễn và không hoàn tác được; hãy đăng ký runner mới để thay.

Chỉ để tham khảo (cần phiên trình duyệt, API token bị từ chối): `POST /api/v1/cronhub/runners/{id}/reenroll|disable|revoke?scope_id=...`
với `Idempotency-Key`, `If-Match "v<version của runner>"` và body `{"reason": "..."}`.

Tắt sẽ thu hồi ngay thông tin đăng nhập của runner: từ lúc đó server từ chối mọi request của runner ấy. CronHub không huỷ các attempt đang chạy vào lúc đó, nhưng runner không gia hạn được lease của chúng nữa. Trong vòng một lease (khoảng 2 phút) nó kill từng task đang chạy, và attempt kết thúc `unknown`, phải đối soát. Vì vậy việc tắt làm gián đoạn công việc đang chạy, đúng như hộp thoại xác nhận trên giao diện cũng nêu. Luôn drain máy trước (6.3) và chỉ tắt runner đã dừng, đã drain. Đưa nó trở lại cần Đăng ký lại (6.5).

### 6.6 Thứ tự nâng cấp

Thứ tự này là bắt buộc. Bộ nạp cấu hình của runner từ chối trường lạ (`DisallowUnknownFields`), và cùng bộ nạp đó
phục vụ `run`, `drain`, `setup` và launcher (launcher đọc lại file ở mỗi yêu cầu bắt đầu), nên một trường mà file thực thi
không biết làm hỏng cả bốn.

1. Sao lưu cơ sở dữ liệu (2.6).
2. **Mọi bản Webkit** và plugin trước (server trước runner). Chạy migration (2.4).
3. **Duyệt lại** CronHub trong Admin > Plugins nếu hash phê duyệt đổi (2.2); rồi đối soát các attempt `unknown` (6.1).
4. **Trước khi cài trên một máy**, kiểm máy theo các quy tắc mới: `grep -lE` và lần chạy thử `systemd-run` trong README của runner,
   "Ghi chú nâng cấp" ("Bus bị che"), và các quy tắc tài khoản, đường dẫn ở "Bật trên máy". Hai kết quả khác nhau: **đường dẫn ghi được nằm trên
   cây thuộc root làm cấu hình không hợp lệ** (runner không nạp); còn kiểm tra trên máy bị trượt (nhóm, thư mục làm việc
   của root) chỉ tắt tài khoản, mục catalog hoặc root đó, kèm dòng log lúc runner khởi động.
5. **Từng máy, qua drain:** `sudo /usr/local/bin/webkit-runner drain --wait --config /etc/webkit-runner/runner.json`; cài
   file thực thi và unit mới; `sudo systemctl daemon-reload`. `postinst` của gói chạy `systemctl try-restart cronhub-task-launcher.service`
   (không cần drain; unit task sống qua lần đó; một lần bắt đầu trùng lúc khởi động lại có thể kết thúc `failed` hoặc `launcher_unavailable`); khi cài tay, bạn tự
   chạy lệnh đó. Trên máy có launcher, chạy `sudo /usr/local/bin/webkit-runner setup --config /etc/webkit-runner/runner.json` (lệnh
   kiểm file và nạp lại systemd; nó chỉ khởi động lại launcher khi file unit đổi, nên `try-restart` ở trên lo phần còn lại). Nếu `setup` thoát 9 (có mục catalog trên máy chưa chuyển), chạy
   `sudo /usr/local/bin/webkit-runner setup --catalog-launcher --no-restart --config /etc/webkit-runner/runner.json` (4.4).
   Rồi `sudo systemctl start webkit-runner`.
6. **Chỉ sau khi cả runner lẫn launcher trên máy đó đã chạy file thực thi mới**, thêm các trường `runner.json` mới (ví dụ
   `execution.limits.*.memory_max`), chạy `setup` (để kiểm), và áp dụng qua drain rồi khởi động, không bao giờ khởi động lại trơn.
7. Kiểm các năng lực mà runner công bố (`memory_max/1` chỉ xuất hiện sau khi launcher xác nhận).

### 6.7 Thứ tự quay lui

Thứ tự này là bắt buộc. Dừng khi vấn đề đã hết. Với sự cố khẩn về script hoặc root, trước tiên tạo (các) file
kill switch (4.5): chúng có tác dụng trong 2 giây và không cần đổi `runner.json`.

1. **Đưa `runner.json` về schema của version đích.** Trường mới hơn (ví dụ `limits.*.memory_max` trước khi có
   chính sách bộ nhớ, hoặc cả khối `execution`, thứ 0.5.x không biết: có từ 0.6.0 ở commit `b99740f`) làm `run`, `drain`, `setup` và launcher lỗi. Khi bỏ
   `allow_root`, **cũng bỏ mọi mục `tasks[]` có `uid` 0**: mục như vậy mà không có `allow_root` làm file không hợp lệ
   (`uid 0 needs execution.allow_root`) và runner từ chối khởi động. Cũng bỏ `managed_scripts` và các tài khoản root nếu
   không cần. Launcher thấy việc bỏ `allow_root` ngay; runner chỉ thấy sau khi khởi động lại.
2. **`sudo /usr/local/bin/webkit-runner drain --wait --config /etc/webkit-runner/runner.json`** (không bao giờ khởi động lại trơn). Xác nhận
   `drain --wait --timeout 0` thoát 0 và `<state_dir>/attempts/` không còn. Runner cũ không đọc được thư mục `attempts/` hay
   file trạng thái Local mới: **chỉ hạ cấp từ trạng thái đã drain**. Runner thấy cả `attempt.json` lẫn một
   `attempts/` không rỗng thì từ chối khởi động.
3. **Trên máy đã được chuyển sang Phase 2** (có drop-in `/etc/systemd/system/webkit-runner.service.d/10-catalog-launcher.conf`), chạy
   `sudo /usr/local/bin/webkit-runner setup --catalog-launcher --undo --no-restart` bằng file thực thi **đang được cài**, trước khi
   thay nó. Thiếu bước này, file cũ chạy dưới drop-in có tập bounding rỗng sẽ lỗi mọi lần bắt đầu catalog trong process với
   `setresuid` `EPERM`. **Đừng** ghim `catalog_exec` khi hạ cấp về bản không có `execution.catalog_exec` (trước Phase 1, bản có
   `launcher/2`): runner và launcher của bản đó từ chối `runner.json` có trường này (bước 1). Chỉ ghim `in_process` trên bản đích có hỗ trợ.
   **Cài file thực thi cũ** (và unit), rồi `sudo systemctl daemon-reload`.
4. **Khởi động lại launcher** để nó chạy cùng file thực thi: `sudo systemctl try-restart cronhub-task-launcher.service`, hoặc chạy
   `sudo /usr/local/bin/webkit-runner setup --config /etc/webkit-runner/runner.json` (lệnh này cũng nạp và kiểm file,
   và gỡ unit launcher khi không còn phần tự bật nào; máy đã drain nên không có gì đang chạy). Nếu `setup` báo
   file không hợp lệ, hãy sửa trước bước 5.
5. **`sudo systemctl start webkit-runner`.**
6. **Phê duyệt / plugin.** Quay lui plugin cần **thêm một lần super admin phê duyệt** (hash đổi). Quay lui ứng dụng về 0.5.x
   chỉ an toàn **khi chưa có revision script nào**: `SELECT count(*) FROM cronhub.job_revisions WHERE task_kind = 'script';`
   phải là `0`; nếu không, hãy sửa tiến lên. Phần Down của migration không dành cho production. Các ảnh hưởng về hành vi của 0.5
   được liệt kê trong ghi chú nâng cấp của README (job `queue` hoặc `parallel` chạy như `skip`; lượt trên 1 h kết thúc `unknown`).
   Diễn tập quay lui (B1-B3) **chưa chạy**.

## 7. Kịch bản ứng phó sự cố (6 kịch bản chính)

Luôn làm: ghi thời điểm, loại và đối tượng trong sự cố, xác nhận nó **trên giao diện** (**Sự cố** (Incidents): thao tác của dòng hoặc hộp thoại chi tiết, **Xác nhận đã nhận** (Acknowledge) hoặc **Đóng sự cố** (Resolve), kèm lý do; `cronhub:manage` và phiên nâng quyền; để tham khảo, API là `POST /api/v1/cronhub/incidents/{id}/acknowledge|resolve?scope_id=...`, chỉ nhận phiên trình duyệt), và đừng tự giải quyết khi tình trạng vẫn còn. Loại **trạng thái** (runner, phân công, attempt unknown) đã giải quyết bằng tay không mở lại trong một giờ; loại **sự kiện** (`attempt_failed`, `tick_missed`) chỉ mở lại khi có attempt mới hơn lần giải quyết ([CH12-incidents.md](../architecture/CH12-incidents.md) mục 2).

### Kịch bản 1. Task theo lịch bị `missed` (`tick_missed`, D2 giảm)

- **Dấu hiệu:** `tick_missed`; nhiều attempt `missed` trong cùng một phút; `cronhub.dispatch` bắt đầu trễ một phút.
- **Nguyên nhân đã biết:** (a) hàng đợi job của Webkit bị trễ (rerun4 mục 7): đã sửa trong Webkit bằng PR #178 (G1, `c20e9696dc9c`); nếu tái diễn sau
  khi ghim thì đó là lỗi quay lại, hãy chuyển cho phía lõi Webkit. (b) đồng hồ server ứng dụng nhanh hơn PostgreSQL quá khoảng
  3 s (2.5). (c) một bản chạy đuổi kịp hoặc Webkit thử lại ghi tick trong 3 s cuối của nó. (d) runner đã dừng hoặc đang drain.
  (e) `jobs.concurrency` dưới 3 (2.3).
- **Kiểm:** độ lệch NTP trên server ứng dụng và DB (dưới 100 ms); Phụ lục A Q1 và Q2 (độ trễ bắt đầu của `cronhub.dispatch`); runner có online không; những phút nào.
- **Hành động:** sửa đồng hồ; đừng nới dung sai. Phút bị lỡ không bao giờ được chạy lại ("không chạy bù"); chạy tay các job bị ảnh hưởng
  nếu chủ dự án quyết định. Ngừng thêm máy khi D2 < 99.5 % (ngoài diễn tập HA; trong lúc diễn tập áp dụng H6 ([thresholds.md](../load/thresholds.md) §6)).

### Kịch bản 2. CronHub ở `pending_approval` sau khi triển khai

- **Dấu hiệu:** plugin bị tắt trong Admin > Plugins; runner bị từ chối; lease không được gia hạn.
- **Hành động:** super admin duyệt lại **ngay**. Rồi liệt kê các attempt `unknown` và đối soát (6.1). Nếu không duyệt được trong 120 s
  của một attempt đang chạy, nó kết thúc `unknown`. Phòng ngừa: triển khai trong khung giờ không có lượt chạy dài, xếp lịch người duyệt (G4).

### Kịch bản 3. `attempt_unknown` (một runner bị chặn)

- **Nguyên nhân:** runner bị kill hoặc khởi động lại mà không drain; mất lease (khoảng trống chờ duyệt, mạng, server khởi động lại); ghi danh
  lại thông tin đăng nhập; `lease_revoked`.
- **Kiểm:** journal của runner; `<state_dir>/attempts/` và `rejected/`; process có chạy không (tiến trình hỗ trợ kill nhóm
  process của task khi runner chết).
- **Hành động:** đối soát (6.1) kèm bằng chứng. `unknown` lặp lại trên một máy: drain rồi xem đồng hồ và tình trạng thông tin đăng nhập
  (`reenroll_required`, 6.5).

### Kịch bản 4. `runner_launcher_unavailable`

- **Ý nghĩa:** runner công bố `launcher: false`, rút `managed_script/1` và root, báo tick Local của script và root
  là `policy_denied` với lý do `launcher_unavailable`, và dò lại mỗi 30 s. **Trên máy đã chuyển sang launcher (mặc định ở
  bản này), task catalog cũng bị rút lại**; chỉ máy còn ở `in_process` vẫn chạy chúng.
- **Kiểm:** `systemctl status cronhub-task-launcher.socket cronhub-task-launcher.service`; socket có mặt; version file thực thi của
  launcher (nó giữ file cũ tới khi khởi động lại); một kiểm tra tài khoản hoặc đường dẫn bị trượt (dòng log); thiếu `/run/dbus`.
- **Hành động:** `systemctl restart cronhub-task-launcher.service` (không cần drain; unit task đang chạy là riêng), hoặc
  `webkit-runner setup --config ...` nếu thiếu unit. Nếu sự cố kéo dài qua một lần nâng cấp gói thì launcher
  chưa được khởi động lại (khi đó `memory_max/1` cũng bị rút).

### Kịch bản 4b. `runner_root_withheld`

- **Ý nghĩa:** runner đã bật root và launcher của nó chạy được, nhưng nó không nhận việc root, trong khi một job
  script root hoặc catalog root đang hoạt động nhắm tới nó. Các lượt Central của nó hiện `policy_denied` trong lịch sử và lịch
  Local của nó dừng; trước khi có sự cố này không có gì khác báo điều đó. Chi tiết sự cố nêu nguyên nhân. **Việc không root không bị ảnh hưởng.**
- **Thứ tự ưu tiên:** khi có nhiều nguyên nhân cùng lúc, sự cố nêu nguyên nhân đầu tiên trong `deny_root`, `memory_cap_unknown`,
  `root_dir_refused`: nguyên nhân chặn mọi job root đứng trên nguyên nhân chặn ít hơn. `root_dir_refused` chỉ ảnh hưởng script
  root (mục catalog root vẫn được nhận), nên chỉ được nêu khi không có nguyên nhân khác; nguyên nhân đổi dần khi bạn
  xử lý từng cái.
- **Nguyên nhân `deny_root`:** có kill switch `/etc/webkit-runner/deny-root`. Đây là chủ ý trong một sự cố root (kịch bản 5);
  xoá file khi đã xem xét xong, hoặc lưu trữ hay đổi đích các job root thì sự cố tự giải quyết.
- **Nguyên nhân `root_dir_refused`:** các kiểm tra trên máy từ chối thư mục làm việc của root (ví dụ người khác ghi được). Đọc
  lời từ chối trong journal của runner và sửa thư mục (`webkit-runner setup --check`).
- **Nguyên nhân `memory_cap_unknown`:** launcher không tính được trần bộ nhớ của root; đặt `execution.limits.root.memory_max`
  trong `runner.json` (ví dụ `"2G"`) hoặc sửa việc đọc bộ nhớ của máy, rồi khởi động lại runner.
- **Nguyên nhân `root_off`:** runner là bản mới và không báo lý do, chỉ có `root: false`: root không còn được nhận (ví
  dụ `allow_root` bị bỏ khỏi `runner.json`). Bật lại root, hoặc lưu trữ hay đổi đích các job script root thì
  sự cố tự giải quyết. Runner cũng bỏ luôn `managed_scripts` thì hoàn toàn không báo `root` và không mở sự cố nào,
  kể cả khi job script root vẫn nhắm tới nó: hãy kiểm các runner đó trong danh sách runner.
- **Nguyên nhân `not_reported`:** runner cũ hơn `root_withheld/1` và chỉ báo `root: false`; đọc journal của nó để biết
  nguyên nhân, hoặc nâng cấp nó. Launcher ngừng chạy thì thuộc kịch bản 4.
- **Tự giải quyết** ở lượt quét kế tiếp sau heartbeat nhận lại việc root.

### Kịch bản 5. `root_new_digest` (nghiêm trọng)

- **Ý nghĩa:** một lượt chạy root đã bắt đầu với mã, tham số hoặc tài khoản chưa từng thấy trên runner đó. Đây là tín hiệu
  thời gian thực duy nhất cho T1; với lượt root Local nó tới cùng báo cáo, có thể nhiều giờ sau. Nó được thông báo ở mọi trạng thái.
- **Hành động:** xác định job, revision, người duyệt và `approval_kind` (tự duyệt hay độc lập) trong audit; hỏi xem có nằm trong dự kiến không.
  Nếu không: tạo `/etc/webkit-runner/deny-root` trên các máy liên quan, thu hồi version script (6.4), tạm dừng job, rồi
  điều tra. Mục catalog root (tham chiếu mã `catalog:<task>@<version>/<policy>@<version>`) cũng mở sự cố này, ở lần
  bắt đầu đầu tiên của mỗi version task trên runner đánh dấu mục đó là root: khi đó tạo `deny-root`, bỏ hoặc sửa mục trong
  catalog của máy, và tạm dừng job. Dấu root do chính runner khai, nên runner bị chiếm sẽ không mở sự cố nào.

### Kịch bản 6. DB bão hoà hoặc 503 (R3, D5, D6)

- **Dấu hiệu:** CPU DB trên mức chấp nhận 79 % (điều tra, không thêm máy) hoặc **85 % (dừng triển khai ngay)**; HTTP 503 `plugin_unavailable` `reason=concurrency` trong phút dồn tải; thao tác trên
  giao diện lỗi vì thiếu slot; nhận việc p95 vượt giới hạn.
- **Bối cảnh:** ở 1 000 máy, đây là kiểu hỏng đã gặp (chạm trần 64, đang xử lý 61-64) với pool plugin mặc định 4; với `limits.db_pool: 8` (E1), hai lần chạy 1 000 máy có 0 lần từ chối như vậy trong khung đo ([báo cáo E1](../load/report-2026-12-27-e1-dbpool.md)), nhưng tick đồng loạt đầu tiên khi cả đội máy khởi động nguội vẫn chạm trần một lần. Ở 300 máy là 0.
- **Kiểm:** `webkit_plugin_db_pool_max{plugin="cronhub"}` bằng 8 trên mọi bản chạy (4 nghĩa là bản đó chưa được khởi động lại từ khi duyệt, 2.2); các nhóm đứng đầu trong `pg_stat_statements` (rerun4 mục 4: `core_api.machine_require` 36 %, nhận việc 12 %); số kết nối
  so với `max_connections`; tick đồng loạt; máy có chu kỳ poll quá ngắn (dưới 5).
- **Hành động:** ở 85 %, dừng triển khai và drain các máy của đợt mới nhất (6.3, rồi tắt, 6.5); không thêm máy; xác nhận mọi runner ở `poll_seconds` 5 (jitter mặc định bật); nếu chủ dự án đồng ý, tạm dừng
  các job đồng loạt nặng nhất. Cách sửa tận gốc (ít lượt đi về hơn cho mỗi request máy) thuộc lõi Webkit (rerun4
  mục 10 ý 2).

### Tra nhanh khác

| Triệu chứng | Nguyên nhân có thể | Hành động đầu tiên |
|---|---|---|
| `runner_offline` | máy hoặc mạng hỏng, runner dừng, đã drain | xem trạng thái dịch vụ; có còn yêu cầu drain không? (runner khi khởi động xoá file drain còn sót) |
| runner thoát 6 | unit mất phần che bus | systemd khởi động lại nó; so với unit của gói |
| runner thoát 7 | phần ghi đè bỏ `InaccessiblePaths` / `TemporaryFileSystem` | sửa unit; nó không được khởi động lại |
| `policy_denied` `kill_switch` | có file deny | là chủ ý; xoá file để chạy lại |
| `policy_denied` (nguyên nhân `config_refused`) | kiểm tra trên máy từ chối tài khoản hoặc đường dẫn; nguyên nhân **chỉ có trong log runner** | đọc dòng log, sửa nhóm hoặc đường dẫn |
| cảnh báo gia hạn "clock skew" | đồng hồ runner nhanh hơn quá 1 h | sửa NTP; không cần ghi danh lại |

## 8. Giới hạn đã biết và rủi ro còn lại

| ID | Phần còn lại | Tình trạng trong đợt thử |
|---|---|---|
| **T25** | Runner vẫn giữ `CAP_SETUID`, `CAP_SETGID` và `CAP_KILL` (process uid 0). Một process thấy được bus là đường vòng tới bus qua `/proc/<pid>/root` khi capability của nó là tập con của runner; điều này gồm cả process thường, không root, của bất kỳ tài khoản nào. Dịch vụ khác và phiên người dùng trên máy không che bus. Cách sửa dứt điểm: **ADR đã được chấp nhận [runner-privilege.md](../architecture/runner-privilege.md)** (runner không có capability setuid), **vẫn đang làm**. Trong lúc chờ: cấp cho dịch vụ root một capability ngoài tập đó (ví dụ `CAP_WAKE_ALARM`) và `InaccessiblePaths=/run/dbus` ở nơi không cần bus. Phát hiện trong lần rà quyền nội bộ của host (runner uid 0 có `CAP_SETUID`/`CAP_SETGID` tới được bus qua `/proc/<pid>/root`) chính là mối đe doạ này |
| **T26** | PID bị dùng lại: trên kernel dưới 6.5 (mọi máy được hỗ trợ trừ Ubuntu 24.04), phép kiểm phía bên kia đọc cgroup hai lần thay vì dùng `SO_PEERPIDFD`; đọc hai lần thu hẹp khoảng hở nhưng không đóng nó. Lab VM V6: khi launcher bị làm khựng, PID dùng lại vẫn nằm trong cgroup của runner khiến launcher chấp nhận một phía lạ **16/16 trên Ubuntu 20.04 và 11/11 trên Rocky 8**. Cần một process uid 0 lạ và một process trong unit của runner fork được tới khi nhận đúng PID vừa được giải phóng |
| swap trên cgroup v1 | Trên cgroup v1 hoặc hybrid (mặc định của RHEL/Rocky/Alma 8, mặc định của Ubuntu 20.04), giới hạn bộ nhớ của task không chặn swap (4.6) |
| Task catalog root | Server chỉ thấy những gì runner báo (`tasks[].root`, `catalog_root/1`): huy hiệu, audit và `root_new_digest` dựa trên lời khai của chính máy, runner quá cũ để báo thì hiện là chưa báo cáo, và file thực thi bị đổi dưới cùng version task chỉ mở `root_new_digest` với runner có báo digest file thực thi (`catalog_digest/1`), còn lượt root Local chỉ được xét theo `run_as` của báo cáo với runner có `local_run_as/1`. Thứ tự nâng cấp: **server trước, rồi tới đội runner** (runner báo digest cho một server chưa có mốc nền sẽ mở một `root_new_digest` cho mỗi mục root ở lần bắt đầu root đầu tiên). Catalog của máy và `allow_root` vẫn là chốt kiểm soát (T13, [managed-scripts.md](../architecture/managed-scripts.md) 4.3 "Root catalog entries"). |
| T1 | Người có `cronhub:approve` và `cronhub:publish` có thể tự duyệt và xuất bản script root tới các máy đã bật; không có cảnh báo thời gian thực cho chính việc duyệt, tín hiệu đầu tiên là `root_new_digest` ở lần bắt đầu root đầu tiên. Workspace có thể yêu cầu người thứ hai (cài đặt `self_approval`, mặc định tắt: `allowed`) |
| T3, T4 | Kẻ tấn công chạy được SQL tuỳ ý, hoặc một điểm kết thúc TLS được cả hai phía tin, có thể giả mạo script: chấp nhận cho đợt thử (D8) |
| T14 | Runner Local đang ngoại tuyến vẫn chạy version đã bị thu hồi tới khi hết cửa sổ |
| Cách ly tài khoản | Tài khoản là đơn vị cách ly. Các task cùng tài khoản thấy nhau trong `/proc`, gửi được tín hiệu cho nhau và, khi `ptrace_scope` của Yama là 0, đọc được bộ nhớ của nhau. **Mỗi miền tin cậy một tài khoản** |
| T11 | Nhiều task chạy cùng lúc có thể cùng vượt RAM (mỗi task có trần 80 %) |
| Kill switch | Không khống chế được script root đã chạy; có tối đa 2 s toàn quyền root |
| Bus | Unit task không root không có D-Bus: script không root không dùng được `systemctl` |
| SELinux / VM | Đã có chứng minh trên VM với SELinux enforcing cho Rocky 8.10 ([lab 28/12](../lab/phase3-vm-lab-2026-12-28.md)) và Rocky 9.9, cgroup v2 ([lab 29/12](../lab/phase3-vm-lab-2026-12-29-rocky9-jammy.md)): policy targeted, boolean mặc định, chỉ miền dịch vụ unconfined, không có AVC nào của CronHub. Ubuntu 22.04.5 đã chạy VM trên mã Phase 3 (cùng lab 29/12; không có SELinux). **Chưa chạy trong VM:** Ubuntu 24.04, Debian 11 và Debian 12 (chỉ lab container); VM Phase 3 với backend thật (phần khác version chỉ dùng trung tâm giả lập); cổng độ trễ 200 lượt và việc đối chiếu catalog dưới unit Phase 3; khởi động lại socket khi có task đang chạy; hàng chờ sau khi chuyển; `RestrictSUIDSGID` trên RHEL 8; `SocketGroup=` khi thiếu nhóm. Alma và RHEL suy ra từ Rocky (chủ dự án quyết định 2026-12-25); độ bao phủ của R13 dưới mô phỏng còn yếu. Phát hiện F3 của lab 29/12 (`setup --runner-user --check` từ chối một máy `hidepid=2` trơn dù runner chạy được) đã sửa ở PR #94 và #95, chưa chạy lại trong VM |
| Sức chứa server | 1 000 máy ở poll 5 s **chưa phát hành được** với bằng chứng hiện có. Với `limits.db_pool: 8` (E1, [báo cáo](../load/report-2026-12-27-e1-dbpool.md)), D5 và D6 bằng 0 ở cả hai lần chạy 1 000 máy, nhưng mỗi lần trượt một cổng: run1000a trượt D2 (99.03 %; việc quy cho một tick khởi động nguội trong giai đoạn làm nóng chưa được chứng minh, R3 189 %), run1000b trượt R3 (200 % do làm tròn, tính là trượt). Với pool 4 ([rerun5](../load/report-2026-12-26-rerun5.md)), D5 và D6 trượt ở 1 000 máy. Còn mở: R3, và trần 64 trong phút dồn tải (rerun4 mục 9). Bản sửa truy vấn nhận việc ngày 2026-12-29 ([báo cáo](../load/report-2026-12-29-claim-plan.md)) chưa được đo ở 1 000 máy |
| Chưa đo | Diễn tập quay lui, khung 30 phút, poll 2 s, mức tăng của R2, lớp dồn tải trong HA |

## 9. Điều kiện kết thúc và dữ liệu để quyết định tiến tới 1 000 máy

**Kết thúc đợt thử (phải đạt tất cả):** đợt 4 xong với ít nhất đủ thời gian quan sát; mọi cổng ở 3.1 đạt, riêng R3 trong khoảng 73-79 %;
không có vi phạm C1-C6 nào không giải thích được; không có `unknown` chưa đối soát quá thời gian trong kịch bản; mọi sự cố `root_new_digest` đã được giải thích;
không có sự cố nghiêm trọng đang mở mà không có người chịu trách nhiệm; một lần diễn tập HA đạt (nếu có 2 bản chạy); đã tập một lần nâng cấp qua drain và một lần quay lui
`runner.json` trong đợt thử.

**Dữ liệu cần thu (theo từng đợt, giữ trong thư mục kết quả theo cấu trúc rerun4, không có bí mật):**

1. SHA commit (plugin, ghim Webkit), version runner, cấu hình máy, cấu hình DB, và bản phân phối/kernel/systemd/cgroup theo nhóm máy.
2. Đạt/trượt theo từng cổng kèm con số: D1, D2 (Phụ lục A Q1 và chuỗi độ trễ bắt đầu trong `core.jobs` của Q2), D3-D7, độ trễ p95 theo lớp, R1-R6, H1-H6, ghi
   `NOT MEASURED` ở chỗ không đo.
3. DB: CPU theo % của một nhân từ máy DB (P2) so với ước tính ở 3.3, ms DB mỗi request, số commit và WAL mỗi request, các nhóm đứng đầu trong `pg_stat_statements`
   (so với rerun4 mục 4), số kết nối.
4. Số lượng theo loại sự cố và thời gian tới lúc xác nhận/giải quyết; mọi `unknown` kèm nguyên nhân; mọi phút `missed` kèm nguyên nhân.
5. Việc dùng root và script: số lượt theo tài khoản, danh sách `root_new_digest`, các lần dùng kill switch, các đợt `launcher_unavailable`.
6. Sự kiện về chính sách bộ nhớ: các lần OOM kill, các máy có cgroup v1 và swap.
7. Thời gian nâng cấp và quay lui, số attempt thành `unknown` vì chúng.
8. Dự phóng mới cho 1 000 máy: chạy lại kịch bản 1 000 máy của rerun4 trên Webkit đã sửa. Các mục còn mở ở đó: D5 (482 và 7 261),
   D6, R3 (206-226 % so với 200 %), trần concurrency trong phút dồn tải. Từ đó tới nay, với `limits.db_pool: 8` (E1, [báo cáo](../load/report-2026-12-27-e1-dbpool.md)):
   D5 và D6 bằng 0 ở cả hai lần chạy 1 000 máy; run1000a trượt D2 (99.03 %; R3 189 %) và
   run1000b trượt R3 (200 % do làm tròn).

**Chỉ tiến tới 1 000 máy nếu:** đạt điều kiện kết thúc đợt thử; D2 giữ ở 99.5 % trở lên trên tải thật; và chủ dự án đã
quyết định về việc cải tiến đường request máy của Webkit (ít lượt đi về hơn, rerun4 mục 10 ý 2) hoặc duyệt ngưỡng R3
mới cho cỡ đích. Quyết định 1 000 máy là của chủ dự án; tài liệu này không đặt con số nào cho nó.

## 10. Cần xác nhận

Không còn mục nào. G2 và G3 đạt ngày 2026-12-25 (plugin PR #49, ghim `c20e9696dc9c`; D2 100.00 % ở 300 máy). Tiêu chí HA
khi kill một bản chạy được chủ dự án quyết định ngày 2026-12-25 và là cổng H6 trong
[thresholds.md](../load/thresholds.md): mỗi lần kill mất tối đa một phút tick Central, tất cả được ghi `missed`, không mất
âm thầm, không trùng, dispatch bình thường từ phút kế tiếp.

## Phụ lục A. Truy vấn đo trên production (chỉ đọc)

**Role giám sát (chủ dự án quyết định 2026-12-25).** Dùng một role riêng có `SELECT` và không có quyền ghi. Tạo role là **bước của người
vận hành, cần superuser của cơ sở dữ liệu, hoặc chủ sở hữu các bảng (role migrate của Webkit)**: cấp quyền trên `core.jobs` cần
chủ sở hữu của bảng đó, không chỉ chủ sở hữu của schema. Tạo role **không có mật khẩu** rồi đặt mật khẩu tương tác, để
không có bản rõ nào vào log DDL:

```sql
CREATE ROLE cronhub_monitor LOGIN CONNECTION LIMIT 2;
-- sau đó, trong psql:  \password cronhub_monitor
ALTER ROLE cronhub_monitor SET statement_timeout = '30s';
ALTER ROLE cronhub_monitor SET default_transaction_read_only = on;
GRANT USAGE ON SCHEMA cronhub, core TO cronhub_monitor;
GRANT SELECT ON core.jobs TO cronhub_monitor;
-- quyền tối thiểu cho các truy vấn của phụ lục này:
GRANT SELECT ON cronhub.job_executions, cronhub.execution_targets, cronhub.job_revisions,
               cronhub.execution_attempts, cronhub.execution_events, cronhub.incidents TO cronhub_monitor;
```

**Cách rộng hơn, kèm cảnh báo:** `GRANT SELECT ON ALL TABLES IN SCHEMA cronhub TO cronhub_monitor` còn cho role đọc
**mã nguồn script, log attempt và bản gắn runner**. Dùng danh sách sáu bảng ở trên trừ khi chủ dự án chấp nhận điều đó. Bảng do
migration về sau thêm vào không nằm trong cách nào.

**Kiểm sau khi tạo.** Role không được chạy được hàm `SECURITY DEFINER` nào trong `core`:

```sql
SELECT p.oid::regprocedure AS function
  FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
 WHERE n.nspname = 'core' AND p.prosecdef
   AND has_function_privilege('cronhub_monitor', p.oid, 'EXECUTE');
```

Truy vấn này phải không trả về dòng nào; nếu có, thu hồi `EXECUTE` (nguyên nhân thường là quyền mặc định cho `PUBLIC`) trước khi dùng role.
`default_transaction_read_only` chỉ là mặc định của phiên mà client tắt được: **chốt bảo vệ thật là role
không có quyền ghi** (không `INSERT`, `UPDATE`, `DELETE`, không sở hữu đối tượng nào của `cronhub` hay `core`, không thuộc role nào
ghi được). Các câu lệnh tạo role chưa được chạy ở đây.

Chạy các truy vấn định kỳ (gợi ý: mỗi 5 phút với Q1-Q2, mỗi giờ với Q3, mỗi phút hoặc khi cần với Q4) bằng role **chỉ đọc** ở trên. Mọi câu lệnh là `SELECT`; có thể buộc phiên chỉ đọc bằng `PGOPTIONS='-c default_transaction_read_only=on'`.
Đặt `scope` là UUID workspace CronHub (ID nhóm), ví dụ
`psql -v scope="'<uuid>'" -f queries.sql`. Q2 đọc bảng `core.jobs` của lõi Webkit, role ở trên đọc được bảng này.

Đã kiểm với: các migration CronHub 00001-00029 chạy trên một PostgreSQL 16 tạm, `core.jobs` được thay bằng một bảng có
các cột mà bản dump rerun4 chọn (`id, name, status, created_at, run_at, redis_published_at, started_at, finished_at,
worker_id, attempt, max_attempts`; bảng thật là của Webkit và không nằm trong repo này). Cả năm truy vấn chạy không lỗi trên
schema rỗng đó; chúng chưa được chạy trên dữ liệu production. Logic D2 theo bộ sinh tải
(`cmd/cronhub-loadgen/reconcile.go`: attempt của tick Central so với sự kiện nhận việc, `execution_events.status = 'claimed'`)
và logic độ trễ theo `docs/load/results/2026-12-25-rerun4-tools/jobs_lag.py` (`started_at - created_at`, trễ khi trên 1 s).
Webkit (ở `c20e969`, `go/internal/core/jobs/jobs.go`) xoá các dòng `core.jobs` đã xong và cũ hơn 30 ngày (`DeleteFinishedJobs`), nên Q2 thấy tối đa 30 ngày lịch sử; hãy lưu số liệu Q2 trong hệ thống giám sát của bạn.

Mức tăng lưu trữ: CronHub tự xoá các lượt chạy đã xong (cùng attempt, sự kiện, kết quả, mảnh log) cũ hơn 30 ngày (README, phần thời hạn giữ dữ liệu; migration 00035), nên các bảng sổ `cronhub.*` ổn định ở khoảng 30 ngày lượt chạy thay vì tăng mãi. Tính kích thước cơ sở dữ liệu cho 30 ngày với tần suất đo được; các lượt dọn đầu tiên sau khi nâng cấp xử lý phần tồn đọng cũ. Đo trên container PostgreSQL 16 có 2 CPU, mọi bảng con đều có dữ liệu cho từng attempt (ba sự kiện, một lượt nhận việc, một kết quả, bốn mảnh log, hai lần gia hạn; 450 000 attempt lịch sử): khoảng 0.9 ms mỗi attempt, nên một lô 1 500 attempt mất khoảng 1.7 s, và một lượt chạy các lô tới 10 s: khoảng 9 000 attempt mỗi lượt 5 phút, khoảng 2.6 triệu attempt mỗi ngày (dòng gọn hơn thì nhanh khoảng gấp ba). So nó với mức tăng của sổ (1 000 runner có tick mỗi phút ghi khoảng 1.4 triệu attempt mỗi ngày): dư khoảng 1.8 lần, không phải một bậc độ lớn, nên hãy theo dõi tuổi của lượt chạy cũ nhất; nếu nó cũ hơn 30 ngày cộng một ngày thì việc dọn đang chậm lại. Chưa đo trên bảng cỡ production.

### Q1. D2: attempt Central được nhận trong đúng phút theo lịch (một giờ gần nhất)

Điều kiện `created_at` cho phép planner dùng index `executions_by_trigger (scope_id, trigger_kind, created_at)` thay vì đọc toàn bộ lịch sử lượt chạy của workspace; lượt chạy theo lịch được tạo ở tick + khoảng 0.25 s, nên giới hạn 2 giờ đủ cho cả dispatch trễ. D2 ở production tính cả attempt trên máy đã dừng hoặc đang drain, còn ngưỡng chỉ được đo trên máy nhanh, nên số ở production sẽ thấp hơn lab. Tick của 5 phút cuối bị loại để attempt còn chờ nhận không bị tính là trễ. `skipped_overlap`
(lượt trước còn chạy) được tính là không đạt D2 ở đây, như trong định nghĩa của ngưỡng; hãy đọc kèm hai bộ đếm bên cạnh.

```sql
WITH w AS (
  SELECT a.id AS attempt_id, a.status, e.scheduled_for_utc,
         (SELECT min(ev.occurred_at) FROM cronhub.execution_events ev
           WHERE ev.attempt_id = a.id AND ev.status = 'claimed') AS first_claim
    FROM cronhub.job_executions e
    JOIN cronhub.execution_targets t ON t.execution_id = e.id
    JOIN cronhub.job_revisions r ON r.id = t.revision_id AND r.mode = 'central'
    JOIN cronhub.execution_attempts a ON a.target_id = t.id
   WHERE e.scope_id = :scope
     AND e.trigger_kind = 'schedule'
     AND e.created_at >= now() - interval '2 hours'
     AND e.scheduled_for_utc >= now() - interval '1 hour'
     AND e.scheduled_for_utc <  now() - interval '5 minutes')
SELECT count(*) AS attempts,
       count(*) FILTER (WHERE first_claim < scheduled_for_utc + interval '1 minute') AS claimed_in_minute,
       round(100.0 * count(*) FILTER (WHERE first_claim < scheduled_for_utc + interval '1 minute')
             / nullif(count(*), 0), 2) AS d2_pct,
       count(*) FILTER (WHERE status = 'missed') AS missed,
       count(*) FILTER (WHERE status = 'skipped_overlap') AS skipped_overlap
  FROM w;
```

Cảnh báo khi `d2_pct` dưới 99.5 (kịch bản 1). Đổi khoảng thời gian để xem khung khác.

### Q2. Độ trễ bắt đầu của `cronhub.dispatch`, `cronhub.incidents`, `cronhub.archive_reconcile`

```sql
SELECT name, date_trunc('hour', created_at) AS hour, count(*) AS runs,
       count(*) FILTER (WHERE started_at - created_at > interval '1 second') AS started_late,
       round(percentile_cont(0.95) WITHIN GROUP (ORDER BY extract(epoch FROM started_at - created_at))::numeric, 3) AS p95_lag_s,
       round(max(extract(epoch FROM started_at - created_at))::numeric, 1) AS max_lag_s
  FROM core.jobs
 WHERE name IN ('cronhub.dispatch', 'cronhub.incidents', 'cronhub.archive_reconcile')
   AND started_at IS NOT NULL AND created_at >= now() - interval '24 hours'
 GROUP BY 1, 2 ORDER BY 2 DESC, 1;

SELECT name, count(*) AS never_started
  FROM core.jobs
 WHERE name IN ('cronhub.dispatch', 'cronhub.incidents', 'cronhub.archive_reconcile')
   AND started_at IS NULL AND created_at < now() - interval '3 minutes' AND created_at >= now() - interval '24 hours'
 GROUP BY 1;
```

Giá trị bình thường ở rerun4: `cronhub.dispatch` được tạo ở đầu phút + 0.25 s và bắt đầu trong 0.02 s. Bắt đầu trễ 60 s là
lỗi hàng đợi mà G1 đã sửa; mọi lần tái diễn là lỗi quay lại, cần chuyển lên.

### Q3. `missed` và `unknown` theo giờ (tick theo lịch, 24 giờ gần nhất)

```sql
SELECT date_trunc('hour', e.scheduled_for_utc) AS hour,
       count(*) FILTER (WHERE a.status = 'missed') AS missed,
       count(*) FILTER (WHERE a.status = 'unknown') AS unknown_now,
       count(*) FILTER (WHERE a.status = 'skipped_overlap') AS skipped_overlap,
       count(*) AS attempts
  FROM cronhub.job_executions e
  JOIN cronhub.execution_targets t ON t.execution_id = e.id
  JOIN cronhub.execution_attempts a ON a.target_id = t.id
 WHERE e.scope_id = :scope AND e.trigger_kind = 'schedule'
   AND e.created_at >= now() - interval '25 hours'
   AND e.scheduled_for_utc >= now() - interval '24 hours'
 GROUP BY 1 ORDER BY 1 DESC;

SELECT count(*) AS unknown_open, min(a.lease_until) AS oldest_lease_until
  FROM cronhub.execution_attempts a
  JOIN cronhub.execution_targets t ON t.id = a.target_id
 WHERE t.scope_id = :scope AND a.status = 'unknown';
```

`unknown_now` là trạng thái **hiện tại** của các attempt trong giờ đó, nên nó giảm khi các attempt được đối soát. Truy vấn thứ hai là
số runner bị chặn còn tồn: cảnh báo khi `unknown_open` trên 0 quá 15 phút (kịch bản 3).

### Q4. Sự cố nghiêm trọng đang mở, theo loại

```sql
SELECT kind, status, count(*) AS incidents, sum(occurrences) AS occurrences,
       min(first_seen_at) AS oldest_first_seen, max(last_seen_at) AS last_seen
  FROM cronhub.incidents
 WHERE scope_id = :scope AND severity = 'critical' AND status IN ('open', 'acknowledged')
 GROUP BY 1, 2 ORDER BY 1, 2;
```

`status` là `open` hoặc `acknowledged` (cả hai đều chưa giải quyết). Các loại nghiêm trọng là `attempt_failed`, `attempt_unknown`,
`local_offline_expired` (không dự kiến gặp: Local đang tắt) và `root_new_digest`.
