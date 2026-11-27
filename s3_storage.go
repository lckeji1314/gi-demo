package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	"github.com/jmoiron/sqlx"
)

// ================================
// S3 存储桶（个人中心图库/头像 + 聊天图片/文件）
// ================================
//
// 启用 S3 后，本服务只为当前用户生成短时预签名 PUT 地址；浏览器直接把文件传到桶，
// 文件内容不经过本服务。头像完成上传后本服务仅检查对象元数据并更新用户头像地址。
// 关闭 S3 时，既有 multipart 本地上传接口仍可用。
//
// 【对象名】沿用本地目录结构，前缀可配置（默认 uploads）：
//   uploads/chat/<服务端生成名>
//   uploads/chatfile/<服务端生成名>
//   uploads/gallery/<uid>/<服务端生成名>
//   uploads/avatar/<服务端生成名>
// 聊天相关的文件名完全由服务端生成，用户原始名只存在于消息 JSON 中，因此对象名
// 天然不含路径穿越片段；读取侧仍会做一次字符集校验作为纵深防御。
//
// 【URL 形状】数据库与消息里存的是绝对地址（https://公开域名/前缀/...）。
// 关闭 S3 时仍写 /uploads/... 相对地址，历史数据继续由本机静态服务提供，
// 两种数据可以长期共存，无需迁移脚本。

const (
	s3ConfigKeyEnabled   = "s3_enabled"
	s3ConfigKeyEndpoint  = "s3_endpoint"
	s3ConfigKeyRegion    = "s3_region"
	s3ConfigKeyBucket    = "s3_bucket"
	s3ConfigKeyAccessKey = "s3_access_key"
	s3ConfigKeySecretKey = "s3_secret_key"
	s3ConfigKeyPublicURL = "s3_public_url"
	s3ConfigKeyPathStyle = "s3_path_style"
	s3ConfigKeyPrefix    = "s3_prefix"

	s3DefaultRegion  = "us-east-1"
	s3DefaultPrefix  = "uploads"
	s3RequestTimeout = 60 * time.Second
)

// s3StorageConfig 从 lc_study_config 解析出的运行期配置。
type s3StorageConfig struct {
	Enabled    bool
	PathStyle  bool
	Endpoint   string // 形如 https://s3.example.com，AWS 官方可留空
	Region     string
	Bucket     string
	AccessKey  string
	SecretKey  string
	PublicBase string // 自定义公开访问域名（CDN），留空则由 Endpoint/Bucket 推导
	Prefix     string // 对象名前缀，默认 uploads
}

// signature 用于判断配置是否变化而需要重建客户端。密钥只参与摘要，不进日志。
func (c s3StorageConfig) signature() string {
	return fmt.Sprintf("%t|%t|%s|%s|%s|%s|%s|%s|%s",
		c.Enabled, c.PathStyle, c.Endpoint, c.Region, c.Bucket,
		c.AccessKey, c.SecretKey, c.PublicBase, c.Prefix)
}

// 写入与读取使用两套独立缓存槽：两者的 sig 前缀不同，若共用同一个槽，
// 上传后紧接着校验（或反之）会互相驱逐，导致每次调用都重建客户端与 TLS 连接。
var s3ClientState struct {
	mu     sync.Mutex
	sig    string
	client *s3.Client
	cfg    s3StorageConfig
}

var s3ReadClientState struct {
	mu     sync.Mutex
	sig    string
	client *s3.Client
	cfg    s3StorageConfig
}

// s3ConfigMemo 进程内配置快照。
//
// GetConfigFromDB 每次调用都是一次 Redis 往返，而一条聊天消息的发送要校验
// 最多 5 张图 + 5 个文件，逐个调用会把 9 个配置项放大成几十次网络请求。
// 这里加一层 30 秒的进程内缓存：配置变更由 invalidateS3Client 主动失效，
// 其余情况最坏 30 秒后收敛，对开关类配置完全够用。
var s3ConfigMemo struct {
	mu      sync.RWMutex
	loaded  time.Time
	cfg     s3StorageConfig
	hasData bool
}

