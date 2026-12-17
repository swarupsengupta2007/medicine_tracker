package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	_ "github.com/gen2brain/heic"
	"golang.org/x/image/draw"
	"golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const (
	// MaxSingleFileBytes caps an individual uploaded image or PDF at 20 MiB.
	MaxSingleFileBytes = 20 << 20
	// MaxTotalUploadBytes caps combined multipart uploads at 40 MiB.
	MaxTotalUploadBytes = 40 << 20
	// DefaultMaxEdgePx bounds normalized images so OCR stays crisp while token cost remains low.
	DefaultMaxEdgePx = 1400
	// MaxRenderPDFPages bounds rasterized pages per PDF document.
	MaxRenderPDFPages = 4
)

// InputFile represents a raw file received from an HTTP upload or test fixture.
type InputFile struct {
	Name         string
	MIMEType     string
	Data         []byte
	RenderedPage bool
}

// MediaItem represents a normalized image or native document ready for a vision provider.
type MediaItem struct {
	Name         string
	MIMEType     string
	Data         []byte
	Width        int
	Height       int
	RenderedPage bool
}

// NormalizedBundle separates universally accepted raster images from native PDFs/HEIF fallback.
type NormalizedBundle struct {
	Images      []MediaItem
	NativePDFs  []MediaItem
	NativeHEIFs []MediaItem
}

// NormalizeOptions controls downscaling and encoding behavior.
type NormalizeOptions struct {
	MaxEdgePx int
}

// DetectMIME inspects magic bytes first and falls back to filename extension or declared header.
func DetectMIME(filename, declared string, data []byte) string {
	if len(data) >= 5 && bytes.Equal(data[:5], []byte("%PDF-")) {
		return "application/pdf"
	}
	if len(data) >= 8 && bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return "image/png"
	}
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return "image/jpeg"
	}
	if len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))) {
		return "image/gif"
	}
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "image/webp"
	}
	if len(data) >= 4 && ((data[0] == 'I' && data[1] == 'I' && data[2] == 42 && data[3] == 0) ||
		(data[0] == 'M' && data[1] == 'M' && data[2] == 0 && data[3] == 42)) {
		return "image/tiff"
	}
	if isISOBMFFHEIF(data) {
		return "image/heic"
	}

	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".pdf":
		return "application/pdf"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".tif", ".tiff":
		return "image/tiff"
	case ".heic":
		return "image/heic"
	case ".heif":
		return "image/heif"
	}

	decl := strings.ToLower(strings.TrimSpace(strings.Split(declared, ";")[0]))
	if decl != "" && decl != "application/octet-stream" {
		return decl
	}
	return ""
}

func isISOBMFFHEIF(data []byte) bool {
	if len(data) < 12 || !bytes.Equal(data[4:8], []byte("ftyp")) {
		return false
	}
	brands := []string{"heic", "heix", "hevc", "hevx", "heim", "heis", "heif", "mif1", "msf1"}
	limit := min(len(data), 64)
	major := string(data[8:12])
	if slices.Contains(brands, major) {
		return true
	}
	for off := 16; off+4 <= limit; off += 4 {
		if slices.Contains(brands, string(data[off:off+4])) {
			return true
		}
	}
	return false
}

// NormalizeForAI validates, decodes (TIFF/HEIF/WebP/PNG/JPEG), rotates upright, downscales, and classifies inputs.
func NormalizeForAI(files []InputFile, opts NormalizeOptions) (*NormalizedBundle, error) {
	if len(files) == 0 {
		return nil, errors.New("no image or PDF file supplied")
	}
	maxEdge := opts.MaxEdgePx
	if maxEdge <= 0 {
		maxEdge = DefaultMaxEdgePx
	}

	bundle := &NormalizedBundle{}
	var total int64
	for idx, f := range files {
		if len(f.Data) == 0 {
			continue
		}
		if len(f.Data) > MaxSingleFileBytes {
			return nil, fmt.Errorf("file %q exceeds %d MiB limit", f.Name, MaxSingleFileBytes>>20)
		}
		total += int64(len(f.Data))
		if total > MaxTotalUploadBytes {
			return nil, fmt.Errorf("combined upload exceeds %d MiB limit", MaxTotalUploadBytes>>20)
		}

		name := strings.TrimSpace(f.Name)
		if name == "" {
			name = fmt.Sprintf("upload_%d", idx+1)
		}
		mime := DetectMIME(name, f.MIMEType, f.Data)
		switch mime {
		case "application/pdf":
			bundle.NativePDFs = append(bundle.NativePDFs, MediaItem{
				Name:     ensureExt(name, ".pdf"),
				MIMEType: "application/pdf",
				Data:     f.Data,
			})
		case "image/png", "image/jpeg", "image/jpg", "image/webp", "image/gif", "image/tiff", "image/heic", "image/heif":
			if mime == "image/jpg" {
				mime = "image/jpeg"
			}
			item, err := normalizeImage(name, mime, f.Data, maxEdge, f.RenderedPage)
			if err != nil {
				if mime == "image/heic" || mime == "image/heif" {
					// Retain original HEIF bytes as fallback for providers like Gemini that ingest HEIF natively.
					bundle.NativeHEIFs = append(bundle.NativeHEIFs, MediaItem{
						Name:     name,
						MIMEType: mime,
						Data:     f.Data,
					})
					continue
				}
				return nil, fmt.Errorf("decode %s (%s): %w", name, mime, err)
			}
			bundle.Images = append(bundle.Images, item)
		default:
			return nil, fmt.Errorf("unsupported file format %q (supported: PNG, JPG, HEIC/HEIF, TIFF, WebP, PDF)", mime)
		}
	}

	if len(bundle.Images) == 0 && len(bundle.NativePDFs) == 0 && len(bundle.NativeHEIFs) == 0 {
		return nil, errors.New("no valid image or PDF payload found")
	}
	return bundle, nil
}

