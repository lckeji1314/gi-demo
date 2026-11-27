package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"time"
)

// ================================
// 聊天附件内容检查（宏文档检测 + 病毒扫描）
// ================================
//
// 扩展名白名单与可执行魔数表都挡不住"带宏的 Office 文档"：一个 .docx 里塞进
// vbaProject.bin，扩展名合法、内容嗅探也只会报 application/vnd.openxmlformats-*，
// 而接收方双击打开就可能执行 VBA。这是白名单里最危险的一类。
//
// 【本地宏检测：不需要外部服务】OOXML（docx/xlsx/pptx）本身是 ZIP 容器，
// vbaProject.bin 作为一个条目登记在 ZIP 的【中央目录】里。archive/zip 打开时
// 只解析中央目录，不解压任何条目 —— 因此列出条目名是 O(条目数) 的纯元数据操作，
// 既不存在解压炸弹风险，也不需要把文件读进内存。
// 传统二进制格式（.doc/.xls/.ppt）是 OLE/CFB 容器，宏项目以 "_VBA_PROJECT" 目录项
// 存在，名字按 UTF-16LE 编码，流式搜索该模式即可。
//
// 【ClamAV：覆盖本地检测到不了的部分】压缩包内的恶意文件（我们不解压）、
// 加密压缩包（无法检查）、已知恶意样本、脚本类载荷。二者互补，都做。
// 未配置 clamd 时跳过扫描；已配置但不可用时【拒绝上传】（fail-closed）——
// 显式开启了病毒扫描却静默放行未扫描的文件，比不开更危险。

const (
	// zipMaxEntriesInspect 中央目录最多检查的条目数。正常 Office 文档为数十个；
	// 上限用于防御刻意构造超多条目的畸形 ZIP 让检查本身变成 CPU 负担。
	zipMaxEntriesInspect = 20000

	// cfbScanMaxBytes 传统 OLE 文档扫描的最大字节数。宏项目的目录项位于容器
	// 元数据中，不必读完整个文件；4MB 足以覆盖常规文档的目录区。
	cfbScanMaxBytes = 4 << 20

	clamdDialTimeout = 3 * time.Second
	clamdScanTimeout = 60 * time.Second
	// clamdChunkSize INSTREAM 分片大小。需小于 clamd 的 StreamMaxLength 且
	// 小于其 MaxScanSize 的分片限制；32KB 是通用安全值。
	clamdChunkSize = 32 << 10
)

// officeDocExts 传统 OLE/CFB 二进制文档扩展名（需要做 _VBA_PROJECT 扫描）
var officeDocExts = map[string]struct{}{
	".doc": {}, ".xls": {}, ".ppt": {}, ".wps": {}, ".et": {}, ".dps": {}, ".rtf": {},
}

// zipMacroEntries ZIP 中央目录里出现即判定含宏的条目名（小写比较）。
//
// vbaProject.bin 是 VBA 工程本体；vbaData.xml 是 Word 宏的附属数据。
// 命中任一即拒绝。
var zipMacroEntries = []string{
	"vbaproject.bin",
	"vbadata.xml",
}

// cfbVBAMarkers CFB 目录项名在文件中的 UTF-16LE 字节模式。
// CFB 的目录项名以 UTF-16LE 存储，因此 "_VBA_PROJECT" 在字节流里表现为
// 每个 ASCII 字符后跟一个 0x00。
var cfbVBAMarkers = [][]byte{
	utf16LEBytes("_VBA_PROJECT"),
	utf16LEBytes("VBA_PROJECT_CUR"),
}

// utf16LEBytes 把 ASCII 字符串转成 UTF-16LE 字节序列
func utf16LEBytes(s string) []byte {
	out := make([]byte, 0, len(s)*2)
	for i := 0; i < len(s); i++ {
		out = append(out, s[i], 0x00)
	}
	return out
}