const s3ConfigMemoTTL = 30 * time.Second

// loadS3StorageConfig 读取配置（带进程内缓存）。
func loadS3StorageConfig() s3StorageConfig {
	s3ConfigMemo.mu.RLock()
	if s3ConfigMemo.hasData && time.Since(s3ConfigMemo.loaded) < s3ConfigMemoTTL {
		cfg := s3ConfigMemo.cfg
		s3ConfigMemo.mu.RUnlock()
		return cfg
	}
	s3ConfigMemo.mu.RUnlock()

	cfg := readS3StorageConfig()

	s3ConfigMemo.mu.Lock()
	s3ConfigMemo.cfg = cfg
	s3ConfigMemo.loaded = time.Now()
	s3ConfigMemo.hasData = true
	s3ConfigMemo.mu.Unlock()
	return cfg
}

// readS3StorageConfig 逐项读库（经 Redis 缓存）。
//
// db 为 nil 表示进程尚未完成存储初始化（单元测试、启动早期）：此时一律按
// "未启用" 处理，绝不因为读不到配置而 panic。
func readS3StorageConfig() s3StorageConfig {
	if db == nil {
		return s3StorageConfig{Region: s3DefaultRegion, Prefix: s3DefaultPrefix}
	}
	get := func(key string) string {
		v, err := GetConfigFromDB(key)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(v)
	}

	cfg := s3StorageConfig{
		Enabled:    s3Truthy(get(s3ConfigKeyEnabled)),
		PathStyle:  s3Truthy(get(s3ConfigKeyPathStyle)),
		Endpoint:   strings.TrimRight(get(s3ConfigKeyEndpoint), "/"),
		Region:     get(s3ConfigKeyRegion),
		Bucket:     get(s3ConfigKeyBucket),
		AccessKey:  get(s3ConfigKeyAccessKey),
		SecretKey:  get(s3ConfigKeySecretKey),
		PublicBase: strings.TrimRight(get(s3ConfigKeyPublicURL), "/"),
		Prefix:     sanitizeS3Prefix(get(s3ConfigKeyPrefix)),
	}
	if cfg.Region == "" {
		cfg.Region = s3DefaultRegion
	}
	return cfg
}

// s3Truthy 解析开关型配置，兼容前端历史写法（1/true/yes）。
func s3Truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// sanitizeS3Prefix 规整对象前缀：去掉首尾斜杠与空白，去掉 . / .. 段。
func sanitizeS3Prefix(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return s3DefaultPrefix
	}
	parts := make([]string, 0, 4)
	for _, seg := range strings.Split(p, "/") {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		parts = append(parts, seg)
	}
	if len(parts) == 0 {
		return s3DefaultPrefix
	}
	return strings.Join(parts, "/")
}

