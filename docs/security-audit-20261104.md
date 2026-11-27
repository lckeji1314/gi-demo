# 全站源码安全审计（2026-11-04）

**结论：当前代码存在严重安全问题。本轮确认 5 组高危问题、4 组中危问题；没有确认用户提供的 P1 工单载荷在当前 Vue/Go 版本中能执行，也没有确认可利用的 SQL 注入。** 已确认问题主要是缺少资源归属校验、匿名文件暴露和敏感密钥外发，不能仅靠过滤输入框或拦截某段 Base64 解决。

审计位置：`E:/gi-demo-master/gi-demo-master1`。本轮为全量源码盘点、危险数据流追踪及隔离验证，没有访问生产网站、真实数据库或真实上游，没有执行所提供的载荷，没有修改业务代码或部署。目录有 `.git` 但 Git 无法识别为有效仓库，因此本次以当前文件内容为基准，没有版本差异或历史审计。

## 已确认问题：按优先级排列

### H-01 高危：聊天图片可匿名枚举并下载

- 位置：[main.go:1347](E:/gi-demo-master/gi-demo-master1/main.go:1347)、[main.go:1391](E:/gi-demo-master/gi-demo-master1/main.go:1391)。公开挂载在 [main.go:1120](E:/gi-demo-master/gi-demo-master1/main.go:1120)。
- 数据流：匿名 `/uploads/chat/` 请求 → 没有图片目录的认证或目录列表拦截 → Go 默认文件服务器生成文件名列表 → 匿名下载具体图片。随机文件名在目录可枚举时没有保密作用。
- 影响：本地保存的聊天图片可能包含账户资料、订单、支付截图。无需恶意输入，也无需管理员点开工单。成立条件是有本地图片且该服务路径可从外部到达；Nginx 是否另行阻断未验证。
- 验证：临时目录中创建假图片，真实文件处理器对匿名目录和文件请求均返回 200，列表含假文件名，文件响应含假内容。
- 修复：关闭所有上传目录浏览；聊天图片、缩略图和附件采用参与者鉴权或短时签名下载。同步检查 Nginx/CDN 直接访问与历史文件规则。

### H-02 高危：匿名商城接口可操作其他商城或用户的订单

- 位置：[handler_shop.go:1067](E:/gi-demo-master/gi-demo-master1/handler_shop.go:1067)、[handler_shop.go:1187](E:/gi-demo-master/gi-demo-master1/handler_shop.go:1187)；公开路由 [main.go:58](E:/gi-demo-master/gi-demo-master1/main.go:58)。
- 入口：`POST /api/shop/update-progress` 和 `POST /api/shop/fix` 的 `id`。
- 数据流：任意访问者提供订单号 → 仅按 `oid` 查库 → 读取订单货源并调用上游，或直接修改订单补刷状态。没有商城域名归属、订单客户凭证或登录校验。
- 影响：知道订单号即可跨商城刷新进度、触发补刷和改变状态。不是“已取得整个数据库”，但属于实际业务越权。
- 验证：无登录信息、未绑定的假域名请求，模拟库返回其他用户订单，真实处理器仍更新该假订单并成功返回。
- 修复：查询必须绑定商城所属 UID；客户操作还要验证服务器签发、绑定订单的操作凭证。授权应发生在读货源和任何修改之前。

### H-03 高危：普通用户可查出并操作其他用户的网课订单

- 位置：[order_status_apply.go:1174](E:/gi-demo-master/gi-demo-master1/order_status_apply.go:1174)、[order_query.go:1187](E:/gi-demo-master/gi-demo-master1/order_query.go:1187)、[handler_batch_refresh.go:61](E:/gi-demo-master/gi-demo-master1/handler_batch_refresh.go:61)、[handler_batch_sync.go:387](E:/gi-demo-master/gi-demo-master1/handler_batch_sync.go:387)。
- 受影响：`/api/order/list/` 下的 `resetCycle`、`resetScore`、`resetDuration`、`refresh`、`batch_refresh`、`batch_sync`、`batchImportRefresh`。
- 数据流：有效普通账号 → 导入补刷按账号与课程名全站匹配，未限制 UID → 返回他人订单号并排队 → 重设接口按订单号查货源，未比对调用者与订单所有者 → 用站点凭据调用上游。登录验证不等于订单授权。
- 影响：他人订单的周期、成绩、时长或补刷流程可被改变；不需要从雪花算法猜订单号，导入匹配本身提供了获取路径，但仍需知道匹配的账号及课程。
- 验证：三个重设用例均以 UID=2 操作模拟 UID=3 订单，模拟上游收到动作；导入匹配返回其他用户订单号并进入本地假队列。
- 修复：统一订单授权函数；普通用户所有查询必须包含其 UID，管理员例外使用可信角色；批量每一项和异步队列入口都要校验，不只校验第一条或前端按钮。

