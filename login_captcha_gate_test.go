package main

import (
	"image"
	"image/color"
	"testing"
)

func TestParseLoginCaptchaThreshold(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want int
	}{
		{"空值回落默认", "", loginCaptchaDefaultThreshold},
		{"空白回落默认", "   ", loginCaptchaDefaultThreshold},
		{"非法值回落默认", "abc", loginCaptchaDefaultThreshold},
		{"零表示每次都要求", "0", 0},
		{"正常值", "7", 7},
		{"负数钳制为 0", "-3", 0},
		{"超上限钳制", "999", loginCaptchaMaxThreshold},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseLoginCaptchaThreshold(tc.raw); got != tc.want {
				t.Fatalf("parseLoginCaptchaThreshold(%q) = %d, want %d", tc.raw, got, tc.want)
			}
		})
	}
}

func TestLoginCaptchaFailureKeyIsStableAndCaseInsensitive(t *testing.T) {
	a := loginCaptchaFailureKey("user", "Alice")
	b := loginCaptchaFailureKey("user", " alice ")
	if a != b {
		t.Fatalf("用户名大小写/空白应归一化: %q vs %q", a, b)
	}
	if a == loginCaptchaFailureKey("ip", "Alice") {
		t.Fatal("不同维度的 key 不应相同")
	}
}

func TestApplyPuzzleDistortionKeepsSize(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 64, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 64; x++ {
			src.Set(x, y, color.RGBA{R: uint8(x * 4), G: uint8(y * 8), B: 128, A: 255})
		}
	}

	dst := applyPuzzleDistortion(src)
	if dst.Bounds().Dx() != 64 || dst.Bounds().Dy() != 32 {
		t.Fatalf("尺寸变化: %v", dst.Bounds())
	}
	// 扭曲是带随机性的，只保证输出不是原图逐像素拷贝。
	same := true
	for i := range src.Pix {
		if src.Pix[i] != dst.Pix[i] {
			same = false
			break
		}
	}
	if same {
		t.Fatal("扭曲后图像与原始图像完全一致，加工未生效")
	}
}

func TestApplyPuzzleDistortionHandlesTinyImages(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1, 1))
	if dst := applyPuzzleDistortion(src); dst.Bounds().Dx() != 1 || dst.Bounds().Dy() != 1 {
		t.Fatalf("1x1 图像异常: %v", dst.Bounds())
	}
}
