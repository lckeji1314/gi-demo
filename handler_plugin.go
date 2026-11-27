package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
)

const (
	pluginUploadDir      = "./uploads/plugins"
	pluginUploadURLBase  = "/uploads/plugins"
	pluginMaxUploadSize  = 100 << 20
	pluginMenuID         = "system_plugin_manager"
	pluginMenuParentID   = "08"
	pluginMenuPermission = ""
	pluginUserMenuID     = "extras_plugin_download"
	pluginUserMenuParent = "07"
)

type PluginItem struct {
	ID           int64  `json:"id" db:"id"`
	Name         string `json:"name" db:"name"`
	Description  string `json:"description" db:"description"`
	UpdateTime   string `json:"updateTime" db:"update_time"`
	OriginalName string `json:"originalName" db:"original_name"`
	FileName     string `json:"fileName" db:"file_name"`
	FilePath     string `json:"filePath" db:"file_path"`
	FileSize     int64  `json:"fileSize" db:"file_size"`
	CreatedAt    string `json:"createdAt" db:"created_at"`
	UpdatedAt    string `json:"updatedAt" db:"updated_at"`
	DownloadURL  string `json:"downloadUrl"`
}

type PublicPluginItem struct {
	ID           int64  `json:"id" db:"id"`
	Name         string `json:"name" db:"name"`
	Description  string `json:"description" db:"description"`
	UpdateTime   string `json:"updateTime" db:"update_time"`
	OriginalName string `json:"originalName,omitempty" db:"original_name"`
	FileName     string `json:"fileName,omitempty" db:"file_name"`
	FileSize     int64  `json:"fileSize,omitempty" db:"file_size"`
	DownloadURL  string `json:"downloadUrl,omitempty"`
	UpdatedAt    string `json:"updatedAt" db:"updated_at"`
}

type UpdatePluginReq struct {
	ID          int64  `json:"id" validate:"required,gt=0"`
	Name        string `json:"name" validate:"required,max=100"`
	Description string `json:"description" validate:"max=2000"`
	UpdateTime  string `json:"updateTime" validate:"required,max=32"`
}

type DeletePluginReq struct {
	IDs []int64 `json:"ids" validate:"required,min=1"`
}

func initPluginModule(ctx context.Context) error {
	if err := os.MkdirAll(pluginUploadDir, 0755); err != nil {
		return fmt.Errorf("创建插件上传目录失败: %w", err)
	}
	return nil
}

func getPluginListHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, pageSize, offset := getPageParams(r)
	name := strings.TrimSpace(r.URL.Query().Get("name"))

	whereSQL := "WHERE 1=1"
	args := []interface{}{}
	if name != "" {
		whereSQL += " AND name LIKE ?"
		args = append(args, "%"+name+"%")
	}

	var records []PluginItem
	queryArgs := append([]interface{}{}, args...)
	queryArgs = append(queryArgs, pageSize, offset)
	if err := db.SelectContext(r.Context(), &records, `
		SELECT id, name, COALESCE(description, '') AS description, update_time,
			original_name, file_name, file_path, file_size,
			DATE_FORMAT(created_at, '%Y-%m-%d %H:%i:%s') AS created_at,
			DATE_FORMAT(updated_at, '%Y-%m-%d %H:%i:%s') AS updated_at
		FROM lc_study_plugins `+whereSQL+`
		ORDER BY id DESC
		LIMIT ? OFFSET ?`, queryArgs...); err != nil {
		sendError(w, "获取插件列表失败", 500)
		return
	}

	var total int
	if err := db.GetContext(r.Context(), &total, "SELECT COUNT(*) FROM lc_study_plugins "+whereSQL, args...); err != nil {
		total = len(records)
	}
	for i := range records {
		records[i].DownloadURL = "/api/system/plugin/download/" + url.PathEscape(records[i].FileName)
	}
	sendSuccess(w, map[string]interface{}{"records": records, "total": total}, "ok")
}

func uploadPluginHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, pluginMaxUploadSize+(1<<20))
	if err := r.ParseMultipartForm(pluginMaxUploadSize + (1 << 20)); err != nil {
		sendError(w, "文件大小超出限制或请求格式错误", 400)
		return
	}
	defer r.MultipartForm.RemoveAll()

	pluginName := strings.TrimSpace(r.FormValue("name"))
	description := strings.TrimSpace(r.FormValue("description"))
	updateTime := strings.TrimSpace(r.FormValue("updateTime"))
	if pluginName == "" {
		sendParamError(w, "请填写插件名字", "name")
		return
	}
	if updateTime == "" {
		updateTime = time.Now().Format("2006-01-02 15:04:05")
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		sendError(w, "请选择要上传的插件压缩包", 400)
		return
	}
	defer file.Close()

	ext, err := validatePluginArchiveUpload(file, header)
	if err != nil {
		sendError(w, err.Error(), 400)
		return
	}
	stored, status, err := savePluginArchive(file, header, ext)
	if err != nil {
		sendError(w, err.Error(), status)
		return
	}

	result, err := db.ExecContext(r.Context(), `
		INSERT INTO lc_study_plugins
			(name, description, update_time, original_name, file_name, file_path, file_size)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		CleanStr(pluginName),
		CleanStr(description),
		CleanStr(updateTime),
		stored.OriginalName,
		stored.FileName,
		stored.FilePath,
		stored.FileSize,
	)
	if err != nil {
		removePluginFile(stored.FileName)
		sendError(w, "保存插件记录失败", 500)
		return
	}
	id, _ := result.LastInsertId()
	sendSuccess(w, map[string]interface{}{
		"id":           id,
		"name":         pluginName,
		"description":  description,
		"updateTime":   updateTime,
		"originalName": stored.OriginalName,
		"fileName":     stored.FileName,
		"filePath":     stored.FilePath,
		"fileSize":     stored.FileSize,
	}, "上传成功")
}

func updatePluginHandler(w http.ResponseWriter, r *http.Request) {
	var req UpdatePluginReq
	var file multipart.File
	var header *multipart.FileHeader
	var ext string
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType == "multipart/form-data" {
		r.Body = http.MaxBytesReader(w, r.Body, pluginMaxUploadSize+(1<<20))
		if err := r.ParseMultipartForm(pluginMaxUploadSize + (1 << 20)); err != nil {
			sendError(w, "文件大小超出限制或请求格式错误", 400)
			return
		}
		defer r.MultipartForm.RemoveAll()
		id, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("id")), 10, 64)
		if err != nil {
			sendParamError(w, "插件 ID 无效", "id")
			return
		}
		req = UpdatePluginReq{
			ID:          id,
			Name:        r.FormValue("name"),
			Description: r.FormValue("description"),
			UpdateTime:  r.FormValue("updateTime"),
		}
		file, header, err = r.FormFile("file")
		if err != nil && err != http.ErrMissingFile {
			sendError(w, "读取上传文件失败", 400)
			return
		}
		if file != nil {
			defer file.Close()
			ext, err = validatePluginArchiveUpload(file, header)
			if err != nil {
				sendError(w, err.Error(), 400)
				return
			}
		}
	} else if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	req.UpdateTime = strings.TrimSpace(req.UpdateTime)
	if err := validate.Struct(&req); err != nil {
		sendError(w, "参数校验失败，请检查输入", 400)
		return
	}

	tx, err := db.BeginTxx(r.Context(), nil)
	if err != nil {
		sendError(w, "更新插件失败", 500)
		return
	}
	defer tx.Rollback()

	// Lock the current filename so concurrent replacements and deletions clean up the right file.
	var oldFileName string
	if err := tx.GetContext(r.Context(), &oldFileName,
		"SELECT file_name FROM lc_study_plugins WHERE id = ? FOR UPDATE", req.ID); err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "插件不存在", 404)
			return
		}
		sendError(w, "查询插件失败", 500)
		return
	}

	var stored *storedPluginArchive
	committed := false
	defer func() {
		if stored != nil && !committed {
			removePluginFile(stored.FileName)
		}
	}()
	if file != nil {
		var status int
		stored, status, err = savePluginArchive(file, header, ext)
		if err != nil {
			sendError(w, err.Error(), status)
			return
		}
		_, err = tx.ExecContext(r.Context(), `
			UPDATE lc_study_plugins
			SET name = ?, description = ?, update_time = ?,
				original_name = ?, file_name = ?, file_path = ?, file_size = ?
			WHERE id = ?`, CleanStr(req.Name), CleanStr(req.Description), CleanStr(req.UpdateTime),
			stored.OriginalName, stored.FileName, stored.FilePath, stored.FileSize, req.ID)
	} else {
		_, err = tx.ExecContext(r.Context(), `
			UPDATE lc_study_plugins
			SET name = ?, description = ?, update_time = ?
			WHERE id = ?`, CleanStr(req.Name), CleanStr(req.Description), CleanStr(req.UpdateTime), req.ID)
	}
	if err != nil {
		sendError(w, "更新插件失败", 500)
		return
	}
	if err := tx.Commit(); err != nil {
		sendError(w, "更新插件失败", 500)
		return
	}
	committed = true
	if stored != nil {
		removePluginFile(oldFileName)
	}
	sendSuccess(w, nil, "更新成功")
}

func deletePluginHandler(w http.ResponseWriter, r *http.Request) {
	var req DeletePluginReq
	if sendParseValidateError(w, ParseJSONAndValidate(r, &req)) {
		return
	}

	tx, err := db.BeginTxx(r.Context(), nil)
	if err != nil {
		sendError(w, "删除插件失败", 500)
		return
	}
	defer tx.Rollback()

	query := "SELECT id, file_name FROM lc_study_plugins WHERE id IN (" + SQLPlaceholders(len(req.IDs)) + ") ORDER BY id FOR UPDATE"
	var rows []struct {
		ID       int64  `db:"id"`
		FileName string `db:"file_name"`
	}
	if err := tx.SelectContext(r.Context(), &rows, query, Int64SliceToArgs(req.IDs)...); err != nil {
		sendError(w, "查询插件失败", 500)
		return
	}
	if len(rows) == 0 {
		sendError(w, "插件不存在", 404)
		return
	}

	deleteQuery := "DELETE FROM lc_study_plugins WHERE id IN (" + SQLPlaceholders(len(req.IDs)) + ")"
	if _, err := tx.ExecContext(r.Context(), deleteQuery, Int64SliceToArgs(req.IDs)...); err != nil {
		sendError(w, "删除插件失败", 500)
		return
	}
	if err := tx.Commit(); err != nil {
		sendError(w, "删除插件失败", 500)
		return
	}

	for _, row := range rows {
		removePluginFile(row.FileName)
	}
	sendSuccess(w, nil, "删除成功")
}

func getAvailablePluginListHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	allowed, err := userCanAccessPluginFiles(r.Context(), mustGetUID(r))
	if err != nil {
		sendError(w, "获取插件下载权限失败", http.StatusInternalServerError)
		return
	}

	records := make([]PublicPluginItem, 0)
	if err := db.SelectContext(r.Context(), &records, `
		SELECT id, name, COALESCE(description, '') AS description, update_time,
			original_name, file_name, file_size,
			DATE_FORMAT(updated_at, '%Y-%m-%d %H:%i:%s') AS updated_at
		FROM lc_study_plugins
		ORDER BY update_time DESC, id DESC`); err != nil {
		sendError(w, "获取插件列表失败", 500)
		return
	}
	for i := range records {
		if allowed {
			records[i].DownloadURL = "/api/extras/plugins/download/" + url.PathEscape(records[i].FileName)
		} else {
			records[i].OriginalName = ""
			records[i].FileName = ""
			records[i].FileSize = 0
		}
	}
	downloadMessage := ""
	if !allowed {
		downloadMessage = "余额大于100可下载插件，管理员不限余额"
	}
	sendSuccess(w, map[string]interface{}{
		"records": records, "total": len(records),
		"canDownload": allowed, "downloadMessage": downloadMessage,
	}, "ok")
}

func userCanAccessPluginFiles(ctx context.Context, uid int64) (bool, error) {
	var user struct {
		Roles string `db:"roles"`
		Money string `db:"money"`
	}
	if err := db.GetContext(ctx, &user, "SELECT roles, COALESCE(money, '0') AS money FROM lc_study_user WHERE uid = ? LIMIT 1", uid); err != nil {
		return false, err
	}
	if hasRole(user.Roles, "role_admin") {
		return true, nil
	}
	balance, err := decimal.NewFromString(strings.TrimSpace(user.Money))
	if err != nil {
		return false, nil
	}
	return balance.GreaterThan(decimal.NewFromInt(100)), nil
}

// servePluginDownload 公开读取已获准列表返回的随机文件名，不再校验下载者身份或余额。
func servePluginDownload(w http.ResponseWriter, r *http.Request) {
	fileName := chi.URLParam(r, "fileName")
	if !isSafeStoredPluginFileName(fileName) {
		http.NotFound(w, r)
		return
	}

	var item struct {
		ID           int64  `db:"id"`
		Name         string `db:"name"`
		OriginalName string `db:"original_name"`
		FileName     string `db:"file_name"`
		FileSize     int64  `db:"file_size"`
		UpdatedAt    string `db:"updated_at"`
	}
	if err := db.GetContext(r.Context(), &item, `
		SELECT id, name, original_name, file_name, file_size,
			DATE_FORMAT(updated_at, '%Y-%m-%d %H:%i:%s') AS updated_at
		FROM lc_study_plugins
		WHERE file_name = ?
		LIMIT 1`, fileName); err != nil {
		if err == sql.ErrNoRows {
			sendError(w, "插件不存在", 404)
			return
		}
		sendError(w, "查询插件失败", 500)
		return
	}

	if !isSafeStoredPluginFileName(item.FileName) {
		log.Printf("[PLUGIN DOWNLOAD] 拒绝异常文件名 plugin_id=%d file=%q", item.ID, item.FileName)
		sendError(w, "插件文件不存在", 404)
		return
	}

	target := filepath.Clean(filepath.Join(pluginUploadDir, item.FileName))
	if !isPathInsideDir(target, pluginUploadDir) {
		log.Printf("[PLUGIN DOWNLOAD] 拒绝越权路径 plugin_id=%d file=%q", item.ID, item.FileName)
		sendError(w, "插件文件不存在", 404)
		return
	}

	info, err := os.Stat(target)
	if err != nil || info.IsDir() {
		sendError(w, "插件文件不存在", 404)
		return
	}

	file, err := os.Open(target)
	if err != nil {
		sendError(w, "读取插件文件失败", 500)
		return
	}
	defer file.Close()

	downloadName := safePluginDownloadName(item.OriginalName, item.FileName)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", buildAttachmentDisposition(downloadName))
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Cache-Control", "public, max-age=300, must-revalidate")
	http.ServeContent(w, r, downloadName, info.ModTime(), file)
}

func isSafeStoredPluginFileName(fileName string) bool {
	fileName = strings.TrimSpace(fileName)
	if fileName == "" || strings.ContainsAny(fileName, `/\`) {
		return false
	}
	if filepath.Base(fileName) != fileName {
		return false
	}
	return isAllowedPluginArchiveExt(strings.ToLower(filepath.Ext(fileName)))
}

func safePluginDownloadName(originalName, fallbackName string) string {
	name := strings.TrimSpace(originalName)
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || name == "." || !isAllowedPluginArchiveExt(strings.ToLower(filepath.Ext(name))) {
		name = filepath.Base(strings.TrimSpace(fallbackName))
	}
	if name == "" || name == "." {
		name = "plugin.zip"
	}
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '"' || r == '\\' || r == '/' {
			return -1
		}
		return r
	}, name)
	if strings.TrimSpace(name) == "" {
		name = "plugin.zip"
	}
	return name
}

func buildAttachmentDisposition(fileName string) string {
	asciiName := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, fileName)
	if strings.Trim(asciiName, "._-") == "" {
		ext := filepath.Ext(fileName)
		if !isAllowedPluginArchiveExt(strings.ToLower(ext)) {
			ext = ".zip"
		}
		asciiName = "plugin" + ext
	}
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, asciiName, url.PathEscape(fileName))
}

func isAllowedPluginArchiveExt(ext string) bool {
	switch ext {
	case ".zip", ".rar", ".7z":
		return true
	default:
		return false
	}
}

type storedPluginArchive struct {
	OriginalName string
	FileName     string
	FilePath     string
	FileSize     int64
}

func validatePluginArchiveUpload(file multipart.File, header *multipart.FileHeader) (string, error) {
	if header.Size > pluginMaxUploadSize {
		return "", fmt.Errorf("插件文件大小不能超过 100MB")
	}
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if !isAllowedPluginArchiveExt(ext) {
		return "", fmt.Errorf("仅支持 .zip、.rar、.7z 压缩包")
	}
	if err := validatePluginArchiveHeader(file, ext); err != nil {
		return "", err
	}
	return ext, nil
}

func savePluginArchive(file multipart.File, header *multipart.FileHeader, ext string) (*storedPluginArchive, int, error) {
	if err := os.MkdirAll(pluginUploadDir, 0755); err != nil {
		return nil, 500, fmt.Errorf("创建上传目录失败")
	}
	fileName, err := randomPluginFileName(ext)
	if err != nil {
		return nil, 500, fmt.Errorf("生成文件名失败")
	}
	dstPath := filepath.Clean(filepath.Join(pluginUploadDir, fileName))
	if !isPathInsideDir(dstPath, pluginUploadDir) {
		return nil, 400, fmt.Errorf("非法的文件路径")
	}
	out, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return nil, 500, fmt.Errorf("保存文件失败")
	}
	written, copyErr := io.Copy(out, io.LimitReader(file, pluginMaxUploadSize+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		removePluginFile(fileName)
		return nil, 500, fmt.Errorf("写入文件失败")
	}
	if written <= 0 || written > pluginMaxUploadSize {
		removePluginFile(fileName)
		if written > pluginMaxUploadSize {
			return nil, 400, fmt.Errorf("插件文件大小不能超过 100MB")
		}
		return nil, 400, fmt.Errorf("上传文件内容为空")
	}
	return &storedPluginArchive{
		OriginalName: CleanStr(filepath.Base(header.Filename)),
		FileName:     fileName,
		FilePath:     pluginUploadURLBase + "/" + fileName,
		FileSize:     written,
	}, 0, nil
}

func validatePluginArchiveHeader(file multipart.File, ext string) error {
	header := make([]byte, 8)
	n, err := file.Read(header)
	if err != nil && err != io.EOF {
		return fmt.Errorf("读取文件失败")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("读取文件失败")
	}
	if n == 0 {
		return fmt.Errorf("上传文件内容为空")
	}

	switch ext {
	case ".zip":
		if n >= 4 && header[0] == 0x50 && header[1] == 0x4b &&
			(header[2] == 0x03 || header[2] == 0x05 || header[2] == 0x07) &&
			(header[3] == 0x04 || header[3] == 0x06 || header[3] == 0x08) {
			return nil
		}
	case ".rar":
		if n >= 7 && string(header[:7]) == "Rar!\x1a\x07\x00" {
			return nil
		}
		if n >= 8 && string(header[:8]) == "Rar!\x1a\x07\x01\x00" {
			return nil
		}
	case ".7z":
		if n >= 6 && header[0] == 0x37 && header[1] == 0x7a && header[2] == 0xbc &&
			header[3] == 0xaf && header[4] == 0x27 && header[5] == 0x1c {
			return nil
		}
	}
	return fmt.Errorf("压缩包格式与扩展名不匹配")
}

func randomPluginFileName(ext string) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d_%s%s", time.Now().UnixNano(), hex.EncodeToString(buf), ext), nil
}

func isPathInsideDir(path, dir string) bool {
	cleanPath, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return false
	}
	cleanDir, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(cleanDir, cleanPath)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && rel != ".." && !filepath.IsAbs(rel)
}

func removePluginFile(fileName string) {
	fileName = strings.TrimSpace(fileName)
	if fileName == "" || filepath.Base(fileName) != fileName {
		return
	}
	target := filepath.Clean(filepath.Join(pluginUploadDir, fileName))
	if !isPathInsideDir(target, pluginUploadDir) {
		return
	}
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		log.Printf("[PLUGIN DELETE] 删除插件文件失败 file=%s err=%v", fileName, err)
	}
}
