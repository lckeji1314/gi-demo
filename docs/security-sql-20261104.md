# Go 输入、SQL 与订单权限专项审计（2026-11-04）

审计对象：`E:/gi-demo-master/gi-demo-master1` 当前本地源码。结论只针对当前源码和本地隔离验证，不代表线上版本已验证。

## 结论

- 确认两组高危订单权限缺口：匿名商城操作缺少身份/商城边界，以及登录用户的批量/重设操作缺少订单归属校验。
- 确认工单创建也缺少订单归属校验；已存在的工单列表 JOIN 防护阻止了直接关联读取他人订单密码，但创建、上游提交和回复仍可跨订单归属。
- 在本次扫描并复核的 SQL 构造点，没有确认用户输入可改变 SQL 语法的注入漏洞。不能把该结论等同于“网站没有严重漏洞”。
- 未发现生产 Go 源码中的 shell 命令执行或 Go/JavaScript 通用代码求值器入口。API 模板执行器是受限占位符替换和 HTTP 调用，不是执行上传的 JavaScript。

## High：匿名请求可操作任意已知订单号，商城隔离缺失

置信度：100%（静态链路及本地隔离复现）。

实际路由在 `E:/gi-demo-master/gi-demo-master1/main.go:58`、`:59`：

| 入口 | 请求字段 | 危险操作 |
|---|---|---|
| `POST /api/shop/update-progress` | `id` | 查询任意订单，带站点货源凭据请求上游，再写回进度 |
| `POST /api/shop/fix` | `id` | 查询任意订单，触发补刷，增加补刷次数、改变订单状态 |

两条路由都没有 `AuthMiddleware`。处理器也没有调用相邻商城接口使用的 `validateDomainAndGetUID`，没有验证 `order.uid`、商城域名或客户凭证。

证据：

- `E:/gi-demo-master/gi-demo-master1/handler_shop.go:1067`：仅按 `oid` 查询订单；`:1112` 执行上游查询；`:1135` 开始更新订单。
- `E:/gi-demo-master/gi-demo-master1/handler_shop.go:1187`：仅按 `oid` 查询订单；`:1211` 在本地订单分支直接写补刷状态；`:1275` 是其他分支的上游补刷调用；`:1292` 写补刷状态。
- `E:/gi-demo-master/gi-demo-master1/order_status_apply.go:813`：`markOrderRefreshStarted` 按 `oid` 更新状态、补刷次数。

影响：取得订单号的未登录访问者可跨商城操作订单。补刷会调用可信站点身份的上游能力；数据库加密货源凭据不阻止应用合法解密后代攻击者调用。生产影响取决于商品上游的补刷语义及配额。

本地复现：用 `sqlmock` 返回 UID=3 的假订单，状态设为 `dockstatus=99`；不带登录上下文、Cookie 或 Bearer，并使用未绑定的 `Host=unbound-audit.invalid`，调用真实处理器仍更新假订单状态并返回成功。没有连接真实数据库或货源。

修复：商城接口先解析并验证商城归属，再以 `oid AND uid=商城所属UID` 查询；客户级操作还应校验服务器签发、绑定订单的查询/操作凭证。不要将知道 `oid` 当作授权。统一复用订单授权函数，授权成功后才读货源或调用上游。

## High：登录用户可查询并操作其他用户订单

置信度：100%（重设和导入路径隔离复现；其他同类路径静态追踪）。

`E:/gi-demo-master/gi-demo-master1/auth_service.go:343` 的通用中间件只验证 JWT 和账号启用状态，再注入用户 UID；它不校验请求里的订单归属。

| 实际入口 | 字段 | 缺陷位置 |
|---|---|---|
| `POST /api/order/list/resetCycle` | `oid`, `cycle` | `order_query.go:1187`，仅按 oid 查询；`:1237` 上游动作 |
| `POST /api/order/list/resetScore` | `oid`, `score` | `order_query.go:1286`，仅按 oid 查询；`:1336` 上游动作 |
| `POST /api/order/list/resetDuration` | `oid`, `duration` | `order_query.go:1385`，仅按 oid 查询；`:1435` 上游动作 |
| `POST /api/order/list/refresh` | `oid` | `order_status_apply.go:654`、`:669`，直接调用不带调用者身份的 `doRefreshOrder` |
| `POST /api/order/list/batch_refresh` | `oids[]` | `handler_batch_refresh.go:61`，只做数量/空值检查后入队；`:166` 调用 `doRefreshOrder` |
| `POST /api/order/list/batch_sync` | `oids[]` | `handler_batch_sync.go:387`、`:450`，按任意 oid 查询及入队，无 uid 过滤 |
| `POST /api/order/list/batchImportRefresh` | `mode`, `rows[][]` | `order_status_apply.go:1132`、`:1153`、`:1174`，全站匹配，无 uid 过滤；`:1214` 返回订单号 |

