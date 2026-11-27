# 智文、优优论文前端恢复记录（2026-10-15）

## 结果

已恢复删除前的 59 个完整前端源码文件：37 个 Vue 文件、21 个 TypeScript 文件、1 个 SCSS 文件。目标为 `E:/gi-demo-master/gi-demo-master1`。

恢复范围包含智文与优优页面、所有子组件、优优前端 API、模板编辑、毕业设计、轮询和日期工具，以及论文后台配置页面和两个配置 API 文件。

另外，在 `src/views/system/interface/AddDeptModal.vue` 补回“智文”货源选项。该共享文件修改前的副本保存在 `.codex/tmp/paper-recovery-20261015/before-restore/`。

## 删除原因及恢复来源

2026-09-22 17:52 的历史聊天中存在请求：“删掉所有的智文和优优论文的相关api对接的代码，不要这两个API对接功能了”。随后前端清理操作删除了这些文件。该次操作还加入了 `filterMenuViews`，因此菜单接口即使仍返回论文菜单，前端也会过滤不存在页面所对应的菜单。

2026-10-14 清理运动、打卡功能之前保存的源码副本中，论文模块已经为空，因而本次缺失早于该次清理。

完整源码从以下本地压缩历史中的 `FileChange` 删除记录提取；删除记录保留了每个原文件的完整 `content`：

`C:/Users/LeChuangbb/.codex/sessions/2026/09/22/rollout-2026-09-22T17-54-03-01a0c889-6a3e-7510-9eae-1f19a09b792c.jsonl.zst`

恢复的是原始源码，未从构建产物反编译。59 个恢复文件的 SHA-256 均与历史记录提取的副本一致。清单与哈希保存在 `.codex/tmp/paper-recovery-20261015/restoration-manifest.json`。

独立源码备份包：`.codex/tmp/paper-recovery-20261015/paper-frontend-originals-20260922.zip`。

## 后端

当前 18 个智文、优优 Go 文件均存在；`main.go` 中 `/paper`、`/youyou`、`/system/config/paper`、`/system/config/youyou` 路由仍注册。后端不需要重新恢复。

没有连接或修改数据库，也没有提交真实生成或付费任务。

## 验证

- 59 个原始文件的哈希核对：通过。
- 恢复模块的本地导入依赖检查：通过，无缺失文件。
- `vue-tsc --noEmit`：通过。
- 使用用户提供的真实菜单数据运行项目原有 `filterMenuViews`：通过，保留 `/paper/paper-zhiwen`、`/paper/paper-youyou`、`/system/paper-config` 三个菜单。
- `go test ./...`：通过。
- 共享文件 ESLint：通过。
- Vite 生产构建：通过。产物位于 `.codex/tmp/paper-recovery-20261015/build/`。
- 未进行需要登录和上游凭据的真实业务下单验证。

## 原始文件恢复清单

- `src/apis/paper-service/youyou-dedup.ts`
- `src/apis/paper-service/youyou-format.ts`
- `src/apis/paper-service/youyou-graduation.ts`
- `src/apis/paper-service/youyou-internship-log.ts`
- `src/apis/paper-service/youyou-internship-report.ts`
- `src/apis/paper-service/youyou-internship-weekly.ts`
- `src/apis/paper-service/youyou-list.ts`
- `src/apis/paper-service/youyou-literature.ts`
- `src/apis/paper-service/youyou-paper.ts`
- `src/apis/paper-service/youyou-ppt.ts`
- `src/apis/paper-service/youyou-proposal.ts`
- `src/apis/paper-service/youyou-taskbook.ts`
- `src/apis/paper-service/youyou-template.ts`
- `src/apis/paper-service/youyou.ts`
- `src/apis/system/paper-config.ts`
- `src/apis/system/youyou-config.ts`
- `src/views/paper-service/paper-youyou/components/DedupModule.vue`
- `src/views/paper-service/paper-youyou/components/FormatModule.vue`
- `src/views/paper-service/paper-youyou/components/GraduationProjectModule.vue`
- `src/views/paper-service/paper-youyou/components/InternshipLogModule.vue`
- `src/views/paper-service/paper-youyou/components/InternshipReportModule.vue`
- `src/views/paper-service/paper-youyou/components/InternshipWeeklyModule.vue`
- `src/views/paper-service/paper-youyou/components/LiteratureModule.vue`
- `src/views/paper-service/paper-youyou/components/OrderListModule.vue`
- `src/views/paper-service/paper-youyou/components/PaperGenModule.vue`
- `src/views/paper-service/paper-youyou/components/PptModule.vue`
- `src/views/paper-service/paper-youyou/components/ProposalModule.vue`
- `src/views/paper-service/paper-youyou/components/TaskbookModule.vue`
- `src/views/paper-service/paper-youyou/components/common/format.ts`
- `src/views/paper-service/paper-youyou/components/common/usePollTask.ts`
- `src/views/paper-service/paper-youyou/components/common/youyouMajors.ts`
- `src/views/paper-service/paper-youyou/components/graduation/GraduationCaseDialog.vue`
- `src/views/paper-service/paper-youyou/components/graduation/GraduationFileTree.vue`
- `src/views/paper-service/paper-youyou/components/graduation/GraduationHistory.vue`
- `src/views/paper-service/paper-youyou/components/template/AbstractSection.vue`
- `src/views/paper-service/paper-youyou/components/template/AcknowledgementSection.vue`
- `src/views/paper-service/paper-youyou/components/template/HeaderFooterSection.vue`
- `src/views/paper-service/paper-youyou/components/template/ReferencesSection.vue`
- `src/views/paper-service/paper-youyou/components/template/TableFigureSection.vue`
- `src/views/paper-service/paper-youyou/components/template/TemplateEditorDialog.vue`
- `src/views/paper-service/paper-youyou/components/template/TemplatePickerDialog.vue`
- `src/views/paper-service/paper-youyou/components/template/TocSection.vue`
- `src/views/paper-service/paper-youyou/components/template/fields/FieldSelect.vue`
- `src/views/paper-service/paper-youyou/components/template/fields/IndentField.vue`
- `src/views/paper-service/paper-youyou/components/template/fields/LineHeightField.vue`
- `src/views/paper-service/paper-youyou/components/template/fields/SpaceField.vue`
- `src/views/paper-service/paper-youyou/components/template/fields/StyleButtons.vue`
- `src/views/paper-service/paper-youyou/components/template/section.scss`
- `src/views/paper-service/paper-youyou/components/template/templateConfig.ts`
- `src/views/paper-service/paper-youyou/index.vue`
- `src/views/paper-service/paper-zhiwen/components/DedupModule.vue`
- `src/views/paper-service/paper-zhiwen/components/GenerateTitleModal.vue`
- `src/views/paper-service/paper-zhiwen/components/OrderCreateModule.vue`
- `src/views/paper-service/paper-zhiwen/components/OrderManageModule.vue`
- `src/views/paper-service/paper-zhiwen/components/ParaEditModule.vue`
- `src/views/paper-service/paper-zhiwen/components/TemplateModal.vue`
- `src/views/paper-service/paper-zhiwen/index.vue`
- `src/views/paper-service/paper-zhiwen/textStream.ts`
- `src/views/system/paper-config/index.vue`
