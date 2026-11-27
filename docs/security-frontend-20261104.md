# 前端安全审计（2026-11-04）

## 结论

本次在当前源码中没有确认“工单文本进入管理员页面后执行 JavaScript，再读取货源”的 XSS 链。工单正文/回复采用 Vue 文本插值；12 处 `v-html` 均有明确转义或清洗。对实际清洗器和聊天渲染器进行了完全断网隔离的 Chrome 测试：60 个 HTML 清洗用例、6 个聊天转义用例未留下脚本标签、事件属性或危险 URL，执行标记始终为 0。

发现 1 项高风险敏感信息外发和 1 项中风险聊天渲染拒绝服务。以上结论仅涉及本地源码及隔离渲染，不能替代线上部署、历史数据、旧 PHP 页面和反向代理的核对。

## 已确认问题

### F-01 / High：绑定 2FA 时把长期 TOTP 密钥发送给第三方二维码网站

- 位置：[Setup2FAModal.vue:20](E:/gi-demo-master/gi-demo-master1/src/views/profile/user/components/Setup2FAModal.vue:20)。
- 来源：[handlers_auth.go:521](E:/gi-demo-master/gi-demo-master1/handlers_auth.go:521) 构造包含账号、站名及 `secret` 的完整 `otpauth://` URI，[handlers_auth.go:543](E:/gi-demo-master/gi-demo-master1/handlers_auth.go:543) 以 `qrCodeUrl` 返回前端。
- 可达链：用户打开个人中心的绑定双重验证弹窗 → `init2FA()` → `setupData = res.data` → `<img>` 请求 `https://api.qrserver.com/v1/create-qr-code/?...&data=<完整 otpauth URI>`。`encodeURIComponent` 只是 URL 编码，不是加密。
- 影响：第三方服务及其可访问请求日志的一方得到实际 TOTP 种子；用户完成验证后，同一个种子在 [handlers_auth.go:643](E:/gi-demo-master/gi-demo-master1/handlers_auth.go:643) 保存为 `google2fa_secret`，能用于后续所有动态码。页面标示的 10 分钟只是初始化有效期，不是绑定后密钥寿命。已知密码的攻击者若同时取得此服务泄露的种子，可绕过第二因素；不应把此问题表述成“仅凭种子直接登录”。
- 修复：用站内前端二维码库离线绘制 canvas/SVG，或后端本地生成图片；不要让包含 TOTP 种子的 URL 离开本站。修复后，对通过该页面绑定、可能暴露的种子重新绑定，并核查第三方请求与本地日志保留情况。
- 置信度：100%；完整源码数据流。没有向第三方发送实际或测试密钥。

### F-02 / Medium：一条特殊文本消息可使收件人的聊天渲染持续失败

- 位置：[ChatDrawer.vue:1014](E:/gi-demo-master/gi-demo-master1/src/layout/components/HeaderRightBar/ChatDrawer.vue:1014)、[ChatDrawer.vue:1019](E:/gi-demo-master/gi-demo-master1/src/layout/components/HeaderRightBar/ChatDrawer.vue:1019)。
- `renderMessageContent()` 尝试解析所有正文为 JSON，只检查 `d.text !== undefined` 就把其赋给 `text`，随后直接执行 `text.replace(...)`。普通文本 `{"text":{}}` 被当作结构化消息后，`text` 是对象，必然抛出 `TypeError: text.replace is not a function`。
- 可达链：[handlers_chat.go:733](E:/gi-demo-master/gi-demo-master1/handlers_chat.go:733) 对文本消息只检查正文非空及长度；[handlers_chat.go:915](E:/gi-demo-master/gi-demo-master1/handlers_chat.go:915) 保存字符串正文；[ChatDrawer.vue:99](E:/gi-demo-master/gi-demo-master1/src/layout/components/HeaderRightBar/ChatDrawer.vue:99) 等 5 处 HTML 出口调用该渲染器。聊天权限允许普通用户联系系统管理员 UID=1（[handlers_chat.go:645](E:/gi-demo-master/gi-demo-master1/handlers_chat.go:645)），因此不是仅能影响自身。
- 影响：收件人查看含该条消息的历史时，聊天组件渲染失败；重载后从持久化历史读到该消息会再次触发。未发现脚本执行、提权或拖库能力，不应归类为 XSS。
- 修复：按明确的消息类型解析结构化内容；仅当 `typeof d.text === 'string'` 时使用，否则保留原始文本或受控占位。统一 `getMessageText()` / `getImageUrl()` / 消息渲染器的解码逻辑，覆盖对象、数组、数字、null 等值。
- 验证：在隔离 Chrome 中运行直接从当前文件抽取的实际函数，`{"text":{}}` 稳定抛出上述错误；没有向真实会话发送消息。
- 置信度：100%（类型错误与来源可达）；没有启动生产后端或对真实用户实施可用性测试。

