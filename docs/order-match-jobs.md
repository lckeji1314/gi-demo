# 匹配下单后台任务

`POST /api/order/match_create` 现在保存任务并立即返回任务摘要，正式订单在后台查课和匹配成功后创建。返回 `success: true` 代表任务已接收，订单成功数以任务进度的 `successCnt` 为准。前后端需要一起更新。

## 部署和运行

服务启动时自动创建四张任务表：`lc_study_match_job`、`lc_study_match_account`、`lc_study_match_item`、`lc_study_match_slot`，自动启动后台工作线程，不增加管理员频率或货源限流配置。原有 `lc_study_order` 表结构无需修改，新增订单明确写入 `remarks=''`。

固定 10 个数据库租约槽限制所有服务实例的匹配查课合计并发。此额度用于匹配下单队列；订单同步等其他已有模块仍执行各自的调度规则。多个任务按最近领取时间轮转。每个账号查课最多尝试 4 次，临时失败间隔约 2、5、10 秒并带随机抖动；重试等待期间释放名额。密码错误、账号不存在、成功返回空课程等明确业务结果直接保留失败明细。

任务资料按商品、学校、账号、密码分组，凭据使用项目现有 AES 密钥加密后保存，公开任务接口不返回密码。单任务支持 1 至 20000 条资料；保存时按批写入，结果按页读取。匹配时统一全角/半角字符、字母大小写和空白字符，保留课程编号及括号内专业；展示和入库仍使用原始名称。任务价格在提交时冻结，必须能被原订单表的 DECIMAL(10,4) 原样存储，超出范围或精度时拒绝提交。

每条正式订单的 INSERT、条件扣款、资金流水、明细成功状态和任务统计在同一数据库事务内提交。重投只处理 pending 明细，成功项不会重复扣费。余额不足暂停该任务，用户充值后可继续。进程退出后的未完成工作会在租约失效后重新参与调度（租约时长 120 秒），已保存的查课结果可以继续使用。

## 接口

- `POST /api/order/match_create`：`{cid,requestId,inputs:[{school,account,password,course}]}`。建议始终传入稳定的 requestId（最多 96 个可见 ASCII 字符）；同用户同标识、同内容返回原任务，不同内容返回 409。未传时生成标识，仅用于兼容旧调用方。
- `GET /api/order/match_jobs`：当前用户最近 20 个任务。
- `GET /api/order/match_jobs/{jobId}?page=1&pageSize=50`：`{job,results,total,page,pageSize}`，每页最多 100 条；加 `status=failed` 只查询失败明细，`total` 为筛选后的总条数，`job` 仍保留整批统计。
- `POST /api/order/match_jobs/{jobId}/retry`：终态任务只重置失败项；暂停任务恢复剩余待处理项。

任务状态：`queued`、`running`、`paused`、`completed`、`failed`。摘要含 `total`、`processed`、`successCnt`、`failedCnt`、`totalCost`、`message`。明细状态为 `pending`、`success`、`failed`，失败原因保存在 `msg`。所有任务读取及恢复均限定登录用户。

页面每约 2 秒查询当前任务；网络失败时自动退避重连，刷新或关闭页面不会取消后台任务。文件预览和结果均分页，避免导入几千条后渲染全部行。

## 验证

```text
go test . -run '^Test(MatchJob|MatchStore|PrepareMatchJob)' -count=1 -timeout=60s
node --test tests/matchJobs.test.mjs
node tests/match-jobs-ui-check.mjs
```

真实数据库集成测试默认跳过；仅对显式 `MATCH_JOB_INTEGRATION_DSN` 指向的隔离本机测试实例执行，验证 2001 条提交、全局并发、租约恢复、事务回滚、余额暂停恢复和仅失败项重试。该测试不会读取项目 `.env`。
