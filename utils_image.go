package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// ImageOption 图片处理的可选参数
type ImageOption struct {
	MaxSize   int64    // 最大文件大小（字节），默认 5MB
	FixedName string   // 固定文件名（不含后缀），兼容旧结构，当前函数不主动使用
	Allowed   []string // 允许的 MIME 类型，默认 jpeg/png/webp
	MaxDim    int      // 输出图片单边最大像素，超过则等比缩小（0 = 不缩放）
	ForcePNG  bool     // 强制输出 PNG（默认按透明度自动选择：不透明 JPEG，含透明 PNG）
}

// 图片尺寸安全限制，防止图片炸弹导致 OOM
const (
	// 单边最大 6000px，避免 8192px 大图解码占用几百 MB 内存
	maxImageDimension = 6000

	// 总像素限制 2000 万像素。RGBA 解码约 80MB，比原来的 67M 像素安全很多
	maxImagePixels = 20 * 1000 * 1000
)

type limitedImageBuffer struct {
	buf   *bytes.Buffer
	limit int64
}

func (w *limitedImageBuffer) Write(p []byte) (int, error) {
	if w.limit > 0 && int64(w.buf.Len()+len(p)) > w.limit {
		return 0, fmt.Errorf("图片编码后大小超出 %dMB 限制", w.limit>>20)
	}
	return w.buf.Write(p)
}

// ProcessImage 安全处理上传图片：
// 1. 读取时限制最大文件大小，避免大文件打爆内存
// 2. Magic Bytes 验证真实 MIME 类型，不信任后缀名
// 3. DecodeConfig 预检图片尺寸，拦截图片炸弹
// 4. 解码 + 重编码，剥离 EXIF、附加数据（兼容旧调用，固定输出 PNG）
func ProcessImage(file io.Reader, opts ...ImageOption) ([]byte, error) {
	opt := ImageOption{}
	if len(opts) > 0 {
		opt = opts[0]
	}
	opt.ForcePNG = true
	data, _, err := ProcessImageEx(file, opt)
	return data, err
}

// ProcessImageEx 与 ProcessImage 相同的安全流程，但支持：
// - MaxDim 等比缩小（限制输出尺寸，直接减小落盘体积）
// - 自动格式：不透明图输出 JPEG（体积远小于 PNG），含透明输出 PNG
// 返回编码数据与对应文件后缀（".jpg" 或 ".png"）
func ProcessImageEx(file io.Reader, opts ...ImageOption) ([]byte, string, error) {
	opt := ImageOption{}
	if len(opts) > 0 {
		opt = opts[0]
	}
	if opt.MaxSize <= 0 {
		opt.MaxSize = 5 << 20
	}
	if len(opt.Allowed) == 0 {
		opt.Allowed = []string{
			"image/jpeg",
			"image/png",
			"image/webp",
		}
	}

	tmp, err := os.CreateTemp("", "safe-image-*")
	if err != nil {
		return nil, "", fmt.Errorf("创建图片临时文件失败")
	}

	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()

	written, err := io.CopyN(tmp, file, opt.MaxSize+1)
	if err != nil && err != io.EOF {
		return nil, "", fmt.Errorf("读取图片失败")
	}
	if written > opt.MaxSize {
		return nil, "", fmt.Errorf("图片大小超出 %dMB 限制", opt.MaxSize>>20)
	}

	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, "", fmt.Errorf("读取图片失败")
	}

	headBuffer := make([]byte, 512)
	n, err := tmp.Read(headBuffer)
	if err != nil || n == 0 {
		return nil, "", fmt.Errorf("文件内容为空")
	}

	contentType := http.DetectContentType(headBuffer[:n])
	if !isAllowedType(contentType, opt.Allowed) {
		return nil, "", fmt.Errorf("仅支持 %s 格式", strings.Join(opt.Allowed, "、"))
	}

	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, "", fmt.Errorf("读取图片失败")
	}

	cfg, _, err := image.DecodeConfig(tmp)
	if err != nil {
		return nil, "", fmt.Errorf("非法的图片内容，无法解析为图片")
	}

	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, "", fmt.Errorf("非法的图片尺寸")
	}

	if cfg.Width > maxImageDimension || cfg.Height > maxImageDimension {
		return nil, "", fmt.Errorf("图片尺寸过大，单边不能超过 %d 像素", maxImageDimension)
	}

	if int64(cfg.Width)*int64(cfg.Height) > int64(maxImagePixels) {
		return nil, "", fmt.Errorf("图片总像素过大，最大支持 %d 万像素", maxImagePixels/10000)
	}

	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, "", fmt.Errorf("读取图片失败")
	}

	img, _, err := image.Decode(tmp)
	if err != nil {
		return nil, "", fmt.Errorf("非法的图片内容，无法解析为图片")
	}

	if opt.MaxDim > 0 {
		img = scaleDownImage(img, opt.MaxDim)
	}

	encoded, ext, err := encodeImageAuto(img, opt.MaxSize, opt.ForcePNG)
	if err != nil {
		return nil, "", fmt.Errorf("图片编码失败: %w", err)
	}

	return encoded, ext, nil
}

