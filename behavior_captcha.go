package main

import (
	_ "embed"
	"fmt"
	"image"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/golang/freetype"
	"github.com/golang/freetype/truetype"
	"github.com/google/uuid"
	"github.com/wenlng/go-captcha/v2/base/option"
	"github.com/wenlng/go-captcha/v2/click"
	"github.com/wenlng/go-captcha/v2/rotate"
)

//go:embed fzshengsksjw_cu.ttf
var goCaptchaChineseFont []byte

const (
	goCaptchaClickWidth    = 300
	goCaptchaClickHeight   = 220
	goCaptchaClickPadding  = 6
	goCaptchaClickThumbW   = 150
	goCaptchaClickThumbH   = 40
	goCaptchaRotateWidth   = 300
	goCaptchaRotateHeight  = 260
	goCaptchaRotateSize    = 220
	goCaptchaRotatePadding = 8
)

type clickCaptchaNewResponse struct {
	CaptchaType string `json:"captchaType"`
	Token       string `json:"token"`
	Image       string `json:"image"`
	Thumb       string `json:"thumb"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	ThumbWidth  int    `json:"thumbWidth"`
	ThumbHeight int    `json:"thumbHeight"`
	ExpiresIn   int    `json:"expiresIn"`
}

type rotateCaptchaNewResponse struct {
	CaptchaType string `json:"captchaType"`
	Token       string `json:"token"`
	Image       string `json:"image"`
	Thumb       string `json:"thumb"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Size        int    `json:"size"`
	ThumbSize   int    `json:"thumbSize"`
	ExpiresIn   int    `json:"expiresIn"`
}

func getConfiguredCaptchaType() (string, error) {
	value, err := GetConfigFromDB("captcha_type")
	if err != nil {
		return "", err
	}

	switch strings.ToLower(strings.TrimSpace(value)) {
	case "click", "rotate", "turnstile":
		return strings.ToLower(strings.TrimSpace(value)), nil
	case "", "slide":
		return "slide", nil
	default:
		return "", fmt.Errorf("验证码类型配置错误")
	}
}

func allowCaptchaChallenge(w http.ResponseWriter, r *http.Request) bool {
	setCaptchaNoStore(w)
	clientIP := getClientIPBestEffort(r)
	if !checkCaptchaRefreshRate(clientIP) {
		sendError(w, "请求过于频繁，请稍后再试", http.StatusTooManyRequests)
		return false
	}
	return true
}

func clickCaptchaNewHandler(w http.ResponseWriter, r *http.Request) {
	if !allowCaptchaChallenge(w, r) {
		return
	}

	clickBg, err := loadPuzzleBackground(goCaptchaClickWidth, goCaptchaClickHeight)
	if err != nil {
		sendError(w, "验证码背景资源不可用", http.StatusInternalServerError)
		return
	}

	font, err := freetype.ParseFont(goCaptchaChineseFont)
	if err != nil {
		sendError(w, "验证码字体资源不可用", http.StatusInternalServerError)
		return
	}

	builder := click.NewBuilder(
		click.WithImageSize(option.Size{Width: goCaptchaClickWidth, Height: goCaptchaClickHeight}),
		click.WithRangeLen(option.RangeVal{Min: 5, Max: 6}),
		click.WithRangeVerifyLen(option.RangeVal{Min: 2, Max: 3}),
	)
	builder.SetResources(
		click.WithChars([]string{"我", "是", "行", "为", "式", "验", "证", "码", "的", "随", "机", "文", "本", "种", "子"}),
		click.WithFonts([]*truetype.Font{font}),
		click.WithBackgrounds([]image.Image{applyPuzzleDistortion(clickBg)}),
	)

	captData, err := builder.Make().Generate()
	if err != nil {
		sendError(w, "生成验证码失败", http.StatusInternalServerError)
		return
	}

	imageData, err := captData.GetMasterImage().ToBase64()
	if err != nil {
		sendError(w, "生成验证码失败", http.StatusInternalServerError)
		return
	}
	thumbData, err := captData.GetThumbImage().ToBase64()
	if err != nil {
		sendError(w, "生成验证码失败", http.StatusInternalServerError)
		return
	}

	dots := captData.GetData()
	targets := make([]CaptchaClickTarget, 0, len(dots))
	for _, dot := range dots {
		targets = append(targets, CaptchaClickTarget{
			Index:  dot.Index,
			X:      dot.X,
			Y:      dot.Y,
			Width:  dot.Width,
			Height: dot.Height,
		})
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Index < targets[j].Index })

	token := uuid.NewString()
	now := time.Now()
	PuzzleCaptchaCache.Set(token, &PuzzleCaptchaRecord{
		CaptchaType: "click",
		ClickDots:   targets,
		Attempts:    0,
		RequestHash: captchaRequestHash(r),
		CreatedAt:   now,
		LastAccess:  now,
	}, puzzleCaptchaTTL)

	sendSuccess(w, clickCaptchaNewResponse{
		CaptchaType: "click",
		Token:       token,
		Image:       imageData,
		Thumb:       thumbData,
		Width:       goCaptchaClickWidth,
		Height:      goCaptchaClickHeight,
		ThumbWidth:  goCaptchaClickThumbW,
		ThumbHeight: goCaptchaClickThumbH,
		ExpiresIn:   int(puzzleCaptchaTTL.Seconds()),
	}, "获取验证码成功")
}

