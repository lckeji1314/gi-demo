# 文件上传安全检查与 PDF 净化项目调研

调研日期：2026-11-02（Asia/Shanghai）。依据项目官方 GitHub 仓库、作者文档及官方配置；未运行第三方项目，也未修改业务代码或部署配置。GitHub 插件接口在当前会话不可用，改用公开 GitHub 页面、原始文件、提交订阅及官方文档查询。

## 选型结论

对当前 Go 项目，优先完善现有 ClamAV 接入，再按业务需要补充 PDF 检查或文档净化：

- **通用上传检查**：扩展名白名单、文件内容类型校验和大小限制，加 ClamAV 恶意内容扫描。
- **PDF 风险检查**：PDFiD 做可疑特征初筛，pdf-parser 辅助进一步分析对象和流；业务系统需另外制定拒绝、隔离、人工复核等策略。
- **生成去除原有活动内容的 PDF 副本**：Dangerzone 在隔离环境中把文档逐页转成像素，再构造新 PDF，可选 OCR。适合接受文档转换的业务。
- **Office 文件**：oletools 检查宏、内嵌对象和 DDE 等风险。

以上工具覆盖不同环节。文件类型识别、杀毒扫描、可疑特征检测和内容重建不能互相替代。OWASP 官方上传指南同时建议类型校验、AV/沙箱以及适用时的 CDR；也明确文件魔数检查不能单独作为安全依据。[S1]

## 推荐项目

