package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ================================
// 聊天文件上传（文档 / 表格 / 压缩包 / 代码等）
// ================================
//
// 【威胁模型与核心防线】
// 需求允许上传 .html/.php/.svg/.js 这类"内容即代码"的文件。/uploads 由 http.FileServer
// 直接服务，若按扩展名推导出 text/html 并让浏览器渲染，上传 evil.html 就是本域下的
// 存储型 XSS —— 攻击者能读取同域 localStorage 里的 Access Token、以受害者身份发请求。
// 扩展名白名单挡不住这一点（.html 本身就在需求要求的名单里），真正的防线是服务方式：
//
//   1. 【主防线】所有聊天文件强制 Content-Disposition: attachment +
//      Content-Type: application/octet-stream，浏览器永远下载、绝不渲染或执行。
//      见 main.go 的 uploadsFileServer。这一条使"上传的文件能否在浏览器里跑起来"
//      与扩展名彻底解耦。
//   2. 【纵深】扩展名白名单：只放行明确列出的类型，天然排除 .exe/.dll/.bat/.msi 等。
//      用白名单而非黑名单 —— 黑名单存在双扩展名、大小写、尾部点/空格、Unicode 等
//      绕过手法，OWASP 明确建议白名单。
//   3. 【纵深】魔数校验：内容以 PE/ELF/Mach-O 开头的一律拒绝，无论扩展名伪装成什么。
//   4. 【纵深】落盘文件名完全由服务端生成，用户提供的原始名只作为数据存在消息 JSON 里，
//      永不参与路径拼接 —— 从根上杜绝路径穿越与 RTL 伪装扩展名落到磁盘上。
//   5. 附件实际存储在不被静态文件服务暴露的 ./private_uploads/chatfile，下载 URL
//      仍为 /uploads/chatfile/...，由下载 handler 统一设置下载响应头后公开读取。
//
// 【明确不做】不解压任何归档文件。只存储不解压，因此不存在解压炸弹（zip bomb）风险；
// 一旦将来要做归档预览，必须重新评估解压比与嵌套深度限制。

const (
	chatFileUploadDir = "./private_uploads/chatfile" // 保留既有存储目录，由下载 handler 公开服务
	maxChatFiles      = 5                            // 单次最多上传文件数
	chatFileMaxSize   = 20 << 20                     // 单个文件最大 20MB
	// multipart 内存缓冲。Go 的 ReadForm 会把不超过该值的分片数据留在内存里，
	// 其余落临时文件。取 2MB 而非 32MB：写盘路径本身就是流式的（io.Copy + LimitReader），
	// 大缓冲买不到任何吞吐，却让并发上传的常驻内存线性膨胀
	// （32MB × 100 并发 ≈ 3GB+，足以打爆常规 4~8GB 主机）。
	chatFileFormMemory = 2 << 20
	maxChatFileNameLen = 120 // 原始文件名最大保留长度（rune 计）
)