## 所有 HTML 渲染出口

| 位置 | 不可信来源 | 当前防护 | 结果 |
| --- | --- | --- | --- |
| `src/layout/components/HeaderRightBar/ChatDrawer.vue:99,101,119,121,130` | 聊天正文、图片/文件附文 | `renderMessageContent()` 先转义 `&<>"'`，再插入固定换行及受限 Unicode 表情图片 | 未确认 XSS；F-02 类型错误 |
| `src/views/home/index.vue:59` | 公告正文 | `sanitizeHtml()` | 未确认 XSS |
| `src/views/order/course-submit/index.vue:62` | 商品说明 | `sanitizeHtml()` | 未确认 XSS |
| `src/views/order/match-submit/index.vue:61` | 商品说明 | `sanitizeHtml()` | 未确认 XSS |
| `src/views/order/no-course-submit/index.vue:42` | 商品说明 | `sanitizeHtml()` | 未确认 XSS |
| `src/views/campus-sports/components/SportsToolboxPanel.vue:9` | 体育上游公告 | 清洗后使用 DOM text 节点识别 `http(s)` 链接 | 未确认 XSS |
| `src/views/qg_dk/cop_dk/components/CopAnnouncement.vue:6` | COP 上游公告 | `sanitizeHtml(..., { allowPresentationStyles: true })` | 未确认 XSS |
| `src/views/paper-service/paper-zhiwen/components/OrderManageModule.vue:165` | 论文报告正文 | `sanitizeHtml()` | 未确认 XSS |

`src/utils/sanitizeHtml.ts` 使用惰性 template 解析、标签白名单、属性白名单和 URL 协议白名单；script、style、iframe、svg、math、form、template 等整段删除，事件属性删除。样式模式只保留限制过的展示样式，不保留 position、URL、expression、变量或 `!important`。隔离测试包含普通事件属性、大小写/实体/制表符混淆协议、SVG/MathML、嵌套模板、结构修复、DOM clobbering 字段和异常样式等。有限用例通过不等于形式化证明清洗器没有任何浏览器变种绕过。

## 工单与其他入口排查