| 项目 | 能力与适用场景 | 边界与接入方式 | 一手来源 |
| --- | --- | --- | --- |
| Cisco-Talos/clamav | 通用恶意文件扫描；可解码、检查 PDF 内部内容，也支持 Office 和归档等格式 | 可使用 clamd 的 TCP/Unix socket、INSTREAM 协议，或命令行。需要维护签名库；没有命中不等于没有威胁；不负责把原文件净化为新文档 | [仓库](https://github.com/Cisco-Talos/clamav)、[扫描文档](https://docs.clamav.net/manual/Usage/Scanning.html)、[配置样例](https://github.com/Cisco-Talos/clamav/blob/main/etc/clamd.conf.sample) |
| freedomofpress/dangerzone | 文档净化/重建：将 PDF、Office 等文档转换成新的 PDF，去除原有脚本、内嵌文件及其他原始活动逻辑 | 有 CLI，适合封装成独立转换任务。不是检测原件是否恶意的工具；逐页图片化后可选 OCR，输出不保留原文档全部功能 | [仓库](https://github.com/freedomofpress/dangerzone)、[FAQ](https://docs.dangerzone.rocks/latest/faq/)、[CLI](https://docs.dangerzone.rocks/latest/reference/cli/dangerzone-cli/) |
| DidierStevens/DidierStevensSuite：PDFiD、pdf-parser | PDFiD 统计 JavaScript、自动动作、启动动作、附件、加密、对象流等相关标记；pdf-parser 用于分析对象、流和引用 | Python 工具，适合初筛与辅助分析。PDFiD 主要是字符串扫描，支持部分名称混淆识别，但不是完整 PDF 解析器；存在误报和漏报，不能只凭关键字为零就放行 | [仓库](https://github.com/DidierStevens/DidierStevensSuite)、[作者 PDF Tools 文档](https://blog.didierstevens.com/programs/pdf-tools/) |
| decalage2/oletools | 检测、提取和分析 Office VBA/XLM 宏、OLE 内嵌对象、DDE 链接，也覆盖 RTF 和 OOXML 等 | Python 工具/库；适合 Office 文档专项检查。检测结果仍需映射成业务策略；不是 PDF 净化器 | [仓库及工具说明](https://github.com/decalage2/oletools) |
| gabriel-vasile/mimetype | Go 文件内容 MIME/类型识别，可辅助发现扩展名与内容类型不匹配 | 纯 Go、无 C 绑定，可直接集成。类型识别不是病毒检测，也不能证明文档内部没有恶意内容；不要信任客户端自行声明的 Content-Type | [仓库及用法](https://github.com/gabriel-vasile/mimetype)、[OWASP 指南](https://cheatsheetseries.owasp.org/cheatsheets/File_Upload_Cheat_Sheet.html) |
| target/strelka | 基于容器的文件分析平台，支持文件提取、元数据收集、YARA 及多种格式扫描；PDF 模块可提取附件、图片、文本及 URL | Go/Python，适合多格式分析与威胁调查。官方明确它本身不是统一判定恶意的检测引擎；业务仍需制定放行规则，部署成本比单个扫描器高 | [仓库](https://github.com/target/strelka)、[PDF 扫描模块](https://github.com/target/strelka/blob/master/src/python/strelka/scanners/scan_pdf.py) |

## PDF 检查时的关键区别

### PDFiD 与 pdf-parser

作者文档列出 `/JS`、`/JavaScript`、`/AA`、`/OpenAction`、`/Launch`、`/Encrypt`、`/ObjStm`、`/RichMedia`、`/XFA` 等特征；PDFiD 源码也包含 `/EmbeddedFile`。命中特征表示需要进一步检查，不能直接等同于恶意。例如自动动作可以用于正常文档功能，标记也可能位于普通文本中。[S2][S3]

作者说明 PDFiD 不解析整个 PDF，增量更新可能影响计数，对象流也会影响可见的分析结果。pdf-parser 则进一步分析对象和流，不负责渲染 PDF。因此不能把简单搜索 `/JavaScript` 字符串、PDFiD 零计数或解析成功当作完整安全结论。[S2]

PDFiD 另有 `--disarm`，但所核实的 0.2.10 源码仅翻转若干 PDF 特征名的大小写，包括 `/JS`、`/JavaScript`、`/AA`、`/OpenAction`、`/JBIG2Decode`、`/RichMedia`、`/Launch`，不包含完整附件清理和文档重建，不能当作全面 CDR。[S3]

### Dangerzone

Dangerzone 官方 FAQ 明确：它不能判断原件是否恶意，而是生成经过重建的副本。它将页面变成像素数据再构造 PDF，可选 OCR；原来的脚本、内嵌文件、程序逻辑和链接等不随原始结构带入新文件。可见文字、二维码、可见水印及图像隐写不属于这种处理能保证消除的内容。[S4]

工程影响：重建输出无法保留原文件数字签名对原始字节的验证语义，交互表单及其他文档结构功能也不能按原样保留。涉及签署文件或需要保真编辑的业务，应先确认是否接受副本转换。此处是重建机制带来的工程判断，不是官方对所有格式的逐项保证。[S4]

官方提供 CLI，支持标准输入/标准输出及退出码，可用于封装独立转换 worker；这不代表仓库直接提供可用的文件上传安全网关。[S5]

## ClamAV 配置不能遗漏的部分

官方配置样例明确区分了以下行为：[S6]

- `ScanPDF` 控制 PDF 解码与额外处理；关闭后只扫描原始文件字节。
- `AlertEncrypted`、`AlertEncryptedArchive`、`AlertEncryptedDoc` 控制对无法正常检查的加密内容进行告警，默认未开启。加密文件不能自动当作“已完整扫描且安全”。
- `MaxFileSize`、`MaxScanSize`、`MaxRecursion` 等限制影响扫描覆盖范围；`AlertExceedsMax` 可将超限结果标记为 `Heuristics.Limits.Exceeded`，应用需区分扫描完成、发现威胁和扫描未完成。
- `StreamMaxLength` 应与应用允许的文件体积相配合；应用上传体积、扫描输入体积与解码后的扫描总量是不同限制。
- `freshclam` 维护官方签名库。clamd TCP 本身不提供认证或流量保护，应使用受控网络或本地 socket。[S7]

## 当前项目已有的接入点

仅对相关上传文件做了定向阅读，以下不是全项目安全审计结论：

- `chat_file_scan.go:90` 的 `inspectChatFileContent` 已包含 ZIP/Office 宏相关检查。
- `chat_file_scan.go:128` 在配置了 clamd 时调用病毒扫描；连接/扫描出错会拒绝本次文件。
- `chat_file_scan.go:227` 从 `CLAMD_ADDR` 读取地址，默认空字符串；未设置时跳过 ClamAV。没有读取部署环境或验证运行中的服务，不能据此断言线上扫描已开启。
- `chat_file_scan.go:253` 已直接实现 clamd `INSTREAM`，无需为了接入 ClamAV 再引入一个同功能客户端库。
- `handlers_chat_file.go:600` 在文件处理流程中调用内容检查。
- 在这条内容检查函数中未看到 PDF 专项对象/活动内容检查或 PDF 重建步骤；当前 PDF 的实际杀毒覆盖取决于是否启用及正确配置 ClamAV。

建议先确认已有 ClamAV 服务与配置，再补 PDF 的策略层。若要求保留原件，可做检测、隔离和拒绝；若允许转换副本，可评估 Dangerzone 独立任务，并只发布通过处理的输出。

## 维护状态与备选项目

维护信息是本次查询快照，不以星标数作为安全判断：

- ClamAV 主分支提交订阅显示 2026-10 仍有提交：[提交来源](https://github.com/Cisco-Talos/clamav/commits/main.atom)。
- mimetype 主分支提交订阅显示 2026-10 仍有提交：[提交来源](https://github.com/gabriel-vasile/mimetype/commits/master.atom)。
- oletools 主分支提交订阅显示 2026-01 仍有提交，README 记录 2025-05-22 的 0.60.3 版本：[提交来源](https://github.com/decalage2/oletools/commits/master.atom)、[README](https://github.com/decalage2/oletools)。
- Strelka 主分支提交订阅显示 2026-08 仍有提交：[提交来源](https://github.com/target/strelka/commits/master.atom)。
- Dangerzone 官方记录 2026-10-22 发布 0.11.1：[发布说明](https://dangerzone.rocks/news/2026-10-22-0.11.1/)。
- PDFiD 官方分发 0.2.10 的源码日期为 2025-03-05：[作者分发文件](https://didierstevens.com/files/software/pdfid_v0_2_10.zip)。该日期只说明所核实文件的版本信息，不保证它是未来查询时的最新版。
- [DocBleach](https://github.com/docbleach/DocBleach) 是与文档 CDR 对口的历史项目，但仓库页面明确显示于 2020-11-09 归档、只读，不建议作为新接入的首选依赖。
- 若以后需要完整分析平台，[Assemblyline](https://github.com/CybercentreCanada/assemblyline) 提供 REST API 与多服务分析架构，但对普通上传入口通常意味着更高部署和运维成本。这是结合架构规模作出的选型判断。
- 若以后是 Node.js 服务，[pompelmi](https://github.com/pompelmi/pompelmi) 是 ClamAV 包装库，支持本地 clamscan 和远程 clamd INSTREAM；它不是独立的新杀毒引擎，当前 Go 后端不需要为此引入 Node.js。

## 来源索引

- [S1：OWASP File Upload Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/File_Upload_Cheat_Sheet.html)
- [S2：Didier Stevens PDF Tools 作者说明](https://blog.didierstevens.com/programs/pdf-tools/)
- [S3：PDFiD 源码](https://github.com/DidierStevens/DidierStevensSuite/blob/master/pdfid.py)
- [S4：Dangerzone FAQ](https://docs.dangerzone.rocks/latest/faq/)
- [S5：Dangerzone CLI](https://docs.dangerzone.rocks/latest/reference/cli/dangerzone-cli/)
- [S6：ClamAV clamd.conf 官方样例](https://github.com/Cisco-Talos/clamav/blob/main/etc/clamd.conf.sample)
- [S7：ClamAV 扫描文档](https://docs.clamav.net/manual/Usage/Scanning.html)
