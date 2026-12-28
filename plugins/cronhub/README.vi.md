# CronHub

[English](README.md) · **Tiếng Việt**

CronHub là plugin Webkit dành cho các job chạy theo lịch hoặc chạy tay có quy trình kiểm soát, do
các runner Linux thực thi. Dashboard của nó đọc từ API và hiện trạng thái runner, job, revision,
cài đặt, lượt chạy và log theo từng workspace. Backend cũng giữ các endpoint observation
và status.

Hướng dẫn, quyết định và bằng chứng lab: [mục lục tài liệu](docs/README.vi.md). Bị gọi lúc đêm trong đợt thử:
[hướng dẫn trực](docs/pilot/oncall.vi.md).

## Phần điều khiển

Người có quyền Webkit phù hợp quản lý được việc gắn runner, cài đặt catalog/policy
của workspace và revision của job. Một job được tạo hoặc sửa dựa trên
một version task và policy đã công bố, gửi đi duyệt, được một
người khác duyệt, rồi publish. Job đã publish có thể tạm dừng và chạy tiếp, chạy tay,
hoặc quay lại một revision đã publish trước đó (việc này tạo revision mới,
cũng đi qua duyệt và publish). Người vận hành xem được các
attempt và log, hoặc huỷ attempt. Mọi thay đổi cần lý do, phiên đã nâng
quyền, bản ghi audit, khoá idempotency và điều kiện version.

Các tài nguyên API chính là `/api/v1/cronhub/dashboard`, `runners`, `catalog`,
`settings`, `jobs` và `runs`, đều giới hạn theo `scope_id`. Lịch sử revision ở
`/api/v1/cronhub/jobs/{id}/revisions`; output của attempt ở
`/api/v1/cronhub/attempts/{id}/logs`. Các route ghi gồm gắn runner,
ghi danh lại, tắt/thu hồi, cài đặt, tạo job/revision, duyệt,
publish, quay lại, tạm dừng, chạy tiếp, chạy và huỷ attempt. Xem
[hợp đồng OpenAPI](api/cronhub.openapi.yaml) để biết dạng request và
quyền cần có.

Sự cố (CH12, [ADR](docs/architecture/CH12-incidents.md)): mỗi phút, job `cronhub.incidents` suy ra các sự cố `attempt_failed`,
`attempt_unknown`, `tick_missed`, `runner_offline`, `runner_reenroll_required`, `local_offline_expired`, `pause_unacknowledged`, `runner_root_withheld` (cảnh báo: một runner đang bật không nhận việc root, nguyên nhân ở `detail.cause`, trong khi có script root hoặc job catalog root đang hoạt động nhắm tới nó; migration 00031) và `runner_launcher_unavailable` (cảnh báo: một runner đang bật báo `profile.launcher: false` trong khi là đích của một revision script hoặc root đang hoạt động, hoặc công bố `catalog_launcher/1` mà không có `task_launcher/1` trong khi là đích của một revision catalog đang hoạt động) từ sổ ghi lượt chạy và trạng thái máy. `GET /cronhub/incidents` (phân trang keyset, lọc theo
`status`, `severity`, `kind`, `env`, `job_id`, `runner_id`, `last_seen_at_after/before`, `q`) và `GET /cronhub/incidents/{id}` (ETag
`"v<n>"`, no-store, không bao giờ 304) cần `cronhub:read` trên đúng `scope_id`; sự cố của workspace khác trả `404`. Sự cố được gộp theo
workspace, loại và đối tượng, tự đóng khi điều kiện hết (lần phát hiện sau mở sự cố mới), và người dùng có thể
`POST /incidents/{id}/acknowledge` hoặc `/resolve` (`cronhub:manage`, phiên đã nâng quyền, `Idempotency-Key`, `If-Match`, có audit).
`GET /cronhub/overview` cấp dữ liệu cho tab Home. Khi được duyệt `notify` và `group_members_public`, plugin gửi một thông báo
trong ứng dụng cho mỗi thành viên workspace đang có `cronhub:read` ở thời điểm đó, theo (workspace, loại), nhiều nhất 15 phút một lần, kèm
số lượng; không được duyệt thì sự cố chỉ nằm trong ứng dụng. Các công cụ MCP chỉ đọc `list_incidents`, `get_incident`, `list_scripts` và `get_revision_summary` kiểm `cronhub:read` trên
đúng `scope_id`. CronHub không phụ thuộc Inventory (không có `requires`, không có `plugin_read`), nên chạy được dù Inventory bật hay tắt.

Mọi lỗi là `application/problem+json` với `code` ổn định
(`validation_failed`, `permission_denied`, `not_found`, `etag_mismatch`,
`if_match_required`, `invalid_state_transition`, `unavailable`, ...). Một `422
validation_failed` liệt kê các mục `errors[]` với `pointer` JSON cho trường trong body
(ví dụ `/schedule`) hoặc `parameter` cho tham số query (ví
dụ `scope_id`). Authz từ chối thì trả `403`; hạ tầng Authz lỗi thì
trả `503`. Người có `cronhub:approve` được duyệt revision của chính mình
(ghi là `approval_kind: self`, hành động audit `cronhub.self_approve`) trừ khi workspace yêu cầu người thứ hai
(bên dưới); `self_action_forbidden` đã lỗi thời và không còn được trả từ 0.6.0. Giao thức runner chỉ đọc mã trạng thái của lỗi.

Workspace có thể yêu cầu người thứ hai bằng cài đặt `self_approval` (tab Cài đặt, hoặc `PATCH /cronhub/settings`
với `cronhub:manage`, phiên nâng quyền, `If-Match`, `Idempotency-Key` và lý do):

| `self_approval` | Cần người duyệt độc lập cho |
|---|---|
| `allowed` (mặc định) | không gì cả: tác giả được duyệt revision của chính mình |
| `forbidden_privileged` | script quản lý; mục catalog được một đích đánh dấu là root, hoặc nhắm tới máy đã bật script quản lý hoặc root mà runner quá cũ để đánh dấu mục |
| `forbidden` | mọi revision |

Độc lập nghĩa là người duyệt không viết revision đó, và với revision script cũng không viết version script mà nó ghim. Server
kiểm lúc duyệt và kiểm lại lúc publish (`409 independent_approval_required`), nên việc siết lại áp dụng cả cho revision đã duyệt
mà chưa publish; khi đó hãy tạo revision mới (hoặc quay lui lần nữa) và nhờ người khác duyệt.
Job đã publish vẫn chạy tiếp: job publish trước khi siết vẫn chạy tay được, kể cả với tham số
mới. Sau khi siết, hãy xem lại các job có revision đang publish mang `approval_kind: self`
(`GET /cronhub/jobs?approval_kind=self` chỉ lọc theo revision mới nhất), và cả các job có
`script_author_approved: true`, vốn được lưu là `independent`. Bản ghi audit của một lần đổi cài đặt có
`previous_self_approval` và `self_approval`. Giới hạn: người đổi được cài đặt có thể nới lỏng trở lại (thấy được trong audit, không bị
ngăn). "Chạy với quyền root" của một mục catalog là điều runner tự báo, được kiểm lúc duyệt và publish; mục
chuyển thành root trên máy sau khi publish không được kiểm lại (`root_new_digest` vẫn phát). Runner
bản hiện tại đã lùi mức vì gặp server cũ hơn giao thức slot gửi profile rỗng và chỉ thử lại heartbeat mới
mỗi 10 phút (và sau mỗi lần gia hạn thông tin đăng nhập), nên trong một lúc ngắn sau khi nâng cấp server như vậy, các mục
root của nó chưa được biết tới và không tính là root.