func rotateCaptchaNewHandler(w http.ResponseWriter, r *http.Request) {
	if !allowCaptchaChallenge(w, r) {
		return
	}

	rotateBg, err := loadPuzzleBackground(goCaptchaRotateSize, goCaptchaRotateSize)
	if err != nil {
		sendError(w, "验证码背景资源不可用", http.StatusInternalServerError)
		return
	}

	builder := rotate.NewBuilder(
		rotate.WithImageSquareSize(goCaptchaRotateSize),
		rotate.WithRangeAnglePos([]option.RangeVal{{Min: 30, Max: 330}}),
	)
	builder.SetResources(rotate.WithImages([]image.Image{
		applyPuzzleDistortion(rotateBg),
	}))

	captData, err := builder.Make().Generate()
	if err != nil {
		sendError(w, "生成验证码失败", http.StatusInternalServerError)
		return
	}

	imageData, err := captData.GetMasterImage().ToBase64()
	if err != nil {
		sendError(w, "生成验证码失败", http.StatusInternalServerError)
		return
	}
	thumbData, err := captData.GetThumbImage().ToBase64()
	if err != nil {
		sendError(w, "生成验证码失败", http.StatusInternalServerError)
		return
	}

	block := captData.GetData()
	if block == nil {
		sendError(w, "生成验证码失败", http.StatusInternalServerError)
		return
	}

	token := uuid.NewString()
	now := time.Now()
	PuzzleCaptchaCache.Set(token, &PuzzleCaptchaRecord{
		CaptchaType: "rotate",
		RotateAngle: block.Angle,
		Attempts:    0,
		RequestHash: captchaRequestHash(r),
		CreatedAt:   now,
		LastAccess:  now,
	}, puzzleCaptchaTTL)

	sendSuccess(w, rotateCaptchaNewResponse{
		CaptchaType: "rotate",
		Token:       token,
		Image:       imageData,
		Thumb:       thumbData,
		Width:       goCaptchaRotateWidth,
		Height:      goCaptchaRotateHeight,
		Size:        goCaptchaRotateSize,
		ThumbSize:   block.Width,
		ExpiresIn:   int(puzzleCaptchaTTL.Seconds()),
	}, "获取验证码成功")
}

func verifyGoCaptchaHandler(w http.ResponseWriter, r *http.Request, req puzzleCaptchaVerifyRequest) {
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
	if record.CaptchaType != req.CaptchaType {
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

	ok := false
	switch req.CaptchaType {
	case "click":
		ok = verifyClickCaptchaDots(req.Dots, record.ClickDots)
	case "rotate":
		ok = req.Angle >= 0 && req.Angle <= 360 && rotate.Validate(req.Angle, record.RotateAngle, goCaptchaRotatePadding)
	}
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
		CaptchaType: record.CaptchaType,
		Scene:       req.Scene,
		RequestHash: record.RequestHash,
		CreatedAt:   time.Now(),
	}, puzzleCaptchaTicketTTL)

	sendSuccess(w, map[string]interface{}{
		"ticket":    ticket,
		"expiresIn": int(puzzleCaptchaTicketTTL.Seconds()),
	}, "验证通过")
}

func verifyClickCaptchaDots(points []captchaClickPoint, targets []CaptchaClickTarget) bool {
	if len(points) == 0 || len(points) != len(targets) {
		return false
	}

	for index, point := range points {
		target := targets[index]
		if point.Index != index+1 || !click.Validate(point.X, point.Y, target.X, target.Y, target.Width, target.Height, goCaptchaClickPadding) {
			return false
		}
	}
	return true
}