### H-04 高危：优优任务状态与 PPT 大纲修改缺少归属校验

- 位置：[handler_youyou_common.go:38](E:/gi-demo-master/gi-demo-master1/handler_youyou_common.go:38)、[handler_youyou_ppt.go:194](E:/gi-demo-master/gi-demo-master1/handler_youyou_ppt.go:194)。独立状态处理器见专项报告。
- 受影响状态：论文、降重、润色、排版、文献综述、PPT、实习日志、实习周志、实习报告，共 9 类；还包括 `/api/youyou/ppt/update-outline`。
- 数据流：普通用户提交 `taskId/task_id` → 没有查询任务归属 → 携全站共享上游身份查询或修改 → 透传响应。部分下载接口虽然有归属检查，状态和修改接口仍可绕过这道业务边界。
- 影响：知道他人任务 ID 后，可跨用户获取上游状态响应，并向上游提交该任务的大纲修改。响应若含正文、大纲、文件路径或下载 URL，也会被透传；真实上游的字段、下载 URL 是否免认证、任务号可获取性尚未验证，不宣称已下载真实论文或批量导出文件。
- 验证：9 个状态处理器在完全没有 owner 查询的 mock 条件下返回模拟任务数据；PPT 修改请求也到达内存上游拦截器。
- 修复：从任务创建/上传草稿阶段开始保存 `uid + task_id + service_type` 绑定；所有状态、修改、生成、下载入口先授权；返回字段采用必要字段白名单。

### H-05 高危：2FA 绑定把长期动态码密钥发送给第三方

- 位置：[Setup2FAModal.vue:20](E:/gi-demo-master/gi-demo-master1/src/views/profile/user/components/Setup2FAModal.vue:20)、[handlers_auth.go:521](E:/gi-demo-master/gi-demo-master1/handlers_auth.go:521)、[handlers_auth.go:643](E:/gi-demo-master/gi-demo-master1/handlers_auth.go:643)。
- 数据流：后端创建含 `secret` 的 `otpauth://` URI → 前端把完整 URI 作为第三方二维码网站的 URL 参数 → 绑定后同一个 secret 成为长期 TOTP 种子。URL 编码不能保密。
- 影响：第三方服务及其可访问日志的一方得到生成动态码所需的种子。仍需其他登录条件才能接管账号，不能表述成仅凭种子直接登录；但第二因素不再只由本站与用户掌握。
- 验证：前后端完整源码数据流确认；没有发送任何真实或测试密钥给第三方。
- 修复：用本地二维码库或站内服务生成图片。修复后评估重新绑定经此页面配置的 2FA，避免旧种子持续暴露。

### M-01 中危：可为别人的订单创建自己可读的工单

- 位置：[order_query.go:1502](E:/gi-demo-master/gi-demo-master1/order_query.go:1502)、[order_query.go:1506](E:/gi-demo-master/gi-demo-master1/order_query.go:1506)。入口为 `/api/order/list/feedback`。
- 证据：取到登录 UID 后只用它填写工单所有者；读取原订单的货源和上游订单号时没有比对 UID。因此可占用别人订单的工单名额、代其提交上游反馈，并读取后来写入该工单的答复。
- 限制：[handlers_other.go:911](E:/gi-demo-master/gi-demo-master1/handlers_other.go:911) 已在非管理员列表关联订单时检查 `o.uid=t.uid`，所以不能宣称该入口直接泄漏他人订单密码。回复包含什么信息取决于客服或上游实际行为。
- 修复：在时间限制、未回复检查、创建、同步上游之前加载并授权订单；网页与对接 API 复用同一授权实现。

