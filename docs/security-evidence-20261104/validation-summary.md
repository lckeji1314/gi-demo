# 2026-11-04 隔离验证记录

下表汇总本轮实际执行结果。数据全为虚构；没有连接生产数据库或真实上游。Go 使用 sqlmock、httptest、内存 HTTP 拦截器与 t.TempDir；浏览器请求全被测试拦截。这里是结果摘要，不伪装成保存的原始终端完整日志。

| 验证 | 结果 | 证据源码 |
|---|---|---|
| 三种重设操作：调用者与订单所有者不同 | 3 个子用例均证明动作仍执行 | security_audit_sql_evidence_test.go.txt |
| 导入补刷匹配他人订单并返回 ID/排队 | 通过缺陷复现断言 | security_audit_sql_evidence_test.go.txt |
| 匿名、未绑定商城域名执行补刷 | 通过缺陷复现断言 | security_audit_sql_evidence_test.go.txt |
| 匿名列举聊天图片及读取内容 | 通过缺陷复现断言 | security_auth_files_audit_test.go.txt |
| 优优任务状态缺 owner 查询 | 9 个子用例均到达模拟上游并回传假数据 | security_auth_files_audit_test.go.txt |
| PPT 大纲修改缺 owner 查询 | 修改请求到达内存拦截器 | security_auth_files_audit_test.go.txt |
| API dock 认证不查询 active | 仅凭有效假对接凭据、白名单 IP 即读假余额 | security_auth_files_audit_test.go.txt |
| S3 图片类型接收活动 MIME | 3 个类型离线签名成功；未上传/执行 | security_auth_files_audit_test.go.txt |
| 工单、货源、配置敏感路由拒绝匿名 | 5 个路由返回 401 | security_audit_root_probe_test.go.txt |
| 管理员中间件拒绝普通/相似名称角色 | 2 个角色返回 403 | security_audit_root_probe_test.go.txt |
| 路由注册盘点 | 591 条方法路径记录/566 个不同路径 | security_audit_root_probe_test.go.txt |
| 工单列表隔离、星途工单范围、其他文件接口认证 | 既有定向测试通过 | 工作区既有 *_test.go |
| HTML 清洗与聊天转义 | 60+6 用例通过，脚本标记执行次数为 0 | ../security-frontend-validation-20261104.json |
| 聊天结构化文本类型错误 | 实际函数抛出 TypeError | ../security-frontend-validation-20261104.json |

主审定向 Go 运行返回 `PASS; ok go-api 0.305s`，SQL 专项定向运行返回 `PASS; ok go-api 0.313s`。认证/文件专项按五个顶层验证函数分次运行并全部通过；完整测试断言与模拟输入在归档源码中。没有进行全套回归或生产渗透测试，也不需要为本次只生成报告而构建生产包。

## 复核方法

在隔离副本中将需要的 `.go.txt` 复制为项目根目录对应 `_test.go`，运行指定测试。不要同时连接生产数据库或启动生产服务；这些测试本身已经用替身隔离依赖。复核后移除临时测试文件，避免把漏洞行为作为长期正确性契约。修复实现后，应将断言反转为拒绝跨所有者访问、拒绝活动上传、关闭目录列表等。

- SQL/订单：`go test . -run '^TestAudit20261104' -count=1 -v`
- 认证/文件：定向运行归档中的五个 `TestSecurityAudit...` 函数。
- 边界/清单：定向运行 `TestSecurityAuditRouteInventory`、`TestSecurityAuditSensitiveRoutesRejectAnonymous`、`TestSecurityAuditAdminBoundaryRejectsSimilarRole`。
- 既有测试：`TestTicketListOrderDetailsAndAccessScope`、`TestXingtuTicketListsRequireOrderScope`、`TestXingtuTicketDetailsRejectDifferentOrder`、`TestOtherFileRoutesStillRequireAuthentication`。
- 前端：`node .codex/tmp/security-frontend-20261104.mjs`；需要本机已安装的 Chrome 和项目依赖，详见前端专项报告。脚本会重建前端清单和验证 JSON。

本轮新生成物仅为审计报告、清单、验证脚本与归档证据；没有产品代码修复或部署。