// chatFileAllowedExts 允许上传的扩展名白名单（统一小写，含前导点）。
//
// 有意排除的类型：Windows 可执行与脚本宿主（exe/dll/scr/com/bat/cmd/msi/vbs/ps1/lnk/reg/hta/cpl）、
// Java 归档（jar/class）、安卓包（apk）、macOS 包（dmg/pkg/app）、Windows 快捷方式等。
// 这些即便强制下载也没有在聊天里传输的正当需求，放行只会增加社工投递木马的便利。
//
// 注意 .svg 不在名单内：SVG 是 XML，可内联 <script>，是公认的 XSS 载体；
// 作为图片走图片上传接口会被 ProcessImageEx 重编码为 JPEG/PNG（脚本被剥离），
// 而作为"文件"上传则没有必要 —— 需要传 SVG 源码时改后缀为 .txt 或打包成 zip。
var chatFileAllowedExts = map[string]struct{}{
	// 文档
	".pdf": {}, ".doc": {}, ".docx": {}, ".rtf": {}, ".odt": {},
	".wps": {}, ".md": {}, ".txt": {}, ".log": {},
	// 表格
	".xls": {}, ".xlsx": {}, ".csv": {}, ".ods": {}, ".et": {},
	// 演示
	".ppt": {}, ".pptx": {}, ".odp": {}, ".dps": {},
	// 压缩包（仅存储，不解压）
	".zip": {}, ".rar": {}, ".7z": {}, ".tar": {}, ".gz": {}, ".tgz": {}, ".bz2": {}, ".xz": {},
	// 代码与配置（强制下载，不会在浏览器中执行）
	".go": {}, ".php": {}, ".html": {}, ".htm": {}, ".css": {}, ".js": {}, ".ts": {},
	".json": {}, ".xml": {}, ".yml": {}, ".yaml": {}, ".toml": {}, ".ini": {}, ".conf": {},
	".java": {}, ".py": {}, ".rb": {}, ".rs": {}, ".c": {}, ".h": {}, ".cpp": {}, ".hpp": {},
	// 有意不含 .env：它鼓励用户把含数据库密码/API 密钥的配置文件走聊天传输，
	// 明文落盘并保留 90 天、每个接收方可读。确有需要时打包成 .zip 或改名 .txt。
	".cs": {}, ".sql": {}, ".sh": {}, ".vue": {}, ".jsx": {}, ".tsx": {},
	// 图片（作为原始文件传输，保留 EXIF 等元数据；内联展示请走 uploadImage）
	".jpg": {}, ".jpeg": {}, ".png": {}, ".gif": {}, ".webp": {}, ".bmp": {},
	// 音视频
	".mp3": {}, ".wav": {}, ".m4a": {}, ".mp4": {}, ".webm": {}, ".mov": {},
}

// executableSignatures 原生可执行文件魔数。命中即拒绝，无论扩展名是什么 ——
// 攻击者把 payload.exe 改名成 report.pdf 是最常见的社工投递手法。
//
// 注意 0xCAFEBABE 同时是 Mach-O 通用二进制与 Java .class 的魔数；两者都不在白名单内，
// 一并拒绝是期望行为。ZIP 魔数（PK\x03\x04）不能作为拒绝依据 ——
// docx/xlsx/pptx/odt 等本身就是 ZIP 容器。
var executableSignatures = [][]byte{
	{0x4D, 0x5A},                   // PE/DOS: "MZ"（.exe/.dll/.scr）
	{0x7F, 0x45, 0x4C, 0x46},       // ELF（Linux 可执行/.so）
	{0xFE, 0xED, 0xFA, 0xCE},       // Mach-O 32 位
	{0xFE, 0xED, 0xFA, 0xCF},       // Mach-O 64 位
	{0xCE, 0xFA, 0xED, 0xFE},       // Mach-O 32 位（小端）
	{0xCF, 0xFA, 0xED, 0xFE},       // Mach-O 64 位（小端）
	{0xCA, 0xFE, 0xBA, 0xBE},       // Mach-O 通用二进制 / Java class
	{0x21, 0x3C, 0x61, 0x72, 0x63}, // "!<arc"：Debian .deb / ar 静态库
}

// ChatFileMeta 一个聊天文件附件的元信息（存入消息 content JSON，并回传前端）
type ChatFileMeta struct {
	URL  string `json:"url"`  // 服务端生成的下载地址，必定形如 /uploads/chatfile/xxx
	Name string `json:"name"` // 展示用原始文件名（已净化，仅作数据，不参与路径）
	Size int64  `json:"size"` // 字节数
	Ext  string `json:"ext"`  // 小写扩展名（含点），前端据此选图标
}

