# 认证、文件与上游代理安全审计

日期：2026-11-04（Asia/Shanghai）。范围：当前工作区源码。没有请求生产站、读取真实业务数据库、上传对象或执行用户提供的载荷。下列验证全部使用虚构数据、sqlmock、内存 HTTP 拦截和临时目录；产品代码未修改。

## 确证发现

### AF-01 / High — 聊天图片目录可匿名枚举和下载

- 位置：`E:/gi-demo-master/gi-demo-master1/main.go:1120`、`main.go:1347`、`main.go:1391`；聊天图片写入目录定义在 `handlers_chat.go:29`。
- 证据：`/uploads/*` 没有认证中间件；`uploadsFileServer` 仅对插件、缩略图和聊天文件目录特殊处理，聊天图片目录最终交给默认 `http.FileServer`。默认文件服务器在没有索引文件时生成目录列表。
- 影响：匿名访问者可以取得聊天图片文件名并下载图片，不需要成为聊天参与者。图片若包含账号、订单截图、付款信息，就会被越权读取。使用本地上传或仍保留历史本地图片时成立；线上 Nginx 是否另外封禁该路径尚未检查。
- 修复：首先关闭所有上传目录列表。聊天图片与附件改为私有存储，通过校验聊天参与者的下载接口或短时签名地址提供；同时覆盖原图、缩略图、历史链接和 Nginx 直出路径。只随机化文件名不足以替代授权。
- 验证：`TestSecurityAuditUnauthenticatedChatImageListing` 在 `t.TempDir()` 创建虚构图片；匿名列表响应包含文件名，匿名文件请求返回虚构内容。测试通过。

### AF-02 / High — 优优任务状态读取和 PPT 大纲修改缺少对象归属校验

- 主要位置：`E:/gi-demo-master/gi-demo-master1/handler_youyou_common.go:38`、`handler_youyou_ppt.go:194`；共享上游身份使用点为 `handler_youyou.go:291`、`handler_youyou_ppt.go:64`。
- 其他受影响位置：`handler_youyou_paper.go:200`、`handler_youyou_dedup.go:271`、`handler_youyou_format.go:121`、`handler_youyou_ppt.go:317`、`handler_youyou_internship.go:137`。通用状态函数被润色和文献综述调用。
- 可达链：路由仅检查已登录（如 `main.go:441`、`main.go:454`、`main.go:461`、`main.go:482`、`main.go:496`、`main.go:506`、`main.go:514`、`main.go:516`）→ 接受客户端 taskId/task_id → 用服务器共享的优优凭证调用上游 → 将响应透传，或提交大纲修改。流程没有先查询当前用户是否拥有该任务。
- 影响：已登录用户在知道或取得其他人的上游任务 ID 后，可以跨用户查询论文、降重、润色、排版、文献综述、PPT、实习日志/周志/报告的状态响应，并尝试修改他人的 PPT 大纲。状态中上游返回的正文、大纲、文件路径或下载地址也会被透传。任务 ID 能否猜测、下载地址能否脱离上游会话直接使用依赖上游实现，未宣称已批量读取真实文档。
- 修复：给所有任务创建/上传阶段建立本地 uid 与上游任务 ID 的绑定，尤其是尚未收费落单的 PPT 草稿；每个读取、轮询、修改、生成和下载操作先检查归属及操作权限，再请求上游。对外返回状态字段白名单。管理员例外应走一致角色判断。
- 已排除：任务书、开题报告状态函数已有 owns 检查；毕业设计草稿有归属校验；通用下载函数也有订单 owner 检查。这些保护没有覆盖上述状态和大纲修改入口。
- 验证：`TestSecurityAuditYouyouStatusWithoutOwnerLookup` 的 9 个子用例全部通过；SQL 只允许货源查询，HTTP 在内存拦截，普通用户仍收到虚构的他人任务内容。`TestSecurityAuditPptOutlineWriteWithoutOwnerLookup` 通过：未发生任何 owner 查询，拦截器收到指定他人任务 ID 的大纲修改请求。没有真正请求上游。

### AF-03 / Medium — 封禁账号后第三方 API 对接仍可通过认证

- 位置：`E:/gi-demo-master/gi-demo-master1/middleware.go:167`、`middleware.go:312`；封禁后的失效处理在 `handler_user_detail.go:262`、`handler_user_detail.go:271`。
- 证据：Web JWT 中间件调用 `isUserActive`，API dock 中间件则只校验功能开关、对接 UID/Key 和 IP。其数据库查询不读取 active，也没有 active 条件。管理员设置 active=0 后吊销 refresh token，但不自动关闭对接密钥；修改 active 本身也不触发对接认证缓存失效。
- 影响：已封禁且仍持有有效对接凭证、符合 IP 白名单的账号可继续调用对接接口。最小证据是余额读取；其他对接业务的范围还受各自业务检查约束。此问题不会让没有密钥的陌生人直接变成管理员。
- 修复：API 鉴权统一检查账号存在且 active=1，封禁/删除时清除对接缓存并撤销凭证，避免仅依赖缓存中的旧状态。
- 验证：`TestSecurityAuditDockAuthenticationOmitsAccountStatus` 通过；仅模拟对接凭证查询与余额查询即可得到成功响应，流程完全不读取账号 active。封禁仍保留凭证的行为由封禁代码交叉核实。