func newS3Client(cfg s3StorageConfig) *s3.Client {
	opts := s3.Options{
		Region:       cfg.Region,
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		UsePathStyle: cfg.PathStyle,
		// 第三方兼容实现（MinIO、七牛、R2 等）对 AWS SDK v2 的默认
		// CRC32 校验和头支持不一，按需才计算可避免 PutObject 被直接拒绝。
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if cfg.Endpoint != "" {
		opts.BaseEndpoint = aws.String(cfg.Endpoint)
	}
	return s3.New(opts)
}

// s3Storage 返回当前配置与客户端；未启用时 client 为 nil。
func s3Storage() (s3StorageConfig, *s3.Client) {
	cfg := loadS3StorageConfig()
	if !cfg.Enabled {
		return cfg, nil
	}

	sig := cfg.signature()
	s3ClientState.mu.Lock()
	defer s3ClientState.mu.Unlock()
	if s3ClientState.client != nil && s3ClientState.sig == sig {
		return cfg, s3ClientState.client
	}
	client := newS3Client(cfg)
	s3ClientState.sig = sig
	s3ClientState.client = client
	s3ClientState.cfg = cfg
	return cfg, client
}

// currentS3Config 供 URL 校验等只读场景使用；未启用时返回零值。
func currentS3Config() s3StorageConfig {
	cfg, _ := s3Storage()
	return cfg
}

// storageEnabled 存储桶是否接管个人中心与聊天附件。
func storageEnabled() bool {
	cfg := currentS3Config()
	return cfg.Enabled && cfg.Bucket != "" && cfg.AccessKey != "" && cfg.SecretKey != ""
}

// invalidateS3Client 配置保存后丢弃缓存的客户端，下次访问按新配置重建。
func invalidateS3Client() {
	s3ClientState.mu.Lock()
	s3ClientState.sig = ""
	s3ClientState.client = nil
	s3ClientState.mu.Unlock()

	s3ReadClientState.mu.Lock()
	s3ReadClientState.sig = ""
	s3ReadClientState.client = nil
	s3ReadClientState.mu.Unlock()

	s3ConfigMemo.mu.Lock()
	s3ConfigMemo.hasData = false
	s3ConfigMemo.mu.Unlock()
}

// ================================
// 对象名与访问地址
// ================================

// s3ObjectKey 组装对象名：<prefix>/<parts...>。
func s3ObjectKey(cfg s3StorageConfig, parts ...string) string {
	clean := make([]string, 0, len(parts)+1)
	clean = append(clean, cfg.Prefix)
	for _, p := range parts {
		p = strings.Trim(p, "/")
		if p != "" {
			clean = append(clean, p)
		}
	}
	return strings.Join(clean, "/")
}

func storageChatImageKey(cfg s3StorageConfig, name string) string {
	return s3ObjectKey(cfg, "chat", name)
}

func storageChatFileKey(cfg s3StorageConfig, name string) string {
	return s3ObjectKey(cfg, "chatfile", name)
}

func storageGalleryKey(cfg s3StorageConfig, uid int64, name string) string {
	return s3ObjectKey(cfg, "gallery", fmt.Sprintf("%d", uid), name)
}

func storageAvatarKey(cfg s3StorageConfig, name string) string {
	return s3ObjectKey(cfg, "avatar", name)
}

// splitS3Endpoint 拆出协议与主机；未配置 Endpoint 时返回 AWS 官方域名。
func splitS3Endpoint(endpoint, region string) (string, string) {
	scheme, host := "https", ""
	if endpoint != "" {
		if idx := strings.Index(endpoint, "://"); idx > 0 {
			scheme = strings.ToLower(endpoint[:idx])
			host = endpoint[idx+3:]
		} else {
			host = endpoint
		}
	}
	host = strings.TrimRight(host, "/")
	if host == "" {
		host = "s3." + region + ".amazonaws.com"
	}
	return scheme, host
}

// escapeS3Key 逐段做百分号编码，保留 "/" 作为层级分隔。
func escapeS3Key(key string) string {
	segs := strings.Split(key, "/")
	for i, seg := range segs {
		segs[i] = url.PathEscape(seg)
	}
	return strings.Join(segs, "/")
}

// objectURL 生成对象的公开访问地址。
// 优先级：自定义公开域名 > 路径风格 / 虚拟主机风格推导。
func (c s3StorageConfig) objectURL(key string) string {
	key = strings.Trim(key, "/")
	if key == "" {
		return ""
	}
	if c.PublicBase != "" {
		return c.PublicBase + "/" + escapeS3Key(key)
	}
	scheme, host := splitS3Endpoint(c.Endpoint, c.Region)
	if c.PathStyle {
		return scheme + "://" + host + "/" + c.Bucket + "/" + escapeS3Key(key)
	}
	if c.Bucket != "" && strings.HasPrefix(host, c.Bucket+".") {
		return scheme + "://" + host + "/" + escapeS3Key(key)
	}
	return scheme + "://" + c.Bucket + "." + host + "/" + escapeS3Key(key)
}

// ownedHosts 列出所有可能出现在对象地址里的主机名，用于校验客户端回传的 URL。
func (c s3StorageConfig) ownedHosts() map[string]struct{} {
	hosts := make(map[string]struct{}, 6)
	add := func(h string) {
		h = strings.ToLower(strings.TrimSpace(h))
		if h != "" {
			hosts[h] = struct{}{}
		}
	}
	if c.PublicBase != "" {
		if u, err := url.Parse(c.PublicBase); err == nil {
			add(u.Host)
		}
	}
	_, host := splitS3Endpoint(c.Endpoint, c.Region)
	add(host)
	if c.Bucket != "" {
		add(c.Bucket + "." + host)
		add(c.Bucket + ".s3." + c.Region + ".amazonaws.com")
	}
	add("s3." + c.Region + ".amazonaws.com")
	return hosts
}

// keyFromURL 把一个本桶对象地址还原为对象名。
func (c s3StorageConfig) keyFromURL(raw string) (string, bool) {
	// 不检查 Enabled：管理员关闭存储桶后，历史消息里的桶地址仍需能通过校验，
	// 否则用户无法再转发/重发既有附件。桶名与公开域名是判断归属的唯一依据。
	if raw == "" || (c.Bucket == "" && c.PublicBase == "") {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", false
	}
	if _, ok := c.ownedHosts()[strings.ToLower(parsed.Host)]; !ok {
		return "", false
	}
	p := strings.TrimPrefix(parsed.EscapedPath(), "/")
	if decoded, unescapeErr := url.PathUnescape(p); unescapeErr == nil {
		p = decoded
	}
	p = strings.Trim(p, "/")
	if p == "" {
		return "", false
	}
	// 路径风格地址的首段是桶名，去掉后才与对象名对齐
	if c.PublicBase == "" && c.Bucket != "" {
		if p == c.Bucket {
			return "", false
		}
		if strings.HasPrefix(p, c.Bucket+"/") {
			p = strings.TrimPrefix(p, c.Bucket+"/")
		}
	}
	return p, true
}

// safeStoredName 校验服务端生成名的字符集，与本地路径校验保持同一标准。
func safeStoredName(name string) bool {
	if name == "" || len(name) > 200 || strings.Contains(name, "..") || strings.HasPrefix(name, ".") {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '_', r == '-', r == '.':
		default:
			return false
		}
	}
	return true
}