`jobs`, `runs`, `runners` và `catalog` phân trang keyset: `page_size`
(mặc định 50, tối đa 200), `page_token` và tuỳ chọn `include_total=true`;
phản hồi là `{items, next_page_token, total_size?}` và `next_page_token`
vắng mặt ở trang cuối. Mỗi danh sách có một thứ tự ổn định (job và lượt chạy mới
nhất trước, runner theo tên, catalog theo runner và task) và token gắn với
`scope_id`, nên token bị sửa hoặc đem dùng cho workspace khác trả `400
invalid_request`. Request không có tham số phân trang nhận trang đầu,
nên ai cần đủ mọi dòng phải đi theo `next_page_token`. Các bộ đếm của
dashboard vẫn được tính theo từng request trên các attempt của workspace.

Bộ lọc danh sách (đều tuỳ chọn, đều trong `scope_id` của người gọi, và gắn vào
token trang, nên token dùng lại với bộ lọc khác trả `400`):
`jobs` nhận `latest_state`, `mode`, `env` và `q` (một phần slug); `runs`
nhận `status`, `trigger_kind`, `runner_id`, `job_id`, `created_at_after`
(bao gồm mốc) và `created_at_before` (không gồm mốc); `runners` nhận `enabled`,
`revoked`, `env` và `q` (một phần tên). Bộ lọc enum và UUID nhận danh sách
phân cách bằng dấu phẩy. Giá trị sai trả `422 validation_failed` với `errors[].parameter`; tham số
không hỗ trợ trả `400`.

`GET /jobs/{id}` và `GET /executions/{id}` đọc một bản ghi (bắt buộc `scope_id`,
`404` khi ngoài workspace). `ETag` là dạng mạnh chuẩn `"v<n>"`;
gửi lại nó làm `If-Match` (`"v3"`) khi ghi job, và request có `If-None-Match` khớp nhận
`304`. Version của job là `version` của job; ETag của execution chỉ là
dấu hiệu thay đổi, còn huỷ dùng `version` của attempt trong `attempts[]`. Trang chi tiết
job không có số máy còn chờ xác nhận tạm dừng, vì schema không
ghi xác nhận theo từng máy.

Tải log: `GET /attempts/{id}/logs/download` trả output đã lưu (đã che) dưới dạng file đính kèm `text/plain`
(`attempt-<id>.log`, `no-store`). Cần `cronhub:download` và `cronhub:logs` trên đúng workspace,
kiểm ở mọi request (không có URL dài hạn nào còn dùng được sau khi thu hồi quyền), và mỗi lần tải được audit là
`cronhub.download_log` trong cùng transaction với lần đọc: audit lỗi thì không gửi gì. `cronhub:download`
được cấp cho vai trò mặc định owner và editor, không cho viewer (`plugin-cronhub.md` dòng 98, `cronhub-ui.md` dòng 37).
Giao diện chỉ hiện nút khi có cả hai quyền và tải qua `downloadBlob` của client trong shell.

Tạm dừng và chạy tiếp (`POST /jobs/{id}/pause` và `/resume`, `cronhub:manage`, phiên đã nâng quyền, `If-Match`, audit là
`cronhub.pause` và `cronhub.resume`) là yêu cầu ở trung tâm: khi tạm dừng, việc lên lịch và việc máy nhận việc dừng lại;
publish một revision mới cũng gỡ tạm dừng. Chạy tiếp giữ các bảo đảm một-chủ-sở-hữu
([plugin-cronhub.md](docs/plans/plugin-cronhub.md) dòng 39-48 và 62):

- Các tick rơi vào lúc tạm dừng bị bỏ qua, không bao giờ chạy bù: con trỏ lịch chuyển tới lúc chạy tiếp và
  bộ lên lịch bắt đầu từ phút kế tiếp. Tạm dừng là chủ ý, không phải lỡ lịch, nên không tạo execution hay bản ghi `missed`
  nào; chuỗi audit ghi ai đã tạm dừng, chạy tiếp và vì sao.
- Không đụng tới attempt. Attempt đang chờ đã bị huỷ do tạm dừng vẫn ở trạng thái huỷ, attempt đang chạy giữ lease
  (tạm dừng và publish để việc đang chạy chạy nốt, không kill: attempt đã bắt đầu chạy tới `max_run_seconds` của chính nó; huỷ, lưu trữ,
  đổi catalog hay policy của workspace, ghi danh lại, thu hồi và tắt thì vẫn dừng nó),
  và attempt unknown giữ nguyên unknown tới khi người vận hành đối soát, nên runner của nó vẫn chặn tick mới
  (`skipped_overlap`). Dòng sở hữu và revision đang hoạt động không đổi.
- Chỉ job đang tạm dừng mới chạy tiếp được (nếu không, 409 `invalid_state_transition`); version cũ trả 412, thiếu `If-Match`
  trả 428. Ai có `cronhub:manage` đều chạy tiếp được, kể cả người đã tạm dừng (kế hoạch không yêu cầu người thứ hai cho
  thao tác vận hành); danh tính máy thì không.

Lịch sử revision `GET /jobs/{id}/revisions` dùng cùng `page_size`, `page_token`
và `include_total` (revision mới nhất trước); token gắn với workspace và
job. `limit`, `before` và `next_before` cũ đã bỏ.

## Ghi danh runner và catalog task

Trước tiên quản trị viên gắn tên và môi trường của runner với một service
account của Webkit. Phản hồi chứa token ghi danh ngắn hạn, dùng một lần. Dùng token
trên máy runner với lệnh ghi danh trong [hướng dẫn runner Linux](cmd/webkit-runner/README.vi.md).
Runner tự sinh khoá riêng và lưu thông tin đăng nhập trong
thư mục trạng thái được bảo vệ. Xoá token ghi danh sau khi dùng.
Để khôi phục khi mất phản hồi ghi danh/gia hạn hoặc thông tin đăng nhập bị thu hồi,
quản trị viên ghi danh lại và cấp token mới; hãy dừng runner
trước khi ghi danh lại.

Mỗi request của runner được cấp phép qua hai bước: host Webkit
xác thực thông tin đăng nhập và chứng chỉ client trước khi plugin thấy
request, rồi CronHub gọi `Machines.RequireInTx` một lần, là cổng cuối của
transaction, sau các lệnh ghi và dưới khoá dòng giữ tới lúc commit. Thông tin đăng nhập
của một runner chỉ chạm được tới bản gắn của chính nó; id của runner khác được trả lời như
id không tồn tại (xem `docs/architecture/managed-scripts.md` §2.3).

Việc chạy task bị giới hạn bởi catalog trên máy runner. Mỗi mục cấu hình
ghim ID/version của task và policy vào một file thực thi đã cài trên máy,
tham số, thư mục làm việc, uid/gid, thời gian tối đa và lựa chọn lưu output.
Server chỉ gửi tham chiếu catalog; nó không cung cấp lệnh hay
cài file thực thi. Heartbeat công bố ID và version của catalog; cài đặt
workspace và revision đã publish phải tương thích với một runner đang bật.
Chương trình `report-v1` đi kèm là ví dụ thử vòng đời vô hại, output cố
định. Nó không đại diện cho catalog task production. Lưu output
mặc định tắt; chỉ bật cho output an toàn với những người được
đọc log.

