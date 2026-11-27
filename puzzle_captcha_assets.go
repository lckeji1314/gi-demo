package main

import (
	"fmt"
	"image"
	"math"
	"sync"
	"time"

	mrand "math/rand"
)

// ================================
// 验证码背景图资产缓存
// ================================
//
// 原实现每次生成验证码都要：
//   1. 递归遍历 uploads/captcha_bg 收集全部图片路径；
//   2. 重新打开并解码一张原图（可能是几 MB 的 JPEG）；
//   3. 再做一次 CatmullRom 缩放。
// 图片数量到 100 张后，这三步都在请求热路径上，纯属重复劳动。
//
// 这里缓存两样东西：
//   - 目录扫描结果（短 TTL，新增图片最多 1 分钟后可见）；
//   - 按 (路径, 宽, 高) 缓存的已解码、已缩放图片。
//
// 缓存内的图片只读：扭曲/噪点等有随机性的加工一律写到新分配的图像里。

const (
	puzzleBgPathCacheTTL = time.Minute
	puzzleImageCacheSize = 96
)

var (
	puzzleBgPathMu  sync.Mutex
	puzzleBgPaths   []string
	puzzleBgPathsAt time.Time

	puzzleImageMu    sync.Mutex
	puzzleImageCache = make(map[string]*image.RGBA)
	puzzleImageOrder []string
)

// loadPuzzleBackground 返回指定尺寸验证码背景图（已解码并缩放）。
// 同一张图重复请求时直接复用缓存，避免重复解码与缩放。
func loadPuzzleBackground(width, height int) (*image.RGBA, error) {
	path, err := pickPuzzleBackgroundPath()
	if err != nil {
		return nil, err
	}
	return cachedPuzzleBackground(path, width, height)
}

// pickPuzzleBackgroundPath 从缓存的路径列表中随机挑一张背景图。
func pickPuzzleBackgroundPath() (string, error) {
	paths := puzzleBackgroundPaths()
	if len(paths) == 0 {
		return "", fmt.Errorf("未找到验证码背景图片: %s", captchaUploadDir)
	}
	return paths[secureRandInt(len(paths))], nil
}

func puzzleBackgroundPaths() []string {
	puzzleBgPathMu.Lock()
	defer puzzleBgPathMu.Unlock()

	if len(puzzleBgPaths) > 0 && time.Since(puzzleBgPathsAt) < puzzleBgPathCacheTTL {
		return puzzleBgPaths
	}

	paths := findPuzzleBackgrounds()
	if len(paths) > 0 {
		puzzleBgPaths = paths
		puzzleBgPathsAt = time.Now()
		return paths
	}
	// 目录暂时读不到时保留旧结果，避免一次 IO 抖动把所有验证码打成 500。
	return puzzleBgPaths
}

func cachedPuzzleBackground(path string, width, height int) (*image.RGBA, error) {
	key := fmt.Sprintf("%s|%d|%d", path, width, height)

	puzzleImageMu.Lock()
	if img, ok := puzzleImageCache[key]; ok {
		puzzleImageMu.Unlock()
		return img, nil
	}
	puzzleImageMu.Unlock()

	source := decodeImageFile(path)
	if source == nil {
		return nil, fmt.Errorf("验证码背景图片无法读取: %s", path)
	}
	// 先解出再缩放，避免持有全局锁做重活。
	resized := resizeImage(source, width, height)

	puzzleImageMu.Lock()
	defer puzzleImageMu.Unlock()
	if img, ok := puzzleImageCache[key]; ok {
		return img, nil
	}
	puzzleImageCache[key] = resized
	puzzleImageOrder = append(puzzleImageOrder, key)
	for len(puzzleImageOrder) > puzzleImageCacheSize {
		oldest := puzzleImageOrder[0]
		puzzleImageOrder = puzzleImageOrder[1:]
		delete(puzzleImageCache, oldest)
	}
	return resized, nil
}