// inspectChatFileContent 对已落盘的附件做内容检查。
// 返回 (false, 面向用户的原因) 表示应拒绝并删除该文件。
//
// 检查顺序按代价递增：ZIP 中央目录（纯元数据）→ CFB 模式扫描（有界读取）
// → ClamAV（进程外，最贵）。任一步拒绝即短路。
func inspectChatFileContent(path, ext string) (bool, string) {
	f, err := os.Open(path)
	if err != nil {
		return false, "读取文件失败"
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return false, "读取文件失败"
	}
	size := info.Size()

	// 1. ZIP 容器（含全部 OOXML 文档）：查中央目录里的宏条目
	head := make([]byte, 4)
	if n, _ := io.ReadFull(f, head); n == 4 && bytes.Equal(head, []byte{0x50, 0x4B, 0x03, 0x04}) {
		hasMacro, err := zipContainsMacro(f, size)
		if err != nil {
			// 畸形/加密 ZIP 无法解析中央目录。不因此拒绝（合法的加密压缩包很常见），
			// 交由 ClamAV 处理；仅记录以便排查。
			log.Printf("[chat] ZIP 中央目录解析失败（交由病毒扫描处理）: %v", err)
		} else if hasMacro {
			return false, "该文件包含 Office 宏（VBA 工程），为防止木马已拒绝。请另存为无宏格式后重发"
		}
	}

	// 2. 传统 OLE/CFB 文档：扫描 _VBA_PROJECT 目录项
	if _, ok := officeDocExts[strings.ToLower(ext)]; ok {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return false, "读取文件失败"
		}
		hasVBA, err := streamContainsAny(io.LimitReader(f, cfbScanMaxBytes), cfbVBAMarkers)
		if err == nil && hasVBA {
			return false, "该文件包含 Office 宏（VBA 工程），为防止木马已拒绝。请另存为无宏格式后重发"
		}
	}

	// 3. ClamAV
	if clamdConfigured() {
		clean, virus, err := clamdScanFile(path)
		switch {
		case err != nil:
			// fail-closed：显式配置了 clamd 说明运维要求扫描，
			// 此时静默放行未扫描的文件违背该意图。
			log.Printf("[chat] 病毒扫描失败，按 fail-closed 拒绝上传: %v", err)
			return false, "文件安全扫描暂时不可用，请稍后重试"
		case !clean:
			log.Printf("[chat] 病毒扫描命中，已拒绝: %s", virus)
			return false, "文件未通过安全扫描，已拒绝"
		}
	}

	return true, ""
}

