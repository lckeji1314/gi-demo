# Turnstile 配置与验证

在“系统配置 → 验证码配置”中选择 **Cloudflare Turnstile**。

- **Site Key**：已预填现有组件的公钥 `0x4AAAAAAFwOYa3w8zc1ZR9j`，也可以修改。
- **Secret Key**：从该组件的 Cloudflare 控制台复制到后台密钥输入框。保存后不回显；留空保存会保留已有密钥，填写新值则替换。
- **允许域名**：填写当前部署实际使用的前端主机名，逗号或换行分隔，例如 `example.com,www.example.com`。不含协议、端口、路径或通配符，每个子域名分别填写；Cloudflare 组件中也必须允许这些域名。生产部署不要添加 `localhost` 或 `127.0.0.1`。

三个必填项缺失时不能启用 Turnstile。设置保存到现有的 `lc_study_config` 键值表，无需新增数据库表。只有管理员能保存配置；公开验证码接口只返回验证类型和 Site Key，公开字典不会返回 Secret Key，管理员配置查询也只返回密钥是否已设置。

Cloudflare 组件请选择 **Managed（托管）模式**。Turnstile 模式下页面不显示单独的验证码框；用户填写表单后直接点击登录、注册或发送验证码，按钮进入处理中。正常用户自动验证并继续提交，只有 Cloudflare 要求交互时才显示验证弹窗。取消、超时或失败不会提交业务请求。无感通过仍须经 Go 后端 Siteverify 校验，不会跳过密码或 2FA。

对应配置键：`captcha_type=turnstile`、`turnstile_site_key`、`turnstile_secret_key`、`turnstile_hostnames`。

## 生效流程

密码登录、邀请码注册、找回密码发送验证码共用同一配置，场景分别是 `login`、`register`、`forgotPassword`。

1. 点击业务提交按钮后，前端从现有 `/api/user/puzzle-captcha/new` 获取当前类型和公钥，按需加载 Cloudflare 官方脚本，以 `execution: execute`、`appearance: interaction-only` 执行当前场景的验证；通过 `before-interactive-callback` 显示交互弹窗。
2. 取得 Cloudflare token 后，提交到 `/api/user/puzzle-captcha/verify`。Go 后端直接调用官方 Siteverify，要求成功、场景匹配和允许域名精确匹配。
3. 后端签发有效期 2 分钟的一次性业务票据，绑定场景及请求环境，仍由现有登录、注册、找回密码接口原子消费。Cloudflare token 只能兑换一次，票据也只能消费一次。
4. 前端在业务票据过期或父表单重置后恢复待验证状态；关闭、失败后重新打开时销毁旧组件并创建新的挑战。

Siteverify 请求设置 10 秒超时并禁止跟随重定向；失败时不放行，也不会自动降级到本地图形验证码。切换验证码类型后，旧类型挑战及不匹配的票据会被拒绝。密码校验、2FA、注册限制和找回密码发送限流继续由原有流程负责。

如需切回本地验证，在相同位置选择滑块、点选或旋转；原有图片资源仍由部署提供。

## 部署验收

- 前端浏览器和 Go 服务器均需能够访问 `challenges.cloudflare.com`。如果 Nginx 设置了 CSP，应按 Cloudflare 官方要求允许该域名的脚本、框架和连接。
- 分别完成三个入口的真实验证；重复提交同一个 Cloudflare token 应被拒绝，重复消费同一业务票据也应被拒绝。
- 验证域名、场景不匹配和过期 token 被拒绝；验证网络失败时显示重试提示。
- 验证手机浏览器、弹窗关闭后重开、提交失败后重试，以及后台再次保存不会清空 Secret Key。

本地安全逻辑测试：`go test ./... -run TestTurnstile -count=1`。这些测试模拟 Cloudflare 响应，不代表真实组件或线上网络已经验收。

参考：[Cloudflare 现有组件接入流程](https://developers.cloudflare.com/turnstile/spin/prompt.md)、[服务端 Siteverify](https://developers.cloudflare.com/turnstile/get-started/server-side-validation/)。