func isAllowedType(contentType string, allowed []string) bool {
	for _, t := range allowed {
		if t == contentType {
			return true
		}
	}
	return false
}

// pngEncode 将图片编码为 PNG 格式的字节数组，并限制编码后大小
func pngEncode(img image.Image, maxSize int64) ([]byte, error) {
	if maxSize <= 0 {
		maxSize = 5 << 20
	}

	buf := bytes.NewBuffer(make([]byte, 0, 256*1024))
	writer := &limitedImageBuffer{
		buf:   buf,
		limit: maxSize,
	}

	if err := png.Encode(writer, img); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// scaleDownImage 等比缩小图片使单边不超过 maxDim（不放大小图）
func scaleDownImage(img image.Image, maxDim int) image.Image {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= maxDim && h <= maxDim {
		return img
	}
	scale := math.Min(float64(maxDim)/float64(w), float64(maxDim)/float64(h))
	nw := int(math.Max(1, math.Round(float64(w)*scale)))
	nh := int(math.Max(1, math.Round(float64(h)*scale)))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, xdraw.Over, nil)
	return dst
}

// hasTransparency 采样检测图片是否含透明像素（步进采样避免全图遍历）
func hasTransparency(img image.Image) bool {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w == 0 || h == 0 {
		return false
	}
	// 不透明色彩模型直接判定
	switch img.ColorModel() {
	case color.YCbCrModel, color.GrayModel, color.Gray16Model, color.CMYKModel:
		return false
	}
	stepX := w/64 + 1
	stepY := h/64 + 1
	for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
			if _, _, _, a := img.At(x, y).RGBA(); a < 0xffff {
				return true
			}
		}
	}
	return false
}

// encodeImageAuto 按透明度自动选择编码格式：
// forcePNG 或含透明像素 → PNG；否则 JPEG（质量 85，体积通常小一个数量级）
func encodeImageAuto(img image.Image, maxSize int64, forcePNG bool) ([]byte, string, error) {
	if forcePNG || hasTransparency(img) {
		data, err := pngEncode(img, maxSize)
		return data, ".png", err
	}
	if maxSize <= 0 {
		maxSize = 5 << 20
	}
	buf := bytes.NewBuffer(make([]byte, 0, 128*1024))
	writer := &limitedImageBuffer{buf: buf, limit: maxSize}
	if err := jpeg.Encode(writer, img, &jpeg.Options{Quality: 85}); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), ".jpg", nil
}

// MakeThumbnail 从原图字节生成 JPEG/PNG 缩略图（单边不超过 maxDim）。
// 输入应为本服务已清洗过的图片数据；失败时返回错误，调用方可忽略缩略图继续主流程。
func MakeThumbnail(data []byte, maxDim int) ([]byte, string, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("解码图片失败")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxImageDimension || cfg.Height > maxImageDimension ||
		int64(cfg.Width)*int64(cfg.Height) > int64(maxImagePixels) {
		return nil, "", fmt.Errorf("图片尺寸超出缩略图处理范围")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("解码图片失败")
	}
	img = scaleDownImage(img, maxDim)
	return encodeImageAuto(img, 5<<20, false)
}

// ================================
// /uploads 按需缩略图
// ================================

// 允许的缩略图尺寸白名单，防止任意尺寸参数刷满磁盘
var allowedThumbSizes = map[string]int{"64": 64, "128": 128, "256": 256, "512": 512}

const thumbCacheDir = "./uploads/.thumbs"

// 缩略图生成并发上限：/uploads 是公开端点，解码大图占内存（20M 像素 RGBA ≈ 80MB），
// 必须限制同时解码数量；抢不到名额直接回退原图，不阻塞请求
var thumbGenSem = make(chan struct{}, 4)