// storageObjectName 从 /uploads/<sub>/<name> 或本桶对象地址中取出 <name>。
// 返回的名称已通过 safeStoredName 校验。
func storageObjectName(raw, sub string) (string, bool) {
	if raw == "" {
		return "", false
	}
	localPrefix := "/uploads/" + sub + "/"
	if strings.HasPrefix(raw, localPrefix) {
		name := strings.TrimPrefix(raw, localPrefix)
		return name, safeStoredName(name)
	}
	cfg := currentS3Config()
	key, ok := cfg.keyFromURL(raw)
	if !ok {
		return "", false
	}
	wantPrefix := cfg.Prefix + "/" + sub + "/"
	if !strings.HasPrefix(key, wantPrefix) {
		return "", false
	}
	name := strings.TrimPrefix(key, wantPrefix)
	return name, safeStoredName(name)
}

// ================================
// 对象读写
// ================================

func s3RequestContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), s3RequestTimeout)
}

// s3PutObject 写入单个对象。body 必须是可 Seek 的（字节切片或文件），
// AWS SDK 在重试与校验和计算时需要倒回读取位置。
func s3PutObject(ctx context.Context, client *s3.Client, cfg s3StorageConfig, key string, body io.Reader, size int64, contentType, cacheControl, disposition string) error {
	if client == nil || cfg.Bucket == "" {
		return errors.New("S3 存储未启用")
	}
	in := &s3.PutObjectInput{
		Bucket: aws.String(cfg.Bucket),
		Key:    aws.String(key),
		Body:   body,
	}
	if size > 0 {
		in.ContentLength = aws.Int64(size)
	}
	if contentType != "" {
		in.ContentType = aws.String(contentType)
	}
	if cacheControl != "" {
		in.CacheControl = aws.String(cacheControl)
	}
	if disposition != "" {
		in.ContentDisposition = aws.String(disposition)
	}
	_, err := client.PutObject(ctx, in)
	return err
}

