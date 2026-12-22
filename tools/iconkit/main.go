// Command iconkit turns the app icon source into every icon OpenClose needs:
//
//	build/appicon.png          1024px master (Wails also makes the macOS .icns from it)
//	build/windows/icon.ico     multi-size Windows icon (app, taskbar, installer)
//	frontend/public/logo.png   logo used inside the app
//
// With -android <res folder> it writes only the Android launcher picture,
// ic_launcher_art, at each screen density (scripts/build-android.ps1).
//
// Source, in order of preference:
//
//	branding/icon.png   a finished picture (any size, square). A solid black
//	                    background around the rounded tile is made transparent.
//	branding/icon.svg   the editable vector version
//
// Run from the repository root:  go run ./tools/iconkit
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"

	_ "image/jpeg"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

func main() {
	android := flag.String("android", "", "write only the Android launcher picture, into this res folder")
	flag.Parse()
	src := flag.Arg(0)
	if src == "" {
		for _, c := range []string{"branding/icon.png", "branding/icon.jpg", "branding/icon.webp", "branding/icon.svg"} {
			if _, err := os.Stat(c); err == nil {
				src = c
				break
			}
		}
	}
	if src == "" {
		fail(fmt.Errorf("no icon source found in branding/"))
	}
	vector := filepath.Ext(src) == ".svg"

	var master *image.RGBA
	var err error
	if vector {
		master, err = render(src, 1024)
	} else {
		master, err = loadPicture(src)
	}
	if err != nil {
		fail(err)
	}
	if *android != "" {
		must(writeAndroid(*android, master))
		fmt.Printf("Android launcher picture written from %s\n", src)
		return
	}
	must(writePNG("build/appicon.png", master))
	must(writePNG("frontend/public/logo.png", resize(master, 256)))

	var imgs []image.Image
	for _, s := range []int{16, 20, 24, 32, 40, 48, 64, 128, 256} {
		if vector {
			// Small sizes come straight from the vector for crisp edges.
			im, err := render(src, s)
			if err != nil {
				fail(err)
			}
			imgs = append(imgs, im)
		} else {
			imgs = append(imgs, resize(master, s))
		}
	}
	must(writeICO("build/windows/icon.ico", imgs))
	fmt.Printf("icons written from %s: build/appicon.png, build/windows/icon.ico, frontend/public/logo.png\n", src)
}

// loadPicture reads a raster icon, makes it 1024x1024 and turns a dark
// background that surrounds the tile (common in exported artwork) transparent.
func loadPicture(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	img := resize(src, 1024)
	clearBackground(img)
	return fillCanvas(img), nil
}

// fillCanvas crops away transparent margins and scales the artwork so it
// fills the icon like other apps' icons do (a tiny 2% edge is kept).
func fillCanvas(img *image.RGBA) *image.RGBA {
	b := img.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.RGBAAt(x, y).A > 24 {
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x), max(maxY, y)
			}
		}
	}
	if maxX <= minX || maxY <= minY {
		return img
	}
	w, h := maxX-minX+1, maxY-minY+1
	side := max(w, h)
	pad := side / 50
	crop := image.NewRGBA(image.Rect(0, 0, side+2*pad, side+2*pad))
	xdraw.Draw(crop, image.Rect(pad+(side-w)/2, pad+(side-h)/2, pad+(side-w)/2+w, pad+(side-h)/2+h), img, image.Pt(minX, minY), xdraw.Src)
	return resize(crop, 1024)
}

// clearBackground flood-fills from the corners through near-black pixels and
// makes them transparent, with a soft ramp so edges stay smooth. Pixels that
// are already transparent are left alone.
func clearBackground(img *image.RGBA) {
	const hard, soft = 6, 20 // luminance: fully clear below hard, ramp to soft
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	lum := func(x, y int) int {
		c := img.RGBAAt(x, y)
		if c.A < 250 {
			return -1 // already has transparency: keep as is
		}
		return (int(c.R)*299 + int(c.G)*587 + int(c.B)*114) / 1000
	}
	seen := make([]bool, w*h)
	stack := [][2]int{{0, 0}, {w - 1, 0}, {0, h - 1}, {w - 1, h - 1}}
	for len(stack) > 0 {
		p := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		x, y := p[0], p[1]
		if x < 0 || y < 0 || x >= w || y >= h || seen[y*w+x] {
			continue
		}
		seen[y*w+x] = true
		l := lum(x, y)
		if l < 0 || l >= soft {
			continue
		}
		c := img.RGBAAt(x, y)
		a := 0
		if l > hard {
			a = (l - hard) * 255 / (soft - hard)
		}
		// Keep the colour (un-premultiplied) and fade it out.
		img.SetRGBA(x, y, color.RGBA{uint8(int(c.R) * a / 255), uint8(int(c.G) * a / 255), uint8(int(c.B) * a / 255), uint8(a)})
		stack = append(stack, [2]int{x + 1, y}, [2]int{x - 1, y}, [2]int{x, y + 1}, [2]int{x, y - 1})
	}
}

