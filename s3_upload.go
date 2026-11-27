package main

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
)

const s3UploadURLTTL = 5 * time.Minute

type s3UploadPresignRequest struct {
	Kind        string `json:"kind"`
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
}

type s3UploadPresignResponse struct {
	Enabled   bool              `json:"enabled"`
	UploadURL string            `json:"uploadUrl,omitempty"`
	Method    string            `json:"method,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	URL       string            `json:"url,omitempty"`
	Filename  string            `json:"filename,omitempty"`
	Name      string            `json:"name,omitempty"`
	Ext       string            `json:"ext,omitempty"`
	Size      int64             `json:"size,omitempty"`
}

func uploadExtension(filename, contentType string) string {
	filename = strings.ReplaceAll(filename, "\\", "/")
	ext := strings.ToLower(filepath.Ext(filepath.Base(filename)))
	if len(ext) > 20 || strings.TrimPrefix(ext, ".") == "" {
		ext = ""
	} else if !safeStoredName("x" + ext) {
		ext = ""
	}
	if ext != "" {
		return ext
	}
	if parsed, _, err := mime.ParseMediaType(contentType); err == nil {
		switch parsed {
		case "image/jpeg":
			return ".jpg"
		case "image/png":
			return ".png"
		case "image/webp":
			return ".webp"
		case "image/gif":
			return ".gif"
		case "image/avif":
			return ".avif"
		case "image/bmp":
			return ".bmp"
		case "image/svg+xml":
			return ".svg"
		case "image/tiff":
			return ".tiff"
		}
	}
	return ""
}

func safeUploadContentType(value string) string {
	if len(value) > 128 || strings.ContainsAny(value, "\r\n") {
		return "application/octet-stream"
	}
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil || mediaType == "" {
		return "application/octet-stream"
	}
	return mediaType
}

func uploadContentType(value, filename string) string {
	contentType := safeUploadContentType(value)
	if contentType != "application/octet-stream" {
		return contentType
	}
	if extension := uploadExtension(filename, value); extension != "" {
		if inferred := mime.TypeByExtension(extension); inferred != "" {
			if mediaType, _, err := mime.ParseMediaType(inferred); err == nil {
				return mediaType
			}
		}
	}
	return contentType
}

func presignUserUpload(ctx context.Context, cfg s3StorageConfig, uid int64, input s3UploadPresignRequest) (s3UploadPresignResponse, error) {
	if uid <= 0 {
		return s3UploadPresignResponse{}, fmt.Errorf("用户身份无效")
	}
	if input.Size <= 0 {
		return s3UploadPresignResponse{}, fmt.Errorf("文件不能为空")
	}
	if input.Filename == "" || len(input.Filename) > 1024 {
		return s3UploadPresignResponse{}, fmt.Errorf("文件名无效")
	}

	name := ""
	ext := uploadExtension(input.Filename, input.ContentType)
	now := time.Now().UnixMilli()
	token := strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	var key, contentType, disposition string
	switch input.Kind {
	case "gallery":
		if input.Size > 5<<20 {
			return s3UploadPresignResponse{}, fmt.Errorf("图库图片不能超过 5MB")
		}
		name = fmt.Sprintf("%d_%d_%s%s", now, uid%10000, token, ext)
		key = storageGalleryKey(cfg, uid, name)
		contentType = uploadContentType(input.ContentType, input.Filename)
	case "avatar":
		if input.Size > 5<<20 {
			return s3UploadPresignResponse{}, fmt.Errorf("头像不能超过 5MB")
		}
		name = fmt.Sprintf("avatar_%d_%d_%s%s", uid, time.Now().UnixNano(), token, ext)
		key = storageAvatarKey(cfg, name)
		contentType = uploadContentType(input.ContentType, input.Filename)
	case "chat":
		if input.Size > chatImageMaxSize {
			return s3UploadPresignResponse{}, fmt.Errorf("聊天图片不能超过 5MB")
		}
		name = fmt.Sprintf("chat_%d_%d_%s%s", uid, now, token, ext)
		key = storageChatImageKey(cfg, name)
		contentType = uploadContentType(input.ContentType, input.Filename)
	case "chatfile":
		if input.Size > chatFileMaxSize {
			return s3UploadPresignResponse{}, fmt.Errorf("聊天文件不能超过 20MB")
		}
		displayName := sanitizeChatFileName(input.Filename)
		if displayName == "" {
			displayName = "file"
		}
		ext = strings.ToLower(filepath.Ext(displayName))
		if len(ext) > 20 || !safeStoredName("x"+ext) {
			ext = ""
		}
		name = fmt.Sprintf("file_%d_%d_%s%s", uid, now, token, ext)
		key = storageChatFileKey(cfg, name)
		contentType = chatFileContentType()
		disposition = chatFileDispositionValue(displayName, name)
		input.Filename = displayName
	default:
		return s3UploadPresignResponse{}, fmt.Errorf("不支持的上传类型")
	}

	put := &s3.PutObjectInput{
		Bucket:       stringPtr(cfg.Bucket),
		Key:          stringPtr(key),
		ContentType:  stringPtr(contentType),
		CacheControl: stringPtr("public, max-age=2592000, immutable"),
	}
	if disposition != "" {
		put.ContentDisposition = stringPtr(disposition)
	}

	presigner := s3.NewPresignClient(newS3Client(cfg))
	presigned, err := presigner.PresignPutObject(ctx, put, func(options *s3.PresignOptions) {
		options.Expires = s3UploadURLTTL
	})
	if err != nil {
		return s3UploadPresignResponse{}, err
	}

	headers := make(map[string]string)
	for key, values := range presigned.SignedHeader {
		if strings.EqualFold(key, "host") || len(values) == 0 {
			continue
		}
		headers[key] = strings.Join(values, ", ")
	}
	headers["Content-Type"] = contentType
	return s3UploadPresignResponse{
		Enabled:   true,
		UploadURL: presigned.URL,
		Method:    presigned.Method,
		Headers:   headers,
		URL:       cfg.objectURL(key),
		Filename:  name,
		Name:      input.Filename,
		Ext:       strings.ToLower(filepath.Ext(input.Filename)),
		Size:      input.Size,
	}, nil
}

func stringPtr(value string) *string { return &value }

func uploadPresignHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var input s3UploadPresignRequest
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		sendError(w, "上传参数无效", http.StatusBadRequest)
		return
	}
	uid := mustGetUID(r)
	if uid <= 0 {
		sendError(w, "登录状态无效", http.StatusUnauthorized)
		return
	}

	cfg := loadS3StorageConfig()
	if !cfg.Enabled {
		sendSuccess(w, s3UploadPresignResponse{Enabled: false}, "使用本地上传")
		return
	}
	if cfg.Bucket == "" || cfg.AccessKey == "" || cfg.SecretKey == "" {
		sendError(w, "S3 配置不完整，无法生成上传地址", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	presigned, err := presignUserUpload(ctx, cfg, uid, input)
	if err != nil {
		sendError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if input.Kind == "gallery" {
		count, err := countStoredGalleryImages(uid)
		if err != nil {
			sendError(w, "读取图库失败", http.StatusInternalServerError)
			return
		}
		if count >= getGalleryMaxLimit() {
			sendError(w, "图库已达上限", http.StatusBadRequest)
			return
		}
	}
	switch input.Kind {
	case "avatar", "gallery":
	case "chat":
		if allowed, message := allowChatImageUpload(uid, 1); !allowed {
			sendError(w, message, http.StatusTooManyRequests)
			return
		}
	case "chatfile":
		if allowed, message := allowChatFileUpload(uid, 1); !allowed {
			sendError(w, message, http.StatusTooManyRequests)
			return
		}
	}
	sendSuccess(w, presigned, "已生成上传地址")
}

func rejectMultipartWhenS3Enabled(w http.ResponseWriter) bool {
	if !loadS3StorageConfig().Enabled {
		return false
	}
	sendError(w, "S3 已启用，请使用预签名地址直接上传", http.StatusConflict)
	return true
}

func completeGalleryUploadHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var input struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.URL == "" {
		sendError(w, "上传结果无效", http.StatusBadRequest)
		return
	}
	uid := mustGetUID(r)
	cfg := loadS3StorageConfig()
	if !cfg.Enabled || !storageEnabled() {
		sendError(w, "S3 存储未启用", http.StatusBadRequest)
		return
	}
	if strings.HasPrefix(input.URL, "/uploads/") {
		sendError(w, "图库图片必须上传到存储桶", http.StatusBadRequest)
		return
	}
	key, ok := cfg.keyFromURL(input.URL)
	wantPrefix := fmt.Sprintf("%s/gallery/%d/", cfg.Prefix, uid)
	if !ok || !strings.HasPrefix(key, wantPrefix) {
		sendError(w, "图库地址无效", http.StatusBadRequest)
		return
	}
	name := strings.TrimPrefix(key, wantPrefix)
	if !safeStoredName(name) {
		sendError(w, "图库地址无效", http.StatusBadRequest)
		return
	}
	size, exists, err := s3ObjectSize(key)
	if err != nil || !exists {
		sendError(w, "图库上传失败", http.StatusBadRequest)
		return
	}
	if size <= 0 || size > 5<<20 {
		_ = s3DeleteObject(key)
		sendError(w, "图库图片不能超过 5MB", http.StatusBadRequest)
		return
	}
	sendSuccess(w, map[string]interface{}{"url": cfg.objectURL(key), "size": size}, "上传完成")
}

func completeAvatarUploadHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var input struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.URL == "" {
		sendError(w, "上传结果无效", http.StatusBadRequest)
		return
	}
	uid := mustGetUID(r)
	cfg := loadS3StorageConfig()
	if !cfg.Enabled || !storageEnabled() {
		sendError(w, "S3 存储未启用", http.StatusBadRequest)
		return
	}
	if strings.HasPrefix(input.URL, "/uploads/") {
		sendError(w, "头像必须上传到存储桶", http.StatusBadRequest)
		return
	}
	name, ok := storageObjectName(input.URL, "avatar")
	if !ok || !strings.HasPrefix(name, fmt.Sprintf("avatar_%d_", uid)) {
		sendError(w, "头像地址无效", http.StatusBadRequest)
		return
	}
	key := storageAvatarKey(cfg, name)
	size, exists, err := s3ObjectSize(key)
	if err != nil || !exists || size <= 0 || size > 5<<20 {
		sendError(w, "头像上传失败或文件大小超限", http.StatusBadRequest)
		return
	}
	if db == nil {
		sendError(w, "保存头像失败", http.StatusServiceUnavailable)
		return
	}
	avatarURL := cfg.objectURL(key)
	if _, err := db.Exec("UPDATE lc_study_user SET avatar = ? WHERE uid = ?", avatarURL, uid); err != nil {
		sendError(w, "保存头像失败", http.StatusInternalServerError)
		return
	}
	invalidateUserCache(uid)
	sendSuccess(w, map[string]string{"url": avatarURL}, "头像更新成功")
}
