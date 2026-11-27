package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	mrand "math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	json "github.com/json-iterator/go"
	xdraw "golang.org/x/image/draw"
)

// CustomError 自定义错误类型，用于携带错误码
type CustomError struct {
	Code    string
	Message string
}

func (e *CustomError) Error() string {
	return e.Message
}

const (
	puzzleCaptchaWidth  = 320
	puzzleCaptchaHeight = 160
	// go-captcha 的官方 tile 素材按 60~70px 的随机尺寸缩放。
	puzzleCaptchaPieceSize    = 60
	puzzleCaptchaPieceMaxSize = 70
	puzzleCaptchaPieceRadius  = 5
	puzzleCaptchaMaxAttempts  = 5
	puzzleCaptchaTolerance    = 10
	puzzleCaptchaTTL          = 3 * time.Minute
	puzzleCaptchaTicketTTL    = 2 * time.Minute
	puzzlePendingLoginTTL     = 3 * time.Minute
	puzzleMinSolveMillis      = 150
	puzzleMaxSolveMillis      = 90000
	puzzleMinTrackPoints      = 4
	// 只拦截采样点极少且长时间停滞的异常请求；不依赖浏览器的具体采样频率。
	puzzleTrackMaxAvgInterval = 1000
	// maxPendingLogin2FAAttempts 单张 login_ticket 允许的最大 TOTP 尝试次数，
	// 达到后立即作废，防止持票暴力枚举 6 位动态码。
	maxPendingLogin2FAAttempts = 5
)

