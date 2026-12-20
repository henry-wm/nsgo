package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/build"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"text/template"

	"github.com/nsgo-dev/nsgo/cmd/nsgo/apk"
)

// assetsDir is the directory beside nsgo.yaml for project files that
// packages do not carry, such as the icons they are made from.
const assetsDir = "assets"

// useDevIcons points icon at the files dev.icon has, for nsgo dev's
// builds.
func (p *project) useDevIcons() {
	if p.Dev.Icon.Windows != "" {
		p.Icon.Windows = p.Dev.Icon.Windows
	}
	if p.Dev.Icon.Linux != "" {
		p.Icon.Linux = p.Dev.Icon.Linux
	}
	if p.Dev.Icon.Apple != "" {
		p.Icon.Apple = p.Dev.Icon.Apple
	}
	if p.Dev.Icon.PNG != "" {
		p.Icon.PNG = p.Dev.Icon.PNG
	}
	if p.Dev.Icon.TVOS != "" {
		p.Icon.TVOS = p.Dev.Icon.TVOS
	}
	if p.Dev.Icon.WatchOS != "" {
		p.Icon.WatchOS = p.Dev.Icon.WatchOS
	}
	if p.Dev.Icon.Android != nil {
		p.Icon.Android = p.Dev.Icon.Android
	}
}

// iconImage decodes the project's PNG icon, nil when it has none.
func (p *project) iconImage() (image.Image, error) {
	return readOptionalIcon(p.Icon.PNG)
}

func (p *project) windowsIconImage() (image.Image, error) {
	if p.Icon.Windows != "" {
		return readOptionalIcon(p.Icon.Windows)
	}
	return p.iconImage()
}

func (p *project) linuxIconImage() (image.Image, error) {
	if p.Icon.Linux != "" {
		return readOptionalIcon(p.Icon.Linux)
	}
	return p.iconImage()
}

func (p *project) androidIconImage() (image.Image, error) {
	if p.Icon.Android != nil && p.Icon.Android.PNG != "" {
		return readOptionalIcon(p.Icon.Android.PNG)
	}
	return p.iconImage()
}

// adaptiveLayerSize is an adaptive icon layer's side in pixels: 108 dp at xxxhdpi, where the table puts the layers.
const adaptiveLayerSize = 432

// androidIconKey returns the nsgo.yaml key for the active Android icon set.
func (p *project) androidIconKey() string {
	if p.Dev.Icon.Android != nil && p.Icon.Android == p.Dev.Icon.Android {
		return "dev.icon"
	}
	return "icon"
}

// androidAdaptiveIcon decodes icon.android's layers, nil when it has none, and returns with them the legacy icon they make, the foreground over the background within the 72 dp a launcher shows of them, for an app without icon.png.
func (p *project) androidAdaptiveIcon() (*apk.AdaptiveIcon, image.Image, error) {
	if p.Icon.Android == nil || (p.Icon.Android.PNG != "" && p.Icon.Android.Foreground == "" && p.Icon.Android.Background == "" && p.Icon.Android.Monochrome == "") {
		return nil, nil, nil
	}
	key := p.androidIconKey()
	a := p.Icon.Android
	if a.Foreground == "" || a.Background == "" {
		return nil, nil, fmt.Errorf("%s.android needs foreground and background", key)
	}
	foreground, err := readSquareIcon(a.Foreground)
	if err != nil {
		return nil, nil, err
	}
	background, err := androidIconLayer(key+".android.background", a.Background)
	if err != nil {
		return nil, nil, err
	}
	fg, bg := scaled(foreground, adaptiveLayerSize), scaled(background, adaptiveLayerSize)
	adaptive := &apk.AdaptiveIcon{Foreground: scaledPNG(fg, adaptiveLayerSize), Background: scaledPNG(bg, adaptiveLayerSize)}
	if a.Monochrome != "" {
		mono, err := readSquareIcon(a.Monochrome)
		if err != nil {
			return nil, nil, err
		}
		adaptive.Monochrome = scaledPNG(mono, adaptiveLayerSize)
	}
	inset := adaptiveLayerSize / 6 // 18 of 108 dp
	legacy := image.NewNRGBA(image.Rect(0, 0, adaptiveLayerSize-2*inset, adaptiveLayerSize-2*inset))
	draw.Draw(legacy, legacy.Bounds(), bg, image.Pt(inset, inset), draw.Src)
	draw.Draw(legacy, legacy.Bounds(), fg, image.Pt(inset, inset), draw.Over)
	return adaptive, legacy, nil
}