// sanitizeChatFileName 净化用户提供的原始文件名，仅用于展示与下载时的建议名。
//
// 防护点：
//   - 只取基名，丢弃任何目录成分（含 Windows 反斜杠），杜绝 ../ 穿越；
//   - 删除双向文本控制字符（U+202A-202E / U+2066-2069 / U+200E/200F）——
//     经典的 RTL-override 伪装：`evil<U+202E>gpj.exe` 在界面上显示为 `evilexe.jpg`；
//   - 删除所有控制字符（含 CR/LF），避免注入 Content-Disposition 响应头；
//   - 去掉 Windows 上会被静默忽略的尾部点与空格（`a.php.` → `a.php`）；
//   - 截断过长名字，保留扩展名。
//
// 返回空字符串表示净化后不剩可用内容，调用方应改用服务端生成名。
func sanitizeChatFileName(raw string) string {
	name := raw
	// 统一分隔符后取基名：filepath.Base 在 Linux 上不识别反斜杠，需先替换
	name = strings.ReplaceAll(name, "\\", "/")
	if idx := strings.LastIndex(name, "/"); idx >= 0 {
		name = name[idx+1:]
	}

	var b strings.Builder
	for _, r := range name {
		switch {
		case r == utf8.RuneError:
			continue
		case unicode.IsControl(r):
			continue // 含 CR/LF/NUL：响应头注入与截断攻击
		case r >= 0x202A && r <= 0x202E, // LRE RLE PDF LRO RLO
			r >= 0x2066 && r <= 0x2069, // LRI RLI FSI PDI
			r == 0x200E, r == 0x200F,   // LRM RLM
			r == 0xFEFF: // BOM/零宽不换行
			continue
		case r == '"': // 双引号会破坏 Content-Disposition 的 filename="..."
			continue
		default:
			b.WriteRune(r)
		}
	}
	name = strings.TrimRight(b.String(), ". \t")
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return ""
	}

	// 超长时保留扩展名截断主干
	if utf8.RuneCountInString(name) > maxChatFileNameLen {
		ext := strings.ToLower(filepath.Ext(name))
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		keep := maxChatFileNameLen - utf8.RuneCountInString(ext)
		if keep < 1 {
			keep = 1
		}
		runes := []rune(stem)
		if len(runes) > keep {
			runes = runes[:keep]
		}
		name = string(runes) + ext
	}
	return name
}

// looksLikeExecutable 判断内容是否以原生可执行文件魔数开头
func looksLikeExecutable(head []byte) bool {
	for _, sig := range executableSignatures {
		if len(head) >= len(sig) && string(head[:len(sig)]) == string(sig) {
			return true
		}
	}
	return false
}

// chatFileExtAllowed 校验扩展名白名单。
// 单独取出以便未来接入可配置名单；当前恒查内置 map。
func chatFileExtAllowed(ext string) bool {
	_, ok := chatFileAllowedExts[strings.ToLower(ext)]
	return ok
}

// isChatFileURL 校验一个 URL 是否是本服务颁发的聊天文件地址。
//
// 【为什么必须校验】send_message 的 files 字段来自客户端，前端会把 url 放进
// <a href> 供下载。若不校验，攻击者可传 `javascript:...` 造成 XSS，
// 或传外站地址把会话变成钓鱼跳板。这里只接受服务端生成的形状：
// /uploads/chatfile/ + 单层安全字符文件名。
func isChatFileURL(u string) bool {
	// 兼容本机静态路径与存储桶绝对地址；两者都只接受服务端生成名。
	_, ok := storageObjectName(u, "chatfile")
	return ok
}