以上相对文件均位于 `E:/gi-demo-master/gi-demo-master1/`。对应路由集中于 `main.go:842` 至 `:850`，只使用通用登录中间件。

完整可达链：普通有效用户 → 导入补刷选择 `user_kcname` → 用已知账号和课程名匹配全站订单 → 响应返回他人 `oid`，同时排队补刷 → 将该订单号提交重设周期/分数/时长 → 后端读出该订单货源并使用站点凭据调用上游。无需知道雪花订单号的生成规则。

本地复现：

- 三种重设处理器的调用者上下文都设为 UID=2，模拟查询返回订单 UID=3；三次请求都成功把假上游订单号和假货源密钥发给本机 `httptest` 服务。
- 导入补刷使用假账号、假课程；模拟库返回其他用户的订单号。处理器把它原样回传并送入本地假队列。测试消费队列任务而不启动补刷 Worker。

修复：为读取/更新/补刷/导入匹配/异步排队统一建立 `loadAuthorizedOrder` 或等效权限层。普通用户查询必须带其 UID；管理员权限须从服务器可信角色读取。异步任务携带调用者/已授权资源范围，并防止授权之后混入额外订单。还应在后端核验商品是否允许修改周期/分数/时长。

## Medium：工单创建不核验订单归属，可代他人订单提交工单

置信度：95%（静态完整链路；未向上游提交真实工单）。

入口：`POST /api/order/list/feedback`，路由 `E:/gi-demo-master/gi-demo-master1/main.go:852`。处理器 `E:/gi-demo-master/gi-demo-master1/order_query.go:1457` 取得调用者 UID，但只用于新工单的 `uid`，没有核对原订单 UID。

- `:1481` 前后只检查下单时间和未回复工单。
- `:1502` 按任意 `oid` 取上游订单号/货源，不取或比对原订单 UID。
- `:1506` 把“调用者 UID + 他人订单号”写成新工单。
- `:1553` 可使用被引用订单的货源向上游提交内容；同步回复保存回该工单。

影响：知道他人订单号的普通用户可为他人订单向上游发消息、占用未回复工单名额、把后续人工或上游答复归到自己可读的工单。回复是否包含敏感内容依赖客服/上游实际行为，不宣称此入口本身必然泄漏密码。

已确认的限制：`E:/gi-demo-master/gi-demo-master1/handlers_other.go:912` 给非管理员的订单关联加了 `o.uid=t.uid`，因此不能用这条工单直接 JOIN 读取他人的账号密码；`handler_api.go:1725` 前后的对接 API 工单创建也已经校验订单 UID。该防护并没有修复网页工单创建入口。

修复：创建前加载并授权订单；订单不存在或归属不符即拒绝，并在任何时间检查、未回复工单检查、数据库插入和上游调用前完成授权。网页与对接 API 复用同一实现。

## Needs verification

### 付款人余额并发检查缺口（若数据库允许负数，影响高）

`E:/gi-demo-master/gi-demo-master1/handler_user.go:468` 在事务外读取并比较余额，`:477` 的事务内扣费却没有余额条件或行锁，随后给下级加钱。`transaction.go:11` 仅启动普通数据库事务，未实现该资源的串行锁。

同类：开户 `handler_user.go:256` / `:283` / `:290`；升级 `:695` / `:730` / `:738`；跨户充值 `:992` / `:1000`。升级处理器对目标用户加了快照比较，但付款人没有同等保护，给不同目标并发操作仍不受该比较限制。

例如付款人余额只够一笔，两笔同时通过事务外读取后，事务内的两个无条件减法都可执行。若 `money` 为允许负数的数值列且没有数据库约束，结果就是超额发放可消费余额；如果生产有拒绝负数的约束，则实际结果可能被数据库阻断。项目没有提供完整 `lc_study_user` 建表定义，本次没有连接生产核实列类型、CHECK 和 SQL mode，所以不宣称实际超额转账已复现。

修复：在同一事务中以 `UPDATE ... SET money=money-? WHERE uid=? AND money>=?` 扣总额，要求 `RowsAffected=1` 才给目标入账；或对付款人锁行并在锁内重新计算。应增加不同目标并发的余额不为负回归测试。