// androidIconLayer decodes an adaptive icon layer: a square PNG, or a #RRGGBB or #RRGGBBAA color as a one-pixel image.
func androidIconLayer(field, value string) (image.Image, error) {
	if !strings.HasPrefix(value, "#") {
		return readSquareIcon(value)
	}
	rgba, err := hex.DecodeString(value[1:])
	if err != nil || len(rgba) != 3 && len(rgba) != 4 {
		return nil, fmt.Errorf("%s: %q is not a #RRGGBB or #RRGGBBAA color", field, value)
	}
	c := color.NRGBA{R: rgba[0], G: rgba[1], B: rgba[2], A: 255}
	if len(rgba) == 4 {
		c.A = rgba[3]
	}
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.SetNRGBA(0, 0, c)
	return img, nil
}

// readOptionalIcon decodes path as a square PNG icon, nil when it is
// empty.
func readOptionalIcon(path string) (image.Image, error) {
	if path == "" {
		return nil, nil
	}
	return readSquareIcon(path)
}

// readSquareIcon decodes a PNG icon and checks that it is square.
func readSquareIcon(path string) (image.Image, error) {
	img, err := readIcon(path)
	if err != nil {
		return nil, err
	}
	if b := img.Bounds(); b.Dx() != b.Dy() {
		return nil, fmt.Errorf("icon %s is %dx%d; use a square image", rel(path), b.Dx(), b.Dy())
	}
	return img, nil
}

// readIcon decodes a PNG icon of any shape, such as the wide art an Apple
// TV's icon fills with.
func readIcon(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("icon %s: %w", rel(path), err)
	}
	return img, nil
}

var bestPNGEncoder = png.Encoder{CompressionLevel: png.BestCompression}

// scaledPNG encodes img scaled to size×size pixels.
func scaledPNG(img image.Image, size int) []byte {
	var out bytes.Buffer
	bestPNGEncoder.Encode(&out, scaled(img, size))
	return out.Bytes()
}

// scaled is img at size×size pixels, averaging the source pixels each one
// covers.
func scaled(img image.Image, size int) *image.NRGBA {
	return scaledTo(img, size, size)
}

// premultipliedAt is img's pixel at (x, y) as color.Color.RGBA gives it.
// It reads the common formats directly, so a pixel does not allocate.
func premultipliedAt(img image.Image, x, y int) (r, g, b, a uint32) {
	switch m := img.(type) {
	case *image.NRGBA:
		i := m.PixOffset(x, y)
		return color.NRGBA{R: m.Pix[i], G: m.Pix[i+1], B: m.Pix[i+2], A: m.Pix[i+3]}.RGBA()
	case *image.NRGBA64:
		i := m.PixOffset(x, y)
		return color.NRGBA64{
			R: uint16(m.Pix[i])<<8 | uint16(m.Pix[i+1]),
			G: uint16(m.Pix[i+2])<<8 | uint16(m.Pix[i+3]),
			B: uint16(m.Pix[i+4])<<8 | uint16(m.Pix[i+5]),
			A: uint16(m.Pix[i+6])<<8 | uint16(m.Pix[i+7]),
		}.RGBA()
	}
	return img.At(x, y).RGBA()
}

// scaledTo is img at w×h pixels, averaging the source pixels each one
// covers.
func scaledTo(img image.Image, w, h int) *image.NRGBA {
	b := img.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0 := b.Min.Y + y*b.Dy()/h
		y1 := max(b.Min.Y+(y+1)*b.Dy()/h, y0+1)
		for x := range w {
			x0 := b.Min.X + x*b.Dx()/w
			x1 := max(b.Min.X+(x+1)*b.Dx()/w, x0+1)
			// Average premultiplied colors, so transparent pixels add
			// no color to the edges.
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := premultipliedAt(img, sx, sy)
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			dst.Set(x, y, color.RGBA64{uint16(r / n), uint16(g / n), uint16(bl / n), uint16(a / n)})
		}
	}
	return dst
}

