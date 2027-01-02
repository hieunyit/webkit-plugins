# Webkit Plugins

[English](README.md) · **Tiếng Việt**

Repo này chứa các plugin Webkit do chính dự án phát triển. Mỗi plugin nằm trong một
thư mục riêng dưới `plugins/`; CI và công cụ tích hợp dùng chung nằm ở
gốc repo.

## Plugin

| Plugin | Đường dẫn | Trạng thái |
| --- | --- | --- |
| CronHub | [`plugins/cronhub`](plugins/cronhub/README.vi.md) | Trung tâm điều khiển job và runner qua API, có quy trình duyệt revision và theo dõi lượt chạy |

## Chạy CronHub trong bộ tích hợp Webkit thật

```sh
./scripts/compose-test.sh --keep
```

Script clone nhánh Webkit đã chọn vào một checkout tạm, chỉ đưa `plugins/cronhub`
vào đó, chạy đồng bộ plugin rồi build image Webkit thật. Compose khởi động Webkit,
PostgreSQL, Redis và Mailpit với database trống, không chèn dữ liệu mẫu. Script kiểm
health của Webkit, kiểm endpoint status của CronHub từ chối request ẩn danh và kiểm
route của SPA. Máy cần Docker, Docker Compose, Git và curl. Nếu chưa cài Node.js/npm,
script dùng image Docker của Node để đồng bộ plugin.

Bộ này phục vụ **HTTPS** (TLS 1.3) tại `127.0.0.1:28443` với chứng chỉ dùng một lần và
CA cho máy, nên đăng ký runner hoạt động được. Mở `https://localhost:28443/cronhub/jobs`.
Script in ra đường dẫn CA của server và vân tay SHA-256: hoặc nhập CA đó vào kho tin cậy
của trình duyệt/hệ điều hành, hoặc chấp nhận cảnh báo chứng chỉ. Runner dùng cùng tệp này
làm `ca_file`.

Để truy cập từ máy khác, hoặc bind và đặt tên host rõ ràng (chứng chỉ server khi đó có
tên này, và script in cảnh báo vì bộ này dùng khoá dev cố định):

```sh
WEBKIT_TEST_BIND=0.0.0.0 WEBKIT_TEST_PUBLIC_HOST=demo.example.test ./scripts/compose-test.sh --keep
```

hoặc giữ bind loopback mặc định và dùng SSH tunnel
(`ssh -L 28443:127.0.0.1:28443 user@host`, rồi mở `https://localhost:28443`).
`WEBKIT_TEST_HTTPS_PORT` đổi cổng. Để tạo một tài khoản quản trị thật trên máy và
nhận lời mời trong Mailpit, chạy:

```sh
./scripts/create-test-admin.sh admin@example.test "CronHub Test Admin"
```

Mở `http://localhost:28025` rồi làm theo lời mời. Script phụ này đọc đường dẫn build tạm mà
`compose-test.sh --keep` đã lưu, nên Compose tự nhận được biến `WEBKIT_TEST_ROOT` cần
thiết. Đổi các cổng khác bằng `WEBKIT_TEST_DB_PORT` và
`CRONHUB_TEST_MAILPIT_PORT`. Để dừng bộ này và xoá volume database, chạy lệnh dọn dẹp mà
`compose-test.sh` in ra.

Bộ này dùng khoá chỉ dành cho dev, cấu hình PostgreSQL trên máy và chế độ tự duyệt
plugin của dev. Chỉ dùng nó để kiểm thử tích hợp trên máy.

## Test đầu cuối

```sh
./scripts/e2e.sh            # build, chạy bộ test, gỡ những gì script đã khởi động
./scripts/e2e.sh --keep     # giữ lại các dịch vụ sau khi chạy
./scripts/e2e.sh -- --grep reconcile   # tham số thêm được chuyển cho `playwright test`
```

