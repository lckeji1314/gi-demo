package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sync"
)

// Official go-captcha resources are deployed alongside the production
// background images. Each tile directory contains tile.png,
// tile-shadow.png and tile-mask.png.
const captchaUploadDir = "uploads/captcha_bg"

type goCaptchaTileResource struct {
	overlay image.Image
	shadow  image.Image
	mask    image.Image
}

var (
	goCaptchaTileOnce sync.Once
	goCaptchaTiles    []*goCaptchaTileResource
	goCaptchaTileErr  error
)

func loadGoCaptchaTileResources() ([]*goCaptchaTileResource, error) {
	goCaptchaTileOnce.Do(func() {
		for i := 1; i <= 4; i++ {
			dir := filepath.Join(captchaUploadDir, fmt.Sprintf("tile-%d", i))
			overlay, err := decodeGoCaptchaTile(filepath.Join(dir, "tile.png"))
			if err != nil {
				goCaptchaTileErr = err
				return
			}
			shadow, err := decodeGoCaptchaTile(filepath.Join(dir, "tile-shadow.png"))
			if err != nil {
				goCaptchaTileErr = err
				return
			}
			mask, err := decodeGoCaptchaTile(filepath.Join(dir, "tile-mask.png"))
			if err != nil {
				goCaptchaTileErr = err
				return
			}
			goCaptchaTiles = append(goCaptchaTiles, &goCaptchaTileResource{
				overlay: overlay,
				shadow:  shadow,
				mask:    mask,
			})
		}
	})
	return goCaptchaTiles, goCaptchaTileErr
}

func decodeGoCaptchaTile(path string) (image.Image, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 go-captcha 资源 %s 失败: %w", filepath.ToSlash(path), err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("解析 go-captcha 资源 %s 失败: %w", filepath.ToSlash(path), err)
	}
	return img, nil
}

func isGoCaptchaTileDirectory(path string) bool {
	switch filepath.Base(filepath.Clean(path)) {
	case "tile-1", "tile-2", "tile-3", "tile-4":
		return true
	default:
		return false
	}
}