// writeMacIcon puts the app's icon into a macOS bundle's Resources and
// returns the Info.plist entries naming it. An Icon Composer .icon
// compiles with actool on Xcode 26 or later; older Xcode uses a sibling
// .icns or the PNG. An .icns is copied, and a PNG becomes an .icns.
func writeMacIcon(ctx context.Context, p *project, resources string) (string, error) {
	minimum, err := p.appleMinimum(nil)
	if err != nil {
		return "", err
	}
	switch filepath.Ext(p.Icon.Apple) {
	case ".icon":
		version, err := actoolVersion(ctx)
		if err != nil {
			return "", err
		}
		supported, err := actoolSupportsIconComposer(version)
		if err != nil {
			return "", err
		}
		if supported {
			return compileAssetsWith(ctx, version, []string{p.Icon.Apple}, iconAssetName(p.Icon.Apple), resources, "macosx", minimum, nil)
		}
		fallback := strings.TrimSuffix(p.Icon.Apple, ".icon") + ".icns"
		if data, err := os.ReadFile(fallback); err == nil {
			warnIn(ctx, "Xcode's actool does not support Icon Composer icons; using %s instead of %s", rel(fallback), rel(p.Icon.Apple))
			return iconFilePlist, os.WriteFile(filepath.Join(resources, "AppIcon.icns"), data, 0o644)
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		img, err := p.iconImage()
		if err != nil {
			return "", err
		}
		if img == nil {
			return "", fmt.Errorf("the Icon Composer app icon needs Xcode 26 or later; provide %s or a PNG icon", rel(fallback))
		}
		warnIn(ctx, "Xcode's actool does not support Icon Composer icons; using %s instead of %s", rel(p.Icon.PNG), rel(p.Icon.Apple))
		return iconFilePlist, os.WriteFile(filepath.Join(resources, "AppIcon.icns"), icns(img), 0o644)
	case ".icns":
		data, err := os.ReadFile(p.Icon.Apple)
		if err != nil {
			return "", err
		}
		return iconFilePlist, os.WriteFile(filepath.Join(resources, "AppIcon.icns"), data, 0o644)
	}
	img, err := p.iconImage()
	if img == nil || err != nil {
		return "", err
	}
	return iconFilePlist, os.WriteFile(filepath.Join(resources, "AppIcon.icns"), icns(img), 0o644)
}

const iconFilePlist = "\t<key>CFBundleIconFile</key><string>AppIcon</string>\n"

// icnsTypes are the PNG entries of an .icns by their pixel size; each
// size above 16 also serves the half size at 2x.
var icnsTypes = []struct {
	kind string
	size int
}{
	{"icp4", 16}, {"icp5", 32}, {"ic11", 32}, {"ic12", 64}, {"ic07", 128},
	{"ic08", 256}, {"ic13", 256}, {"ic09", 512}, {"ic14", 512}, {"ic10", 1024},
}

// icns writes img as an .icns of PNG entries, so no Apple tool is needed.
func icns(img image.Image) []byte {
	pngs := map[int][]byte{}
	var body bytes.Buffer
	for _, t := range icnsTypes {
		if pngs[t.size] == nil {
			pngs[t.size] = scaledPNG(img, t.size)
		}
		body.WriteString(t.kind)
		binary.Write(&body, binary.BigEndian, uint32(8+len(pngs[t.size])))
		body.Write(pngs[t.size])
	}
	var out bytes.Buffer
	out.WriteString("icns")
	binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return out.Bytes()
}

// writeIOSAssets compiles the icon and launch screen into one asset catalog's output and returns the Info.plist entries naming the icon. tvOS uses its own layered icon and top shelf art.
func writeIOSAssets(ctx context.Context, p *project, sys *appleOS, app string, simulator bool) (string, error) {
	minimum, err := p.appleMinimum(sys)
	if err != nil {
		return "", err
	}
	sdk := sys.sdkName(simulator)
	if sys == tvOS {
		return writeTVOSIcon(ctx, p, app, sdk)
	}
	var inputs []string
	var name string
	var img image.Image
	if filepath.Ext(p.Icon.Apple) == ".icon" {
		inputs = append(inputs, p.Icon.Apple)
		name = iconAssetName(p.Icon.Apple)
	} else {
		img, err = p.iconImage()
		if err != nil {
			return "", err
		}
		if img != nil {
			img = fullBleedIcon(img)
		}
	}
	if img == nil && p.LaunchScreen == nil {
		if len(inputs) == 0 {
			return "", nil
		}
		return compileIcon(ctx, inputs[0], app, sdk, minimum, sys.idioms)
	}
	tmp, err := os.MkdirTemp("", "nsgo-assets-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	catalog := filepath.Join(tmp, "Assets.xcassets")
	if img != nil {
		name = "AppIcon"
		if err := writeDir(filepath.Join(catalog, "AppIcon.appiconset"), map[string][]byte{
			"Icon.png":      scaledPNG(img, 1024),
			"Contents.json": []byte(`{"images":[{"filename":"Icon.png","idiom":"universal","platform":"ios","size":"1024x1024"}],"info":{"author":"nsgo","version":1}}`),
		}); err != nil {
			return "", err
		}
	}
	if p.LaunchScreen != nil {
		if err := writeIOSLaunchCatalog(p.LaunchScreen, catalog); err != nil {
			return "", err
		}
	}
	inputs = append(inputs, catalog)
	return compileAssets(ctx, inputs, name, app, sdk, minimum, sys.idioms)
}

// fullBleedIcon is img as iOS wants an app icon: opaque and filling its square. iOS rounds an icon itself and draws transparent pixels black, so the shared PNG, often a desktop tile inset on transparent corners as macOS's grid draws it, would show inside a black frame. A tile is cropped to fill the square, and its rounded corners take the color along its edge, which iOS's own mask then cuts away; artwork on a transparent background, with no tile, is laid on white. An opaque image is returned as it is.
func fullBleedIcon(img image.Image) image.Image {
	b := img.Bounds()
	art := image.Rectangle{}
	opaque := true
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a != 0xffff {
				opaque = false
			}
			if a != 0 {
				art = art.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if opaque {
		return img
	}
	var back color.Color = color.White
	if d := art.Dx() - art.Dy(); !art.Empty() && d*d*2500 <= art.Dx()*art.Dx() && edgeMostlyOpaque(img, art) {
		// A square tile inside a transparent margin: its edge is opaque but for the rounded corners.
		back = edgeColor(subImage(img, art))
	} else {
		art = b
	}
	dst := image.NewNRGBA(image.Rect(0, 0, art.Dx(), art.Dy()))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(back), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), img, art.Min, draw.Over)
	return dst
}

// edgeMostlyOpaque reports whether most pixels along r's edge in img are opaque, as a rounded tile's are.
func edgeMostlyOpaque(img image.Image, r image.Rectangle) bool {
	var on, all int
	check := func(x, y int) {
		all++
		if _, _, _, a := img.At(x, y).RGBA(); a == 0xffff {
			on++
		}
	}
	for x := r.Min.X; x < r.Max.X; x++ {
		check(x, r.Min.Y)
		check(x, r.Max.Y-1)
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		check(r.Min.X, y)
		check(r.Max.X-1, y)
	}
	return on*2 > all
}

// subImage is the part r of img.
func subImage(img image.Image, r image.Rectangle) image.Image {
	if s, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return s.SubImage(r)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(dst, dst.Bounds(), img, r.Min, draw.Src)
	return dst
}

// writeTVOSIcon compiles the app's icon into an Apple TV bundle: the
// project's brand assets as they are, a wide image as the icon's front
// layer and top shelf art, or the PNG at three quarters of their height
// over its edges' color.
func writeTVOSIcon(ctx context.Context, p *project, app, sdk string) (string, error) {
	minimum, err := p.appleMinimum(tvOS)
	if err != nil {
		return "", err
	}
	icon := p.Icon.TVOS
	if icon == "" {
		icon = p.Icon.PNG
	}
	switch filepath.Ext(icon) {
	case "":
		return "", nil
	case ".brandassets":
		return compileBrandAssets(ctx, icon, app, sdk, minimum, tvOS.idioms)
	}
	img, err := readIcon(icon)
	if err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp("", "nsgo-icon-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	catalog := filepath.Join(tmp, "Assets.xcassets")
	// An image of the project's own is wide art that fills the card; the
	// PNG it falls back to keeps its square shape over its color.
	wide := p.Icon.TVOS != ""
	if err := writeTVBrandAssets(filepath.Join(catalog, "AppIcon.brandassets"), img, wide); err != nil {
		return "", err
	}
	return compileIcon(ctx, catalog, app, sdk, minimum, tvOS.idioms)
}

// compileBrandAssets compiles Xcode's brand assets collection, the
// layered icon and top shelf images an Apple TV asks for, into out:
// actool takes one inside an asset catalog, so a temporary catalog names
// it AppIcon.
func compileBrandAssets(ctx context.Context, dir, out, platform, minimum string, idioms []string) (string, error) {
	tmp, err := os.MkdirTemp("", "nsgo-icon-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	catalog := filepath.Join(tmp, "Assets.xcassets")
	if err := copyDir(dir, filepath.Join(catalog, "AppIcon.brandassets")); err != nil {
		return "", err
	}
	return compileIcon(ctx, catalog, out, platform, minimum, idioms)
}

// copyDir copies src's files into dst, making it.
func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dst, strings.TrimPrefix(path, src))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// writeDir writes files into dir, making it.
func writeDir(dir string, files map[string][]byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// catalogInfo is the info every asset catalog's Contents.json ends with.
const catalogInfo = `"info":{"author":"nsgo","version":1}`

// writeTVBrandAssets writes an Apple TV's icons from an image: the app
// icon and its App Store form as two layers the focus tilts apart, the
// icon over its own edges' color, and the top shelf images, the icon
// centered on that color. A wide image, the project's own for tvOS,
// fills its frames instead of leaving the color around it.
func writeTVBrandAssets(dir string, icon image.Image, wide bool) error {
	back := edgeColor(icon)
	art := tvImage
	if wide {
		art = tvFit
	}
	stack := func(name, idiom string, w, h int, scales ...int) error {
		layer := func(layer string, draw func(w, h int) []byte) error {
			files := map[string][]byte{}
			var images []string
			for _, scale := range scales {
				file := fmt.Sprintf("%s@%dx.png", strings.ToLower(layer), scale)
				files[file] = draw(w*scale, h*scale)
				images = append(images, fmt.Sprintf(`{"filename":%q,"idiom":%q,"scale":"%dx"}`, file, idiom, scale))
			}
			files["Contents.json"] = []byte(`{"images":[` + strings.Join(images, ",") + `],` + catalogInfo + `}`)
			d := filepath.Join(dir, name+".imagestack", layer+".imagestacklayer")
			if err := writeDir(filepath.Join(d, "Content.imageset"), files); err != nil {
				return err
			}
			return writeDir(d, map[string][]byte{"Contents.json": []byte(`{` + catalogInfo + `}`)})
		}
		if err := layer("Front", func(w, h int) []byte { return art(icon, nil, w, h) }); err != nil {
			return err
		}
		if err := layer("Back", func(w, h int) []byte { return tvImage(nil, back, w, h) }); err != nil {
			return err
		}
		return writeDir(filepath.Join(dir, name+".imagestack"), map[string][]byte{
			"Contents.json": []byte(`{"layers":[{"filename":"Front.imagestacklayer"},{"filename":"Back.imagestacklayer"}],` + catalogInfo + `}`),
		})
	}
	if err := stack("App Icon", "tv", 400, 240, 1, 2); err != nil {
		return err
	}
	if err := stack("App Icon - App Store", "tv-marketing", 1280, 768, 1); err != nil {
		return err
	}
	shelf := func(name string, w, h int) error {
		return writeDir(filepath.Join(dir, name+".imageset"), map[string][]byte{
			"shelf@1x.png": art(icon, back, w, h),
			"shelf@2x.png": art(icon, back, w*2, h*2),
			"Contents.json": []byte(`{"images":[{"filename":"shelf@1x.png","idiom":"tv","scale":"1x"},` +
				`{"filename":"shelf@2x.png","idiom":"tv","scale":"2x"}],` + catalogInfo + `}`),
		})
	}
	if err := shelf("Top Shelf Image", 1920, 720); err != nil {
		return err
	}
	if err := shelf("Top Shelf Image Wide", 2320, 720); err != nil {
		return err
	}
	return writeDir(dir, map[string][]byte{"Contents.json": []byte(`{"assets":[` +
		`{"filename":"App Icon - App Store.imagestack","idiom":"tv","role":"primary-app-icon","size":"1280x768"},` +
		`{"filename":"App Icon.imagestack","idiom":"tv","role":"primary-app-icon","size":"400x240"},` +
		`{"filename":"Top Shelf Image Wide.imageset","idiom":"tv","role":"top-shelf-image-wide","size":"2320x720"},` +
		`{"filename":"Top Shelf Image.imageset","idiom":"tv","role":"top-shelf-image","size":"1920x720"}],` + catalogInfo + `}`)})
}

// tvImage draws a w×h PNG: back filling it, if any, and icon over it,
// if any, centered at three quarters of its height.
func tvImage(icon image.Image, back color.Color, w, h int) []byte {
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if back != nil {
		draw.Draw(dst, dst.Bounds(), image.NewUniform(back), image.Point{}, draw.Src)
	}
	if icon != nil {
		size := h * 3 / 4
		at := image.Pt((w-size)/2, (h-size)/2)
		draw.Draw(dst, image.Rectangle{Min: at, Max: at.Add(image.Pt(size, size))}, scaled(icon, size), image.Point{}, draw.Over)
	}
	var out bytes.Buffer
	bestPNGEncoder.Encode(&out, dst)
	return out.Bytes()
}

// tvFit draws a w×h PNG: back filling it, if any, and icon over it, if
// any, scaled as large as it fits and centered, so wide art fills the
// frame.
func tvFit(icon image.Image, back color.Color, w, h int) []byte {
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if back != nil {
		draw.Draw(dst, dst.Bounds(), image.NewUniform(back), image.Point{}, draw.Src)
	}
	if icon != nil {
		b := icon.Bounds()
		iw, ih := w, h
		if b.Dx()*h > b.Dy()*w {
			// Wider than the frame: its width sets the size.
			ih = max(1, b.Dy()*w/b.Dx())
		} else {
			iw = max(1, b.Dx()*h/b.Dy())
		}
		at := image.Pt((w-iw)/2, (h-ih)/2)
		draw.Draw(dst, image.Rectangle{Min: at, Max: at.Add(image.Pt(iw, ih))}, scaledTo(icon, iw, ih), image.Point{}, draw.Over)
	}
	var out bytes.Buffer
	bestPNGEncoder.Encode(&out, dst)
	return out.Bytes()
}

// edgeColor is the opaque average of img's edge pixels, the color a
// full-bleed icon's background has.
func edgeColor(img image.Image) color.Color {
	b := img.Bounds()
	var r, g, bl, n uint64
	add := func(x, y int) {
		cr, cg, cb, ca := img.At(x, y).RGBA()
		if ca == 0 {
			return
		}
		// Unpremultiply, so the edge's antialiasing does not darken it.
		r, g, bl, n = r+uint64(cr)*0xffff/uint64(ca), g+uint64(cg)*0xffff/uint64(ca), bl+uint64(cb)*0xffff/uint64(ca), n+1
	}
	for x := b.Min.X; x < b.Max.X; x++ {
		add(x, b.Min.Y)
		add(x, b.Max.Y-1)
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		add(b.Min.X, y)
		add(b.Max.X-1, y)
	}
	if n == 0 {
		return color.Black
	}
	return color.RGBA64{uint16(r / n), uint16(g / n), uint16(bl / n), 0xffff}
}

func iconAssetName(input string) string {
	if filepath.Ext(input) == ".icon" {
		return strings.TrimSuffix(filepath.Base(input), ".icon")
	}
	return "AppIcon"
}

// compileIcon runs actool on an Icon Composer .icon or an asset catalog
// holding AppIcon and returns the Info.plist entries naming the icon.
func compileIcon(ctx context.Context, input, out, platform, minimum string, idioms []string) (string, error) {
	return compileAssets(ctx, []string{input}, iconAssetName(input), out, platform, minimum, idioms)
}

// actoolSupportsIconComposer reports whether actool's Xcode can compile
// Icon Composer .icon files, introduced in Xcode 26.
func actoolSupportsIconComposer(version string) (bool, error) {
	value, err := decodePlist([]byte(version))
	if err != nil {
		return false, fmt.Errorf("read actool version: %w", err)
	}
	root, ok := value.(map[string]any)
	if !ok {
		return false, errors.New("read actool version: expected a dictionary")
	}
	info, ok := root["com.apple.actool.version"].(map[string]any)
	if !ok {
		return false, errors.New("read actool version: missing com.apple.actool.version")
	}
	short, ok := info["short-bundle-version"].(string)
	if !ok {
		return false, errors.New("read actool version: missing short-bundle-version")
	}
	parsed, valid := appleVersion(short)
	if !valid {
		return false, fmt.Errorf("read actool version: invalid short-bundle-version %q", short)
	}
	return parsed[0] >= 26, nil
}

var actoolVersionCache sync.Map // string -> string

type actoolDiskCache struct {
	Key     string `json:"k"`
	Version string `json:"v"`
}

func xcodeVersionKey() string {
	devDir := os.Getenv("DEVELOPER_DIR")
	pathEnv := os.Getenv("PATH")
	var b strings.Builder
	b.WriteString(devDir)
	b.WriteByte(0)
	b.WriteString(pathEnv)
	// Include Xcode's version.plist stat when using the default Developer dir or explicit DEVELOPER_DIR.
	roots := []string{}
	if devDir != "" {
		roots = append(roots, filepath.Dir(devDir))
	} else {
		roots = append(roots, "/Applications/Xcode.app/Contents")
		if link, err := os.Readlink("/var/db/xcode_select_link"); err == nil {
			b.WriteByte(0)
			b.WriteString(link)
			roots = append(roots, filepath.Dir(link))
		}
	}
	for _, root := range roots {
		if fi, err := os.Stat(filepath.Join(root, "version.plist")); err == nil {
			fmt.Fprintf(&b, "\x00%s:%d:%d", root, fi.Size(), fi.ModTime().UnixNano())
			break
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:16])
}

// actoolVersion returns what actool --version prints, the plist naming its Xcode's version.
func actoolVersion(ctx context.Context) (string, error) {
	if !hasCustomRunner(ctx) {
		key := xcodeVersionKey()
		if v, ok := actoolVersionCache.Load(key); ok {
			return v.(string), nil
		}
		if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
			cachePath := filepath.Join(cacheDir, "nsgo", "actool-version.json")
			if raw, err := os.ReadFile(cachePath); err == nil {
				var c actoolDiskCache
				if json.Unmarshal(raw, &c) == nil && c.Key == key && c.Version != "" {
					actoolVersionCache.Store(key, c.Version)
					return c.Version, nil
				}
			}
		}
		version, err := output(ctx, "xcrun", "actool", "--version")
		if err != nil {
			return "", fmt.Errorf("the asset catalog needs Xcode's actool: %w", err)
		}
		actoolVersionCache.Store(key, version)
		if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
			dir := filepath.Join(cacheDir, "nsgo")
			if os.MkdirAll(dir, 0o755) == nil {
				if raw, err := json.Marshal(actoolDiskCache{Key: key, Version: version}); err == nil {
					_ = os.WriteFile(filepath.Join(dir, "actool-version.json"), raw, 0o644)
				}
			}
		}
		return version, nil
	}
	version, err := output(ctx, "xcrun", "actool", "--version")
	if err != nil {
		return "", fmt.Errorf("the asset catalog needs Xcode's actool: %w", err)
	}
	return version, nil
}

// compileAssets writes actool's output to out and caches it by tool version, arguments and source files. name is empty for catalogs without an icon.
func compileAssets(ctx context.Context, inputs []string, name, out, platform, minimum string, idioms []string) (string, error) {
	version, err := actoolVersion(ctx)
	if err != nil {
		return "", err
	}
	return compileAssetsWith(ctx, version, inputs, name, out, platform, minimum, idioms)
}

// compileAssetsWith is compileAssets for the actool whose version is already read.
func compileAssetsWith(ctx context.Context, version string, inputs []string, name, out, platform, minimum string, idioms []string) (string, error) {
	args := []string{"--platform", platform, "--minimum-deployment-target", minimum}
	if name != "" {
		args = append(args, "--app-icon", name)
	}
	for _, idiom := range idioms {
		args = append(args, "--target-device", idiom)
	}
	sum := sha256.New()
	fmt.Fprintf(sum, "%s\n%q\n", version, args)
	for _, input := range inputs {
		fmt.Fprintf(sum, "%q\n", filepath.Base(input))
		err := filepath.WalkDir(input, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			fmt.Fprintf(sum, "%q %d\n", strings.TrimPrefix(path, input), len(data))
			sum.Write(data)
			return err
		})
		if err != nil {
			return "", err
		}
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "nsgo", "icons", hex.EncodeToString(sum.Sum(nil)[:16]))
	if _, err := os.Stat(dir); err != nil {
		if err := runActool(ctx, inputs, dir, args, name != ""); err != nil {
			return "", err
		}
	}
	var plist string
	if name != "" {
		data, err := os.ReadFile(filepath.Join(dir, "Info.plist"))
		if err != nil {
			return "", err
		}
		plist = plistEntries(string(data))
	}
	files := filepath.Join(dir, "files")
	return plist, filepath.WalkDir(files, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		target := filepath.Join(out, strings.TrimPrefix(path, files))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// runActool compiles inputs into dir: the catalog and icon files in files, and the partial Info.plist naming the icon when present.
func runActool(ctx context.Context, inputs []string, dir string, args []string, icon bool) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), "tmp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	files := filepath.Join(tmp, "files")
	if err := os.MkdirAll(files, 0o755); err != nil {
		return err
	}
	partial := filepath.Join(tmp, "Info.plist")
	cmd := append([]string{"actool", "--compile", files}, args...)
	if icon {
		cmd = append(cmd, "--output-partial-info-plist", partial)
	}
	if err := run(ctx, "xcrun", append(cmd, inputs...)...); err != nil {
		return fmt.Errorf("the asset catalog needs Xcode's actool: %w", err)
	}
	// actool can report problems in its output and still succeed.
	if icon {
		data, err := os.ReadFile(partial)
		if err != nil {
			return err
		}
		if plistEntries(string(data)) == "" {
			return fmt.Errorf("actool compiled no icon from %s", rel(inputs[0]))
		}
	}
	if !icon || len(inputs) > 1 {
		if _, err := os.Stat(filepath.Join(files, "Assets.car")); err != nil {
			return fmt.Errorf("actool compiled no asset catalog: %w", err)
		}
	}
	// Another build may have filled dir meanwhile, with the same files.
	if err := os.Rename(tmp, dir); err != nil {
		if _, statErr := os.Stat(dir); statErr != nil {
			return err
		}
	}
	return nil
}

