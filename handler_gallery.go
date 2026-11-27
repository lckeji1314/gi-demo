package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	json "github.com/json-iterator/go"
)

// ================================
// 用户图库接口（纯文件系统，无数据库）
// ================================

const galleryBaseDir = "./uploads"

// 默认图片名称（不可删除）
const defaultGalleryImage = "wk.png"

// getGalleryMaxLimit 获取图库最大上传数量（从配置缓存读取，默认15）
func getGalleryMaxLimit() int {
	if val, err := GetConfigFromDB("gallery_max_limit"); err == nil && val != "" {
		if n, parseErr := strconv.Atoi(val); parseErr == nil && n > 0 {
			return n
		}
	}
	return 15 // 修正注释与代码保持一致
}

// uploadGalleryImageHandler 上传用户图库图片（支持多文件，串行安全处理）
func uploadGalleryImageHandler(w http.ResponseWriter, r *http.Request) {
	if rejectMultipartWhenS3Enabled(w) {
		return
	}
	uid := mustGetUID(r)

	// ---------- 请求体大小限制 ----------
	// 注意：如果你允许多文件上传，5MB 的总请求体限制可能偏小，如果需要可适当调大，例如 50<<20 (50MB)
	r.Body = http.MaxBytesReader(w, r.Body, 50<<20)
	if err := r.ParseMultipartForm(50 << 20); err != nil {
		sendError(w, "文件大小超出限制或请求格式错误", 400)
		return
	}

	// ---------- 获取图库最大数量 ----------
	maxGalleryImages := getGalleryMaxLimit()

	// ---------- 获取当前已上传数量 ----------
	uploadDir := fmt.Sprintf("%s/%d", galleryBaseDir, uid)
	useS3 := storageEnabled()
	s3Cfg := s3StorageConfig{}
	if useS3 {
		s3Cfg = currentS3Config()
	} else {
		// 确保目录存在
		os.MkdirAll(uploadDir, 0755)
	}

	currentCount, errCount := countStoredGalleryImages(uid)
	if errCount != nil {
		sendError(w, "读取图库失败", 500)
		return
	}

	// ---------- 获取上传文件 ----------
	form := r.MultipartForm
	if form == nil || form.File == nil {
		sendError(w, "未找到上传文件", 400)
		return
	}
	fileHeaders := form.File["files"]
	if len(fileHeaders) == 0 {
		fileHeaders = form.File["file"] // 兼容单文件字段
	}
	if len(fileHeaders) == 0 {
		sendError(w, "未找到上传文件", 400)
		return
	}

	// ---------- 串行处理文件 ----------
	type resultItem struct {
		Index    int    `json:"index"`
		Filename string `json:"filename"`
		Path     string `json:"path"`
		OK       bool   `json:"ok"`
		Err      string `json:"err,omitempty"`
	}

	results := make([]resultItem, 0, len(fileHeaders))
	actualUploaded := 0

	for i, header := range fileHeaders {
		// 1. 检查容量限制
		if currentCount >= maxGalleryImages {
			results = append(results, resultItem{
				Index:    i,
				Filename: header.Filename,
				OK:       false,
				Err:      fmt.Sprintf("图库已达上限（%d张）", maxGalleryImages),
			})
			continue
		}

		// 2. 打开文件
		file, err := header.Open()
		if err != nil {
			results = append(results, resultItem{Index: i, Filename: header.Filename, OK: false, Err: "无法读取文件"})
			continue
		}

		// 3. 安全处理图片（自动格式：不透明 JPEG / 含透明 PNG，限制最大边长直接减小落盘体积）
		encoded, ext, err := ProcessImageEx(file, ImageOption{
			MaxSize: 5 << 20, // 单文件最大 5MB
			Allowed: []string{"image/jpeg", "image/png", "image/webp"},
			MaxDim:  1600,
		})
		file.Close()

		if err != nil {
			results = append(results, resultItem{Index: i, Filename: header.Filename, OK: false, Err: err.Error()})
			continue
		}

		// 4. 生成唯一文件名 (加入索引 i 避免同一毫秒内的命名冲突)
		newFilename := fmt.Sprintf("%d_%d_%d%s", time.Now().UnixMilli(), uid%10000, i, ext)
		dstPath := filepath.Clean(filepath.Join(uploadDir, newFilename))
		// 路径遍历防护：确保最终路径在 uploadDir 内
		if !strings.HasPrefix(dstPath, filepath.Clean(uploadDir)+string(os.PathSeparator)) {
			results = append(results, resultItem{Index: i, Filename: header.Filename, OK: false, Err: "非法的文件路径"})
			continue
		}

		// 5. 写入存储：启用存储桶时直接写对象，返回绝对地址供前端直连读取
		fileURL := fmt.Sprintf("/uploads/%d/%s", uid, newFilename)
		if useS3 {
			key := storageGalleryKey(s3Cfg, uid, newFilename)
			if err := s3PutReader(encoded, key, imageContentType(ext), "public, max-age=2592000, immutable"); err != nil {
				logS3Error("上传图库图片", key, err)
				results = append(results, resultItem{Index: i, Filename: header.Filename, OK: false, Err: "保存文件失败"})
				continue
			}
			fileURL = s3Cfg.objectURL(key)
		} else if err := os.WriteFile(dstPath, encoded, 0644); err != nil {
			results = append(results, resultItem{Index: i, Filename: header.Filename, OK: false, Err: "保存文件失败"})
			continue
		}

		// 6. 记录成功
		results = append(results, resultItem{
			Index:    i,
			Filename: header.Filename,
			Path:     fileURL,
			OK:       true,
		})

		currentCount++
		actualUploaded++
	}

	sendSuccess(w, map[string]interface{}{
		"total":    len(fileHeaders),
		"uploaded": actualUploaded,
		"results":  results,
		"count":    currentCount,
	}, fmt.Sprintf("处理完成，成功 %d 个", actualUploaded))
}