// writeAndroid makes the picture for Android's adaptive icon. A launcher cuts
// the middle 72 of its 108 units into a circle, a squircle or whatever shape
// it likes, and may slide the rest into view as icons move. The tile's own
// rounded rim would be cut unevenly by that, so the picture is only what is
// inside the rim, with its edges carried out to fill all 108 units.
func writeAndroid(res string, tile *image.RGBA) error {
	const (
		units  = 108.0
		shown  = 72.0
		inside = 0.88 // how much of the tile the shown part spans, clear of the rim
		round  = 0.16 // the rounding of its corners, inside the tile's own
		large  = 1296 // drawn at this size, then scaled down to each density
	)
	size := float64(tile.Bounds().Dx())
	half, radius := size*inside/2, size*round
	art := image.NewRGBA(image.Rect(0, 0, large, large))
	for y := range large {
		for x := range large {
			// Where this pixel falls on the tile, from its middle. Past the
			// edge it takes the colour of the nearest place inside.
			place := func(i int) float64 { return ((float64(i)+0.5)/large - 0.5) * units * size * inside / shown }
			px, py := place(x), place(y)
			dx, dy := math.Abs(px)-(half-radius), math.Abs(py)-(half-radius)
			if d := math.Hypot(dx, dy); dx > 0 && dy > 0 && d > radius {
				px = math.Copysign(half-radius+dx/d*radius, px)
				py = math.Copysign(half-radius+dy/d*radius, py)
			}
			px, py = min(max(px, -half), half), min(max(py, -half), half)
			c := tile.RGBAAt(int(size/2+px), int(size/2+py))
			c.A = 255 // drawn over black
			art.SetRGBA(x, y, c)
		}
	}
	for density, n := range map[string]int{"mdpi": 108, "hdpi": 162, "xhdpi": 216, "xxhdpi": 324, "xxxhdpi": 432} {
		if err := writePNG(filepath.Join(res, "mipmap-"+density, "ic_launcher_art.png"), resize(art, n)); err != nil {
			return err
		}
	}
	return nil
}

func render(path string, size int) (*image.RGBA, error) {
	icon, err := oksvg.ReadIcon(path, oksvg.StrictErrorMode)
	if err != nil {
		// Fall back to tolerant parsing so unsupported attributes don't stop a build.
		icon, err = oksvg.ReadIcon(path, oksvg.IgnoreErrorMode)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", path, err)
		}
	}
	icon.SetTarget(0, 0, float64(size), float64(size))
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	scanner := rasterx.NewScannerGV(size, size, img, img.Bounds())
	icon.Draw(rasterx.NewDasher(size, size, scanner), 1)
	return img, nil
}

func resize(src image.Image, size int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	return dst
}

func writePNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

// writeICO stores PNG-compressed images (supported since Windows Vista).
func writeICO(path string, imgs []image.Image) error {
	var blobs [][]byte
	for _, im := range imgs {
		var b bytes.Buffer
		if err := png.Encode(&b, im); err != nil {
			return err
		}
		blobs = append(blobs, b.Bytes())
	}
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, [3]uint16{0, 1, uint16(len(imgs))})
	offset := 6 + 16*len(imgs)
	for i, im := range imgs {
		w := im.Bounds().Dx()
		dim := byte(w)
		if w >= 256 {
			dim = 0
		}
		binary.Write(&out, binary.LittleEndian, struct {
			W, H, Colors, Reserved byte
			Planes, BPP            uint16
			Size, Offset           uint32
		}{dim, dim, 0, 0, 1, 32, uint32(len(blobs[i])), uint32(offset)})
		offset += len(blobs[i])
	}
	for _, b := range blobs {
		out.Write(b)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}

func must(err error) {
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "iconkit:", err)
	os.Exit(1)
}