// plistEntries returns the keys and values of a plist's top dictionary.
func plistEntries(plist string) string {
	start := strings.Index(plist, "<dict>")
	end := strings.LastIndex(plist, "</dict>")
	if start < 0 || end < start {
		return ""
	}
	return strings.TrimSpace(plist[start+len("<dict>") : end])
}

// writeLinuxIcon puts the icon beside a Linux executable as <id>.png,
// with a desktop entry that names it.
func writeLinuxIcon(p *project, dir string) error {
	img, err := p.linuxIconImage()
	if err != nil {
		return err
	}
	if img != nil {
		if err := os.WriteFile(filepath.Join(dir, p.ID+".png"), scaledPNG(img, 512), 0o644); err != nil {
			return err
		}
	}
	types, definitions, err := p.linuxFileTypes()
	if err != nil {
		return err
	}
	if len(definitions) > 0 {
		if err := os.WriteFile(filepath.Join(dir, p.ID+".mime.xml"), definitions, 0o644); err != nil {
			return err
		}
	}
	n, err := p.appNames()
	if err != nil {
		return err
	}
	entry := desktopData{Name: p.Name, Exec: p.Name, ID: p.ID, MIMETypes: types, URLSchemes: p.URLSchemes, Categories: p.linuxCategories()}
	if n != nil {
		entry.Name = n.names[n.source]
		for _, lang := range n.languages()[1:] {
			entry.Names = append(entry.Names, [2]string{desktopLocale(lang), n.names[lang]})
		}
	}
	f, err := os.Create(filepath.Join(dir, p.ID+".desktop"))
	if err != nil {
		return err
	}
	defer f.Close()
	return desktopEntry.Execute(f, entry)
}