// ================================
// 图形扭曲与噪点
// ================================
//
// 开源滑块的主要破解方式是 OpenCV 找缺口轮廓再拟合抖动轨迹。
// 对背景做轻微的正弦扭曲并叠加低强度噪点，可以打散缺口模板的边缘特征，
// 同时保持视觉上的自然度（振幅只有 2~5px，肉眼几乎无感）。
//
// 注意：扭曲必须作用在"未切图"的背景上，切图坐标才能与校验坐标保持一致。

func applyPuzzleDistortion(src *image.RGBA) *image.RGBA {
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return src
	}

	rnd := mrand.New(mrand.NewSource(time.Now().UnixNano() + int64(secureRandInt(1<<30))))

	warpX := 2.0 + rnd.Float64()*3.0
	warpY := 1.0 + rnd.Float64()*2.0
	periodX := 26.0 + rnd.Float64()*34.0
	periodY := 26.0 + rnd.Float64()*34.0
	phaseX := rnd.Float64() * 2 * math.Pi
	phaseY := rnd.Float64() * 2 * math.Pi

	dst := image.NewRGBA(bounds)
	for y := 0; y < h; y++ {
		offsetY := warpY * math.Sin(2*math.Pi*float64(y)/periodY+phaseY)
		for x := 0; x < w; x++ {
			offsetX := warpX * math.Sin(2*math.Pi*float64(x)/periodX+phaseX)
			sx := float64(x) - offsetX
			sy := float64(y) - offsetY

			r, g, b, a := sampleBilinear(src, sx, sy)
			// 每个通道叠加 ±5 的随机扰动，进一步破坏边缘模板匹配。
			r += float64(rnd.Intn(11) - 5)
			g += float64(rnd.Intn(11) - 5)
			b += float64(rnd.Intn(11) - 5)

			i := dst.PixOffset(bounds.Min.X+x, bounds.Min.Y+y)
			dst.Pix[i] = clampByte(r)
			dst.Pix[i+1] = clampByte(g)
			dst.Pix[i+2] = clampByte(b)
			dst.Pix[i+3] = a
		}
	}
	return dst
}

// sampleBilinear 在 RGBA 图像上做双线性采样，越界时钳制到边缘像素。
func sampleBilinear(src *image.RGBA, x, y float64) (float64, float64, float64, uint8) {
	bounds := src.Bounds()
	maxX := bounds.Max.X - bounds.Min.X - 1
	maxY := bounds.Max.Y - bounds.Min.Y - 1
	if maxX < 0 || maxY < 0 {
		return 0, 0, 0, 0
	}

	if x < 0 {
		x = 0
	} else if x > float64(maxX) {
		x = float64(maxX)
	}
	if y < 0 {
		y = 0
	} else if y > float64(maxY) {
		y = float64(maxY)
	}

	x0 := int(math.Floor(x))
	y0 := int(math.Floor(y))
	x1 := minInt(x0+1, maxX)
	y1 := minInt(y0+1, maxY)
	dx := x - float64(x0)
	dy := y - float64(y0)

	px := func(px, py int) (float64, float64, float64, uint8) {
		i := src.PixOffset(px, py)
		return float64(src.Pix[i]), float64(src.Pix[i+1]), float64(src.Pix[i+2]), src.Pix[i+3]
	}

	r00, g00, b00, a00 := px(x0, y0)
	r10, g10, b10, a10 := px(x1, y0)
	r01, g01, b01, a01 := px(x0, y1)
	r11, g11, b11, a11 := px(x1, y1)

	w00 := (1 - dx) * (1 - dy)
	w10 := dx * (1 - dy)
	w01 := (1 - dx) * dy
	w11 := dx * dy

	r := r00*w00 + r10*w10 + r01*w01 + r11*w11
	g := g00*w00 + g10*w10 + g01*w01 + g11*w11
	b := b00*w00 + b10*w10 + b01*w01 + b11*w11
	a := float64(a00)*w00 + float64(a10)*w10 + float64(a01)*w01 + float64(a11)*w11

	return r, g, b, uint8(math.Round(a))
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v)
}