// ResolveThumbnail 根据 /uploads/... 的 URL 路径与 thumb 参数解析缩略图磁盘路径。
// 缩略图按需生成并缓存到 uploads/.thumbs/<size>/ 下（原图更新后自动重新生成）；
// 任何失败返回 ok=false，调用方回退到原图，不影响正常访问。
func ResolveThumbnail(cleanURLPath, sizeStr string) (string, bool) {
	size, ok := allowedThumbSizes[sizeStr]
	if !ok {
		return "", false
	}
	rel := strings.TrimPrefix(cleanURLPath, "/uploads/")
	if rel == cleanURLPath || rel == "" || strings.HasPrefix(strings.ToLower(rel), ".thumbs/") || !isImageFile(rel) {
		return "", false
	}

	uploadsRoot := filepath.Clean("./uploads")
	origPath := filepath.Clean(filepath.Join(uploadsRoot, filepath.FromSlash(rel)))
	if !strings.HasPrefix(origPath, uploadsRoot+string(os.PathSeparator)) {
		return "", false
	}
	origInfo, err := os.Stat(origPath)
	if err != nil || origInfo.IsDir() || origInfo.Size() > 20<<20 {
		return "", false
	}

	cacheBase := filepath.Join(thumbCacheDir, sizeStr, filepath.FromSlash(rel))
	// 缩略图可能是 .jpg（不透明）/.png（含透明），.orig 标记表示"缩略图不比原图小，直接用原图"。
	// 命中且不早于原图时直接复用，避免每次请求重新解码
	for _, ext := range []string{".jpg", ".png", ".orig"} {
		p := cacheBase + ext
		if info, statErr := os.Stat(p); statErr == nil && !info.ModTime().Before(origInfo.ModTime()) {
			if ext == ".orig" {
				return origPath, true
			}
			return p, true
		}
	}

	// 并发解码限流：抢不到名额时回退原图，防止公开端点被并发解码打爆内存
	select {
	case thumbGenSem <- struct{}{}:
		defer func() { <-thumbGenSem }()
	default:
		return "", false
	}

	data, err := os.ReadFile(origPath)
	if err != nil {
		return "", false
	}
	thumbData, ext, err := MakeThumbnail(data, size)
	if err != nil {
		return "", false
	}
	// 缩略图没有变小（如本就极小的图）：落 .orig 标记后回退原图，后续请求不再解码
	if int64(len(thumbData)) >= origInfo.Size() {
		thumbData = nil
		ext = ".orig"
	}

	dst := cacheBase + ext
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return "", false
	}
	// 临时文件 + 重命名，避免并发生成时读到半截文件
	tmp, err := os.CreateTemp(filepath.Dir(dst), "thumbgen-*")
	if err != nil {
		return "", false
	}
	tmpName := tmp.Name()
	_, writeErr := tmp.Write(thumbData)
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(tmpName)
		return "", false
	}
	if err := os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(tmpName)
		return "", false
	}
	// 原图内容变化后清掉其他后缀的陈旧缓存（尽力而为）
	for _, other := range []string{".jpg", ".png", ".orig"} {
		if other != ext {
			_ = os.Remove(cacheBase + other)
		}
	}
	if ext == ".orig" {
		return origPath, true
	}
	return dst, true
}

// ProcessImageToFile 处理图片并直接保存到目标路径，返回保存后的路径
func ProcessImageToFile(file io.Reader, uploadDir, filename string, opts ...ImageOption) (string, error) {
	encoded, err := ProcessImage(file, opts...)
	if err != nil {
		return "", err
	}

	if err := os.MkdirAll(uploadDir, 0755); err != nil {
		return "", fmt.Errorf("创建上传目录失败")
	}

	filename = strings.TrimSpace(filename)
	if filename == "" {
		return "", fmt.Errorf("文件名不能为空")
	}

	// 路径遍历防护：禁止 filename 里带目录
	if filepath.Base(filename) != filename {
		return "", fmt.Errorf("非法的文件名")
	}

	cleanUploadDir := filepath.Clean(uploadDir)
	dstPath := filepath.Clean(filepath.Join(cleanUploadDir, filename))

	// 确保最终路径仍然在 uploadDir 下
	if dstPath != filepath.Join(cleanUploadDir, filename) {
		return "", fmt.Errorf("非法的文件路径")
	}

	out, err := os.Create(dstPath)
	if err != nil {
		return "", fmt.Errorf("保存文件失败")
	}
	defer out.Close()

	if _, err := out.Write(encoded); err != nil {
		return "", fmt.Errorf("写入文件失败")
	}

	return dstPath, nil
}