// desktopData is what a desktop entry says: the app's name, in its other languages by locale too, its executable, and its ID, which names its icon and is the class of its windows that docks match them by, as the Linux backend gives them the ID as the program name. It registers the media types of the files the app opens, and its URL schemes as x-scheme-handler types, whose links the launcher passes as %U, with files as file URLs.
type desktopData struct {
	Name, Exec, ID string
	Names          [][2]string
	MIMETypes      []string
	URLSchemes     []string
	Categories     []string
}

// desktopString escapes a Desktop Entry string, before Exec's separate argument parsing. Keep field codes out of the executable's name.
func desktopString(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(s)
}

func desktopExec(s string) string {
	prefix := ""
	// GIO checks argv[0] exists before expanding %%. Keep a literal '%' in a command argument, so discovery and launch see the same path.
	if strings.Contains(s, "%") {
		prefix = "env -- "
	}
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`, `%`, `%%`).Replace(s)
	return prefix + desktopString(`"`+s+`"`)
}

var desktopEntry = template.Must(template.New("desktop").Funcs(template.FuncMap{
	"s": desktopString, "exec": desktopExec,
}).Parse(`[Desktop Entry]
Type=Application
Name={{s .Name}}
{{- range .Names}}
Name[{{index . 0}}]={{s (index . 1)}}
{{- end}}
Exec={{exec .Exec}}{{if .URLSchemes}} %U{{else if .MIMETypes}} %F{{end}}
Icon={{.ID}}
Terminal=false
{{- if or .MIMETypes .URLSchemes}}
MimeType={{range .MIMETypes}}{{.}};{{end}}{{range .URLSchemes}}x-scheme-handler/{{.}};{{end}}
{{- end}}
StartupWMClass={{.ID}}
{{- if .Categories}}
Categories={{range .Categories}}{{.}};{{end}}
{{- end}}
`))

// windowsAppObject leaves the executable's single resource table to the
// app when it already supplies one for this architecture.
func windowsAppObject(ctx context.Context, p *project, goarch string) ([]byte, error) {
	own, err := windowsAppResources(p.Dir, goarch)
	if err != nil || own != "" {
		if own != "" {
			warnIn(ctx, "%s holds the executable's resources, so nsgo leaves the manifest, icon and version to that file", own)
		}
		return nil, err
	}
	img, err := p.windowsIconImage()
	if err != nil {
		return nil, err
	}
	var images [][]byte
	if img != nil {
		for _, size := range windowsIconSizes {
			images = append(images, scaledPNG(img, size))
		}
	}
	version, err := p.windowsVersion()
	if err != nil {
		return nil, err
	}
	return windowsResource(goarch, images, windowsIconSizes, version)
}

// Go packs a .syso by opening its physical path, even under -overlay.
// Keep the object in its own content-addressed package. Only this build
// sees the import, so another go command never lists a transient app file.
func windowsResourceOverlay(ctx context.Context, p *project, target string, syso []byte) (map[string]string, error) {
	if syso == nil {
		return nil, nil
	}
	dir := filepath.Join(".nsgo", "_winres", fmt.Sprintf("%x", sha256.Sum256(syso)))
	gomod, err := enclosingGoMod(p.Dir)
	if err != nil {
		return nil, err
	}
	if gomod == "" {
		return nil, fmt.Errorf("cannot locate go.mod for Windows resources in %s", p.Dir)
	}
	pkg, err := enclosingPackagePath(ctx, filepath.Join(p.Dir, dir), gomod)
	if err != nil {
		return nil, err
	}
	name := "main"
	if p.testBinary {
		// A target test may have only external *_test.go files.
		out, err := goListFor(ctx, p, target, "-find", "-f", "{{.Name}}")
		if err != nil {
			return nil, err
		}
		name = strings.TrimSpace(string(out))
	}
	if _, err := cacheFileAt(filepath.Join(p.Dir, dir, "resources.syso"), string(syso)); err != nil {
		return nil, err
	}
	stub, err := p.cacheFile("winres", ".go", "package resources\n")
	if err != nil {
		return nil, err
	}
	hook, err := p.cacheFile("winres", ".go", fmt.Sprintf("package %s\nimport _ %q\n", name, pkg))
	if err != nil {
		return nil, err
	}
	return map[string]string{
		filepath.Join(dir, "resources.go"): stub,
		"zz_nsgo_winres.go":                hook,
	}, nil
}

// windowsResourceObject names the object in the companion and installer builds.
func windowsResourceObject(goarch string) string { return "nsgo_icon_windows_" + goarch + ".syso" }

// windowsAppResources returns the name of an object of the app's own in dir that go build links for Windows on goarch and that holds resources, or "".
func windowsAppResources(dir, goarch string) (string, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = "windows", goarch, false
	for _, file := range files {
		name := file.Name()
		if file.IsDir() || !strings.HasSuffix(name, ".syso") {
			continue
		}
		if ok, err := ctx.MatchFile(dir, name); err != nil || !ok {
			continue
		}
		f, err := pe.Open(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		f.Close()
		for _, section := range f.Sections {
			if section.Name == ".rsrc" || strings.HasPrefix(section.Name, ".rsrc$") {
				return name, nil
			}
		}
	}
	return "", nil
}

// windowsIconSizes are the sizes Explorer, the taskbar and title bars
// pick from at common scales.
var windowsIconSizes = []int{16, 20, 24, 32, 40, 48, 64, 256}
