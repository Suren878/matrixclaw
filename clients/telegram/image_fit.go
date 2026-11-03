package telegram

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"

	xdraw "golang.org/x/image/draw"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// Chat models take pictures up to a few megabytes and a few thousand pixels a
// side (Anthropic: 5 MB); larger ones are scaled down to maxFittedImageSide.
const (
	maxModelImageBytes  = 4 << 20
	maxModelImageSide   = 4096
	maxFittedImageSide  = 2560
	maxDecodedImagePix  = 64 << 20
	fittedJPEGQuality   = 88
	fittedImageMIMEJPEG = "image/jpeg"
	fittedImageMIMEPNG  = "image/png"
)

var errImageFormat = errors.New("not a picture this server can read")

// fittedImage is a picture as a chat model is shown it.
type fittedImage struct {
	content  []byte
	mimeType string
	// changed marks a picture converted or scaled down from the original.
	changed bool
}

// fitImage returns content as a chat model takes it: BMP and TIFF become PNG
// or JPEG, and a picture over the size limits is scaled down. Other pictures
// are kept as they are.
func fitImage(content []byte) (fittedImage, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil {
		return fittedImage{}, fmt.Errorf("%w: %w", errImageFormat, err)
	}
	convert := format == "bmp" || format == "tiff"
	large := len(content) > maxModelImageBytes || max(config.Width, config.Height) > maxModelImageSide
	if !convert && !large {
		return fittedImage{content: content, mimeType: "image/" + format}, nil
	}
	if config.Width*config.Height > maxDecodedImagePix {
		return fittedImage{}, fmt.Errorf("picture is too large to process: %dx%d pixels", config.Width, config.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return fittedImage{}, fmt.Errorf("%w: %w", errImageFormat, err)
	}
	if side := max(config.Width, config.Height); side > maxFittedImageSide {
		width, height := config.Width*maxFittedImageSide/side, config.Height*maxFittedImageSide/side
		scaled := image.NewRGBA(image.Rect(0, 0, max(width, 1), max(height, 1)))
		xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), img, img.Bounds(), xdraw.Src, nil)
		img = scaled
	}
	out, mimeType, err := encodeFitted(img)
	if err != nil {
		return fittedImage{}, err
	}
	return fittedImage{content: out, mimeType: mimeType, changed: true}, nil
}

// encodeFitted is PNG for a picture with transparency that stays small, else
// JPEG over white.
func encodeFitted(img image.Image) ([]byte, string, error) {
	var buf bytes.Buffer
	if !opaque(img) {
		if err := png.Encode(&buf, img); err != nil {
			return nil, "", err
		}
		if buf.Len() <= maxModelImageBytes {
			return buf.Bytes(), fittedImageMIMEPNG, nil
		}
		flat := image.NewRGBA(img.Bounds())
		draw.Draw(flat, flat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
		img = flat
		buf.Reset()
	}
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: fittedJPEGQuality}); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), fittedImageMIMEJPEG, nil
}

func opaque(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	return false
}