// galleryItem 图库项结构
type galleryItem struct {
	Filename  string `json:"filename"`
	FilePath  string `json:"filePath"`
	FileSize  int64  `json:"fileSize"`
	CreatedAt int64  `json:"createdAt"`
	IsDefault bool   `json:"isDefault"` // 是否为默认图片
}

// getUserGalleryHandler 获取用户图库列表
func getUserGalleryHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	items := make([]galleryItem, 0, 16)
	var totalSize int64
	hasDefaultImage := false

	if storageEnabled() {
		cfg := currentS3Config()
		objects, err := s3ListPrefix(galleryObjectPrefix(cfg, uid))
		if err != nil {
			logS3Error("读取图库列表", galleryObjectPrefix(cfg, uid), err)
			sendError(w, "读取图库失败", 500)
			return
		}
		for _, obj := range objects {
			if !isImageFile(obj.Name) {
				continue
			}
			isDefault := obj.Name == defaultGalleryImage
			if isDefault {
				hasDefaultImage = true
			}
			items = append(items, galleryItem{
				Filename:  obj.Name,
				FilePath:  cfg.objectURL(obj.Key),
				FileSize:  obj.Size,
				CreatedAt: obj.LastModified.UnixMilli(),
				IsDefault: isDefault,
			})
			totalSize += obj.Size
		}
	} else {
		uploadDir := fmt.Sprintf("%s/%d", galleryBaseDir, uid)

		entries, err := os.ReadDir(uploadDir)
		if err != nil {
			if os.IsNotExist(err) {
				sendSuccess(w, map[string]interface{}{
					"list":  []galleryItem{buildDefaultGalleryItem()},
					"count": 1,
					"used":  float64(0),
					"limit": float64(getGalleryMaxLimit()),
				}, "获取成功")
				return
			}
			sendError(w, "读取图库失败", 500)
			return
		}

		for _, entry := range entries {
			if entry.IsDir() || !isImageFile(entry.Name()) {
				continue
			}

			info, err := entry.Info()
			if err != nil {
				continue
			}
			// 检查是否为默认图片
			isDefault := entry.Name() == defaultGalleryImage
			if isDefault {
				hasDefaultImage = true
			}

			items = append(items, galleryItem{
				Filename:  entry.Name(),
				FilePath:  fmt.Sprintf("/uploads/%d/%s", uid, entry.Name()),
				FileSize:  info.Size(),
				CreatedAt: info.ModTime().UnixMilli(),
				IsDefault: isDefault,
			})
			totalSize += info.Size()
		}
	}

	// 如果默认图片不存在，添加到列表开头
	if !hasDefaultImage {
		items = append([]galleryItem{buildDefaultGalleryItem()}, items...)
	}

	// 按创建时间倒序（默认图片保持最前）
	sort.Slice(items, func(i, j int) bool {
		if items[i].IsDefault {
			return true
		}
		if items[j].IsDefault {
			return false
		}
		return items[i].CreatedAt > items[j].CreatedAt
	})

	sendSuccess(w, map[string]interface{}{
		"list":  items,
		"count": len(items),
		"used":  float64(totalSize) / 1024 / 1024,
		"limit": float64(getGalleryMaxLimit()),
	}, "获取成功")
}

