package main

import (
	"image"
	"image/draw"

	xdraw "golang.org/x/image/draw"
)

// renderGoCaptchaTile follows go-captcha/v2/slide's drawing order:
//
//  1. Scale and draw ShadowImage on a copy of the background.
//  2. Crop the clean background at the target position and apply MaskImage.
//  3. Draw OverlayImage over the masked crop to form the draggable tile.
func renderGoCaptchaTile(bg *image.RGBA, resource *goCaptchaTileResource, x, y, size int) (*image.RGBA, *image.RGBA) {
	master := image.NewRGBA(bg.Bounds())
	draw.Draw(master, master.Bounds(), bg, image.Point{}, draw.Src)

	shadow := scaleGoCaptchaTileImage(resource.shadow, size)
	shadowRect := image.Rect(x, y, x+size, y+size)
	draw.Draw(master, shadowRect, shadow, image.Point{}, draw.Over)

	cleanCrop := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.Draw(cleanCrop, cleanCrop.Bounds(), bg, image.Pt(x, y), draw.Src)

	mask := scaleGoCaptchaTileImage(resource.mask, size)
	tile := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.DrawMask(tile, tile.Bounds(), cleanCrop, image.Point{}, mask, image.Point{}, draw.Over)

	overlay := scaleGoCaptchaTileImage(resource.overlay, size)
	draw.Draw(tile, tile.Bounds(), overlay, image.Point{}, draw.Over)

	return master, nrgbaToRGBA(tile)
}

func addGoCaptchaDecoyShadow(dst *image.RGBA, resource *goCaptchaTileResource, x, y, size int) {
	shadow := scaleGoCaptchaTileImage(resource.shadow, size)
	draw.Draw(dst, image.Rect(x, y, x+size, y+size), shadow, image.Point{}, draw.Over)
}

func goCaptchaDecoyPosition(width, height, size, targetX, targetY int) (int, int) {
	const margin = 8

	x := margin
	if targetX < width/2 {
		x = width - size - margin
	}
	y := margin
	if targetY < height/2 {
		y = height - size - margin
	}
	return x, y
}

func scaleGoCaptchaTileImage(src image.Image, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	xdraw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	return dst
}

func nrgbaToRGBA(src *image.NRGBA) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), src, image.Point{}, draw.Src)
	return dst
}
