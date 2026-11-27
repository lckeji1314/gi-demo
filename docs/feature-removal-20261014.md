# 功能删除清单（2026-10-14）

本次修改范围：`E:/gi-demo-master/gi-demo-master1` 的实际前后端源码。

共删除 **34 个文件**（8 个 Go 文件、19 个 Vue 文件、5 个 TypeScript 文件、1 个 SVG、1 个导入脚本），修改 **17 个共享文件**，移除 **39 个 HTTP 接口入口**。不计函数清单文件，源码净减少 **9575 行**。

## 按功能说明

| 功能 | 删除内容 | 移除接口数 |
| --- | --- | ---: |
| 黑鲨运动 | 订单页面、下单弹窗、工具箱、前端 API、订单处理器、上游适配器、订单同步与退款调度器；共享运动配置中的公告、普通价格、人脸价格、密价字段和加载/校验/保存逻辑 | 6 |
| 摆摊打卡 | 订单页面、下单/编辑、加天数、补签、日志、相册弹窗；系统配置页面和 API；订单及配置处理器、上游适配器、专用缓存、学校配置导入脚本 | 16 |
| 强国打卡（图图） | 订单页面、下单、验证码、密码修改、续费、推送、截图、退款；系统配置页面和 API；订单处理器、上游适配器、同步调度器、配置预热、菜单图标 | 17 |
| 小米运动 | 主源码中没有独立的业务模块；删除货源平台“小米”选项和 API 文档中的“小米运动”示例 | 0 |

同时移除：相关 Go 数据结构、调度器启动与停止调用、后台定时任务定义、前后端任务日志映射、9 个旧业务日志筛选选项、用户协议中的强国业务描述；清理生成的函数清单中的 140 条旧记录。

共享运动配置接口只接受当前仍存在配置页面的平台，并过滤数据库及旧缓存中的其他平台配置，避免已移除的配置通过共享入口返回或保存。

## 完整文件删除列表

- `extract_schools.cjs`
- `handler_baitan.go`
- `handler_heisha.go`
- `handler_heisha_sync_scheduler.go`
- `handler_tutu_sync.go`
- `handlers_tutu.go`
- `src/apis/campus-sports/heisha/index.ts`
- `src/apis/qg_dk_order/btdk/index.ts`
- `src/apis/qg_dk_order/ttqg/index.ts`
- `src/apis/system/baitan.ts`
- `src/apis/system/tutu-qiangguo.ts`
- `src/icons/icon-menu-qiangguo.svg`
- `src/views/campus-sports/heisha-sports/components/HeishaAddOrderModal.vue`
- `src/views/campus-sports/heisha-sports/components/HeishaToolsDrawer.vue`
- `src/views/campus-sports/heisha-sports/index.vue`
- `src/views/qg_dk/btdk_order/components/BtdkAddDaysModal.vue`
- `src/views/qg_dk/btdk_order/components/BtdkGalleryModal.vue`
- `src/views/qg_dk/btdk_order/components/BtdkLogModal.vue`
- `src/views/qg_dk/btdk_order/components/BtdkOrderModal.vue`
- `src/views/qg_dk/btdk_order/components/BtdkReplaPlanModal.vue`
- `src/views/qg_dk/btdk_order/index.vue`
- `src/views/qg_dk/ttqg_order/components/TtAddOrderModal.vue`
- `src/views/qg_dk/ttqg_order/components/TtCodeModal.vue`
- `src/views/qg_dk/ttqg_order/components/TtPasswordModal.vue`
- `src/views/qg_dk/ttqg_order/components/TtPushModal.vue`
- `src/views/qg_dk/ttqg_order/components/TtRenewModal.vue`
- `src/views/qg_dk/ttqg_order/components/TtScreenshotModal.vue`
- `src/views/qg_dk/ttqg_order/components/TtToolsDrawer.vue`
- `src/views/qg_dk/ttqg_order/index.vue`
- `src/views/system/baitan/index.vue`
- `src/views/system/tutu-qiangguo/index.vue`
- `upstream_baitan_adapter.go`
- `upstream_heisha_adapter.go`
- `upstream_tutu_adapter.go`

## 共享文件修改列表

- `user_info_utils.go`
- `upstream_adapter_helpers.go`
- `main.go`
- `models.go`
- `cache_warmer.go`
- `handler_sync_task.go`
- `sync_scheduler.go`
- `src/apis/system/syncTask.ts`
- `redis_cache.go`
- `src/views/system/sports-config/index.vue`
- `src/views/system/interface/AddDeptModal.vue`
- `src/views/extras/api-doc/index.vue`
- `src/components/dialog/UserAgreement/index.vue`
- `handlers_auth.go`
- `code-audit-function-inventory.json`
- `functions.txt`
- `src/views/extras/logs/index.vue`

## 保留的通用函数与其他功能

- `getUserMoneyDecimal` 从已删除的 `handlers_tutu.go` 移到 `user_info_utils.go`，继续供用户认证、其他运动模块和其他业务查询余额。
- `upstreamPayloadString` 从已删除的 `upstream_heisha_adapter.go` 移到 `upstream_adapter_helpers.go`，继续供雷电、闪电等上游请求使用。
- `src/views/qg_dk/cop_dk/` 是实习打卡，保留其全部 17 个文件；已逐文件核对与修改前完全一致。
- 项目已有的 `filterMenuViews` 会过滤缺失页面及因此变空的目录，无需额外硬编码旧业务菜单。

## 验证

- `go test ./...`：通过。
- 修改文件的 ESLint：通过；日志页使用 `--no-ignore` 显式检查，另修正其已有的未用类型导入、导入顺序、宏位置及末尾逗号问题。
- Vite 生产构建：通过（3616 个模块，2 分 7 秒）；构建产物中未发现已移除业务的引用。最终日志页的额外修正仅涉及格式、宏位置和未用类型导入，不改变运行逻辑。
- `vue-tsc --noEmit`：有 3 处已有的星途日期字段类型错误；已对删除前源码副本运行同一检查，确认是完全相同的错误：
  - `src/views/campus-sports/xingtu-sports/components/batch-order-modal.vue:16`
  - `src/views/campus-sports/xingtu-sports/components/edit-modal.vue:53`
  - `src/views/campus-sports/xingtu-sports/components/order-modal.vue:27`
- 使用包含被 Git 忽略文件的扫描方式检查主源码，相关业务标识已无匹配。

## 范围与数据

没有连接或修改数据库，已有订单、余额、配置记录及数据库菜单记录仍保留。删除的是源码与功能入口。

`Mall-Frontend/src` 与 `Mall-Frontend/public` 中未发现这些功能代码。工作区已有的历史备份、`.codex` 审计和临时文件、历史构建产物、依赖包不属于本次主源码删除范围，未批量改写。设备识别依赖中的 Xiaomi 品牌匹配用于登录设备展示，与小米运动业务无关。

修改前文件的临时恢复备份：`C:/Users/LeChuangbb/AppData/Local/Temp/codex-feature-removal-20261014-rd6z5y79`。

最终构建及日志：`E:/gi-demo-master/feature-removal-validation/`。