`scripts/e2e.sh` đưa plugin vào Webkit ở đúng ref ghim trong `go.mod`, rồi khởi động dự án Compose riêng
(`cronhub-e2e`, đổi được bằng `CRONHUB_E2E_PROJECT`; script chỉ gỡ đúng dự án đó) từ
`docker-compose.test.yml` và `docker-compose.e2e.yml`: Webkit phục vụ trực tiếp TLS 1.3 với CA cho máy (CA và chứng chỉ
dùng một lần được sinh vào thư mục tạm lúc test, qua `tls.cert_file`, `tls.key_file`,
`machine_ca.file` và `machine_ca.key_file`), PostgreSQL, Redis và một container `webkit-runner` thật có catalog
gồm các task vô hại dạng `/usr/bin/dash -c ...`. Sau đó script chạy bộ Playwright trong
`plugins/cronhub/e2e` trên giao diện. Không có gì thật bị đụng tới: không có máy pilot, không có thông tin đăng nhập.

Bộ test là một kịch bản tuần tự (workers: 1, các file chạy theo thứ tự): quản trị viên đăng nhập với MFA và nâng quyền; đăng ký
runner qua giao diện chỉ với tên và môi trường (không cần service account), token ghi danh dùng một lần, ghi danh mTLS và
heartbeat kèm catalog; tạo job, người thứ hai duyệt và
publish, một revision tự duyệt được gắn nhãn đúng như vậy, chế độ manual và central; một lượt chạy do runner thực thi với output đã che, kiểm
quyền xem log và quyền tải log riêng; một attempt `unknown` (runner bị kill giữa chừng) được đối soát qua giao diện với `If-Match`, lý do và
bản ghi audit. Các mục trong kế hoạch mà sản phẩm chưa có được đánh dấu `test.fixme` kèm tham chiếu kế hoạch
(`tests/99-plan-gaps.spec.ts`). Trường hợp chế độ Local bật tuỳ chọn của workspace, tạo và publish một job Local, rồi chờ runner nhận lịch và xác nhận tạm dừng. Người dùng, vai trò, nhóm workspace và service
account được tạo qua chính API của Webkit (lời mời, ghi danh MFA, vai trò, gán vai trò); SQL trực tiếp chỉ dùng
để tua nhanh lease 2 phút cho trường hợp `unknown`. Test chờ theo điều kiện của giao diện và API, không bao giờ chờ thời gian cố định.

Cần có: Docker với Compose, Git, curl, OpenSSL, Node.js 22 trở lên (lần đầu sẽ tải image và
mã nguồn Webkit đã ghim, nên cần mạng). Trình duyệt là Chromium của Playwright (`npx playwright install
--with-deps chromium`, CI cũng chạy lệnh này). Nếu máy thiếu thư viện hệ thống, chạy `E2E_BROWSER=docker
./scripts/e2e.sh` để chỉ riêng trình duyệt chạy từ image Playwright chính thức. Đổi cổng bằng
`WEBKIT_E2E_HTTPS_PORT`, `WEBKIT_E2E_DB_PORT` và `CRONHUB_E2E_MAILPIT_PORT`. Khi lỗi, trace của Playwright
nằm trong `plugins/cronhub/e2e/test-results` cùng `compose.log` và `runner.log`; job CI `e2e` tải chúng lên
kèm báo cáo HTML. Các file này (trace, `compose.log`, `runner.log`) chứa thông tin đăng nhập
dùng một lần của bộ test (mật khẩu, bí mật TOTP, token ghi danh, cookie phiên của một bộ dịch vụ sẽ bị huỷ sau
khi chạy); chúng được giữ 7 ngày, nên chỉ cho người được đọc CI truy cập artifact của repo.
Bộ test mất khoảng 6 phút sau khi đã build xong image.

## Cache image Docker trong CI