### 优优状态轮询缺少订单归属；真实下载影响待协议核验

`E:/gi-demo-master/gi-demo-master1/handler_youyou_paper.go:200`、`handler_youyou_dedup.go:271`、`handler_youyou_format.go:121`、`handler_youyou_ppt.go:317` 及共享 `handler_youyou_common.go:38` 都直接把 `taskId` 发给统一上游凭据，缺少本地 `uid`/订单授权，并把上游 JSON 整体回给调用者。下载处理器则有归属检查。

代码能确认越过本地订单范围查询状态；认证/文件专项随后用 9 个隔离用例验证了缺少 owner 查询和透传响应，并确认 PPT 大纲修改也存在同类授权缺口，已在总报告列为 H-04。是否可以由此下载他人论文/文档，仍需验证真实上游是否返回直接可用的下载链接、任务号可获取性以及下载链接权限。本次未访问真实上游，不把真实文件泄漏作为已证实事实。修复应在调用上游前按 `task_id + service_type + uid` 授权，并只返回前端必要字段。

## SQL、模板与误报排除

使用 Go AST 解析根目录全部 213 个生产 Go 文件，找到 1,073 处直接 `db` / `tx` SQL 调用，其中 238 处不是纯字符串字面量表达式，逐类复核其构造方式。数量不包括 prepared statement 的执行次数、其他包内 SDK 实现，也不代表 1,073 个独立 HTTP 接口。

| 类别 | 代表位置 | 审计结果 |
|---|---|---|
| 搜索/筛选/分页 | `order_query.go:58`、`handler_user.go:37`、`handler_recharge.go:1691`、各运动/论文列表 | 条件 SQL 固定，实际筛选值通过 `?` 绑定 |
| 动态可选字段 | `handler_class_quick_update.go:112`、`handler_interface.go:216`、`handler_sync_task.go:506` | 由代码固定字段片段组成，值参数化 |
| 客户端字段选择 | `handler_class.go:217`、`:242`；`handlers_cop_php.go:369`；`handlers_killer_php.go:325`；`handler_user_detail.go:57` | 字段白名单/固定映射，未确认字段名 SQL 注入 |
| 批量 IN | `crud_helper.go:88`、`handler_class.go:246`、`handler_pledge.go:1537`、批量订单 | 拼接的是问号列表，用户值单独绑定 |
| 拉单匹配列 | `handler_pull_order_sync_match.go:157`、`:228`、`:290` | 匹配及更新列白名单，值绑定，WHERE 限定货源 |
| 统计表/列 | `handler_statistics.go:60`、`:193` | 仅内部固定表列名，UID 是整数格式化 |
| 迁移 SQL | `handler_order_sync.go:345`、`handler_category.go:68`、`xingtu_schema.go` | 来自代码固定结构配置，不是请求原文 |
| API 模板 | `template_exec.go:124`、`:159`、`:241`；`order_template_exec.go:45` | 受限命名占位符和 JSON 路径解析，无 shell/eval；上游请求权限仍须单独审核 |

未使用“过滤单引号”或识别 `P1[...]` 字样作为安全结论；真正边界是参数化 SQL、按上下文的输出编码和资源授权。

## 覆盖与证据文件

- 全项目生产 Go 搜索：SQL 构造、DB 执行点、shell/eval/template、请求字段、HTTP 处理器及其授权调用。
- 重点逐段读：网课订单查询/创建/重设/补刷/批量同步、工单、公开商城、用户资金操作、动态字段更新、运动模块列表及对接搜索、论文任务状态和下载授权、模板解释器。
- [238 处动态 SQL 调用清单](security-sql-inventory-20261104.txt)。[609 个 Handler 定义清单](security-handler-inventory-20261104.csv)。这是源码覆盖清单，不能等同于所有业务分支已运行。
- [隔离验证源码](security-evidence-20261104/security_audit_sql_evidence_test.go.txt)。[验证结果摘要](security-evidence-20261104/validation-summary.md)。测试以 `.go.txt` 归档，避免让“漏洞行为成功”成为以后产品回归要求。
- 没有修改产品代码，没有执行用户提供载荷，没有生产数据库/远程货源探测，没有真实工单或订单写入。
- 未覆盖线上部署产物、Nginx、运行中的 PHP 兼容站点、真实数据库结构、完整外部依赖漏洞数据库。前端 XSS、通用鉴权、文件/上传专项由其他审计分支覆盖。