// validateChatFiles 校验客户端在 send_message 中提交的附件列表，返回净化后的副本。
// 任何一项不合法即整条消息拒绝（而非静默丢弃附件），避免收发双方看到的内容不一致。
func validateChatFiles(uid int64, files []ChatFileMeta) ([]ChatFileMeta, error) {
	if len(files) == 0 {
		return nil, fmt.Errorf("参数错误: files 为空")
	}
	if len(files) > maxChatFiles {
		return nil, fmt.Errorf("单次最多发送%d个文件", maxChatFiles)
	}
	out := make([]ChatFileMeta, 0, len(files))
	for _, f := range files {
		storedName, ok := storageObjectName(f.URL, "chatfile")
		if !ok {
			return nil, fmt.Errorf("非法的文件地址")
		}
		if !strings.HasPrefix(storedName, fmt.Sprintf("file_%d_", uid)) {
			return nil, fmt.Errorf("只能发送自己上传的文件")
		}
		name := sanitizeChatFileName(f.Name)
		if name == "" {
			return nil, fmt.Errorf("文件名不合法")
		}
		ext := strings.ToLower(filepath.Ext(storedName))
		isLocal := strings.HasPrefix(f.URL, "/uploads/")
		if isLocal {
			if strings.ToLower(filepath.Ext(name)) != ext {
				return nil, fmt.Errorf("文件名与已上传文件类型不一致")
			}
			if !chatFileExtAllowed(ext) {
				return nil, fmt.Errorf("不支持的文件类型: %s", ext)
			}
		}
		if !isLocal {
			ext = strings.ToLower(filepath.Ext(name))
		}
		var size int64
		if isLocal {
			filePath, okPath := chatFilePath(storedName)
			if !okPath {
				return nil, fmt.Errorf("非法的文件路径")
			}
			info, statErr := os.Lstat(filePath)
			if statErr != nil || !info.Mode().IsRegular() {
				return nil, fmt.Errorf("文件不存在或已失效")
			}
			size = info.Size()
		} else {
			// 存储桶：以对象实际大小为准，不信任客户端上报的 size。
			objectSize, exists, headErr := s3ObjectSize(storageChatFileKey(currentS3Config(), storedName))
			if headErr != nil {
				return nil, fmt.Errorf("文件校验失败，请稍后重试")
			}
			if !exists {
				return nil, fmt.Errorf("文件不存在或已失效")
			}
			size = objectSize
		}
		if size <= 0 || size > chatFileMaxSize || f.Size != size {
			return nil, fmt.Errorf("文件大小与上传记录不一致")
		}
		out = append(out, ChatFileMeta{URL: f.URL, Name: name, Size: size, Ext: ext})
	}
	return out, nil
}

// chatFilePath 解析服务端生成的附件名，绝不接受任何用户控制的路径片段。
func chatFilePath(storedName string) (string, bool) {
	if !isChatFileURL("/uploads/chatfile/" + storedName) {
		return "", false
	}
	path := filepath.Clean(filepath.Join(chatFileUploadDir, storedName))
	base := filepath.Clean(chatFileUploadDir) + string(os.PathSeparator)
	return path, strings.HasPrefix(path, base)
}

// chatFileDispositionValue 构造安全的 Content-Disposition 头值。
//
// 同时给出 ASCII 回退名与 RFC 5987 的 filename*（UTF-8 百分号编码），
// 后者让中文名在现代浏览器里正确显示；两者都经过百分号编码/字符过滤，
// 不可能注入 CRLF 或引号来伪造额外响应头。
func chatFileDispositionValue(displayName, fallback string) string {
	name := sanitizeChatFileName(displayName)
	if name == "" {
		name = fallback
	}
	// ASCII 回退：非 ASCII 与危险字符统一替换为下划线
	var ascii strings.Builder
	for _, r := range name {
		if r < 0x20 || r > 0x7E || r == '"' || r == '\\' || r == ';' || r == ',' {
			ascii.WriteByte('_')
			continue
		}
		ascii.WriteRune(r)
	}
	asciiName := strings.TrimSpace(ascii.String())
	if asciiName == "" {
		asciiName = fallback
	}
	return fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s",
		asciiName, url.PathEscape(name))
}

// chatAttachmentFileName 查询公开下载的建议文件名；元信息缺失或查询失败不影响下载。
func chatAttachmentFileName(storedName string) string {
	if db == nil {
		return storedName
	}
	var name string
	if err := db.Get(&name, `
		SELECT display_name
		FROM lc_study_message_files
		WHERE stored_name = ? AND kind = ?
		ORDER BY id DESC LIMIT 1`, storedName, chatAttachmentKindFile); err != nil {
		return storedName
	}
	if name = sanitizeChatFileName(name); name == "" {
		return storedName
	}
	return name
}