Các registry công khai giới hạn lượt pull ẩn danh (`429` từ `public.ecr.aws`), nên job CI không pull image gốc
trực tiếp. `.github/actions/docker-images` khôi phục các image mà job cần từ một tarball `actions/cache`
(`docker save`); chỉ khi không có cache mới pull, có giới hạn số lần thử (6 lần, tổng 600 giây), rồi lưu tarball.
Các job khởi động PostgreSQL bằng `scripts/ci/start-postgres.sh` (cùng image, thông tin đăng nhập, cổng và phép kiểm `pg_isready`
như `services: postgres` trước đây; service đó được pull trước mọi bước nên không dùng được cache).

- `scripts/ci/docker-images.txt` là danh sách duy nhất của các ref đã ghim (`<nhóm> <ref>`). Các nhóm: `postgres`, `webkit`
  (image gốc và frontend BuildKit `# syntax=docker/dockerfile:1.7` của `deploy/Dockerfile` trong Webkit ở bản ghim trong `go.mod`), `compose` (`docker-compose.test.yml`), `runner`
  (`cmd/webkit-runner/Dockerfile`).
- Muốn nâng một bản ghim, sửa dòng đó và file dùng nó trong cùng một PR. `scripts/ci/docker-images.sh verify`
  (mọi job đều chạy, và CI chạy trên Dockerfile của Webkit đã đưa vào) báo lỗi khi một Dockerfile, file compose hay workflow
  dùng image không có trong danh sách, nên cache không thể âm thầm lỗi thời. Sau khi nâng bản ghim Webkit, chép digest
  mới từ `deploy/Dockerfile` của Webkit vào nhóm `webkit`.
- Máy chạy CI dùng kho image containerd của Docker (action tự bật). Với kho cũ, `docker load`
  bỏ mất digest của manifest và BuildKit vẫn hỏi registry để phân giải `FROM repo:tag@sha256:...`; với
  kho containerd, image đã nạp đủ để phân giải tại chỗ. Khi có cache, action chứng minh điều này bằng cách build
  `# syntax=docker/dockerfile:1.7` + `FROM <ref>` cho mọi ref trong lúc các host registry bị chặn trong `/etc/hosts`
  (trap sẽ khôi phục). `verify` cũng đọc chỉ thị `# syntax=` của Dockerfile.
- Khoá cache băm các ref đã chọn và tháng hiện tại, nên ref chỉ có tag (`postgres:16`, `redis:7.2-alpine`,
  ...) được làm mới mỗi tháng. Không bao giờ thêm container `services:` vào workflow; `verify` sẽ từ chối.

## API CronHub và runner

Dashboard đọc dữ liệu theo workspace từ API: tổng quan, runner, job, revision, catalog, cài đặt,
lượt chạy và log. Các thao tác ghi gồm gắn, tắt, thu hồi hoặc ghi danh lại
runner; đổi cài đặt workspace; tạo và sửa job; gửi revision đi
duyệt; duyệt và publish revision; yêu cầu chạy, tạm dừng job, huỷ
attempt, xem log và quay lại một revision đã publish. Các route này dùng
quyền của Webkit, phiên người dùng đã nâng quyền, bản ghi audit, khoá
idempotency và điều kiện version. API và giao diện không tạo tài khoản hệ điều hành,
không triển khai máy runner và không cài file thực thi của task.

Ghi danh runner bắt đầu khi một người có quyền `cronhub:manage` trên workspace
đăng ký runner theo tên và môi trường; không cần service account, role hay
role binding, vì lõi tự quản lý danh tính của runner. CronHub trả về một token ghi danh ngắn hạn, dùng một lần. Trên
máy runner, runner Linux tự tạo khoá và đổi token lấy
thông tin đăng nhập của máy; sau khi dùng, hãy xoá token và bảo vệ thư mục
trạng thái của runner. Nếu mất phản hồi khi ghi danh hoặc gia hạn, hay thông tin đăng nhập bị thu hồi,
quản trị viên phải ghi danh lại và cấp token mới. Xem
[hướng dẫn runner](plugins/cronhub/cmd/webkit-runner/README.vi.md).