func normalizeImage(name, mime string, raw []byte, maxEdge int, renderedPage bool) (MediaItem, error) {
	orient := 1
	if mime == "image/jpeg" {
		orient = readJPEGOrientation(raw)
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err == nil && (mime == "image/png" || mime == "image/jpeg") &&
		orient <= 1 && max(cfg.Width, cfg.Height) <= maxEdge && len(raw) <= 4<<20 {
		outMIME := "image/jpeg"
		if format == "png" {
			outMIME = "image/png"
		}
		return MediaItem{
			Name:         ensureExt(name, extForMIME(outMIME)),
			MIMEType:     outMIME,
			Data:         raw,
			Width:        cfg.Width,
			Height:       cfg.Height,
			RenderedPage: renderedPage,
		}, nil
	}

	img, _, err := decodeAnyImage(mime, raw)
	if err != nil {
		return MediaItem{}, err
	}
	if orient > 1 {
		img = applyOrientation(img, orient)
	}
	img = downscaleImage(img, maxEdge)
	b := img.Bounds()

	preferPNG := mime == "image/png" || mime == "image/tiff" || mime == "image/gif" || renderedPage
	encoded, outMIME, err := encodeNormalized(img, preferPNG)
	if err != nil {
		return MediaItem{}, err
	}
	return MediaItem{
		Name:         ensureExt(name, extForMIME(outMIME)),
		MIMEType:     outMIME,
		Data:         encoded,
		Width:        b.Dx(),
		Height:       b.Dy(),
		RenderedPage: renderedPage,
	}, nil
}

func decodeAnyImage(mime string, raw []byte) (image.Image, string, error) {
	if mime == "image/tiff" {
		img, err := tiff.Decode(bytes.NewReader(raw))
		if err == nil {
			return img, "tiff", nil
		}
	}
	img, fmtName, err := image.Decode(bytes.NewReader(raw))
	if err == nil {
		return img, fmtName, nil
	}
	if mime == "image/heic" || mime == "image/heif" {
		if converted, convErr := convertHEICWithCLI(raw); convErr == nil {
			if cImg, cFmt, dErr := image.Decode(bytes.NewReader(converted)); dErr == nil {
				return cImg, cFmt, nil
			}
		}
	}
	return nil, "", err
}

func encodeNormalized(img image.Image, preferPNG bool) ([]byte, string, error) {
	if preferPNG {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err == nil && buf.Len() <= 3<<20 {
			return buf.Bytes(), "image/png", nil
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, flattenAlphaWhite(img), &jpeg.Options{Quality: 88}); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "image/jpeg", nil
}

func flattenAlphaWhite(src image.Image) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	return dst
}

func downscaleImage(src image.Image, maxEdge int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || max(w, h) <= maxEdge {
		return src
	}
	var nw, nh int
	if w >= h {
		nw = maxEdge
		nh = max(1, (h*maxEdge)/w)
	} else {
		nh = maxEdge
		nw = max(1, (w*maxEdge)/h)
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

// RasterizePDFsIfNeeded converts raw PDFs to PNG pages for backends that cannot natively ingest application/pdf.
func RasterizePDFsIfNeeded(ctx context.Context, bundle *NormalizedBundle) ([]MediaItem, error) {
	if bundle == nil {
		return nil, errors.New("empty media bundle")
	}
	if len(bundle.Images) > 0 {
		// Return rasterized images directly when the client already rendered PDF pages or supplied photos.
		return bundle.Images, nil
	}
	if len(bundle.NativePDFs) == 0 {
		return nil, errors.New("selected provider cannot decode raw HEIF without libheif or client conversion")
	}

	var out []MediaItem
	for idx, pdfItem := range bundle.NativePDFs {
		pages, err := rasterizePDFWithTools(ctx, pdfItem.Data, idx+1)
		if err != nil {
			return nil, err
		}
		out = append(out, pages...)
	}
	return out, nil
}

func rasterizePDFWithTools(ctx context.Context, pdfBytes []byte, docIdx int) ([]MediaItem, error) {
	tmpDir, err := os.MkdirTemp("", "medtracker-pdf-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "input.pdf")
	if err := os.WriteFile(inPath, pdfBytes, 0o600); err != nil {
		return nil, err
	}

	prefix := filepath.Join(tmpDir, "page")
	var ran bool
	if pdftoppm, err := exec.LookPath("pdftoppm"); err == nil {
		cmd := exec.CommandContext(ctx, pdftoppm, "-png", "-r", "150", "-f", "1", "-l", fmt.Sprintf("%d", MaxRenderPDFPages), inPath, prefix)
		if err := cmd.Run(); err == nil {
			ran = true
		}
	}
	if !ran {
		if mutool, err := exec.LookPath("mutool"); err == nil {
			cmd := exec.CommandContext(ctx, mutool, "draw", "-F", "png", "-r", "150", "-o", prefix+"-%d.png", inPath, fmt.Sprintf("1-%d", MaxRenderPDFPages))
			if err := cmd.Run(); err == nil {
				ran = true
			}
		}
	}
	if !ran {
		return nil, errors.New("PDF rasterization requires pdftoppm/mutool on the server or browser upload via the Web UI (OpenAI, Anthropic, Gemini, and OpenRouter also accept PDFs directly)")
	}

	matches, err := filepath.Glob(prefix + "*.png")
	if err != nil || len(matches) == 0 {
		return nil, errors.New("PDF produced no renderable pages")
	}
	sort.Strings(matches)
	if len(matches) > MaxRenderPDFPages {
		matches = matches[:MaxRenderPDFPages]
	}

	var items []MediaItem
	for pageIdx, p := range matches {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		item, err := normalizeImage(fmt.Sprintf("doc%d_page%d.png", docIdx, pageIdx+1), "image/png", raw, DefaultMaxEdgePx, true)
		if err != nil {
			continue
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil, errors.New("failed to encode rendered PDF pages")
	}
	return items, nil
}

func convertHEICWithCLI(raw []byte) ([]byte, error) {
	tmpDir, err := os.MkdirTemp("", "medtracker-heic-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "input.heic")
	outPath := filepath.Join(tmpDir, "output.jpg")
	if err := os.WriteFile(inPath, raw, 0o600); err != nil {
		return nil, err
	}
	for _, tool := range []struct {
		bin  string
		args []string
	}{
		{"heif-convert", []string{inPath, outPath}},
		{"heif-dec", []string{inPath, outPath}},
		{"magick", []string{inPath, outPath}},
		{"ffmpeg", []string{"-y", "-i", inPath, "-frames:v", "1", outPath}},
	} {
		path, err := exec.LookPath(tool.bin)
		if err != nil {
			continue
		}
		if err := exec.Command(path, tool.args...).Run(); err == nil {
			if out, rErr := os.ReadFile(outPath); rErr == nil && len(out) > 0 {
				return out, nil
			}
		}
	}
	return nil, errors.New("no CLI HEIC decoder succeeded")
}

func extForMIME(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/pdf", "application/pdf":
		return ".pdf"
	default:
		return ".jpg"
	}
}

func ensureExt(name, ext string) string {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	if base == "" {
		base = "upload"
	}
	return base + ext
}

// readJPEGOrientation reads the EXIF TIFF Orientation tag (1..8) if present in APP1.
func readJPEGOrientation(data []byte) int {
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xff {
			return 1
		}
		marker := data[pos+1]
		if marker == 0xda || marker == 0xd9 {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if segLen < 2 || pos+2+segLen > len(data) {
			return 1
		}
		if marker == 0xe1 && segLen > 8 && bytes.Equal(data[pos+4:pos+10], []byte("Exif\x00\x00")) {
			return parseTIFFOrientation(data[pos+10 : pos+2+segLen])
		}
		pos += 2 + segLen
	}
	return 1
}

func parseTIFFOrientation(tiffData []byte) int {
	if len(tiffData) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiffData[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(tiffData[2:4]) != 42 {
		return 1
	}
	ifdOff := int(order.Uint32(tiffData[4:8]))
	if ifdOff < 0 || ifdOff+2 > len(tiffData) {
		return 1
	}
	count := int(order.Uint16(tiffData[ifdOff : ifdOff+2]))
	for i := 0; i < count; i++ {
		entry := ifdOff + 2 + i*12
		if entry+12 > len(tiffData) {
			break
		}
		if order.Uint16(tiffData[entry:entry+2]) == 0x0112 {
			val := int(order.Uint16(tiffData[entry+8 : entry+10]))
			if val >= 1 && val <= 8 {
				return val
			}
			return 1
		}
	}
	return 1
}

func applyOrientation(src image.Image, orient int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	var dst *image.RGBA
	if orient >= 5 && orient <= 8 {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	} else {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	}

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			var dx, dy int
			switch orient {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			default:
				dx, dy = x, y
			}
			dst.Set(dx, dy, c)
		}
	}
	return dst
}