// zipContainsMacro 只读 ZIP 中央目录，判断是否存在宏工程条目。
// 【不解压任何条目】因此不存在解压炸弹风险。
func zipContainsMacro(r io.ReaderAt, size int64) (bool, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return false, err
	}
	for i, entry := range zr.File {
		if i >= zipMaxEntriesInspect {
			return false, fmt.Errorf("ZIP 条目数超过 %d，放弃检查", zipMaxEntriesInspect)
		}
		// 条目名可能带任意目录前缀（如 word/vbaProject.bin），取基名比较。
		// 同时统一小写：ZIP 条目名大小写敏感，但 Office 不在意，攻击者可用
		// vbaProject.BIN 之类的变体规避大小写敏感的比较。
		name := strings.ToLower(entry.Name)
		if idx := strings.LastIndexAny(name, `/\`); idx >= 0 {
			name = name[idx+1:]
		}
		for _, macro := range zipMacroEntries {
			if name == macro {
				return true, nil
			}
		}
	}
	return false, nil
}

// streamContainsAny 流式搜索若干字节模式，跨读取边界安全。
//
// 用固定缓冲 + 重叠区：每次保留 (最长模式-1) 字节到下一轮，
// 使跨越缓冲边界的模式也能被命中。内存占用恒定，与文件大小无关。
func streamContainsAny(r io.Reader, patterns [][]byte) (bool, error) {
	maxPat := 0
	for _, p := range patterns {
		if len(p) > maxPat {
			maxPat = len(p)
		}
	}
	if maxPat == 0 {
		return false, nil
	}

	const bufSize = 64 << 10
	buf := make([]byte, bufSize+maxPat)
	filled := 0
	for {
		n, err := io.ReadFull(r, buf[filled:filled+bufSize])
		if n > 0 {
			window := buf[:filled+n]
			for _, p := range patterns {
				if bytes.Contains(window, p) {
					return true, nil
				}
			}
			// 保留尾部 maxPat-1 字节作为下一轮的重叠区
			keep := maxPat - 1
			if keep > len(window) {
				keep = len(window)
			}
			copy(buf[:keep], window[len(window)-keep:])
			filled = keep
		}
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return false, nil
			}
			return false, err
		}
	}
}

// ================================
// ClamAV (clamd) 客户端
// ================================
//
// 直接实现 clamd 的 INSTREAM 协议而不引入第三方库：协议本身只有几十行，
// 而多一个依赖就多一份供应链与版本风险。
//
// 配置：CLAMD_ADDR，形如 "127.0.0.1:3310"（TCP）或 "unix:///var/run/clamav/clamd.ctl"。
// 留空 = 不启用扫描。

// clamdAddr 返回配置的 clamd 地址，空串表示未启用
func clamdAddr() string {
	return strings.TrimSpace(getEnv("CLAMD_ADDR", ""))
}

// clamdConfigured 是否启用了病毒扫描
func clamdConfigured() bool { return clamdAddr() != "" }

// clamdDial 按配置建立到 clamd 的连接，支持 TCP 与 unix socket
func clamdDial() (net.Conn, error) {
	addr := clamdAddr()
	if addr == "" {
		return nil, errors.New("clamd 未配置")
	}
	if strings.HasPrefix(addr, "unix://") {
		return net.DialTimeout("unix", strings.TrimPrefix(addr, "unix://"), clamdDialTimeout)
	}
	return net.DialTimeout("tcp", addr, clamdDialTimeout)
}

// clamdScanFile 用 INSTREAM 把文件内容发给 clamd 扫描。
//
// 用 INSTREAM 而非 SCAN 命令：SCAN 要求 clamd 进程能直接读到该路径，
// 在容器化部署下通常不成立；INSTREAM 通过 socket 传内容，无路径耦合。
//
// 返回 (clean, 病毒名, error)。error 非空表示扫描未能完成 —— 调用方按
// fail-closed 处理，不可当作 clean。
func clamdScanFile(path string) (bool, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, "", fmt.Errorf("打开文件失败: %w", err)
	}
	defer f.Close()

	conn, err := clamdDial()
	if err != nil {
		return false, "", fmt.Errorf("连接 clamd 失败: %w", err)
	}
	defer conn.Close()
	// 整体超时，避免 clamd 卡死时挂住上传请求
	if err := conn.SetDeadline(time.Now().Add(clamdScanTimeout)); err != nil {
		return false, "", err
	}

	// zINSTREAM：z 前缀表示命令以 NUL 结尾（相比 n 前缀的换行更稳妥）
	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return false, "", fmt.Errorf("发送命令失败: %w", err)
	}

	// 分片发送：每片 = 4 字节大端长度 + 数据；以长度 0 结束
	w := bufio.NewWriterSize(conn, clamdChunkSize+8)
	chunk := make([]byte, clamdChunkSize)
	var lenBuf [4]byte
	for {
		n, readErr := f.Read(chunk)
		if n > 0 {
			binary.BigEndian.PutUint32(lenBuf[:], uint32(n))
			if _, err := w.Write(lenBuf[:]); err != nil {
				return false, "", fmt.Errorf("发送数据失败: %w", err)
			}
			if _, err := w.Write(chunk[:n]); err != nil {
				return false, "", fmt.Errorf("发送数据失败: %w", err)
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return false, "", fmt.Errorf("读取文件失败: %w", readErr)
		}
	}
	// 结束标记
	binary.BigEndian.PutUint32(lenBuf[:], 0)
	if _, err := w.Write(lenBuf[:]); err != nil {
		return false, "", fmt.Errorf("发送结束标记失败: %w", err)
	}
	if err := w.Flush(); err != nil {
		return false, "", fmt.Errorf("刷新失败: %w", err)
	}

	// 响应形如 "stream: OK\x00" 或 "stream: Eicar-Test-Signature FOUND\x00"
	respBytes, err := io.ReadAll(io.LimitReader(conn, 4096))
	if err != nil {
		return false, "", fmt.Errorf("读取响应失败: %w", err)
	}
	resp := strings.TrimRight(string(respBytes), "\x00\n\r ")
	if resp == "" {
		return false, "", errors.New("clamd 返回空响应")
	}
	switch {
	case strings.HasSuffix(resp, "OK"):
		return true, "", nil
	case strings.Contains(resp, "FOUND"):
		virus := strings.TrimSpace(strings.TrimSuffix(
			strings.TrimPrefix(resp, "stream:"), "FOUND"))
		return false, virus, nil
	default:
		// ERROR / size limit exceeded 等：视为扫描失败，交给 fail-closed
		return false, "", fmt.Errorf("clamd 异常响应: %s", resp)
	}
}

// logChatScanConfig 启动时打印扫描配置，避免"以为开了其实没开"
func logChatScanConfig() {
	if clamdConfigured() {
		log.Printf("聊天附件病毒扫描已启用 (clamd=%s，扫描失败将拒绝上传)", clamdAddr())
	} else {
		log.Println("聊天附件病毒扫描未启用 (未设置 CLAMD_ADDR)；Office 宏检测始终生效")
	}
}
