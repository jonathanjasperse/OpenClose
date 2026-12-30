package docs

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// MaxImageSide keeps pictures small enough to process quickly; vision models
// downscale internally anyway.
const MaxImageSide = 1344

// ImageDataURL loads an image, fixes phone-camera rotation, shrinks it and
// returns a JPEG data URL for the model.
func ImageDataURL(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", errors.New("this picture format isn't supported (try JPG or PNG)")
	}
	img = orient(img, exifOrientation(raw))
	img = shrink(img, MaxImageSide)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, flatten(img), &jpeg.Options{Quality: 88}); err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// Thumbnail writes a small JPEG preview used by the app's interface.
func Thumbnail(src, dst string, side int) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	small, err := Smaller(raw, side)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, small, 0o644)
}

// Smaller makes a JPEG of a picture that is at most side pixels long and tall.
func Smaller(raw []byte, side int) ([]byte, error) {
	size, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if size.Width*size.Height > 200_000_000 {
		return nil, errors.New("this picture is too large")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	// Turned after it is small, which is many times quicker for a photo.
	img = orient(shrink(img, side), exifOrientation(raw))
	var buf bytes.Buffer
	err = jpeg.Encode(&buf, flatten(img), &jpeg.Options{Quality: 82})
	return buf.Bytes(), err
}

func shrink(img image.Image, side int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= side && h <= side {
		return img
	}
	if w > h {
		h = h * side / w
		w = side
	} else {
		w = w * side / h
		h = side
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(1, w), max(1, h)))
	xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)
	return dst
}

// flatten puts transparent images on white so JPEG doesn't turn them black.
func flatten(img image.Image) image.Image {
	b := img.Bounds()
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, image.White, image.Point{}, draw.Src)
	draw.Draw(dst, b, img, b.Min, draw.Over)
	return dst
}

func orient(img image.Image, o int) image.Image {
	if o <= 1 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	var dst *image.RGBA
	if o >= 5 {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	} else {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.At(b.Min.X+x, b.Min.Y+y)
			var nx, ny int
			switch o {
			case 2:
				nx, ny = w-1-x, y
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			dst.Set(nx, ny, c)
		}
	}
	return dst
}

// exifOrientation reads the orientation tag from a JPEG's EXIF block.
func exifOrientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 < len(b) {
		if b[i] != 0xFF {
			return 1
		}
		marker := b[i+1]
		size := int(binary.BigEndian.Uint16(b[i+2:]))
		if marker == 0xE1 && i+10 < len(b) && string(b[i+4:i+10]) == "Exif\x00\x00" {
			tiff := b[i+10:]
			if len(tiff) < 8 {
				return 1
			}
			var bo binary.ByteOrder = binary.BigEndian
			if string(tiff[:2]) == "II" {
				bo = binary.LittleEndian
			}
			off := int(bo.Uint32(tiff[4:]))
			if off+2 > len(tiff) {
				return 1
			}
			n := int(bo.Uint16(tiff[off:]))
			for k := 0; k < n; k++ {
				e := off + 2 + k*12
				if e+12 > len(tiff) {
					return 1
				}
				if bo.Uint16(tiff[e:]) == 0x0112 {
					return int(bo.Uint16(tiff[e+8:]))
				}
			}
			return 1
		}
		if marker == 0xDA {
			return 1
		}
		i += 2 + size
	}
	return 1
}