// buildDefaultGalleryItem 构建默认图片项
func buildDefaultGalleryItem() galleryItem {
	return galleryItem{
		Filename:  defaultGalleryImage,
		FilePath:  fmt.Sprintf("/uploads/%s", defaultGalleryImage),
		FileSize:  0,
		CreatedAt: 0,
		IsDefault: true,
	}
}

// deleteUserGalleryImageHandler 删除用户图库图片（已修复安全漏洞）
func deleteUserGalleryImageHandler(w http.ResponseWriter, r *http.Request) {
	uid := mustGetUID(r)

	// 从请求体读取 JSON
	var body struct {
		Filename string `json:"filename"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		sendError(w, "无效的请求体", 400)
		return
	}
	filename := body.Filename
	if filename == "" {
		sendError(w, "缺少文件名", 400)
		return
	}

	// 防御目录遍历攻击 (Path Traversal)
	if filepath.Base(filename) != filename || !isImageFile(filename) {
		sendError(w, "非法的文件名", 400)
		return
	}
	// 禁止删除默认图片
	if filename == defaultGalleryImage || filename == fmt.Sprintf("/uploads/%s", defaultGalleryImage) {
		sendError(w, "默认图片不可删除", 400)
		return
	}

	if storageEnabled() {
		cfg := currentS3Config()
		key := storageGalleryKey(cfg, uid, filename)
		_, exists, err := s3ObjectSize(key)
		if err != nil {
			logS3Error("读取图库对象", key, err)
			sendError(w, "删除文件失败", 500)
			return
		}
		if !exists {
			sendError(w, "文件不存在", 400)
			return
		}
		if err := s3DeleteObject(key); err != nil {
			logS3Error("删除图库图片", key, err)
			sendError(w, "删除文件失败", 500)
			return
		}
		sendSuccess(w, nil, "删除成功")
		return
	}

	uploadDir := fmt.Sprintf("%s/%d", galleryBaseDir, uid)
	dstPath := filepath.Clean(filepath.Join(uploadDir, filename))
	// 双重防护：filepath.Base 已校验，再确认最终路径在 uploadDir 内
	if !strings.HasPrefix(dstPath, filepath.Clean(uploadDir)+string(os.PathSeparator)) {
		sendError(w, "非法的文件路径", 400)
		return
	}

	if err := os.Remove(dstPath); err != nil {
		if os.IsNotExist(err) {
			sendError(w, "文件不存在", 400)
			return
		}
		sendError(w, "删除文件失败", 500)
		return
	}

	sendSuccess(w, nil, "删除成功")
}

// isImageFile 判断文件名是否为图片（仅用于目录遍历过滤，不作为安全校验）
func isImageFile(name string) bool {
	lower := strings.ToLower(name)
	switch filepath.Ext(lower) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".svg", ".avif", ".ico", ".tif", ".tiff", ".heic", ".heif":
		return true
	default:
		return false
	}
}

// uploadAvatarHandler 上传用户头像（已移除冗余代码）
func uploadAvatarHandler(w http.ResponseWriter, r *http.Request) {
	if rejectMultipartWhenS3Enabled(w) {
		return
	}
	uid := mustGetUID(r)

	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	if err := r.ParseMultipartForm(5 << 20); err != nil {
		sendError(w, "文件大小超出5MB限制", 400)
		return
	}

	fileHeaders := r.MultipartForm.File["file"]
	if len(fileHeaders) == 0 {
		fileHeaders = r.MultipartForm.File["files"]
	}
	if len(fileHeaders) == 0 {
		sendError(w, "未找到上传文件", 400)
		return
	}

	file, err := fileHeaders[0].Open()
	if err != nil {
		sendError(w, "无法读取文件", 400)
		return
	}
	defer file.Close()

	encoded, ext, err := ProcessImageEx(file, ImageOption{
		MaxSize: 5 << 20,
		Allowed: []string{"image/jpeg", "image/png", "image/webp"},
		MaxDim:  512, // 头像最大显示 88px，512 覆盖所有场景并大幅减小体积
	})
	if err != nil {
		sendClientSafeError(w, err, "操作失败", 400)
		return
	}

	filename := fmt.Sprintf("avatar_%d_%d%s", uid, time.Now().UnixNano(), ext)
	relativePath := fmt.Sprintf("/uploads/avatar/%s", filename)

	if storageEnabled() {
		cfg := currentS3Config()
		key := storageAvatarKey(cfg, filename)
		// 文件名含纳秒时间戳，换头像后地址必然变化，因此可以放心长缓存。
		if err := s3PutReader(encoded, key, imageContentType(ext), "public, max-age=2592000, immutable"); err != nil {
			logS3Error("上传头像", key, err)
			sendError(w, "保存文件失败", 500)
			return
		}
		relativePath = cfg.objectURL(key)
	} else {
		uploadDir := filepath.Join(galleryBaseDir, "avatar")
		if err := os.MkdirAll(uploadDir, 0755); err != nil {
			sendError(w, "创建目录失败", 500)
			return
		}

		dstPath := filepath.Clean(filepath.Join(uploadDir, filename))
		// 路径遍历防护：确保最终路径在 uploadDir 内
		if !strings.HasPrefix(dstPath, filepath.Clean(uploadDir)+string(os.PathSeparator)) {
			sendError(w, "非法的文件路径", 400)
			return
		}

		// 直接覆盖写入，去除冗余的 os.Remove，避免出现"头像真空期"
		if err := os.WriteFile(dstPath, encoded, 0644); err != nil {
			sendError(w, "保存文件失败", 500)
			return
		}
	}

	// 更新数据库 avatar 字段
	_, err = db.Exec("UPDATE lc_study_user SET avatar = ? WHERE uid = ?", relativePath, uid)
	if err != nil {
		sendError(w, "头像保存失败", 500)
		return
	}

	invalidateUserCache(uid)

	sendSuccess(w, map[string]interface{}{
		"url": relativePath,
	}, "头像更新成功")
}

// galleryObjectPrefix 图库对象前缀（含结尾斜杠），与 storageGalleryKey 保持一致。
func galleryObjectPrefix(cfg s3StorageConfig, uid int64) string {
	return s3ObjectKey(cfg, "gallery", fmt.Sprintf("%d", uid)) + "/"
}

// countStoredGalleryImages 统计某用户图库已用张数；两种存储返回同一语义。
func countStoredGalleryImages(uid int64) (int, error) {
	if storageEnabled() {
		cfg := currentS3Config()
		objects, err := s3ListPrefix(galleryObjectPrefix(cfg, uid))
		if err != nil {
			return 0, err
		}
		n := 0
		for _, obj := range objects {
			if isImageFile(obj.Name) {
				n++
			}
		}
		return n, nil
	}

	uploadDir := filepath.Join(galleryBaseDir, fmt.Sprintf("%d", uid))
	entries, err := os.ReadDir(uploadDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() && isImageFile(e.Name()) {
			n++
		}
	}
	return n, nil
}
