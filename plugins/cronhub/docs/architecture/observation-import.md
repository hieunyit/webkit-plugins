# Nhập dữ liệu quan sát lịch

API hiện đọc bản chụp đã lưu. Cổng nhập cần được triển khai riêng sau khi chốt chủ sở hữu của từng runner. Một token có quyền đọc hoặc cùng nhóm với runner không đủ để báo cáo thay runner đó.

## Hợp đồng cổng nhập dự kiến

- Nhận bản chụp đã lược bỏ dữ liệu nhạy cảm, tối đa 256 KiB. Lấy runner và nhóm từ liên kết đã xác minh của danh tính người gửi. Đối chiếu liên kết với bản ghi runner trong cùng transaction. Không cấp quyền theo ID có trong payload.
- Tách quyền `cronhub:observations:import` khỏi quyền đọc. Danh tính runner chỉ được ghi quan sát của chính nó. Nếu hỗ trợ nhập fixture thủ công, cấp quyền quản trị riêng và ghi rõ người nhập, nhóm và runner.
- Giữ khóa hàng trong lúc đối chiếu phiên bản, lưu dữ liệu và ghi audit cùng transaction. Audit giữ ID, phiên bản, kết quả và số mục đổi. Không lưu nội dung lịch hay payload trong audit. Gửi lại đúng phiên bản và nội dung trả kết quả không đổi. Phiên bản cũ hoặc cùng phiên bản khác nội dung trả 409.
- Lịch không được dialect hỗ trợ, gồm múi giờ không có trong gói dữ liệu đi kèm, trả 422 với mã riêng `observation_schedule_unsupported`. Trả lỗi cả bản chụp và giữ dữ liệu đã xác nhận gần nhất. Không biến lỗi phân tích thành mục bị xóa. Bộ thu thập phải báo lỗi thay vì loại bỏ dòng không hỗ trợ trước khi gửi.
- Bản chụp phải có phiên bản từ 1 đến 9007199254740991. Trong kết quả đọc, phiên bản 0 biểu thị máy chưa có bản chụp. Phiên bản dương với danh sách rỗng biểu thị một bản chụp hoàn chỉnh đã xác nhận lịch trống.

Kiểm thử qua host phải chứng minh từ chối runner báo cáo thay runner khác trong cùng nhóm, từ chối nhóm khác, từ chối dữ liệu thừa và không đổi bản đã lưu khi audit hoặc phân tích lỗi. Kiểm tra đồng thời và gửi lại cùng phiên bản phải chạy trên PostgreSQL với role của plugin.