type puzzleCaptchaNewResponse struct {
	CaptchaType string `json:"captchaType"`
	Token       string `json:"token"`
	BgImage     string `json:"bgImage"`
	Piece       string `json:"piece"`
	PieceY      int    `json:"pieceY"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	PieceSize   int    `json:"pieceSize"`
	ExpiresIn   int    `json:"expiresIn"`
}

type puzzleCaptchaVerifyRequest struct {
	CaptchaType  string               `json:"captchaType"`
	Token        string               `json:"token"`
	X            int                  `json:"x"`
	Y            int                  `json:"y"`
	Scene        string               `json:"scene"`
	Track        []puzzleCaptchaPoint `json:"track"`
	Duration     int                  `json:"duration"`
	DisplayWidth int                  `json:"displayWidth"`
	Dots         []captchaClickPoint  `json:"dots"`
	Angle        int                  `json:"angle"`
}

type captchaClickPoint struct {
	Index int `json:"index"`
	X     int `json:"x"`
	Y     int `json:"y"`
}

type puzzleCaptchaPoint struct {
	X int `json:"x"`
	Y int `json:"y"`
	T int `json:"t"`
}

var puzzleBgExts = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
}

func puzzleCaptchaNewHandler(w http.ResponseWriter, r *http.Request) {
	setCaptchaNoStore(w)
	captchaType, err := getConfiguredCaptchaType()
	if err != nil {
		sendError(w, "验证码配置暂不可用，请稍后重试", http.StatusServiceUnavailable)
		return
	}
	switch captchaType {
	case "turnstile":
		turnstileNewHandler(w, r)
		return
	case "click":
		clickCaptchaNewHandler(w, r)
		return
	case "rotate":
		rotateCaptchaNewHandler(w, r)
		return
	}

	setCaptchaNoStore(w)
	clientIP := getClientIPBestEffort(r)
	if !checkCaptchaRefreshRate(clientIP) {
		sendError(w, "请求过于频繁，请稍后再试", http.StatusTooManyRequests)
		return
	}

	bg, err := loadPuzzleBackground(puzzleCaptchaWidth, puzzleCaptchaHeight)
	if err != nil {
		sendError(w, "验证码背景资源不可用", http.StatusInternalServerError)
		return
	}
	// 扭曲必须发生在切图之前，切图坐标才能与校验坐标保持一致。
	bg = applyPuzzleDistortion(bg)
	tileResources, err := loadGoCaptchaTileResources()
	if err != nil || len(tileResources) == 0 {
		sendError(w, "生成验证码资源失败", http.StatusInternalServerError)
		return
	}

	// go-captcha 默认将官方 120px 素材随机缩放到约 60~70px。
	pieceSize := puzzleCaptchaPieceSize + secureRandInt(puzzleCaptchaPieceMaxSize-puzzleCaptchaPieceSize+1)
	targetX := secureRandInt(puzzleCaptchaWidth-pieceSize-10) + 5
	targetY := secureRandInt(puzzleCaptchaHeight-pieceSize-10) + 5
	resourceIndex := secureRandInt(len(tileResources))
	resource := tileResources[resourceIndex]
	master, piece := renderGoCaptchaTile(bg, resource, targetX, targetY, pieceSize)
	decoyX, decoyY := goCaptchaDecoyPosition(puzzleCaptchaWidth, puzzleCaptchaHeight, pieceSize, targetX, targetY)
	decoyResource := tileResources[(resourceIndex+1)%len(tileResources)]
	addGoCaptchaDecoyShadow(master, decoyResource, decoyX, decoyY, pieceSize)

	bgData, err := encodeJPEGDataURL(master)
	if err != nil {
		sendError(w, "生成验证码失败", http.StatusInternalServerError)
		return
	}
	pieceData, err := encodePNGDataURL(piece)
	if err != nil {
		sendError(w, "生成验证码失败", http.StatusInternalServerError)
		return
	}

	token := uuid.NewString()
	PuzzleCaptchaCache.Set(token, &PuzzleCaptchaRecord{
		CaptchaType: "slide",
		TargetX:     targetX,
		TargetY:     targetY,
		Attempts:    0,
		RequestHash: captchaRequestHash(r),
		CreatedAt:   time.Now(),
		LastAccess:  time.Now(),
	}, puzzleCaptchaTTL)

	sendSuccess(w, puzzleCaptchaNewResponse{
		CaptchaType: "slide",
		Token:       token,
		BgImage:     bgData,
		Piece:       pieceData,
		PieceY:      targetY,
		Width:       puzzleCaptchaWidth,
		Height:      puzzleCaptchaHeight,
		PieceSize:   pieceSize,
		ExpiresIn:   int(puzzleCaptchaTTL.Seconds()),
	}, "获取验证码成功")
}

func puzzleCaptchaVerifyHandler(w http.ResponseWriter, r *http.Request) {
	setCaptchaNoStore(w)
	var req puzzleCaptchaVerifyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		sendError(w, "请求格式错误", http.StatusBadRequest)
		return
	}

	req.Token = strings.TrimSpace(req.Token)
	req.Scene = strings.TrimSpace(req.Scene)
	if req.Token == "" {
		sendError(w, "验证码不能为空", http.StatusBadRequest)
		return
	}
	if req.Scene != "login" && req.Scene != "register" && req.Scene != "forgotPassword" {
		sendError(w, "验证码场景错误", http.StatusBadRequest)
		return
	}
	captchaType, err := getConfiguredCaptchaType()
	if err != nil {
		sendError(w, "验证码配置暂不可用，请稍后重试", http.StatusServiceUnavailable)
		return
	}
	if req.CaptchaType == "" {
		req.CaptchaType = "slide"
	}
	if req.CaptchaType != captchaType {
		sendError(w, "验证码类型已变化，请重新验证", http.StatusBadRequest)
		return
	}
	if captchaType == "turnstile" {
		turnstileVerifyHandler(w, r, req)
		return
	}
	if req.CaptchaType == "click" || req.CaptchaType == "rotate" {
		verifyGoCaptchaHandler(w, r, req)
		return
	}

	item := PuzzleCaptchaCache.Get(req.Token)
	if item == nil {
		sendError(w, "验证码已过期，请重新验证", http.StatusBadRequest)
		return
	}
	record := item.Value()
	if record == nil {
		PuzzleCaptchaCache.Delete(req.Token)
		sendError(w, "验证码已过期，请重新验证", http.StatusBadRequest)
		return
	}
	if record.CaptchaType != "" && record.CaptchaType != "slide" {
		PuzzleCaptchaCache.Delete(req.Token)
		sendError(w, "验证码类型已变化，请重新验证", http.StatusBadRequest)
		return
	}
	if record.Attempts >= puzzleCaptchaMaxAttempts {
		PuzzleCaptchaCache.Delete(req.Token)
		sendError(w, "验证码错误次数过多，请重新获取", http.StatusBadRequest)
		return
	}
	if record.RequestHash != captchaRequestHash(r) {
		PuzzleCaptchaCache.Delete(req.Token)
		sendError(w, "验证环境已变化，请重新验证", http.StatusBadRequest)
		return
	}

	solvedX := normalizePuzzleX(req.X, req.DisplayWidth)
	ok := math.Abs(float64(solvedX-record.TargetX)) <= puzzleCaptchaTolerance &&
		math.Abs(float64(req.Y-record.TargetY)) <= puzzleCaptchaPieceRadius &&
		validatePuzzleTrack(req.Track, req.Duration)
	if !ok {
		record.Attempts++
		record.LastAccess = time.Now()
		if record.Attempts >= puzzleCaptchaMaxAttempts {
			PuzzleCaptchaCache.Delete(req.Token)
		} else {
			PuzzleCaptchaCache.Set(req.Token, record, puzzleCaptchaTTL)
		}
		sendError(w, "验证失败，请重试", http.StatusBadRequest)
		return
	}

	PuzzleCaptchaCache.Delete(req.Token)
	ticket := uuid.NewString()
	PuzzleCaptchaTicketCache.Set(ticket, &PuzzleCaptchaTicketRecord{
		CaptchaType: "slide",
		Scene:       req.Scene,
		RequestHash: record.RequestHash,
		CreatedAt:   time.Now(),
	}, puzzleCaptchaTicketTTL)

	sendSuccess(w, map[string]interface{}{
		"ticket":    ticket,
		"expiresIn": int(puzzleCaptchaTicketTTL.Seconds()),
	}, "验证通过")
}

func setCaptchaNoStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
}

// 统一验证码 ticket 消费入口
func consumeCaptchaTicket(ticket, scene string, r *http.Request) error {
	ticket = strings.TrimSpace(ticket)
	if ticket == "" {
		return &CustomError{Code: "CAPTCHA_REQUIRED", Message: "请先完成验证"}
	}
	captchaType, err := getConfiguredCaptchaType()
	if err != nil {
		return &CustomError{Code: "CAPTCHA_UNAVAILABLE", Message: "验证码配置暂不可用，请稍后重试"}
	}

	// GETDEL 原子消费：并发提交同一张票据时只有一个请求能拿到记录
	item := PuzzleCaptchaTicketCache.Take(ticket)
	if item == nil {
		return &CustomError{Code: "CAPTCHA_EXPIRED", Message: "安全验证已过期，请重新验证"}
	}
	record := item.Value()
	if record == nil {
		return &CustomError{Code: "CAPTCHA_EXPIRED", Message: "安全验证已过期，请重新验证"}
	}
	if (record.CaptchaType != "" && record.CaptchaType != captchaType) || (record.CaptchaType == "" && captchaType == "turnstile") {
		return &CustomError{Code: "CAPTCHA_TYPE_CHANGED", Message: "验证码类型已变化，请重新验证"}
	}
	if record.Scene != scene {
		return &CustomError{Code: "CAPTCHA_SCENE_MISMATCH", Message: "安全验证场景不匹配，请重新验证"}
	}
	if record.RequestHash != captchaRequestHash(r) {
		return &CustomError{Code: "CAPTCHA_ENV_CHANGED", Message: "验证环境已变化，请重新验证"}
	}
	return nil
}

func consumePuzzleCaptchaTicket(ticket, scene string, r *http.Request) (bool, string) {
	if err := consumeCaptchaTicket(ticket, scene, r); err != nil {
		return false, err.Error()
	}
	return true, ""
}

func createPendingLogin2FATicket(uid int64, username string, r *http.Request) string {
	ticket := uuid.NewString()
	PendingLogin2FACache.Set(ticket, &PendingLogin2FARecord{
		UID:         uid,
		Username:    username,
		RequestHash: captchaRequestHash(r),
		CreatedAt:   time.Now(),
	}, puzzlePendingLoginTTL)
	return ticket
}

func verifyPendingLogin2FATicket(ticket string, uid int64, username string, r *http.Request) (bool, string) {
	ticket = strings.TrimSpace(ticket)
	if ticket == "" {
		return false, "登录验证已过期，请重新登录"
	}
	item := PendingLogin2FACache.Get(ticket)
	if item == nil {
		return false, "登录验证已过期，请重新登录"
	}
	record := item.Value()
	if record == nil {
		PendingLogin2FACache.Delete(ticket)
		return false, "登录验证已过期，请重新登录"
	}
	if record.UID != uid || !strings.EqualFold(record.Username, username) || record.RequestHash != captchaRequestHash(r) {
		PendingLogin2FACache.Delete(ticket)
		return false, "登录验证无效，请重新登录"
	}
	// 单张票据的尝试次数用原子自增计数，并发下不会丢自增
	n, err := redisAtomicFixedWindowIncr(PendingLogin2FATryCache, ticket, puzzlePendingLoginTTL)
	if err == nil && n > int64(maxPendingLogin2FAAttempts) {
		PendingLogin2FACache.Delete(ticket)
		PendingLogin2FATryCache.Delete(ticket)
		return false, "验证尝试次数过多，请重新登录"
	}
	return true, ""
}

func consumePendingLogin2FATicket(ticket string) {
	if ticket != "" {
		PendingLogin2FACache.Delete(ticket)
		PendingLogin2FATryCache.Delete(ticket)
	}
}

func normalizePuzzleX(x int, displayWidth int) int {
	if displayWidth <= 0 || displayWidth == puzzleCaptchaWidth {
		return x
	}
	return int(math.Round(float64(x) * float64(puzzleCaptchaWidth) / float64(displayWidth)))
}

func validatePuzzleTrack(track []puzzleCaptchaPoint, duration int) bool {
	// Pointer-event timing and hand jitter vary by device, so track data is only
	// checked for basic integrity here; the server-side target coordinate remains authoritative.
	if duration < puzzleMinSolveMillis || duration > puzzleMaxSolveMillis {
		return false
	}
	if len(track) < puzzleMinTrackPoints {
		return false
	}
	first := track[0]
	last := track[len(track)-1]
	if last.X <= first.X {
		return false
	}

	// 采样间隔合理性：平均每段耗时过长 → 点是稀疏硬凑的，而非真人连续 move 采集。
	if duration/(len(track)-1) > puzzleTrackMaxAvgInterval {
		return false
	}

	// 时间戳必须单调，且相邻点不能出现不可能的超大跳跃。
	validIntervals := 0
	for i := 1; i < len(track); i++ {
		if track[i].T < track[i-1].T {
			return false
		}
		if track[i].T == track[i-1].T {
			continue
		}
		validIntervals++
		if absInt(track[i].X-track[i-1].X) > puzzleCaptchaWidth {
			return false
		}
	}

	return validIntervals >= 2
}

func captchaRequestHash(r *http.Request) string {
	ip := getClientIPBestEffort(r)
	ua := r.Header.Get("User-Agent")
	acceptLang := r.Header.Get("Accept-Language")
	acceptEnc := r.Header.Get("Accept-Encoding")
	// 增强指纹：加入更多浏览器特征，防止简单伪造UA绕过
	// 新增：Sec-CH-UA（Chromium客户端提示）、DNT、Viewport
	secChUA := r.Header.Get("Sec-CH-UA")
	secChUAPlatform := r.Header.Get("Sec-CH-UA-Platform")
	dnt := r.Header.Get("DNT")
	viewport := r.Header.Get("Viewport-Width")
	sum := sha256.Sum256([]byte(ip + "|" + ua + "|" + acceptLang + "|" + acceptEnc + "|" + secChUA + "|" + secChUAPlatform + "|" + dnt + "|" + viewport))
	return hex.EncodeToString(sum[:])
}

func findPuzzleBackgrounds() []string {
	var paths []string
	var walk func(string)
	walk = func(currentDir string) {
		entries, err := os.ReadDir(currentDir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			path := filepath.Join(currentDir, entry.Name())
			if entry.IsDir() {
				if isGoCaptchaTileDirectory(path) {
					continue
				}
				walk(path)
				continue
			}
			ext := strings.ToLower(filepath.Ext(entry.Name()))
			if puzzleBgExts[ext] {
				paths = append(paths, path)
			}
		}
	}
	walk(captchaUploadDir)
	return paths
}

func decodeImageFile(path string) image.Image {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".png" {
		img, err := png.Decode(f)
		if err == nil {
			return img
		}
		return nil
	}
	img, err := jpeg.Decode(f)
	if err == nil {
		return img
	}
	return nil
}

func resizeImage(src image.Image, width, height int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	sb := src.Bounds()
	sw := sb.Dx()
	sh := sb.Dy()
	targetRatio := float64(width) / float64(height)
	srcRatio := float64(sw) / float64(sh)
	crop := sb
	if srcRatio > targetRatio {
		newW := int(float64(sh) * targetRatio)
		x0 := sb.Min.X + secureRandInt(maxInt(1, sw-newW+1))
		crop = image.Rect(x0, sb.Min.Y, x0+newW, sb.Max.Y)
	} else if srcRatio < targetRatio {
		newH := int(float64(sw) / targetRatio)
		y0 := sb.Min.Y + secureRandInt(maxInt(1, sh-newH+1))
		crop = image.Rect(sb.Min.X, y0, sb.Max.X, y0+newH)
	}
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, xdraw.Over, nil)
	return dst
}

func encodePNGDataURL(img image.Image) (string, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func encodeJPEGDataURL(img image.Image) (string, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 100}); err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func secureRandInt(max int) int {
	if max <= 0 {
		return 0
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return mrand.Intn(max)
	}
	// 在无符号空间内取模，避免 int 溢出（n==MinInt64 时 -n 仍为负）导致返回负数 → 负索引 panic
	n := uint64(b[0])<<56 | uint64(b[1])<<48 | uint64(b[2])<<40 | uint64(b[3])<<32 |
		uint64(b[4])<<24 | uint64(b[5])<<16 | uint64(b[6])<<8 | uint64(b[7])
	return int(n % uint64(max))
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
