# Tài liệu CronHub

[English](README.md) · **Tiếng Việt**

Tài liệu cho người cài đặt và vận hành CronHub có đủ tiếng Anh và tiếng Việt, ở hai file riêng: `X.md` là bản
tiếng Anh, `X.vi.md` là bản tiếng Việt. Quyết định, kế hoạch và số đo là hồ sơ nên giữ nguyên một ngôn ngữ như lúc
viết, ghi rõ trong các bảng bên dưới.

## Hướng dẫn (đủ hai ngôn ngữ)

- [CronHub](../README.vi.md): tính năng, ghi danh, kiểm nhanh trên máy, giới hạn
- [Hướng dẫn runner](../cmd/webkit-runner/README.vi.md): cài, cấu hình, nâng cấp và quay lui runner Linux
- [Sổ tay chạy thử](pilot/ch15-pilot-runbook.vi.md): các đợt triển khai, giám sát, kịch bản sự cố
- [Hướng dẫn trực](pilot/oncall.vi.md): một trang cho người bị gọi lúc đêm trong đợt thử

## Kiến trúc và quyết định

| Tài liệu | Ngôn ngữ |
|---|---|
| [CH00: kiến trúc, ranh giới và điều kiện triển khai](architecture/CH00.md) | Tiếng Việt |
| [CH05: danh tính máy và phiên nâng cao](architecture/CH05.md) | Tiếng Việt |
| [CH11: điều kiện mở thao tác quản trị](architecture/CH11.md) | Tiếng Việt |
| [CH12: báo cáo chỉ đọc và tóm tắt qua MCP](architecture/CH12.md) | Tiếng Anh |
| [CH12: sự cố, cảnh báo gộp và trang Tổng quan](architecture/CH12-incidents.md) | Tiếng Anh |
| [CH13: trạng thái runner thật](architecture/CH13.md) | Tiếng Việt |
| [Chế độ Local (ngoại tuyến)](architecture/local-mode.md) | Tiếng Anh |
| [Lưu trữ log](architecture/log-archive.md) | Tiếng Anh |
| [Lượt chạy dài, chính sách chồng lượt, root và script quản lý](architecture/managed-scripts.md) | Tiếng Anh |
| [Nhập dữ liệu quan sát lịch](architecture/observation-import.md) | Tiếng Việt |
| [Đặc quyền của runner: không có capability setuid](architecture/runner-privilege.md) | Tiếng Anh |
| [Cài runner bằng một lệnh (thiết kế)](architecture/runner-oneline-install.md) | Tiếng Anh |

## Kế hoạch

| Tài liệu | Ngôn ngữ |
|---|---|
| [Kế hoạch giao việc](plans/plugin-cronhub.md) | Tiếng Việt |
| [Bàn giao UI/UX](plans/cronhub-ui.md) | Tiếng Việt |
| [Nghiệm thu và phát hành](plans/cronhub-acceptance.md) | Tiếng Việt |

## Tải và sức chứa

| Tài liệu | Ngôn ngữ |
|---|---|
| [Ngưỡng tải, HA và quay lui](load/thresholds.md) | Tiếng Anh |
| [Báo cáo tải, lần chạy lại 4 (tham chiếu của đợt thử)](load/report-2026-12-25-rerun4.md) | Tiếng Anh |
| [Kiểm lại tỷ lệ nhận việc trong phút ở 300 máy](load/report-2026-12-25-recheck-c20e969.md) | Tiếng Anh |
| [Báo cáo tải, lần chạy lại 5](load/report-2026-12-26-rerun5.md) | Tiếng Anh |
| [Pool cơ sở dữ liệu bằng 8 ở 1 000 máy](load/report-2026-12-27-e1-dbpool.md) | Tiếng Anh |
| [Chạy bền 14 giờ](load/report-2026-12-28-soak.md) | Tiếng Anh |
| [Chạy bền 14 giờ có tồn đọng cần xoá](load/report-2026-12-29-soak2.md) | Tiếng Anh |
| [Chi phí câu lệnh nhận việc](load/report-2026-12-29-claim-plan.md) | Tiếng Anh |
| [Bật và tắt chuỗi hash audit ở 300 máy](load/report-2026-12-28-hash-chain.md) | Tiếng Anh |
| [Các báo cáo và phép đo trước đó](load/) | Tiếng Anh |

## Bằng chứng từ lab

| Tài liệu | Ngôn ngữ |
|---|---|
| [File thực thi thật trên bảy bản phân phối](lab/r3r4-lab-2026-12-24.md) | Tiếng Anh |
| [Task launcher](lab/launcher-lab-2026-12-24.md) | Tiếng Anh |
| [Chặn bus với unit thật](lab/runner-dbus-deny-2026-12-24.md) | Tiếng Anh |
| [Launcher trong máy ảo](lab/vm-lab-2026-12-24.md) | Tiếng Anh |
| [Task catalog qua launcher](lab/catalog-launcher-lab-2026-12-25.md) | Tiếng Anh |
| [Kế hoạch lab Phase 3](lab/phase3-lab-plan.md) | Tiếng Anh |
| [Phase 3 trong máy ảo](lab/phase3-vm-lab-2026-12-28.md) | Tiếng Anh |
| [Phase 3 trên Rocky 9 và Ubuntu 22.04](lab/phase3-vm-lab-2026-12-29-rocky9-jammy.md) | Tiếng Anh |
| [Lịch sử: runner và server khác version (đã bỏ tương thích 2026-12-28)](lab/mixed-versions-2026-12-29.md) | Tiếng Anh |
| [Lịch sử: version lẫn, phần 2: `runner_id` NULL, đổi replica, backfill (đã bỏ tương thích 2026-12-28)](lab/mixed-versions-2026-12-28-part2.md) | Tiếng Anh |
| [Phase 3 trong container, kiểm tra lại](lab/phase3-recheck-2026-12-27.md) | Tiếng Anh |
| [Phase 3 với backend thật](lab/phase3-real-backend-2026-12-28.md) | Tiếng Anh |
| [Cài runner bằng một dòng lệnh: bằng chứng đã có và phần còn phải chạy trên máy ảo](lab/runner-oneline-install-lab-2027-01-01.md) | Tiếng Anh |
| [Cách chạy lab container](../lab/README.md) | Tiếng Anh |
| [Cách chạy lab máy ảo](../lab/vm/README.md) | Tiếng Anh |
| [Cách chạy lab với backend thật](../lab/realcenter/README.md) | Tiếng Anh |

## Phát hành và phát triển

| Tài liệu | Ngôn ngữ |
|---|---|
| [Ghi chú phát hành runner Phase 3 (bản nháp)](release/phase3-notes.md) | Tiếng Anh |
| [Review mã nguồn Phase 3D](release/phase3-3d-review.md) | Tiếng Anh |
| [Module frontend](../frontend/README.md) | Tiếng Anh |