// serveChatFile 在通用 uploads 路由中公开发送聊天附件，并统一设置强制下载响应头。
func serveChatFile(w http.ResponseWriter, r *http.Request, storedName string) bool {
	filePath, ok := chatFilePath(storedName)
	if !ok {
		http.NotFound(w, r)
		return true
	}
	info, err := os.Lstat(filePath)
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return true
	}

	// 附件可包含 HTML/JS/PHP/SVG 源码；永远按二进制附件下载，绝不让浏览器解析它。
	w.Header().Set("Cache-Control", "public, max-age=2592000, immutable")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", chatFileDispositionValue(chatAttachmentFileName(storedName), storedName))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")

	// 配置了 nginx 内部重定向时，把实际发送交给 nginx（Go 设置下载响应头）。
	// 好处是大文件不再占用 Go 的 goroutine 与内存带宽，并可用上 sendfile。
	// 上面那些安全响应头由 nginx 透传，因此保护不变 —— 但 internal location
	// 必须按 chatAccelPrefix 的注释配置，否则 Content-Type 会被 nginx 按扩展名重推导。
	if prefix := chatAccelPrefix(); prefix != "" {
		// storedName 已由 isChatFileURL 限定为 [A-Za-z0-9_.-]，不含需要转义的字符，
		// 因此可直接拼进 URI；这也是不允许原始文件名参与路径的另一个好处。
		w.Header().Set("X-Accel-Redirect", prefix+storedName)
		return true
	}

	http.ServeFile(w, r, filePath)
	return true
}

// chatAccelPrefix 返回 nginx 内部重定向前缀，空串表示由 Go 直接发送文件。
//
// 用 CHAT_ACCEL_PREFIX 显式开启（例如 "/internal-chatfile/"）。默认关闭：
// 若代码发出 X-Accel-Redirect 而 nginx 没有对应的 internal location，
// 客户端会收到一个空响应体 —— 下载功能静默损坏，且很难排查。
//
// 对应的 nginx 配置（假设附件目录为 /srv/app/private_uploads/chatfile/）：
//
//	location /internal-chatfile/ {
//	    internal;                                   # 仅接受内部重定向，外部直接访问返回 404
//	    alias /srv/app/private_uploads/chatfile/;    # 注意结尾斜杠
//	    add_header Content-Type application/octet-stream always;  # 覆盖按扩展名的推导
//	    add_header X-Content-Type-Options nosniff always;
//	}
//
// 该 location 必须带 internal，让公开下载仍通过统一入口设置强制下载响应头，
// 避免浏览器直接按扩展名渲染上传的 HTML/JS 等内容。
func chatAccelPrefix() string {
	prefix := strings.TrimSpace(getEnv("CHAT_ACCEL_PREFIX", ""))
	if prefix == "" {
		return ""
	}
	// 必须是绝对路径且以斜杠结尾，否则拼出来的 URI 会指向错误位置
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return prefix
}

// chatFileUploadTask 单个文件的处理任务（并发落盘）
type chatFileUploadTask struct {
	Index    int
	Header   *multipart.FileHeader
	File     multipart.File
	OK       bool
	URL      string
	Name     string // 净化后的展示名
	Ext      string
	Size     int64
	ErrMsg   string
	rawName  string
	skipProc bool // 入口层已判定失败，无需处理
}