### AF-04 / Medium，主站同源部署时可升为 High — S3 图片上传允许活动 HTML/SVG 内容

- 位置：`E:/gi-demo-master/gi-demo-master1/s3_upload.go:98`、`s3_upload.go:115`、`s3_upload.go:160`；完成确认在 `s3_upload.go:262` 和 `s3_upload.go:305`。
- 证据：gallery/avatar/chat 类型保留客户端扩展名，并通过 `uploadContentType` 接受客户端声明的 MIME 类型。可以签发 HTML 类型对象；这三种类型不设置强制下载 disposition。完成确认只检查对象归属、存在和大小，不下载解码验证图片。与本地上传调用 `ProcessImageEx` 的行为不同。
- 影响：启用 S3 时，普通登录用户能把活动内容放在网站认可的公开存储域名。若该公开地址和主站同源且以活动内容响应，诱导管理员打开即可形成同源脚本执行风险；若是隔离的存储域名，不能据此声称能读取主站令牌或货源接口。当前没有读取线上 S3/反向代理配置，因此主站 XSS 结论保持条件性。
- 修复：先写隔离/私有暂存区，服务器确认文件实际格式并重新编码后发布到正式图片目录；图片类型采用严格允许列表，拒绝 SVG/HTML 等活动格式。上传域名与主站使用独立源，未验证对象不得公开或被聊天引用。检查 S3/CDN 实际响应头。仅信任扩展名或声明 MIME 不够。
- 验证：`TestSecurityAuditS3ImageKindsAcceptActiveContent` 的 gallery/avatar/chat 子用例全部通过；使用虚构密钥进行离线预签名，确认活动 MIME 被接受且没有 attachment。没有上传、打开或执行任何活动内容。

## 需进一步核实

- `E:/gi-demo-master/gi-demo-master1/handler_zhiwen.go:2249` 的智文大纲状态代理也只用客户端 orderId 和共享上游凭证请求，没有本地归属检查；需要确认上游该 ID 的含义、敏感返回字段以及未落单草稿的归属模型，然后与 AF-02 一并修复。未验证线上越权响应。
- 反向代理是否直接提供 uploads、是否关闭目录列表、S3 是否与主站同源、对象默认 Content-Type/CSP/CORS、历史文件访问规则需要部署侧确认。
- 通用 HTTP 客户端默认允许重定向，货源、接口模板、推送及存储端点有外部请求能力；本轮未确认普通用户可控制任意请求目标的完整 SSRF 链，因此不把“使用 http.Client”本身作为 SSRF 漏洞。

## 覆盖与边界

- 已盘点 main 路由注册和独立运动平台路由注册的认证层；重点逐段检查 JWT、refresh token、API dock、管理员角色、会话管理、WebSocket 握手与 Origin、Passkey/找回密码相关认证边界。
- 文件范围包括本地图库/头像/聊天图片/聊天附件、S3 预签名和完成确认、对象 URL 归属、插件下载、缩略图路径以及优优/智文下载代理。
- 已搜索生产 Go 源码中的外部 HTTP 请求、文件读取/路径拼接/文件服务器入口，并追踪主要用户可控参数；未逐个执行全部业务路由，不代表每条复杂业务逻辑都已人工穷尽。
- 已看到的有效措施包括 JWT 固定 HS256、账号状态检查、refresh 轮换、WebSocket Origin 校验、部分下载归属校验、本地图片重新编码、聊天文件强制 attachment/nosniff/sandbox、文件路径字符限制和目录内约束；不能用这些措施推导全站无漏洞。
- 排除生成产物、依赖目录、备份/恢复目录、二进制和真实上传资料。未读取密钥明文、未检查生产日志或数据库实际状态。

## 验证记录

证据已归档为 [security_auth_files_audit_test.go.txt](security-evidence-20261104/security_auth_files_audit_test.go.txt)，在并行测试全部结束后移出根目录。共 5 个顶层验证用例，含 9 个状态读取子用例和 3 个 S3 类型子用例，定向运行均通过。结果见 [验证摘要](security-evidence-20261104/validation-summary.md)。

这些是证明当前缺陷存在的 characterization checks，**通过不表示漏洞已修复**。修复时应改写为断言拒绝越权/活动内容的回归测试；不应永久把“不安全行为继续成立”作为通过标准。没有修改产品代码，也没有部署。