## Kiểm nhanh bằng Compose trên máy

Từ gốc repo, khởi động bộ tích hợp Webkit riêng biệt:

```sh
./scripts/compose-test.sh --keep
```

Script clone nhánh Webkit đã chọn vào thư mục tạm, đưa plugin CronHub
vào đó, build Webkit rồi khởi động Webkit, PostgreSQL, Redis và
Mailpit với database trống. Nó kiểm health của host, việc từ chối API ẩn danh
và route SPA; nó không ghi danh runner hay chạy job. Mở
`http://localhost:28080/cronhub/jobs`. Tạo quản trị viên thử trên máy và
nhận lời mời trong Mailpit bằng:

```sh
./scripts/create-test-admin.sh admin@example.test "CronHub Test Admin"
```

Mở `http://localhost:28025` để làm theo lời mời. Script phụ lấy
đường dẫn Webkit tạm đã giữ lại từ script compose. Script compose in ra
đúng lệnh dọn dẹp; lệnh đó xoá volume database thử. Bộ này dùng
khoá và cấu hình chỉ dành cho dev, không phải công thức triển khai production.

Build và chạy test backend từ thư mục này:

```sh
go test -race -p 1 ./backend/...
```

Cách build, cài, ghi danh, siết bảo mật và khôi phục runner:
xem [cmd/webkit-runner/README.vi.md](cmd/webkit-runner/README.vi.md).

## Frontend

Giao diện theo chuẩn frontend của Webkit (`web/AGENTS.md`, `docs/ai/frontend/*`) và kế hoạch giao diện CronHub.
Mã nguồn ở `frontend/src`; `frontend/api/schema.d.ts` và `schema.zod.ts` được sinh từ
`api/cronhub.openapi.yaml` bằng `gen-api` của Webkit và không được sửa tay.

- Phạm vi workspace: scope của shell là tham chiếu scope của lõi `cronhub.cronhub_group:<id>` (dạng mà `/me/permissions?scope=`
  và cache quyền dùng, như mọi loại scope của plugin); API CronHub nhận id trần làm `scope_id`.
  Chỉ `frontend/src/lib/scope.ts` chuyển đổi giữa hai dạng. Nhờ vậy vai trò chỉ gắn vào một workspace vẫn dùng được: route và
  mục menu mở cho mọi người đã đăng nhập (trước khi chọn workspace không có `cronhub:read` toàn hệ thống để kiểm),
  danh sách workspace lấy từ `GET /cronhub/scopes` (các workspace người gọi đọc được; danh sách
  nhóm của lõi cần quyền riêng), và trang kiểm `cronhub:read` trên workspace đã chọn: trạng thái chờ,
  trạng thái 403, hoặc lỗi thử lại được nếu không tải được quyền. Link chỉ có uuid workspace được đổi thành
  tham chiếu. Dù thế nào API vẫn kiểm mọi quyền.
- Route (trang tải lười; trang tự kiểm `cronhub:read` theo workspace): `/cronhub` (chuyển tới dashboard), `/cronhub/dashboard`,
  `/cronhub/incidents`, `/cronhub/jobs`, `/cronhub/jobs/:jobId`, `/cronhub/scripts`, `/cronhub/scripts/:scriptId`, `/cronhub/executions`, `/cronhub/executions/:executionId`,
  `/cronhub/runners`, `/cronhub/settings`. `/cronhub/runs` cũ chuyển tới `/cronhub/executions`.
- Danh sách dùng `ListPage`/`DataTable` với bộ lọc, tìm kiếm, `page_size` và `page_token` trên URL (phân trang keyset).
  Job lọc theo trạng thái revision, cách phân phối, môi trường và tên; lượt chạy theo trạng thái, nguồn kích hoạt, runner, job và
  khoảng thời gian tạo; runner theo bật, đã thu hồi, môi trường và tên. Đổi bộ lọc thì bỏ `page_token`, và
  `422` có `errors[].parameter` được hiện ngay ở bộ lọc tương ứng.
- Trang chi tiết đọc một bản ghi: `GET /jobs/{id}` (thời điểm tạo, lý do tạm dừng) và `GET /executions/{id}` (đích và
  attempt; huỷ gửi `version` của chính attempt làm `If-Match`). `404` hiện "không tìm thấy", không thử lại. Không hiện
  số máy còn chờ xác nhận tạm dừng, vì API không có dữ liệu đó.