// uploadChatFileHandler 聊天文件上传接口。
// 单次最多 5 个、每个最多 20MB；扩展名白名单 + 魔数拒绝可执行文件 + 每用户配额。
func uploadChatFileHandler(w http.ResponseWriter, r *http.Request) {
	if rejectMultipartWhenS3Enabled(w) {
		return
	}
	uid := mustGetUID(r)

	// 【必须先于 ParseMultipartForm 注册】解析失败时（客户端中途断开、body 超限）
	// Go 可能已经把部分分片落成临时文件，而 r.MultipartForm 也可能已非 nil。
	// 若 defer 注册在解析之后，这些错误路径会在 defer 存在之前就 return，
	// 临时文件永久残留 —— 攻击者反复发起并中断上传即可堆满磁盘。
	// 闭包在调用时才读 r.MultipartForm，因此提前注册完全安全。
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll() // 清理 Go 落的临时文件
		}
	}()

	// 粗粒度准入：在解析 multipart（即在花费内存/磁盘）之前先按最小代价 1 个文件计数。
	// 真实文件数在解析后由 allowChatFileUpload 补齐差额。
	// 若把唯一的配额校验放在解析之后，被 429 拒绝的请求依然已经付出了完整的
	// 内存缓冲 + 临时文件落盘开销，配额就保护不了它背后的资源。
	if allowed, msg := allowChatFileUpload(uid, 1); !allowed {
		sendError(w, msg, 429)
		return
	}

	// 请求体总大小限制（5 * 20MB + multipart 开销）
	r.Body = http.MaxBytesReader(w, r.Body, maxChatFiles*chatFileMaxSize+(4<<20))
	if err := r.ParseMultipartForm(chatFileFormMemory); err != nil {
		sendError(w, "文件大小超出限制或请求格式错误", 400)
		return
	}

	form := r.MultipartForm
	if form == nil || form.File == nil {
		sendError(w, "未找到上传文件", 400)
		return
	}
	fileHeaders := form.File["files"]
	if len(fileHeaders) == 0 {
		fileHeaders = form.File["file"]
	}
	if len(fileHeaders) == 0 {
		sendError(w, "未找到上传文件", 400)
		return
	}
	if len(fileHeaders) > maxChatFiles {
		sendError(w, fmt.Sprintf("单次最多上传%d个文件", maxChatFiles), 400)
		return
	}

	// 补齐配额差额：解析前的粗粒度准入已按 1 个文件计过数，此处只补剩余的 n-1，
	// 否则单文件上传会被计费两次。n==1 时传 0，allowChatFileUpload 的循环不执行、直接放行。
	if allowed, msg := allowChatFileUpload(uid, len(fileHeaders)-1); !allowed {
		sendError(w, msg, 429)
		return
	}

	// 即使启用了存储桶，这里仍需要一个本机暂存目录：文件必须先落盘才能做
	// 宏/ZIP 中央目录检查与 ClamAV 扫描（两者都需要随机访问完整文件），
	// 检查通过后再上传到桶并删除本地副本。
	if err := os.MkdirAll(chatFileUploadDir, 0o755); err != nil {
		sendError(w, "创建上传目录失败", 500)
		return
	}

	tasks := make([]*chatFileUploadTask, len(fileHeaders))
	for i, header := range fileHeaders {
		t := &chatFileUploadTask{Index: i, Header: header, rawName: header.Filename}
		t.Name = sanitizeChatFileName(header.Filename)
		t.Ext = strings.ToLower(filepath.Ext(t.Name))
		tasks[i] = t

		if header.Size > chatFileMaxSize {
			t.ErrMsg, t.skipProc = "文件超出20MB限制", true
			continue
		}
		if header.Size <= 0 {
			t.ErrMsg, t.skipProc = "空文件", true
			continue
		}
		if t.Name == "" {
			t.ErrMsg, t.skipProc = "文件名不合法", true
			continue
		}
		if !chatFileExtAllowed(t.Ext) {
			t.ErrMsg, t.skipProc = "不支持的文件类型", true
			continue
		}
		f, err := header.Open()
		if err != nil {
			t.ErrMsg, t.skipProc = "无法读取文件", true
			continue
		}
		t.File = f
	}

	var wg sync.WaitGroup
	for _, task := range tasks {
		if task.skipProc || task.File == nil {
			continue
		}
		wg.Add(1)
		go func(t *chatFileUploadTask) {
			defer wg.Done()
			processChatFileTask(t, uid)
		}(task)
	}
	wg.Wait()

	type resultItem struct {
		Index int    `json:"index"`
		URL   string `json:"url"`
		Name  string `json:"name"`
		Ext   string `json:"ext"`
		Size  int64  `json:"size"`
		OK    bool   `json:"ok"`
		Err   string `json:"err,omitempty"`
	}
	results := make([]resultItem, 0, len(tasks))
	success := 0
	for _, t := range tasks {
		if t.OK {
			success++
		}
		results = append(results, resultItem{
			Index: t.Index, URL: t.URL, Name: t.Name, Ext: t.Ext,
			Size: t.Size, OK: t.OK, Err: t.ErrMsg,
		})
	}

	sendSuccess(w, map[string]interface{}{
		"total":    len(fileHeaders),
		"uploaded": success,
		"results":  results,
	}, fmt.Sprintf("处理完成，成功 %d 个", success))
}