- 通用工单：[TicketDetailModal.vue:88](E:/gi-demo-master/gi-demo-master1/src/views/extras/ticket/components/TicketDetailModal.vue:88) 正文、96 行回复均为 Vue 插值。标题、账号、密码、订单号同为文本或 Arco 普通文本单元格。
- 星途工单：[ticket-thread.vue:18](E:/gi-demo-master/gi-demo-master1/src/views/campus-sports/xingtu-sports/components/ticket-thread.vue:18) 使用 `{{ message.content }}`。
- 破界工单：[feedback-modal.vue:28](E:/gi-demo-master/gi-demo-master1/src/views/campus-sports/pojie-sports/components/feedback-modal.vue:28) 使用 `{{ message.content }}`。
- COP 反馈：[CopFeedbackModal.vue:130](E:/gi-demo-master/gi-demo-master1/src/views/qg_dk/cop_dk/components/CopFeedbackModal.vue:130)、[FeedbackModal.vue:127](E:/gi-demo-master/gi-demo-master1/src/views/qg_dk/cop_dk/components/FeedbackModal.vue:127) 把文本作为 `h()` 的文本 children，没有使用 innerHTML。
- 订单备注：[src/views/order/list/index.vue:448](E:/gi-demo-master/gi-demo-master1/src/views/order/list/index.vue:448) 等使用文本 children，不拼入 HTML。日志列表、商品名称、账号名、地址等使用 Vue 插值/普通表格渲染；本次没有发现另一个隐式 HTML 出口。
- `P1[...]` 在本地前端没有匹配的解码/执行逻辑。查到的 `atob` 位于 passkey ArrayBuffer 转换，不接受工单正文。
- `src/App.vue:65` 确实动态执行 `custom_js`，但它是显式管理员自定义脚本功能；写接口在 `main.go:86` 同时经过登录和 `adminAuthMiddleware`。未证明普通账号能写该配置，因此不单独报为 XSS。其权限应视同修改站点代码。
- 破界人脸链接渲染前在 `src/views/campus-sports/pojie-sports/index.vue:182` 起使用 `new URL` 并限制为 http/https；体育工具箱链接有相同协议校验。
- 毕设案例图片在 `src/apis/paper-service/youyou-graduation.ts:126` 起校验目标 origin 和精确站内代理路径，再附加访问令牌；没有把令牌直接发到上游案例 URL。
- 上传到存储桶的 `src/apis/file/direct-upload.ts:45` 使用普通 fetch 和 `credentials:'omit'`，没有通过全局带 token 的 HTTP 包装器。
- 导出 XLSX 使用字符串数组 `aoa_to_sheet`，没有把用户输入赋给 formula 字段；未报告为 CSV/Excel 公式注入。

## 交叉复核：公开图片与订单 ID

- [main.go:1347](E:/gi-demo-master/gi-demo-master1/main.go:1347) 的 `http.FileServer` 对 `/uploads/chat/` 没有身份或会话校验，[main.go:1377](E:/gi-demo-master/gi-demo-master1/main.go:1377) 只对 `/uploads/chatfile/` 分支作受控处理，其他路径直接在 [main.go:1391](E:/gi-demo-master/gi-demo-master1/main.go:1391) 返回文件。图片上传后 [handlers_chat_optimized.go:937](E:/gi-demo-master/gi-demo-master1/handlers_chat_optimized.go:937) 返回该公开路径，聊天页面 [ChatDrawer.vue:124](E:/gi-demo-master/gi-demo-master1/src/layout/components/HeaderRightBar/ChatDrawer.vue:124) 直接用它加载图片，`?thumb` 也走 [main.go:1384](E:/gi-demo-master/gi-demo-master1/main.go:1384) 的公开处理。匿名枚举/读取的服务端验证由鉴权/文件审计分工完成；前端没有再加一层访问保护。图片名称即使随机，也不等同于会话鉴权。
- 订单列表 [order_query.go:125](E:/gi-demo-master/gi-demo-master1/order_query.go:125) 对非管理员按当前 UID 限制，前端 [src/views/order/list/index.vue:27](E:/gi-demo-master/gi-demo-master1/src/views/order/list/index.vue:27) 允许按订单号过滤，列表响应 [src/views/order/list/index.vue:290](E:/gi-demo-master/gi-demo-master1/src/views/order/list/index.vue:290) 含 `oid`，多个操作调用 [src/apis/order/list.ts:94](E:/gi-demo-master/gi-demo-master1/src/apis/order/list.ts:94) 等只传 `oid`。服务端 `reset*` 等越权问题与 `user_kcname` 泄露其他 `oid` 的独立验证由后端审计分工负责；**列表显示当前账号自己的 ID，并不消除独立处理器的所有权校验责任**。本交叉复核没有借生产接口获取其他用户的 ID。
- 全部 `:src`、`:href`、iframe `:src`、`window.open`、动态脚本创建和 `srcdoc` 搜索再次核对：没有发现普通用户文本直接进入主站可执行脚本的另一条高置信度链。上游下载 URL 和支付 iframe 的剩余条件列在下方 Needs verification。