- Tab Scripts (script được quản lý, mục 8 của ADR): danh sách và trang script hiện metadata (slug, trình thông dịch, version,
  SHA-256, kích thước, hợp đồng tham số) cho mọi người đọc. Mã nguồn của một version và phần so sánh hai cột được hỏi từ
  API cho mọi người dùng, và chỉ hiện khi API trả `content` (`cronhub:write` hoặc `cronhub:approve`); câu trả lời chỉ có
  metadata là trạng thái bình thường, và không gửi request so sánh khi thiếu cả hai quyền đó. Trình soạn là textarea
  chữ đều (không thêm gói JS). Dòng giống mật khẩu (422 `script_contains_secret`, mức `warning`) hiện các
  dòng đó và cần xác nhận rõ trước khi gửi lại cùng nội dung với `acknowledge_secret_warning`; mức
  chặn và lỗi 422 về ký tự ẩn (kèm số dòng) chỉ chỉ ra chỗ cần sửa. Các ký tự giống dấu cách
  (U+00A0, U+3000, U+2000-200A, ...) được vẽ thành dấu `U+XXXX` trong trình xem, phần so sánh và thông báo của trình soạn. `429`
  từ endpoint so sánh (4 lượt đồng thời mỗi process, 1 lượt mỗi người) hiện thông báo bận kèm nút thử lại.
  Job script (B6, commit e024536, PR #18): trình soạn revision nhận loại task "script" với ô chọn script và
  version (version đã thu hồi bị khoá), `run_as` giới hạn ở các tài khoản mà mọi đích đều có (root kèm cảnh báo đỏ), và
  tham số có kiểu theo hợp đồng tham số. Hộp thoại duyệt hiện trình thông dịch, digest và tài khoản của
  revision, phần so sánh hai cột với version đang hoạt động (hoặc toàn bộ mã nguồn của script mới; cả hai chỉ dành cho người có
  `cronhub:write` hoặc `cronhub:approve`), cùng các thay đổi về hợp đồng và tham số. Hộp thoại Chạy tay nhận giá trị có kiểu cho
  các tham số nhập tay, gửi trong `arguments`.
- Thao tác ghi đi qua `useCronHubMutation`: scope, `If-Match` (ETag mạnh chuẩn `"v3"` qua `versionIfMatch`),
  một `Idempotency-Key` dùng lại khi thử lại cùng nội dung, và thông báo riêng cho
  403/404/409/412/415/422/428 theo `code`. Form dùng `FormDialog` + zod; 412 giữ nguyên phần đang sửa
  (`useConflict412`); thao tác đổi trạng thái hỏi lý do trong từng hộp thoại và có `ConfirmDialog`.
- Quyền: duyệt `cronhub:approve`, huỷ `cronhub:cancel`, publish/quay lại `cronhub:publish`, chạy
  `cronhub:run`, ghi `cronhub:write`, log `cronhub:logs`, tải log `cronhub:download` (cần cả `logs`), quản trị runner/tạm dừng/chạy tiếp/cài đặt/đối soát
  `cronhub:manage`. Trong lúc
  tải quyền, các nút được ẩn và không hiện trạng thái "bị từ chối". API vẫn là nơi quyết định.
- Múi giờ của job central chỉ được gửi cho job central. Thời điểm hiện theo ngôn ngữ đang dùng và ghi rõ múi giờ.
- Token ghi danh hiện một lần trong hộp thoại, chỉ giữ trong state của component, và bị xoá khi đóng, đổi workspace
  hay rời trang. Màn đăng ký runner chỉ liệt kê service account đang hoạt động của chính người gọi.
- Test chạy trong một checkout Webkit, không chạy độc lập: `scripts/test-webkit-host.sh` đồng bộ
  plugin vào Webkit và chạy `npm test --prefix web -- cronhub` (vitest) cùng lint, typecheck, build,
  `check:i18n` và `check:budget`.

## Thời hạn giữ dữ liệu

Sổ ghi lượt chạy được giữ cố định 30 ngày (không cấu hình được), bằng thời hạn của log lưu trữ. Job
`cronhub.archive_reconcile` (5 phút một lần, mỗi lúc một lượt trên mọi replica nhờ lease job của Webkit) xoá một
execution khi nó cũ hơn 30 ngày và **đã xong**: mọi đích có attempt, mọi attempt có `finished_at`
(trạng thái kết thúc), và lần kết thúc mới nhất đã quá 30 ngày. Mọi thứ gắn với nó được xoá theo, con
trước, mỗi lô một transaction ngắn: gia hạn lease, lượt nhận online, kết quả attempt, đoạn log của attempt, sự kiện
execution, attempt, đích, execution. Một lô giới hạn theo số attempt (1 500, là chi phí thật của việc xoá), không theo
execution, vì một execution phát tới nhiều máy có thể có hàng nghìn attempt và câu lệnh quá 10 giây bị
database huỷ; execution lớn hơn mức đó được cắt theo từng đích trọn vẹn qua nhiều transaction. Mỗi lượt lấy lô
liên tục trong tối đa 10 giây, nên tốc độ dọn đi theo tốc độ database: khoảng 9 000 attempt mỗi lượt, 2,6 triệu mỗi ngày,
bằng khoảng 1,8 lần mức tăng của 1 000 runner chạy mỗi phút (đo trên container 2 CPU với đủ dòng con; xem
runbook pilot). Phần tồn sau khi nâng cấp được dọn qua nhiều lượt 5 phút. `FOR UPDATE SKIP LOCKED` giữ hai lượt dọn khỏi đụng nhau.

- Việc chưa xong không bao giờ bị xoá dù cũ tới đâu: execution có attempt đang chờ, đã nhận, đang chạy, đang yêu cầu huỷ hoặc
  unknown, hay có đích chưa có attempt, được giữ nguyên. Attempt `unknown` ở lại tới khi có người đối soát,
  nên tuổi của nó không bị giới hạn 30 ngày. Lượt cha của một lần chạy lại ở lại tới khi lần chạy lại bị xoá.
- Không đụng tới bản ghi audit (theo chính sách của Webkit). Log lưu trữ có hạn 30 ngày riêng (logstore); trạng thái
  sự cố giữ 25 giờ; sự cố đã đóng và bản ghi lần đầu chạy root được giữ.
- Sau 30 ngày, id execution trong chi tiết sự cố cũ, trong bookmark hay trong bản ghi audit không còn mở được:
  trang execution và route log trả 404, còn danh sách lịch sử và dashboard chỉ đơn giản không hiện lượt chạy đó nữa. Dataset theo ngày (`cronhub.execution_daily`) bao tối đa 30 ngày, đúng thời hạn giữ: yêu cầu 31 ngày trả
  `out_of_range` (trước đây là 31 ngày).
- Báo cáo Local của một tick cũ hơn 30 ngày (gửi lại một báo cáo đã xoá, hoặc báo cáo đầu tiên tới muộn như vậy)
  được trả lời `duplicate` để runner dọn hàng chờ, rồi bị bỏ: không có execution, attempt hay dòng `root_first_starts`,
  nên một lượt chạy root trong đó không mở sự cố `root_new_digest`. Phần còn lại là một bản ghi audit
  `machine_local_report_expired` (job, revision, id sự kiện, thời điểm tick, kết quả, `run_as` mà runner báo và, từ
  revision, dấu root hoặc digest của script; không bao giờ có nội dung báo cáo) và một dòng log cảnh báo có khoá `reason`.
- Migration 00035 thêm hai index (`CONCURRENTLY`) cho việc quét theo tuổi và tham chiếu chạy lại.

## Giới hạn hiện tại

- Nguồn task chỉ là catalog có version trên máy runner, đúng như kế hoạch pilot. Script viết trực tiếp, Git và bundle nằm ngoài phạm vi pilot và cần một ADR riêng.
- Chế độ job: Manual, Central và Local (offline, xem [ADR](docs/architecture/local-mode.md)). Local tắt ở mỗi workspace cho tới khi người vận hành đặt `offline_max_seconds` trong cài đặt.
- Ghi chú nâng cấp (chế độ Local): triển khai theo thứ tự sau. Migration 00014 chỉ thêm. Nâng **mọi replica** của server trước, rồi mới đặt `offline_max_seconds` > 0 cho workspace. Replica bản cũ không biết rằng attempt Local không được nhận ở trung tâm, nên nó có thể giao một attempt Local đang chờ cho runner qua `POST /claim` trong khi các replica khác đã nhận revision Local. Nâng runner sau cùng: runner không có năng lực `local_schedule/1` bị từ chối làm đích Local.
- Ghi chú nâng cấp (schema script được quản lý, migration 00018-00019, B1): chỉ thêm. Thứ tự là server trước, runner sau. **Lùi ứng dụng về 0.5.x** chỉ an toàn khi chưa có revision script nào. Chạy `SELECT count(*) FROM cronhub.job_revisions WHERE task_kind = 'script';` trước: `0` thì được lùi; lớn hơn `0` thì phải đi tới (mã 0.5 không đọc được `catalog_id` NULL). Mã 0.5 lặng lẽ bỏ qua các cột mới của revision: `max_run_seconds` trên 3600, `concurrency_policy` khác `skip` và `run_as` khác `catalog` không có tác dụng ở đó. Điều này an toàn, vì runner 0.5 vẫn kill ở mốc 1 giờ, bỏ qua lượt chồng nhau và dùng tài khoản của catalog. Phần Down của các migration từ chối chạy khi còn script, revision script hoặc bản tự duyệt; chúng dành cho database mới và test, không dành cho rollback production.
- Ghi chú nâng cấp (chính sách chồng lượt của Local, R2): không có migration. Server trước, runner sau. Runner công bố `local_overlap/1` (cùng `local_schedule/1`) sau khi được nâng; trước đó trung tâm không bao giờ gửi cho nó bản giao Local phụ thuộc chính sách này hoặc thời gian chạy tối đa khác 3600 giây, và việc ghi revision từ chối đích đó (`422 /target_ids/<i>`). Revision Local hiện có (skip, 3600 giây) giữ nguyên định dạng snapshot và digest, nên runner đang giữ không bị ảnh hưởng. Sau khi replica server đầu tiên được nâng, các lượt Local cùng đợt phát được ghi `missed` muộn hơn (tick + thời hạn + thời gian chờ + `max_run_seconds` + 300 giây thay vì tick + thời hạn); replica 0.6 trước R2 vẫn dùng mốc ngắn hơn, nên nâng mọi replica trước khi dùng `queue` cho job Local. **Định dạng đổi với revision Local hiện có:** revision catalog Local có `max_run_seconds` khác 3600 (kể cả mặc định 21600 của B2) chuyển từ định dạng snapshot 1 sang 3 trên server R2. Runner đang giữ nó ở định dạng 1 bị dừng ở lần sync kế tiếp (bản giao cũ được nhả khi runner xác nhận, nên process đang chạy sẽ chạy xong trước) và chỉ được mời snapshot mới nếu công bố `local_overlap/1`; cho tới khi runner được nâng, job đó không chạy Local trên nó. Khi nâng server cuốn chiếu, replica trước R2 và replica R2 không thống nhất digest của các revision này (định dạng 1 và 3), nên các job Local đó đứng lại (không mất và không chạy trùng lượt nào) tới khi mọi replica được nâng: nâng mọi replica trước khi có runner nào công bố `local_overlap/1`. Người vận hành chọn một trong hai thứ tự: runner trước, thì các lượt dài hơn 1 giờ của những job Local đó bị cắt ở 1 giờ tới khi server được nâng; server trước, thì những job đó không chạy Local tới khi runner của chúng được nâng. Trước khi nâng server, liệt kê chúng: `SELECT j.slug, r.revision_number, r.max_run_seconds FROM cronhub.jobs j JOIN cronhub.job_revisions r ON r.id=j.active_revision_id WHERE r.mode='local' AND r.max_run_seconds<>3600 AND j.archived_at IS NULL;` và nâng runner của các job đó trước (runner không có trường này mà vẫn nhận định dạng 1 sẽ giới hạn lượt chạy ở 3600 giây). Runner cũ hơn R2 không đọc được file trạng thái Local mới: chỉ hạ bản sau `webkit-runner drain --wait`.
- Ghi chú nâng cấp (chính sách chồng lượt, migration 00022-00023, B3): 00022 thêm một cột cho phép null (chỉ đổi catalog); 00023 dựng một index một phần bằng `CONCURRENTLY` (không transaction) trên `execution_attempts`. Server trước, runner không cần đổi: lượt nhận việc chỉ đưa ra attempt mà chính sách cho phép. Thay đổi hành vi: lượt chạy tay nay theo chính sách chồng lượt của job, nên với mặc định `skip`, lượt chạy tay yêu cầu khi job còn chạy trên máy đó được ghi `skipped_overlap` thay vì chờ phía sau (dùng `queue` để có hành vi cũ, với hạn chót `max_run_seconds` + 300 giây). Nâng cuốn chiếu: nâng mọi replica trước job `queue` đầu tiên, vì phần đối soát của replica 0.5 bỏ qua `not_after` và ghi attempt `queue` đang chờ là `missed` khi hết phút của tick. Lùi ứng dụng về 0.5.x: 0.5 bỏ qua `concurrency_policy`, `max_parallel` và `not_after`; job `queue` hoặc `parallel` khi đó chạy như `skip`, và attempt đang chờ có `not_after` kết thúc theo quy tắc một phút.
- Ghi chú nâng cấp (plan của lượt nhận việc, migration 00032-00034): 00032 thêm `execution_attempts.runner_id` cho phép null (chỉ đổi catalog) và điền cho các attempt đang mở; 00033 (không transaction) điền mọi dòng còn lại từ `execution_targets` bằng 16 câu `UPDATE`, mỗi câu một phần mười sáu không gian UUID, đều autocommit (khoá ngắn hơn; lỗi như 55P03 hết hạn chờ khoá chỉ phải làm lại các khoảng còn thiếu khi chạy lại; chạy lại an toàn). Mọi dòng attempt được ghi lại và, với năm index của bảng, không câu nào là HOT: bảng VÀ index tăng gần gấp đôi tới khi vacuum, và WAL bằng khoảng 2-3 lần kích thước bảng (replica trễ, WAL lưu trữ). Đo ở 200 000 dòng: 8,6 giây, 119 MB WAL, bảng từ 24 lên 48 MB; ước thô 10 triệu dòng khoảng 6 GB WAL và 7 phút. Đo kích thước trước bằng `SELECT count(*), pg_size_pretty(pg_total_relation_size('cronhub.execution_attempts')) FROM cronhub.execution_attempts;` và chuẩn bị đĩa khoảng gấp đôi số đó cộng WAL. Khi một khoảng đang chạy, sự kiện kết quả tới muộn của một dòng đã xong (`ledger/event.go`, `FOR UPDATE` không có `SKIP LOCKED`) có thể chờ tới khi khoảng đó commit; runner thử lại và không mất gì. Khi DBA cấp phát migration, chạy bằng chủ schema theo thứ tự 00032, 00033, 00034; 00034 dựng một index một phần bằng `CONCURRENTLY` (không transaction). Câu nhận việc đọc các attempt đang mở của chính runner (`runner_id = $1`, cộng nhánh `runner_id IS NULL` cho dòng đang mở do replica bản trước ghi; runner của đích luôn được kiểm). Server trước, runner không cần đổi. Sau khi replica cuối được nâng, chạy `UPDATE` của 00033 thêm một lần (replica cũ có thể đã để lại dòng đang mở có `runner_id` NULL: attempt chạy tay cho máy không còn, attempt `unknown` chưa đối soát); một bản sau nên bỏ nhánh NULL và đặt cột NOT NULL. Lùi về bản trước vẫn chạy (bản đó bỏ qua cột này). Báo cáo: `docs/load/report-2026-12-29-claim-plan.md`.
- Ghi chú nâng cấp (lượt chạy dài, migration 00020, B2): index dựng bằng `CONCURRENTLY` và chỉ thêm. Server trước, runner sau (R1). Runner không có `long_run/1` giữ phản hồi giao thức như trước và chỉ được giao revision đúng 3600 giây (mặc định cho các đích đó; revision mới của job giữ giá trị trước khi bỏ trống trường này). Có thể lùi ứng dụng về 0.5.x: 0.5 bỏ qua `max_run_seconds` và quay lại trần 1 giờ, nên lượt quá 1 giờ đang chạy lúc lùi kết thúc `lease_limit_reached` rồi `unknown`, và tạm dừng hay publish lại kill attempt đang chạy.
- Ghi chú nâng cấp (slot của runner, R1): không có migration. Server trước, runner sau, và nâng mỗi runner 0.6 qua drain (`webkit-runner drain --wait`, cài, `systemctl start webkit-runner`; xem README của runner), vì khởi động lại thẳng biến mọi lượt đang chạy thành `unknown`. Runner 0.5 không drain được và không bao giờ được gửi SIGUSR1 (tín hiệu này kill nó): chờ `webkit-runner drain --wait --timeout 0` thoát 0 rồi `systemctl restart`. Runner 0.6 công bố `slots/1` và `long_run/1`, gửi `profile` trong heartbeat và giữ tối đa `execution.central_slots` attempt Central (mặc định 1, nên không gì đổi tới khi người vận hành tăng). Server lưu profile, cho phép từng đó lease mỗi runner, tôn trọng `held_attempt_ids` khi nhận việc và có `POST /cronhub/runners/{runner_id}/attempts/check`. Runner 0.6 gặp server chưa có các phần này (bản 0.6 cũ hơn hoặc 0.5) tự lùi (422 nêu trường lạ) về mức server biết (một slot và kiểm từng attempt; trần một giờ chỉ khi server không có `long_run/1`) và thử lại mỗi 10 phút; runner 0.5 với server này không đổi gì (một slot, không có trường trả lời mới). `attempt.json` của runner thành `attempts/<attempt_id>.json`: chỉ hạ bản runner khi đã drain xong (runner cũ không thấy `attempts/`).
- Ghi chú nâng cấp (công cụ MCP về script, M1): 0.6.0 thêm các công cụ MCP chỉ đọc `cronhub.list_scripts` và `cronhub.get_revision_summary` (chỉ metadata và nhãn kiểm soát; không bao giờ có nội dung hay tham số script) vào `capabilities.mcp_tools` trong `plugin.yaml`. **Việc này đổi hash duyệt năng lực: sau khi nâng cấp, CronHub ở `pending_approval` và bị tắt tới khi super admin duyệt lại năng lực trong Admin > Plugins.** Hãy lên lịch duyệt cùng lúc triển khai; job, API runner và dữ liệu của plugin không bị ảnh hưởng sau khi duyệt. Không có migration; lùi về bản 0.6.0 cũ hơn hoặc 0.5.x cũng cần duyệt lại vì cùng lý do. Trong lúc `pending_approval`, API runner và job cũng bị chặn, nên runner không gia hạn được lease 120 giây: attempt còn chạy lúc triển khai kết thúc `unknown` (và chặn runner tới khi đối soát) nếu việc duyệt lâu hơn lease. Duyệt ngay sau khi triển khai, hoặc triển khai khi không có lượt dài đang chạy, rồi đối soát các attempt `unknown` còn lại.
- Ghi chú nâng cấp (worker job, CH14 rerun4): `plugin.yaml` thêm `limits.job_workers: 3` (mặc định của tier standard là 2; Webkit kẹp theo trần lõi `jobs.concurrency`, mặc định 4, nên bản triển khai có `jobs.concurrency` dưới 3 nhận giá trị thấp hơn đó). Lý do: `cronhub.dispatch` và `cronhub.incidents` chạy mỗi phút, `cronhub.archive_reconcile` mỗi 5 phút, nên ba job có thể cùng đến hạn, và worker job của Webkit khi chạm trần sẽ bỏ qua một job và ack nó, job đó phải chờ lượt phát lại kế tiếp. **`limits` nằm trong hash duyệt năng lực: sau khi nâng cấp, CronHub ở `pending_approval` và bị tắt tới khi super admin duyệt lại trong Admin > Plugins** (hoặc snapshot duyệt của bản triển khai đã có hash mới). Lên lịch duyệt cùng lúc triển khai như ghi chú M1 ở trên; lưu ý về lease của runner khi đang chờ duyệt cũng áp dụng. Không có migration, không đổi API; lùi lại cần duyệt lần nữa. Cách sửa gốc (job bị bỏ qua do chạm trần không được ack) thuộc về lõi Webkit.
- Ghi chú nâng cấp (pool DB của plugin, CH14 E1): `plugin.yaml` thêm `limits.db_pool: 8` (mặc định của tier standard là 4; trần `plugins.max_db_pool` của Webkit mặc định 8, nên lõi không cần đổi, và bản triển khai đã hạ trần nhận giá trị thấp hơn). Cổng transaction của host (`backend/txgate.go`) cho vào pool-1 transaction mỗi replica, nên pool mặc định 4 chỉ có 3 slot, và đợt dồn mỗi 5 phút ở 1 000 máy xếp hàng tại cổng tới khi trần đồng thời 64 của Webkit trả 503. Với 8 thì có 7 slot mỗi replica và 16 kết nối plugin cho hai replica (tính vào ngân sách `max_connections` của PostgreSQL: 8 mỗi pod Webkit, tới `plugins.max_pods`; với `plugins.provisioning: external`, script role từ `server migrate --plugin-sql` có `CONNECTION LIMIT` bằng pool x `plugins.max_pods` + 2, tức 82 thay vì 42 ở 10 pod). **`limits` nằm trong hash duyệt năng lực: sau khi nâng cấp, CronHub ở `pending_approval` và bị tắt tới khi super admin duyệt lại trong Admin > Plugins** (hoặc snapshot duyệt của bản triển khai đã có hash mới); trong lúc chờ, plugin bị chặn và không phục vụ gì. **Duyệt không đổi kích thước pool đang chạy:** Webkit chỉ tính lại giới hạn (`ApplyApproval`) lúc khởi động và dựng pool một lần, còn cổng của CronHub lấy kích thước từ pool đang chạy, nên sau khi duyệt trong Admin > Plugins, các pod đang chạy vẫn giữ pool 4 và 3 slot (Admin hiện `db_pool` 4) tới khi khởi động lại. Sau khi duyệt, khởi động lại từng replica Webkit một (cuốn chiếu), rồi kiểm `webkit_plugin_db_pool_max{plugin="cronhub"}` bằng 8 ở mọi replica. Ngoại lệ là bản triển khai mà snapshot duyệt (`approval_mode: git`, file `plugins.capabilities.json` đã commit và nhúng trong bản build) đã có hash mới: Webkit duyệt ở bước chuẩn bị, trước khi tính giới hạn và dựng pool, nên pod khởi động với 8 và không cần khởi động lại. **Thứ tự với `plugins.provisioning: external`:** lúc migrate, Webkit tính role theo giá trị 8 trong manifest dù trạng thái duyệt thế nào, và `server migrate` lỗi (`CONNECTION LIMIT 42, want at least 82`) khi role còn ở 42; vì vậy chạy `server migrate --plugin-sql`, nhờ DBA chạy script role vừa sinh lại, rồi `server migrate`, triển khai, duyệt, khởi động lại cuốn chiếu. Ngân sách kết nối tăng 4 mỗi pod Webkit (4 lên 8); `serve` từ chối khởi động khi ngân sách dự kiến (`db.expected_replicas` x số kết nối mỗi pod + `db.reserved_conns`) vượt 100 % `max_connections` hoặc giới hạn của role ứng dụng, xem dòng log khởi động `db connection budget`. Lên lịch duyệt cùng lúc triển khai như các ghi chú trên; lưu ý về lease của runner cũng áp dụng. Không có migration, không đổi API; lùi về bản không có `db_pool` cần duyệt lần nữa.
- Cấu hình vận hành (CH14 E4, pilot): đặt `plugins.breaker.cooldown: 1m` của Webkit (env `WEBKIT_PLUGINS_BREAKER_COOLDOWN=1m`). Mặc định của Webkit là `plugins.breaker.threshold` 20 lỗi trong `plugins.breaker.window` 1 phút, `cooldown` lần đầu 5 phút và gấp đôi tới `max_cooldown` 1 giờ, `reset_after` 30 phút, `max_recoveries` 5, `auto_recover` true. Trong lần chạy lại 5 của CH14, host đứng 10-20 giây làm ngắt cầu dao và mọi request của runner bị từ chối đủ 5 phút (D2 63-98 % ở hai lượt bị nhiễu); thời gian chờ đầu 1 phút rút ngắn đợt gián đoạn đó, và cầu dao vẫn gấp đôi khi ngắt lặp lại. Đây là cấu hình của lõi Webkit, không phải trường trong manifest của plugin, và không cần duyệt plugin.
- Ghi chú nâng cấp (job script, B6): migration 00024 (loại sự cố `root_new_digest`, khoá bảng ngắn trên `cronhub.incidents` và `cronhub.incident_notify_state`) và 00025 (index một phần trên `job_revisions (script_version_id)`, dựng bằng `CONCURRENTLY`). Manifest không đổi. Revision script chỉ nhắm tới runner công bố `managed_script/1` kèm trình thông dịch và tài khoản trong profile của heartbeat (R3); khi chưa có runner như vậy, không ghi được job script và không gì đổi với job catalog hay runner cũ (lượt nhận việc và bản giao của chúng giữ đúng các trường cũ). Bản giao Local của revision script dùng định dạng snapshot `cronhub-local-snapshot/2`; bản giao catalog giữ định dạng 1, nên bản đang giữ không bị mời lại khi nâng cấp. Hợp đồng truyền mà R3 cài đặt nằm ở mục 6.9 của ADR.
- Giao thức máy (R3 và R4, migration 00026): body kết quả và body báo cáo Local nhận thêm `reason` tuỳ chọn (`kill_switch` đi với `failed` hoặc `policy_denied`, `launcher_unavailable` đi với `policy_denied`, `config_refused` đi với `policy_denied` (migration 00030: phép kiểm máy của runner từ chối một tài khoản, một mục catalog hay một thư mục root; runner nói chuyện với server không có 00030 báo cùng kết quả đó mà không kèm lý do và giữ nguyên nhân trong log), `draining` chỉ có trong báo cáo Local với `skipped_overlap` hoặc `missed`; mọi thứ khác là 422 `/reason`). Giá trị được lưu ở `attempt_results.reason` và hiện thành `reason` trên các attempt của chi tiết execution; runner cũ không bao giờ gửi. Phản hồi nhận việc có `job_id` (và `scheduled_for`, là tick, với lượt theo lịch) cho runner công bố `managed_script/1` hoặc `task_launcher/1` (launcher đối chiếu `allow_root.job_ids` với nó); runner khác nhận dạng trước đây. Server trước, runner sau: migration 00026 chỉ nới hai CHECK và thêm một cột cho phép null.
- Lý do kết quả `config_refused` (migration 00030): `attempt_results_reason_check` được thay bằng cùng CHECK có thêm `config_refused` (`NOT VALID`, không quét bảng), và enum reason của body kết quả, body báo cáo Local và chi tiết execution có thêm giá trị này. Server trước, runner sau: runner 0.6 gửi `config_refused` cùng `policy_denied`; gặp server không có 00030, nó nhận 422 `/reason` `not_in_enum`, gửi lại kết quả một lần nữa không kèm lý do và không gửi giá trị đó nữa, nên thứ tự nâng cấp không quan trọng và không có gì lặp vô hạn. Down xoá lý do của các dòng có giá trị này (trạng thái và log vẫn còn). Chi tiết execution hiện lý do của từng attempt. Cờ lùi `noConfigRefused` của runner chỉ tồn tại trong process: sau khi nâng server, `config_refused` hiện lại trên giao diện khi runner khởi động lại; trước đó nguyên nhân nằm trong log lượt chạy.
- Ghi chú nâng cấp (launcher cho catalog, phần server của Phase 1 trong runner-privilege.md): không có migration. Heartbeat nhận và lưu năng lực tham khảo `catalog_launcher/1` (runner công bố nó bất cứ khi nào mô hình catalog là `launcher`, dù launcher lên hay xuống; `task_launcher/1` vẫn nghĩa là "liên lạc được launcher"). Nó hiện trong `capabilities` của danh sách và chi tiết runner; không có gì được đưa ra hay từ chối dựa trên nó. Sự cố `runner_launcher_unavailable` nay bao cả đích catalog: runner đang bật có `catalog_launcher/1` mà không có `task_launcher/1`, và là đích của revision đang hoạt động của một job catalog còn sống. Runner không có `catalog_launcher/1` (chạy trong process, mặc định) không gây ra gì. Không thêm trường nào vào profile của heartbeat, nên server và runner cũ không bị ảnh hưởng; server cũ lưu tên này rồi bỏ qua. Nâng server trước khi runner công bố nó.
- Ghi chú nâng cấp (mục catalog root, T13): không có migration. Các mục catalog trong heartbeat có thể mang `root: true` (mục chạy với uid 0) và khi đó runner thêm `catalog_root/1`; khi đọc revision có thêm `root_target_ids` và `root_unreported_target_ids`, danh sách catalog có thêm `root`, và một lượt Central bắt đầu hay báo cáo Local của mục có dấu ghi vào `root_first_starts` (tham chiếu mã `catalog:<task>@<version>/<policy>@<version>`) và mở `root_new_digest` như script root. Thứ tự nào cũng được: runner bản này nói chuyện với server cũ bị từ chối heartbeat có dấu với 422 `unknown_field` và gửi lại không có dấu (giữ profile), thử lại mỗi 10 phút; runner cũ nói chuyện với server này không gửi dấu, và một đích đã bật script quản lý hoặc root (profile của nó có trường `root`) mà không có `catalog_root/1` được hiện cho người duyệt là chưa báo cáo. Dấu này chỉ để tham khảo (do chính runner khai, mục 4.3 của ADR).
- Sửa sau review phân quyền (migration 00027 và 00028): `root_new_digest` (và việc người dùng xác nhận hoặc tự đóng bất kỳ sự cố nghiêm trọng nào) không còn chặn thông báo; `root_new_digest` được báo ở mọi trạng thái và không bị gộp thành một tin mỗi 15 phút. 00027 dựng một index một phần nhỏ bằng `CONCURRENTLY` trên `cronhub.incidents` (không transaction, chỉ thêm). 00028 đánh dấu các sự cố nghiêm trọng đã xác nhận hoặc tự đóng và mọi `root_new_digest` không còn mở là đã báo, nên khi nâng cấp không có đợt thông báo cũ. Ghi danh lại runner nay cũng xoá năng lực và profile đã lưu tới khi có heartbeat của máy mới. Route lấy script phục vụ một runner chỉ là đích của revision đang hoạt động (chưa giữ lượt nhận) chỉ khi lượt nhận việc sẽ đưa revision đó cho nó (`managed_script/1`, `profile.root` với script root, job không tạm dừng). Dạng API và manifest không đổi.
- Một attempt giữ lease 120 giây do runner gia hạn; lease không bao giờ vượt lúc nhận + `max_run_seconds` của revision (60-21600, bị chặn trên bởi `max_run_cap_seconds` của workspace) + 120 giây. Mất lease thì kết thúc `unknown`. Attempt `unknown` chặn runner của nó (không nhận việc mới, không thử lại) tới khi người có quyền đối soát: `POST /cronhub/attempts/{id}/reconcile` (`cronhub:manage`, phiên vừa nâng quyền) ghi bằng chứng và quyết định (`succeeded`, `failed`, `timed_out` hoặc `cancelled`; attempt chưa từng bắt đầu chỉ được `cancelled`), giữ lịch sử và nhả runner. Danh sách Executions và trang chi tiết execution có thao tác này.
- Mỗi workspace có một mục catalog/policy đang hoạt động; đổi cài đặt ảnh hưởng tới mọi job trong workspace đó.
- Tick của Central phải được nhận trong đúng phút đã lên lịch; nếu không, nó được ghi là missed.
- Lệch đồng hồ (lịch Central): bộ lên lịch đọc phút từ đồng hồ database, còn Webkit chạy job phát ở mỗi ranh giới phút cộng 250 ms theo đồng hồ của máy ứng dụng. Giữ máy ứng dụng và PostgreSQL đồng bộ NTP. Để chịu độ lệch nhỏ, job phát ghi phút M ngay khi đồng hồ database còn cách M không quá 3 giây (`dispatchSkewTolerance`); tick không bao giờ nhận được hay được đưa ra trước M theo đồng hồ database (`scheduled_for_utc<=clock_timestamp()` trong lượt nhận). Đồng hồ ứng dụng nhanh hơn database quá khoảng 3 giây vẫn ghi tick muộn một lượt và chúng kết thúc `missed` (sự cố `tick_missed`); hãy sửa đồng hồ, đừng nới khoảng này. Tick Central được ghi lần đầu trong 3 giây cuối của nó (job phát chạy muộn, Webkit thử lại, replica bắt kịp) được ghi `missed` (trước khi có dung sai, nó được xếp hàng trong số giây còn lại rồi mới missed). Đồng hồ ứng dụng chậm hơn database chỉ làm việc phát muộn (tick ghi muộn, như trước). Không có migration; nâng replica theo thứ tự nào cũng được. Replica cũ không bao giờ ghi tick sớm và không có cổng ở lượt nhận, nên runner do nó phục vụ có thể thấy tick sớm (do replica mới ghi) là nhận được và bị trả 409 tối đa 3 giây, vì sự kiện nhận sẽ đi trước tick và sổ ghi từ chối; runner thử lại ở lần hỏi kế tiếp và không gì bắt đầu sớm. Tạm dừng, thay thế hay publish trong khoảng 3 giây này huỷ tick của phút đó là `disallowed` khi nó đến hạn.
- Danh sách có phân trang (page_size tới 200) nhưng chi tiết execution trả mọi đích trong một phản hồi, và không ghi xác nhận tạm dừng theo từng máy, nên giao diện chưa hiện được số xác nhận còn chờ.
- Tìm tự do (`q`) khớp chuỗi con, không có index trigram; đủ dùng với kích thước mỗi workspace của pilot.
- Tab Discovery (observation) và giao diện xem trước bản nháp của CH04/CH10 đã bị gỡ cùng frontend demo; phần observation ở backend vẫn còn. Để sau.
- Sự cố (CH12): chưa suy ra drift (chưa lưu kết quả drift); người có vai trò trên workspace mà không thuộc nhóm của nó thấy sự cố nhưng không được báo, vì plugin không liệt kê được người giữ vai trò; xác nhận và đóng cần `cronhub:manage` (không có quyền riêng); việc suy ra là tăng dần (đường kết quả giữ hai bảng trạng thái nhỏ của 25 giờ gần nhất, dựng lại từ attempt mỗi giờ; một process dựng lại chúng ở mọi lượt trong 15 phút đầu, nên chịu được replica bản cũ chạy cạnh, xem mục 7 của ADR). Tab Home là tab của CronHub, không phải widget trên trang chủ Webkit: SDK đã ghim không có điểm mở rộng widget.
- Những điểm khác kế hoạch và chưa làm:
  - Tab Calendar là lịch chỉ đọc của các lượt sắp chạy thuộc job central và local đã publish (`GET /cronhub/calendar`, khoảng tối đa 31 ngày, tính theo múi giờ riêng của từng job); nó là bản xem trước, không phải bản ghi những gì đã chạy. Sản phẩm chưa có khung bảo trì nên không có gì chồng lên. Dòng thời gian ở trang chi tiết execution dựng từ các trường API đã trả (thời điểm dự kiến, lúc tạo, lúc attempt bắt đầu và kết thúc), không từ nhật ký chuyển trạng thái.
  - Không có số máy còn chờ xác nhận tạm dừng hay tắt, vì API không có dữ liệu xác nhận theo từng máy.
  - API runner không cho biết runner gắn với service account nào, nên giao diện không ẩn được nút ghi danh lại với runner gắn vào account mà người gọi không sở hữu; lõi trả 403 và giao diện giải thích.
- Ghi danh runner cần phần xác thực máy của lõi Webkit (`machine_tx`, hieunyit/webkit PR #89). `go.mod` ghim Webkit `v1.0.0` (commit `487f7e9`), bản phát hành đầu tiên; bản này có lease theo từng job (`module.JobHandler.Lease`, PR #183), request máy dùng hai transaction (PR #184, migration `202612291000`) và `module.NoReplayStore()` (#175). Bộ test checkout đúng tag đó.
- Bộ test đầu cuối từ giao diện tới runner (`scripts/e2e.sh`, `e2e/`) chạy một container runner thật với bộ Compose có TLS/mTLS; bộ `compose-test.sh` thường vẫn không có runner.
- Ghi chú nâng cấp (thời hạn giữ sổ ghi, migration 00035): hai index dựng bằng `CONCURRENTLY` trên `job_executions` (không transaction, chỉ thêm). Server trước; runner, API và `plugin.yaml` không đổi (không cần duyệt lại). Các lượt đầu sau khi nâng cấp xoá mọi thứ cũ hơn 30 ngày theo lô, nên sẽ có thêm tải ghi trên `cronhub.*` trong vài giờ đầu với database đã chạy lâu. Dataset `cronhub.execution_daily` nay nhận tối đa 30 ngày (trước là 31): client yêu cầu 31 nhận `out_of_range`. Lùi về bản không có bước dọn này vẫn an toàn: các dòng đã xoá thì mất, ngoài ra không gì đổi.
- Ghi chú nâng cấp (duyệt bởi người thứ hai, migration 00036): thêm `scope_settings.self_approval` với mặc định
  `allowed`, nên không gì đổi tới khi workspace chọn giá trị khác. `plugin.yaml` không đổi (không cần duyệt lại) và
  runner không đổi. Nâng cấp **mọi replica** trước khi đặt `forbidden_privileged` hoặc `forbidden`: replica của bản
  trước không kiểm cài đặt này, và cũng vì vậy lùi ứng dụng về bản cũ sẽ ngừng việc kiểm (cột vẫn còn).
- Ghi chú nâng cấp (ghim lõi Webkit từ `cab6066` lên `v1.0.0`): `plugin.yaml` và capability không đổi (không cần duyệt lại), không có migration CronHub. Webkit thêm các migration lõi `202612291400`-`202612291402` (job và lượt giao sự kiện: `unregistered_since`, trigger đánh thức) và `202612291500` (`core_api.audit_append` từ chối `changes` trên 1 MiB): chạy `webkit migrate` trước khi dùng binary mới (Helm làm việc này trong hook). Replica nhận một job mà bản build của nó không đăng ký nay trả job lại thay vì tốn một lượt thử. Khi bật PrometheusRule của chart, `WebkitAuditPluginPending` cảnh báo nếu hơn 2 000 bản ghi audit của plugin (mọi plugin) nằm chờ quá 10 phút; các thao tác ghi có audit của CronHub bị từ chối ở `plugins.audit_max_pending` (mặc định 10 000 mỗi plugin, không phải điểm mới). Ở production, `WEBKIT_KEYS_PAGE_TOKEN` dưới 32 byte nay làm app từ chối khởi động kể cả khi `config.strict=false`. Các thay đổi khác của 1.0.0 nằm trong `docs/guides/upgrading.md` của lõi; bản triển khai còn cần những thay đổi nào tuỳ vào commit lõi đang chạy.