// s3PutReader 以字节切片形式写入对象（图片处理后的结果都在这条路径上）。
func s3PutReader(data []byte, key, contentType, cacheControl string) error {
	cfg, client := s3Storage()
	if client == nil {
		return errors.New("S3 存储未启用")
	}
	ctx, cancel := s3RequestContext()
	defer cancel()
	return s3PutObject(ctx, client, cfg, key, bytes.NewReader(data), int64(len(data)), contentType, cacheControl, "")
}

// s3PutFile 以本地文件形式写入对象；写完由调用方决定是否删除本地副本。
func s3PutFile(localPath, key, contentType, cacheControl, disposition string) error {
	cfg, client := s3Storage()
	if client == nil {
		return errors.New("S3 存储未启用")
	}
	f, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	ctx, cancel := s3RequestContext()
	defer cancel()
	return s3PutObject(ctx, client, cfg, key, f, info.Size(), contentType, cacheControl, disposition)
}

// s3ReadClient 返回只读操作使用的客户端。
//
// 与 s3Storage 的区别：不检查 Enabled。管理员关闭存储桶后，历史消息里仍然
// 保存着桶地址，发送路径必须能继续对它们做 HeadObject 校验（大小与存在性），
// 否则用户无法再转发既有附件。只要桶名与密钥仍在，客户端就是可用的。
func s3ReadClient() (s3StorageConfig, *s3.Client) {
	cfg := loadS3StorageConfig()
	if cfg.Bucket == "" || cfg.AccessKey == "" || cfg.SecretKey == "" {
		return cfg, nil
	}
	sig := cfg.signature()
	s3ReadClientState.mu.Lock()
	defer s3ReadClientState.mu.Unlock()
	if s3ReadClientState.client != nil && s3ReadClientState.sig == sig {
		return cfg, s3ReadClientState.client
	}
	client := newS3Client(cfg)
	s3ReadClientState.sig = sig
	s3ReadClientState.client = client
	s3ReadClientState.cfg = cfg
	return cfg, client
}

// s3ObjectSize 返回对象大小；对象不存在时 exists=false。
func s3ObjectSize(key string) (size int64, exists bool, err error) {
	cfg, client := s3ReadClient()
	if client == nil {
		return 0, false, errors.New("S3 存储未启用")
	}
	ctx, cancel := s3RequestContext()
	defer cancel()
	out, err := client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if s3IsNotFound(err) {
			return 0, false, nil
		}
		return 0, false, err
	}
	if out.ContentLength == nil {
		return 0, true, nil
	}
	return *out.ContentLength, true, nil
}

// s3DeleteObject 删除单个对象；对象不存在视为成功。
func s3DeleteObject(key string) error {
	cfg, client := s3Storage()
	if client == nil {
		return errors.New("S3 存储未启用")
	}
	ctx, cancel := s3RequestContext()
	defer cancel()
	_, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil && s3IsNotFound(err) {
		return nil
	}
	return err
}

// s3ObjectInfo 列表项。
type s3ObjectInfo struct {
	Key          string
	Name         string
	Size         int64
	LastModified time.Time
}

// s3ListPrefix 列出前缀下的全部对象（自动翻页，单次调用最多 1000 个一页）。
func s3ListPrefix(prefix string) ([]s3ObjectInfo, error) {
	cfg, client := s3Storage()
	if client == nil {
		return nil, errors.New("S3 存储未启用")
	}
	ctx, cancel := s3RequestContext()
	defer cancel()

	out := make([]s3ObjectInfo, 0, 32)
	var token *string
	for {
		page, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket:            aws.String(cfg.Bucket),
			Prefix:            aws.String(prefix),
			ContinuationToken: token,
		})
		if err != nil {
			return nil, err
		}
		for _, obj := range page.Contents {
			if obj.Key == nil {
				continue
			}
			key := *obj.Key
			name := key[strings.LastIndex(key, "/")+1:]
			if name == "" {
				continue
			}
			info := s3ObjectInfo{Key: key, Name: name}
			if obj.Size != nil {
				info.Size = *obj.Size
			}
			if obj.LastModified != nil {
				info.LastModified = *obj.LastModified
			}
			out = append(out, info)
		}
		if page.IsTruncated == nil || !*page.IsTruncated || page.NextContinuationToken == nil {
			break
		}
		token = page.NextContinuationToken
	}
	return out, nil
}