### M-02 中危：封禁账号仍可能继续使用 API 对接

- 位置：[middleware.go:167](E:/gi-demo-master/gi-demo-master1/middleware.go:167)、[middleware.go:312](E:/gi-demo-master/gi-demo-master1/middleware.go:312)。
- 证据：对接认证只查密钥及 IP，不查询 `active`；封禁处理也没有自动关闭对接密钥。它要求攻击者已有合法对接凭据且符合 IP 白名单，不是匿名认证绕过。
- 验证：mock 仅提供对接凭据与余额查询，流程完全不读取账号状态即可成功；封禁保留凭据由源码交叉确认。
- 修复：所有认证入口统一核验账号有效状态；封禁/删除时清除对接缓存并撤销对接凭据。

### M-03 中危：特定文本消息可持续破坏聊天渲染

- 位置：[ChatDrawer.vue:1014](E:/gi-demo-master/gi-demo-master1/src/layout/components/HeaderRightBar/ChatDrawer.vue:1014)、[ChatDrawer.vue:1019](E:/gi-demo-master/gi-demo-master1/src/layout/components/HeaderRightBar/ChatDrawer.vue:1019)。
- 证据：把文本尝试解析为 JSON 后，未经类型检查就将其中 `text` 交给字符串替换函数。普通聊天允许持久化这种文本，也允许用户联系管理员。
- 影响：若 `text` 是对象等非字符串，查看含该消息的历史会重复触发类型错误，影响会话界面；未发现脚本执行能力。
- 验证：实际渲染函数在隔离 Chrome 中稳定抛出 `TypeError`，未发送真实消息。
- 修复：仅接受明确消息格式；确认 `typeof text === 'string'` 后才渲染，否则保留原文或使用安全占位。

### M-04 中危：S3 图片直传接受活动内容；同源部署时风险可升为高危

- 位置：[s3_upload.go:115](E:/gi-demo-master/gi-demo-master1/s3_upload.go:115)、[s3_upload.go:160](E:/gi-demo-master/gi-demo-master1/s3_upload.go:160)。
- 证据：图库、头像、聊天图片直传信任客户端扩展名和 Content-Type，可为活动 HTML 类型签名；完成确认只检查存在、大小和对象归属，没有重新解码图片，也未强制附件下载。
- 影响：启用 S3 后，普通用户可在被网站认可的公开存储域放置活动文件。**只有公开存储与主站同源、以活动内容响应且被打开等条件满足时，才可推导为主站脚本执行。** 本轮没有读取线上存储配置，不能把它当成已经成立的管理员 XSS/拖库链。
- 验证：三个类型均离线签名成功，无真实上传、访问或脚本执行。
- 修复：未验证文件只进隔离私有暂存区；服务器检查实际格式并重编码图片后发布；拒绝 HTML/SVG 等活动格式；使用独立存储源并校验实际响应头。

## 你提供的 P1 载荷实际在做什么

Base64 仅作为文本解码，得到 1,166 字符 JavaScript。行为为：读取旧 PHP 工单列表，找含 `P1[` 的工单，尝试读取三种货源管理路径，再将响应内容编码成 `R1 ...` 写回那条工单的回复。攻击者随后通过自己能看的回复获取数据；不一定需要把数据发到站外。

**它是用于已取得脚本执行机会后的数据读取/回传载荷，不是仅靠这串文本就能执行的 SQL 注入语句。** 当前提供的完整段落没有包含把 `P1[...]` 解码并执行的启动代码；不能据此推定它在任何输入框都会触发。

当前项目中原样链路没有确认成立的依据：

1. 通用工单正文/回复是 Vue 文本插值：[TicketDetailModal.vue:88](E:/gi-demo-master/gi-demo-master1/src/views/extras/ticket/components/TicketDetailModal.vue:88)。星途、破界、COP 工单也未发现把正文直接当 HTML 或 JavaScript 执行。
2. 未发现 `P1` 解码执行入口；当前 Go 路由没有载荷所用的旧 PHP 工单/货源页面。线上是否并存旧 PHP 站点不在这些源码中。
3. 工单内容入库与搜索使用参数绑定；回复接口有管理员校验，普通用户列表有归属过滤。
4. [货源列表](E:/gi-demo-master/gi-demo-master1/handler_interface.go:108) 要求管理员权限，返回的 URL、账号、密码为占位符。数据库加密本身不是 XSS 或越权防线，也不能据此保证管理员权限下所有接口都不会暴露秘密。
5. 网页工单内容目前限 5–300 字，原帖整段超出；这只限制该原样输入，不能作为脚本注入防护，短载荷或其他入口仍必须依赖编码、清洗和权限。

