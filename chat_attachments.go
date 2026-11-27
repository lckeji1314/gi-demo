package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// ================================
// 聊天附件索引表
// ================================
//
// 记录图片与文件所属消息、原始展示名及摘要，供附件元信息查询、审计与磁盘回收。
// 下载公开访问，不使用收发方字段限制下载权限。

// chatAttachmentKind 区分附件类型：图片走 /uploads/chat/，文件走 /uploads/chatfile/。
const (
	chatAttachmentKindFile  = 1
	chatAttachmentKindImage = 2
)

// chatAttachment 一条待登记的附件记录
type chatAttachment struct {
	StoredName  string // 服务端生成的落盘文件名（不含目录）
	DisplayName string // 展示名（已净化）
	Size        int64
	Ext         string
	SHA256      string // 内容摘要，十六进制小写；取不到时为空串
	Kind        int    // chatAttachmentKindFile / chatAttachmentKindImage
}

// chatAttachmentHashCache 上传时算好的 SHA-256 暂存，供随后的 send_message 落库使用。
//
// 为什么要缓存：哈希在上传落盘时用 io.MultiWriter 顺流算出，零成本；而登记到附件表
// 是在发送消息那一刻。两步之间需要一个不可被客户端篡改的传递通道 —— 客户端上报的
// 哈希毫无意义（攻击者可控）。缓存未命中时回落到读盘重算，因此 Redis 故障或 TTL
// 过期都不影响正确性，只是多一次磁盘读。
// TTL 24h：远大于"上传后点发送"的正常间隔。
var chatAttachmentHashCache = NewRedisJSONCache[string, string](RedisDBMiscRuntime, "chat:atthash", 24*time.Hour)

// rememberChatAttachmentHash 暂存上传时算出的摘要
func rememberChatAttachmentHash(storedName, sum string) {
	if storedName == "" || sum == "" {
		return
	}
	chatAttachmentHashCache.Set(storedName, sum, CacheDefaultTTL)
}

// cachedChatAttachmentSHA256 只读取上传时暂存的摘要，不做任何磁盘 IO。
//
// 发送路径必须用这个版本：sendMessageToUser 现在是同步落库，用户点"发送"到
// 消息可见之间的每一毫秒都在等待。若在此读盘重算，5 张图 / 5 个文件意味着
// 最多 100MB 的读取 + 哈希挡在发送路径上。
// 摘要用于审计与未来的去重/黑名单，不是鉴权依据，缺失只是少一份元数据。
func cachedChatAttachmentSHA256(storedName string) string {
	if item := chatAttachmentHashCache.Get(storedName); item != nil {
		return item.Value()
	}
	return ""
}

// chatAttachmentSHA256 取附件摘要：优先用上传时缓存的值，未命中则流式读盘重算。
// 【会产生磁盘 IO】不要在发送路径上调用，用 cachedChatAttachmentSHA256。
// 供离线回填等明确可以承担 IO 的场景使用。
func chatAttachmentSHA256(storedName, filePath string) string {
	if sum := cachedChatAttachmentSHA256(storedName); sum != "" {
		return sum
	}
	f, err := os.Open(filePath)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	// LimitReader 兜底：即使磁盘上出现异常大的文件也不会无界读取
	if _, err := io.Copy(h, io.LimitReader(f, chatFileMaxSize+1)); err != nil {
		return ""
	}
	sum := hex.EncodeToString(h.Sum(nil))
	rememberChatAttachmentHash(storedName, sum)
	return sum
}