// s3Ping 用 HeadBucket 验证配置是否可用，供后台"测试连接"使用。
func s3Ping(cfg s3StorageConfig) error {
	if cfg.Bucket == "" {
		return errors.New("存储桶名称不能为空")
	}
	if cfg.AccessKey == "" || cfg.SecretKey == "" {
		return errors.New("Access Key 与 Secret Key 不能为空")
	}
	client := newS3Client(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(cfg.Bucket)}); err != nil {
		return err
	}
	return nil
}

// s3IsNotFound 判断错误是否为"对象/桶不存在"。
// 兼容 AWS 的 NoSuchKey/NotFound 与部分兼容实现的 "StatusCode: 404" 文案。
func s3IsNotFound(err error) bool {
	if err == nil {
		return false
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NotFound", "NoSuchKey", "NoSuchBucket", "404":
			return true
		}
	}
	return strings.Contains(err.Error(), "StatusCode: 404")
}

// logS3Error 统一记录存储桶错误，避免把密钥带进日志。
func logS3Error(action, key string, err error) {
	if err == nil {
		return
	}
	log.Printf("[s3] %s 失败 key=%s err=%v", action, key, err)
}

// ================================
// 配置校验与脱敏
// ================================

// s3SecretConfigured 供后台回显"已保存密钥"。
func s3SecretConfigured() bool {
	v, err := GetConfigFromDB(s3ConfigKeySecretKey)
	return err == nil && strings.TrimSpace(v) != ""
}

// prepareS3ConfigUpdate 在事务内补齐"密钥留空表示不修改"的语义，
// 并校验开关、桶名、前缀与地址格式，避免把不可用的配置写进库。
//
// 与 Turnstile 的处理一致：任何一项变更都必须读一次旧值做合并，
// 否则前端把掩码后的空串写回会直接清空密钥。
func prepareS3ConfigUpdate(ctx context.Context, tx *sqlx.Tx, items []ConfigRow) ([]ConfigRow, error) {
	keys := map[string]bool{
		s3ConfigKeyEnabled: true, s3ConfigKeyEndpoint: true, s3ConfigKeyRegion: true,
		s3ConfigKeyBucket: true, s3ConfigKeyAccessKey: true, s3ConfigKeySecretKey: true,
		s3ConfigKeyPublicURL: true, s3ConfigKeyPathStyle: true, s3ConfigKeyPrefix: true,
	}
	changed := false
	for _, item := range items {
		if keys[CleanStr(item.ConfigKey)] {
			changed = true
			break
		}
	}
	if !changed {
		return items, nil
	}

	var saved []ConfigRow
	if err := tx.SelectContext(ctx, &saved, `SELECT config_key, config_value FROM lc_study_config
		WHERE config_key IN ('s3_enabled','s3_endpoint','s3_region','s3_bucket','s3_access_key',
			's3_secret_key','s3_public_url','s3_path_style','s3_prefix') FOR UPDATE`); err != nil {
		return nil, fmt.Errorf("读取 S3 存储配置失败")
	}
	values := map[string]string{}
	for _, row := range saved {
		values[row.ConfigKey] = row.ConfigValue
	}

	updated := make([]ConfigRow, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		key, value := CleanStr(item.ConfigKey), CleanStr(item.ConfigValue)
		if !keys[key] {
			updated = append(updated, item)
			continue
		}
		if seen[key] {
			return nil, fmt.Errorf("S3 存储配置项重复")
		}
		seen[key] = true

		switch key {
		case s3ConfigKeySecretKey:
			// 留空 = 保留已保存的密钥，与 Turnstile 行为一致
			if value == "" {
				continue
			}
		case s3ConfigKeyEnabled, s3ConfigKeyPathStyle:
			if value != "" && value != "0" && value != "1" && !strings.EqualFold(value, "true") && !strings.EqualFold(value, "false") {
				return nil, fmt.Errorf("S3 开关配置只能是 0 或 1")
			}
			if strings.EqualFold(value, "true") {
				value = "1"
			} else if strings.EqualFold(value, "false") {
				value = "0"
			}
		case s3ConfigKeyPrefix:
			value = sanitizeS3Prefix(value)
		case s3ConfigKeyEndpoint, s3ConfigKeyPublicURL:
			if value != "" {
				parsed, err := url.Parse(value)
				if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
					return nil, fmt.Errorf("%s 必须是 http(s) 地址", key)
				}
				value = strings.TrimRight(value, "/")
			}
		}
		values[key] = value
		updated = append(updated, ConfigRow{ConfigKey: key, ConfigValue: value})
	}

	enabled := s3Truthy(values[s3ConfigKeyEnabled])
	if enabled {
		bucket := strings.TrimSpace(values[s3ConfigKeyBucket])
		if bucket == "" {
			return nil, fmt.Errorf("启用 S3 存储前请填写存储桶名称")
		}
		if !validS3BucketName(bucket) {
			return nil, fmt.Errorf("存储桶名称格式不正确")
		}
		if strings.TrimSpace(values[s3ConfigKeyAccessKey]) == "" || strings.TrimSpace(values[s3ConfigKeySecretKey]) == "" {
			return nil, fmt.Errorf("启用 S3 存储前请填写 Access Key 与 Secret Key")
		}
	}
	return updated, nil
}