因此，针对这个例子应保留文本转义、富文本清洗与后台授权，同时修复以上已确认漏洞；仅封禁 `P1[`、Base64 或单引号无法覆盖同类攻击。

## 需进一步核实的高影响问题

- **余额并发竞争**：[handler_user.go:468](E:/gi-demo-master/gi-demo-master1/handler_user.go:468) 在事务外检查余额，事务内扣款没有 `money>=金额` 条件；开户、升级、跨户充值有同类路径。若数据库允许负余额，并发可超额发放资金。本地缺完整建表约束，未连接数据库核实；详见 SQL 专项。应使用条件扣款且检查受影响行数，或锁付款人行并在事务内重算。
- **智文大纲状态的对象授权**：[handler_zhiwen.go:2249](E:/gi-demo-master/gi-demo-master1/handler_zhiwen.go:2249) 缺本地归属查询；还需核实上游 ID 和草稿归属、实际响应字段。
- **部署边界**：线上静态包是否与源码一致、是否并存旧 PHP、Nginx 的目录规则、S3 是否主站同源、CSP 和历史恶意内容均未实测。没有确认生产已经被攻破，也没有进行日志取证或历史数据排查。
- **上游链接/SSRF**：部分下载 URL、iframe 和通用 HTTP 重定向需结合上游控制权验证；未确认普通用户可控目标的完整高危链，不把危险 API 的存在本身当作漏洞。

## 覆盖、验证与交付

| 范围 | 实际完成 | 不能据此推导 |
|---|---|---|
| 前端 | 476 个源文件危险出口检索；280 个 Vue 模板解析，其中 views 下 215 个（含 54 个 index 模板和子组件）；全部 12 个 v-html 追踪 | 215/280 个独立线上可导航页面 |
| 输入 | 164 个模板里的 1,247 处静态表单控件声明，另记 21 处动态组件和 237 处未展开模型绑定 | 所有数据库驱动字段、v-for 运行实例、权限组合都已逐一操作 |
| 后端 | 213 个生产 Go 文件、约 89,185 行；609 个 Handler 定义盘点；实际注册 566 条路径/591 条方法路径记录（含通配方法展开） | 609 个独立路由或所有业务分支已执行 |
| SQL | Go AST 提取 1,073 处直接 db/tx 调用，复核 238 处非纯字符串构造；没有确认可利用 SQL 注入 | 整站无漏洞或外部依赖已审计 |
| 隔离运行 | Chrome 60 个清洗用例、6 个聊天转义用例及类型异常验证；Go mock 的越权/文件/认证与既有权限测试 | 生产数据库、真实客户订单、真实上游已验证 |

优先处理 H-01/H-02 的匿名入口，再统一订单和论文任务授权、停止 2FA 密钥外发；M-04 需要尽快核实同源部署条件。修复后应把证据测试改成“拒绝越权”的安全回归断言，再用隔离测试环境的管理员/普通用户/不同所有者身份复核。

- [逐模板覆盖表](security-page-coverage-20261104.md)
- [每处控件、绑定及行号清单](security-frontend-input-inventory-20261104.json)
- [后端路由清单](security-route-inventory-20261104.json) · [Handler 清单](security-handler-inventory-20261104.csv) · [动态 SQL 清单](security-sql-inventory-20261104.txt)
- [前端专项](security-frontend-20261104.md) · [SQL/订单专项](security-sql-20261104.md) · [认证/文件专项](security-auth-files-20261104.md)
- [验证记录与复核说明](security-evidence-20261104/validation-summary.md) · [浏览器测试结果](security-frontend-validation-20261104.json)

审计证据测试以 `.go.txt` 归档，不混入产品测试。它们通过意味着问题在受控条件下被证明，不意味着漏洞已经修复。本轮没有修改业务代码。