Task và policy là một danh sách cho phép có version, cấu hình ngay trên từng runner;
server chỉ gửi tham chiếu catalog, không bao giờ gửi lệnh shell.
Heartbeat của runner công bố ID và version của task và policy. Cài đặt workspace và
từng revision phải khớp với một mục catalog đã công bố. Task
`report.health` đi kèm chỉ là task thử vô hại, không phải catalog job
dùng chung. Runner chạy các file thực thi đã duyệt trên máy, dưới giới hạn đã cấu hình về người dùng,
nhóm, thời gian, hệ thống file và việc lưu output.

Bộ Compose ở trên là phép kiểm tích hợp trên máy, dùng khoá chỉ dành cho dev
và database trống. Nó kiểm Webkit khởi động được, route API được bảo vệ
và SPA được phục vụ; nó không cấu hình runner production và không chứng minh
hệ thống sẵn sàng cho production. Muốn dùng thử trên máy, làm theo hướng dẫn mời quản trị viên
ở trên, rồi cấu hình workspace, gắn runner,
catalog của runner và job qua giao diện hoặc API. Không dùng khoá hay
thông tin đăng nhập dev của bộ này ở bất kỳ nơi nào khác.

Chạy test backend của CronHub từ thư mục plugin:

```sh
cd plugins/cronhub
go test -race -p 1 ./backend/...
```

## Giới hạn hiện tại

- Nguồn task chỉ là catalog có version trên máy runner, đúng như kế hoạch pilot. Script viết trực tiếp, Git và bundle nằm ngoài phạm vi pilot và cần một ADR riêng.
- Chế độ job: Manual, Central và Local (lịch do runner giữ). Local mặc định tắt: workspace cho phép bằng `offline_max_seconds` trong Cài đặt (tối đa 4 giờ), mỗi revision Local có thời hạn offline riêng, và runner phải bật `local_schedule`. Quyết định và việc còn mở: `plugins/cronhub/docs/architecture/local-mode.md`. Chưa làm: route để người vận hành xác nhận một runner không liên lạc được đã dừng (lịch của nó chưa được nhả nên trung tâm không bao giờ lấy lại job), so sánh lượt đã báo với lượt dự kiến của Local, và huỷ một lượt Local đang chạy.
- Một attempt giữ lease 2 phút, runner gia hạn mỗi 40 giây khi task còn chạy, tối đa một giờ kể từ lúc nhận (`ledger.MaxAttemptDuration`); task cần lâu hơn sẽ kết thúc là `unknown`. Chưa cấu hình được thời gian tối đa cho từng job.
- Mỗi workspace có một mục catalog/policy đang hoạt động; đổi cài đặt ảnh hưởng tới mọi job trong workspace đó.
- Tick của Central phải được nhận trong đúng phút đã lên lịch; nếu không, nó được ghi là missed.
- Danh sách bị giới hạn 500 dòng, không phân trang.
- Tab Discovery (observation) và giao diện xem trước bản nháp của CH04/CH10 đã bị gỡ cùng frontend demo; phần observation ở backend vẫn còn. Để sau.
- Ghi danh runner cần phần xác thực máy của lõi Webkit (`machine_tx`, hieunyit/webkit PR #89). `go.mod` ghim bản phát hành Webkit `v1.1.0` (có PR #219, danh tính runner do lõi quản lý, và `module.GroupScope` cùng `scope.deleted`, PR #223), và `plugin.yaml` yêu cầu `webkit_compat: ">=1.1.0 <2.0.0"`; bản này có lease theo từng job (`module.JobHandler.Lease`, PR #183), request máy dùng hai transaction (PR #184, migration `202612291000`) và `module.NoReplayStore()` (#175). Bộ test checkout đúng tag đó.
- Phần được test đầu cuối (từ giao diện tới runner) nằm trong `scripts/e2e.sh`; xem mục "Test đầu cuối" ở trên để biết nó kiểm những gì và các mục kế hoạch còn mở.
