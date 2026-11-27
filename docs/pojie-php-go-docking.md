# Go 文件变更说明

本次已修改工作区 `E:\gi-demo-master\gi-demo-master1`，并将更新文件复制到本包 `Go后端更新/`。共新增 3 个 Go 文件、更新 5 个 Go 文件，未删除 Go 文件。

| 类型 | 文件 | 具体内容 |
| --- | --- | --- |
| 新增 | handlers_pojie_php.go | 注册 PHP 兼容入口；解析 JSON/表单；复用 UID/KEY、接口开关、IP 白名单并检查账号状态；适配项目、报价、查询、学校、下单、订单列表/详情/同步/退款、日志、人脸链接；按账户限制访问，转换本地订单编号，保持幂等请求和未知结果待确认。 |
| 新增 | handlers_pojie_php_tickets.go | 适配工单提交、列表、详情和回复；保留本地工单映射、固定请求编号，图片以链接文本转交；校验工单及关联订单归属。 |
| 新增 | handlers_pojie_php_test.go | 覆盖鉴权、禁用账户、跨用户访问、重复请求、回执、退款确认、搜索参数绑定以及真实 PHP 客户端到本地 Go 模拟服务的 HTTP 契约。 |
| 更新 | main.go | 在现有 /api/v1 分组新增 `sub.Route("/pojie", registerPojieDockEndpoints)`。 |
| 更新 | pojie_client.go | 接受统一 success/code=200/message 返回与旧 code/msg；message 优先；HTTP 4xx 明确失败和超时/冲突/待确认分别处理；识别 Go /api/v1 与套娃完整路径。普通原站根地址仍沿用原协议。 |
| 更新 | pojie_client_test.go | 增补地址规范化、标准返回、消息优先级、HTTP 错误和不确定回执测试。 |
| 更新 | pojie_refund.go | 套娃退款优先采用 amount（原始计价单位），兼容旧 money；丢失退款回执恢复优先 refund_basis，防止 PHP 上级修改费率后错误结算。 |
| 更新 | pojie_orders_test.go | 增补改费率后退款比例、原始金额优先、旧回执兼容及丢失回执恢复测试。 |

主入口：`POST /api/v1/pojie/upstream.php`；同协议别名：`POST /api/v1/pojie/api.php`。

本次没有新增、删除或改名 Go 数据表，继续使用现有 xl_study_pj_order / ticket / ticket_message。PHP 表迁移仅针对 PHP 站点，不能将 PHP 安装SQL导入 Go 数据库。

部署：以上文件基于当前工作区的破界、杀手、雷电、星途等已有服务；它们不是独立 Go 项目。覆盖到同版本 Go 工程后执行 `go build -buildvcs=false`，部署编译产物并重启服务。若目标 main.go 与此工作区不同，应将上表的一行路由注册合并到既有 `/api/v1` 分组，保留目标工程其余路由。

已完成本地验证：

- `go test ./... -run "^TestPojie" -count=1` 通过；设置 PHP_BINARY 和 POJIE_PHP_PACKAGE 后，PHP 7.4 → Go 本地 HTTP 契约也通过。
- `go build -buildvcs=false -o .codex/tmp/pojie-docking-validation.exe .` 通过。当前目录没有可用 Git 元数据，因此禁用 VCS 版本戳；未将验证用 exe 作为生产程序交付。
- 18 个 PHP 文件在 PHP 7.4 语法检查通过；3 个页面内联 JavaScript 解析通过。
- `开发验证/pojie_php_contract.php` 在 PHP 7.4.33、8.4.25 均通过 49/49 项离线检查，涵盖地址、响应、权限、金额精度、退款恢复、工单待确认映射。

所有付费流程使用模拟验证；未连接真实订单接口，未执行数据库迁移，未部署或重启线上 Go。Go 工单沿用已有服务限制：文字及图片链接合计最多 2000 字；PHP 页面上传图片仍保留。