// validS3BucketName 按 AWS 通用规则校验：3~63 位小写字母/数字/点/连字符，
// 以字母或数字开头结尾，不含连续的相邻点。
func validS3BucketName(name string) bool {
	if len(name) < 3 || len(name) > 63 {
		return false
	}
	if strings.Contains(name, "..") {
		return false
	}
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '.' || r == '-':
			if i == 0 || i == len(name)-1 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// ================================
// 内容类型
// ================================

// imageContentType 依据服务端生成的后缀给出 Content-Type。
// 图片都经过 ProcessImageEx 重编码，后缀只会是 .jpg/.png，因此无需通用 mime 表。
func imageContentType(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return "image/jpeg"
	}
}

// chatFileContentType 聊天附件统一按二进制下载：对象存储端也设置 attachment，
// 浏览器从桶地址下载时同样不会把 html/php 之类渲染成页面。
func chatFileContentType() string {
	return "application/octet-stream"
}

// ================================
// 后台配置接口
// ================================

// s3ConfigStatusHandler 返回存储桶当前状态（不含任何密钥明文）[GET] /api/system/config/s3/status
func s3ConfigStatusHandler(w http.ResponseWriter, r *http.Request) {
	cfg := loadS3StorageConfig()
	sendSuccess(w, map[string]interface{}{
		"enabled":          cfg.Enabled && storageEnabled(),
		"bucket":           cfg.Bucket,
		"region":           cfg.Region,
		"endpoint":         cfg.Endpoint,
		"publicUrl":        cfg.PublicBase,
		"pathStyle":        cfg.PathStyle,
		"prefix":           cfg.Prefix,
		"secretConfigured": s3SecretConfigured(),
	}, "查询成功")
}

// s3TestHandler 使用当前已保存的配置做一次 HeadBucket 连通性检查
// [POST] /api/system/config/s3/test
func s3TestHandler(w http.ResponseWriter, r *http.Request) {
	if !storageEnabled() {
		sendError(w, "请先保存并启用 S3 存储配置", 400)
		return
	}
	cfg := currentS3Config()
	if err := s3Ping(cfg); err != nil {
		logS3Error("测试连接", cfg.Bucket, err)
		sendError(w, "连接存储桶失败，请检查地址、区域、桶名与密钥", 400)
		return
	}
	sendSuccess(w, map[string]interface{}{
		"bucket": cfg.Bucket,
		"prefix": cfg.Prefix,
	}, "连接成功")
}
