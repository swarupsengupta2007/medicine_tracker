package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"golang.org/x/image/tiff"
)

func makeTestImage(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 140, B: 180, A: 255})
		}
	}
	return img
}

func TestDetectMIMEByMagicBytes(t *testing.T) {
	heicSample := []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c', 0, 0, 0, 0, 'm', 'i', 'f', '1'}
	tiffSample := []byte{'I', 'I', 42, 0, 8, 0, 0, 0}
	pdfSample := []byte("%PDF-1.7\n...")

	if got := DetectMIME("photo.bin", "", heicSample); got != "image/heic" {
		t.Fatalf("expected image/heic, got %q", got)
	}
	if got := DetectMIME("scan.bin", "", tiffSample); got != "image/tiff" {
		t.Fatalf("expected image/tiff, got %q", got)
	}
	if got := DetectMIME("rx.bin", "", pdfSample); got != "application/pdf" {
		t.Fatalf("expected application/pdf, got %q", got)
	}
}

func TestNormalizeForAIHandlesTIFFDownscaleAndPDF(t *testing.T) {
	// 1. Wide TIFF gets decoded and downscaled to maxEdge=800.
	var tiffBuf bytes.Buffer
	if err := tiff.Encode(&tiffBuf, makeTestImage(1600, 800), nil); err != nil {
		t.Fatalf("encode test tiff: %v", err)
	}

	// 2. Oversized PNG gets downscaled cleanly.
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, makeTestImage(1200, 1000)); err != nil {
		t.Fatalf("encode test png: %v", err)
	}

	// 3. Small JPEG stays JPEG.
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, makeTestImage(400, 300), &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode test jpeg: %v", err)
	}

	bundle, err := NormalizeForAI([]InputFile{
		{Name: "label.tif", Data: tiffBuf.Bytes()},
		{Name: "front.png", Data: pngBuf.Bytes()},
		{Name: "back.jpg", Data: jpgBuf.Bytes()},
		{Name: "rx.pdf", Data: []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF")},
	}, NormalizeOptions{MaxEdgePx: 800})
	if err != nil {
		t.Fatalf("NormalizeForAI: %v", err)
	}

	if len(bundle.Images) != 3 {
		t.Fatalf("expected 3 normalized images, got %d", len(bundle.Images))
	}
	if bundle.Images[0].Width != 800 || bundle.Images[0].Height != 400 {
		t.Fatalf("expected TIFF downscaled to 800x400, got %dx%d", bundle.Images[0].Width, bundle.Images[0].Height)
	}
	if bundle.Images[0].MIMEType != "image/png" && bundle.Images[0].MIMEType != "image/jpeg" {
		t.Fatalf("unexpected MIME after TIFF normalization: %q", bundle.Images[0].MIMEType)
	}
	if bundle.Images[1].Width != 800 {
		t.Fatalf("expected PNG downscaled width 800, got %d", bundle.Images[1].Width)
	}
	if len(bundle.NativePDFs) != 1 || bundle.NativePDFs[0].MIMEType != "application/pdf" {
		t.Fatalf("expected 1 native PDF, got %+v", bundle.NativePDFs)
	}
}