// ensureChatAttachmentSchema 创建附件元信息表。
//
// 用 CREATE TABLE IF NOT EXISTS 自动建表而非要求先跑 SQL 脚本：ensureChatSchema 引用的
// scripts/create_chat_tables.sql 并不在仓库里（.gitignore 排除了 *.sql），
// 若这里也要求手工迁移，新环境会直接卡死且没有可执行的脚本。
func ensureChatAttachmentSchema() error {
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS lc_study_message_files (
			id           BIGINT       NOT NULL AUTO_INCREMENT,
			stored_name  VARCHAR(200) NOT NULL COMMENT '服务端生成的落盘文件名',
			message_id   BIGINT       NOT NULL COMMENT 'lc_study_messages.id',
			msg_id       VARCHAR(64)  NOT NULL DEFAULT '' COMMENT '消息业务ID(UUID)',
			sender_uid   BIGINT       NOT NULL,
			receiver_uid BIGINT       NOT NULL,
			display_name VARCHAR(255) NOT NULL DEFAULT '' COMMENT '展示用文件名(已净化)',
			size         BIGINT       NOT NULL DEFAULT 0,
			ext          VARCHAR(32)  NOT NULL DEFAULT '',
			sha256       CHAR(64)     NOT NULL DEFAULT '' COMMENT '内容摘要，审计/去重/黑名单用',
			kind         TINYINT      NOT NULL DEFAULT 1 COMMENT '1=文件 2=图片',
			created_at   BIGINT       NOT NULL DEFAULT 0,
			PRIMARY KEY (id),
			UNIQUE KEY uk_stored_msg (stored_name, message_id),
			KEY idx_sha256 (sha256),
			KEY idx_created (created_at)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='聊天附件索引(元信息与磁盘回收)'`,
	); err != nil {
		return fmt.Errorf("创建 lc_study_message_files 失败: %w", err)
	}

	return nil
}

// insertChatAttachments 在消息所在事务内登记附件行。
// 与消息 INSERT 同事务，避免已发送附件缺失引用记录而被当作孤儿文件清理。
func insertChatAttachments(tx *sqlx.Tx, messageID int64, msgID string, senderUID, receiverUID int64, atts []chatAttachment, now int64) error {
	for _, a := range atts {
		if a.StoredName == "" {
			continue
		}
		if _, err := tx.Exec(`
			INSERT INTO lc_study_message_files
				(stored_name, message_id, msg_id, sender_uid, receiver_uid, display_name, size, ext, sha256, kind, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE id = id`,
			a.StoredName, messageID, msgID, senderUID, receiverUID,
			a.DisplayName, a.Size, a.Ext, a.SHA256, a.Kind, now); err != nil {
			return fmt.Errorf("登记附件 %s 失败: %w", a.StoredName, err)
		}
	}
	return nil
}

// isChatImageURL 校验一个 URL 是否是本服务颁发的聊天图片地址。
// 规则与 isChatFileURL 一致，仅前缀不同。
func isChatImageURL(u string) bool {
	// 兼容两种形状：本机静态路径 /uploads/chat/<name>，以及启用存储桶后的
	// 绝对地址 <公开域名>/[prefix/]chat/<name>。两者都只接受服务端生成名。
	_, ok := storageObjectName(u, "chat")
	return ok
}

// chatImagePath 把图片落盘名解析为磁盘路径，并确认未逃出图片目录。
func chatImagePath(storedName string) (string, bool) {
	if !isChatImageURL("/uploads/chat/" + storedName) {
		return "", false
	}
	path := filepath.Clean(filepath.Join(chatImageUploadDir, storedName))
	base := filepath.Clean(chatImageUploadDir) + string(os.PathSeparator)
	return path, strings.HasPrefix(path, base)
}

// validateChatImages 校验客户端提交的图片 URL 列表，返回净化后的副本。
//
// 【为什么必须校验】此前发送路径只检查图片数量，完全不校验 URL 形状 ——
// 客户端可传入任意外站地址，前端会直接放进 <img src>，使会话变成
// 钓鱼/追踪像素的投递面（外站服务器能拿到每个查看者的 IP 与时间）。
// 这里只接受服务端自己颁发的 /uploads/chat/ 地址。
func validateChatImages(uid int64, images []string) ([]string, error) {
	if len(images) == 0 {
		return nil, fmt.Errorf("参数错误: images 为空")
	}
	if len(images) > maxChatImages {
		return nil, fmt.Errorf("单次最多发送%d张图片", maxChatImages)
	}
	out := make([]string, 0, len(images))
	for _, u := range images {
		storedName, ok := storageObjectName(u, "chat")
		if !ok || !strings.HasPrefix(storedName, fmt.Sprintf("chat_%d_", uid)) {
			return nil, fmt.Errorf("非法的图片地址")
		}
		var size int64
		if strings.HasPrefix(u, "/uploads/") {
			filePath, ok := chatImagePath(storedName)
			if !ok {
				return nil, fmt.Errorf("非法的图片路径")
			}
			info, err := os.Lstat(filePath)
			if err != nil || !info.Mode().IsRegular() {
				return nil, fmt.Errorf("图片不存在或已失效")
			}
			size = info.Size()
		} else {
			objectSize, exists, err := s3ObjectSize(storageChatImageKey(currentS3Config(), storedName))
			if err != nil || !exists {
				return nil, fmt.Errorf("图片不存在或已失效")
			}
			size = objectSize
		}
		if size <= 0 || size > chatImageMaxSize {
			return nil, fmt.Errorf("图片大小超出5MB限制")
		}
		out = append(out, u)
	}
	return out, nil
}

// buildChatAttachments 把消息里的图片与文件汇总为待登记的附件索引行。
//
// 形状非法的条目被跳过而非报错：发送路径的 validateChatImages/validateChatFiles
// 已经做过强校验，这里跳过只是防御性兜底，不应把已通过校验的消息卡住。
// 大小与摘要取不到时留空 —— 它们用于审计与磁盘回收，不是鉴权依据。
func buildChatAttachments(images []string, files []ChatFileMeta) []chatAttachment {
	atts := make([]chatAttachment, 0, len(images)+len(files))

	for _, u := range images {
		storedName, ok := storageObjectName(u, "chat")
		if !ok {
			continue
		}
		att := chatAttachment{
			StoredName:  storedName,
			DisplayName: storedName, // 图片不保留用户原始名，展示名即落盘名
			Ext:         strings.ToLower(filepath.Ext(storedName)),
			Kind:        chatAttachmentKindImage,
		}
		// 只取 Stat（元数据，无内容读取）。图片经 ProcessImageEx 重编码后落盘，
		// 上传路径没有暂存摘要，因此这里 sha256 会是空串 —— 有意如此，
		// 不能为了补一个审计字段就在同步发送路径上读几十 MB 图片。
		// 仅本机存储能零成本 Stat；对象存储的大小不在发送热路径上查询。
		if path, local := chatImagePath(storedName); local && strings.HasPrefix(u, "/uploads/") {
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				att.Size = info.Size()
			}
		}
		att.SHA256 = cachedChatAttachmentSHA256(storedName)
		atts = append(atts, att)
	}

	for _, f := range files {
		storedName, ok := storageObjectName(f.URL, "chatfile")
		if !ok {
			continue
		}
		att := chatAttachment{
			StoredName:  storedName,
			DisplayName: f.Name,
			Size:        f.Size,
			Ext:         f.Ext,
			Kind:        chatAttachmentKindFile,
		}
		// 文件上传路径用 MultiWriter 顺流算过摘要并暂存，此处必然命中缓存、零 IO。
		// 未命中（Redis 故障 / 超过 TTL）时留空，不读盘补算 —— 见 cachedChatAttachmentSHA256。
		att.SHA256 = cachedChatAttachmentSHA256(storedName)
		atts = append(atts, att)
	}
	return atts
}

// chatAttachmentReferenced 判断某个落盘文件是否已被任何消息引用。
// 供磁盘回收判定"孤儿文件"（上传后从未发送）使用。
func chatAttachmentReferenced(storedName string) bool {
	var cnt int
	if err := db.Get(&cnt,
		"SELECT COUNT(1) FROM lc_study_message_files WHERE stored_name = ? LIMIT 1", storedName); err != nil {
		// 查询失败时保守认为"已被引用"，绝不因为一次 DB 抖动删掉用户文件
		return true
	}
	return cnt > 0
}