// processChatFileTask 校验并落盘单个文件。
// 落盘名完全由服务端生成，用户提供的原始名只作为展示数据回传。
func processChatFileTask(t *chatFileUploadTask, uid int64) {
	defer t.File.Close()

	// 读取头部做魔数校验：拒绝原生可执行文件，无论扩展名伪装成什么
	head := make([]byte, 8)
	n, err := io.ReadFull(t.File, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		t.ErrMsg = "读取文件失败"
		return
	}
	head = head[:n]
	if looksLikeExecutable(head) {
		t.ErrMsg = "禁止上传可执行文件"
		return
	}
	// 回到开头，准备完整写入
	if _, err := t.File.Seek(0, io.SeekStart); err != nil {
		t.ErrMsg = "读取文件失败"
		return
	}

	newName := fmt.Sprintf("file_%d_%d_%s%s", uid, time.Now().UnixMilli(),
		uuid.New().String()[:8], t.Ext)
	dstPath := filepath.Clean(filepath.Join(chatFileUploadDir, newName))
	// 路径遍历防护：newName 由服务端拼装，此处仍做最终确认
	if !strings.HasPrefix(dstPath, filepath.Clean(chatFileUploadDir)+string(os.PathSeparator)) {
		t.ErrMsg = "非法的文件路径"
		return
	}

	out, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.ErrMsg = "保存文件失败"
		return
	}
	// 再次限制写入量：header.Size 由客户端声明，不可信，以实际写入字节数为准。
	// 同时用 MultiWriter 顺流计算 SHA-256：数据本来就要流过一遍，
	// 加一个 hash writer 不产生额外内存占用，也不需要落盘后再读一次。
	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(out, hasher), io.LimitReader(t.File, chatFileMaxSize+1))
	closeErr := out.Close()
	if err != nil || closeErr != nil {
		os.Remove(dstPath)
		t.ErrMsg = "写入文件失败"
		return
	}
	if written > chatFileMaxSize {
		os.Remove(dstPath)
		t.ErrMsg = "文件超出20MB限制"
		return
	}

	// 内容检查（Office 宏 / 病毒）。必须在落盘之后：宏检测要读 ZIP 中央目录，
	// 需要随机访问；ClamAV 也需要一个完整文件。检查不通过立即删除，
	// 绝不让未通过检查的文件在磁盘上留存 —— 落盘名一旦泄露即可被下载。
	//
	// 注意本函数运行在每文件一个 goroutine 里，因此单次请求最多 5 个并发扫描；
	// 启用 ClamAV 后上传请求耗时会明显上升（最坏受 clamdScanTimeout 约束）。
	if ok, reason := inspectChatFileContent(dstPath, t.Ext); !ok {
		os.Remove(dstPath)
		t.ErrMsg = reason
		return
	}

	t.OK = true
	t.Size = written
	t.URL = "/uploads/chatfile/" + newName
	// 暂存摘要，供随后 send_message 登记附件行时取用（零 IO，见 cachedChatAttachmentSHA256）
	rememberChatAttachmentHash(newName, hex.EncodeToString(hasher.Sum(nil)))

	// 启用存储桶时把已校验通过的本地文件转发到对象存储，然后删除本地副本。
	// 顺序不能反：「先上传再检查」会让恶意文件在检查前就进入可下载状态。
	if storageEnabled() {
		cfg := currentS3Config()
		key := storageChatFileKey(cfg, newName)
		disposition := chatFileDispositionValue(t.Name, newName)
		if err := s3PutFile(dstPath, key, chatFileContentType(), "public, max-age=2592000, immutable", disposition); err != nil {
			logS3Error("上传聊天文件", key, err)
			os.Remove(dstPath)
			t.OK = false
			t.ErrMsg = "保存文件失败"
			return
		}
		// 本地副本只用于内容检查，上传成功后必须删除，否则磁盘仍会单调增长。
		os.Remove(dstPath)
		t.URL = cfg.objectURL(key)
	}
}