## Needs verification

1. [OrderManageModule.vue:240](E:/gi-demo-master/gi-demo-master1/src/views/paper-service/paper-zhiwen/components/OrderManageModule.vue:240) 将上游下载接口返回的 URL 直接交给 `window.open`，没有与人脸链接一样的 http/https 校验，也未传 `noopener,noreferrer`。后端 `processZhiwenResponse` 可原样转发 `data.url`。当前未证明普通站点账号可控制该字段，且不同浏览器对 `javascript:` 新窗口处理有差异，因此没有报告为已确认普通用户 XSS。应限制协议和允许的下载来源，或使用本站下载代理；如上游具有可被其他商户控制的下载链接，应进一步验证。
2. `GiIframe.vue` 默认同时包含 `allow-scripts allow-same-origin`。当前只有充值页使用，来源为支付配置和服务端构造的跳转 URL；没有证明普通用户可让它加载攻击者控制的同源 HTML。若同源存在可执行上传内容，需连同上传服务/反向代理一起核验，不能仅因这两个 sandbox token 就断言有漏洞。
3. 线上实际静态包、CSP、外部上游界面、旧版 PHP 工单页面、浏览器扩展/插件以及管理员手动复制执行行为不在当前本地前端源码中。原始 P1 载荷需要另一个执行入口，不能因为它是 Base64 就自行执行。

## Coverage

- 枚举和全量危险出口搜索：476 个 `.vue/.ts/.tsx/.js/.jsx/.html` 源码文件。
- 解析全部 280 个 Vue SFC 模板，其中 215 个在 `src/views`，包含页面和子组件；不是声称 215 个独立可导航页面。
- 提取 164 个含静态表单控件文件中的 1247 处控件声明（含文本、密码、下拉、上传、单选、开关等）。清单另外记录 21 处动态 `<component>` 声明及 237 处其它组件上的 `v-model` 绑定；它们可能是值、可见性或选择状态，不等价于 237 个独立输入。`GiForm`/`GiEditTable` 的表单项由运行时 `columns`、行数据和插槽生成，[SystemConfigForm.vue:58](E:/gi-demo-master/gi-demo-master1/src/views/system/config/SystemConfigForm.vue:58) 也按配置动态选组件。`v-for`、运行时 schema 和条件渲染未逐一展开为浏览器中的每个输入实例；清单中的 `inputs: []` 不能解读为文件没有动态输入。
- `src/views/extras/logs/index.vue` 被项目 `.gitignore` 的 `logs` 规则忽略，已额外通过文件树枚举与 `rg --no-ignore` 纳入。
- 除危险出口外，追踪了通用/星途/破界/COP 工单、订单备注/日志、聊天、商品说明、公告、个人中心 2FA、链接/iframe、动态脚本、下载及带令牌请求的来源和调用。
- 运行验证：Chrome `156.0.8078.80`，60 项清洗用例 + 6 项聊天用例 + 1 项畸形 JSON 类型验证；全部网络请求由隔离测试拦截，未连接站点、数据库、真实用户或第三方服务。
- 排除：node_modules 依赖实现的全面审计、构建产物 dist、回收/恢复副本、图片字体、运行时数据库、生产环境扫描；没有对每个后端业务权限在浏览器发真实请求。后端 SQL/鉴权/上传由其他审计分工覆盖。

完整机器可核对的控件和渲染出口清单：[security-frontend-input-inventory-20261104.json](E:/gi-demo-master/gi-demo-master1/docs/security-frontend-input-inventory-20261104.json)。

隔离验证结果：[security-frontend-validation-20261104.json](E:/gi-demo-master/gi-demo-master1/docs/security-frontend-validation-20261104.json)。

复核脚本位于 `.codex/tmp/security-frontend-20261104.mjs`，从当前源文件抽取函数并使用已安装的本机 Chrome。运行 `node .codex/tmp/security-frontend-20261104.mjs` 会重建上述 JSON，不修改产品代码。
