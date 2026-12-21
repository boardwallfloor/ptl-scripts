package media

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "golang.org/x/image/webp" // register WebP decoder for image.DecodeConfig
)

func makePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x % 255), uint8(y % 255), 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{200, uint8(x % 255), uint8(y % 255), 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSaveProductImageDerivatives(t *testing.T) {
	dir := t.TempDir()
	svc := New(dir, 10<<20)
	stored, err := svc.SaveProductImage(7, bytes.NewReader(makePNG(t, 1600, 1200)))
	if err != nil {
		t.Fatal(err)
	}
	if stored.Width != 1200 || stored.Height != 900 {
		t.Errorf("main derivative size = %dx%d, want 1200x900", stored.Width, stored.Height)
	}
	if !strings.HasPrefix(stored.BasePath, "7/") {
		t.Errorf("unexpected base path %q", stored.BasePath)
	}
	resolve := func(u string) (string, bool) { return svc.Resolve(strings.TrimPrefix(u, "/media/")) }
	// main WebP: RIFF/WEBP + ≤1200px
	mainAbs, ok := resolve(URL(stored.BasePath, "1200"))
	if !ok {
		t.Fatalf("main path not resolvable: %s", URL(stored.BasePath, "1200"))
	}
	data, err := os.ReadFile(mainAbs)
	if err != nil {
		t.Fatal(err)
	}
	if string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		t.Errorf("main file is not WebP")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || format != "webp" {
		t.Fatalf("decode main webp config: %v (%s)", err, format)
	}
	if cfg.Width != 1200 || cfg.Height != 900 {
		t.Errorf("actual main webp dims %dx%d", cfg.Width, cfg.Height)
	}
	// thumbnail: ≤400px
	thumbAbs, _ := resolve(URL(stored.BasePath, "400"))
	tdata, _ := os.ReadFile(thumbAbs)
	tcfg, _, err := image.DecodeConfig(bytes.NewReader(tdata))
	if err != nil || tcfg.Width != 400 || tcfg.Height != 300 {
		t.Errorf("thumb dims = %dx%d err=%v, want 400x300", tcfg.Width, tcfg.Height, err)
	}
	// og: JPEG 1200x630
	ogAbs, _ := resolve(URL(stored.BasePath, "og"))
	odata, _ := os.ReadFile(ogAbs)
	if odata[0] != 0xff || odata[1] != 0xd8 {
		t.Errorf("og file is not JPEG")
	}
	ocfg, format, err := image.DecodeConfig(bytes.NewReader(odata))
	if err != nil || format != "jpeg" || ocfg.Width != 1200 || ocfg.Height != 630 {
		t.Errorf("og dims = %dx%d format=%s err=%v", ocfg.Width, ocfg.Height, format, err)
	}
}

func TestSmallImageIsNotUpscaled(t *testing.T) {
	dir := t.TempDir()
	svc := New(dir, 10<<20)
	stored, err := svc.SaveProductImage(1, bytes.NewReader(makeJPEG(t, 300, 200)))
	if err != nil {
		t.Fatal(err)
	}
	if stored.Width != 300 || stored.Height != 200 {
		t.Errorf("small image should not be upscaled: %dx%d", stored.Width, stored.Height)
	}
}

func TestRejectsBadUploads(t *testing.T) {
	svc := New(t.TempDir(), 1<<20)
	if _, err := svc.SaveProductImage(1, bytes.NewReader([]byte("this is not an image"))); !errors.Is(err, ErrUnsupported) {
		t.Errorf("text upload err = %v, want ErrUnsupported", err)
	}
	if _, err := svc.SaveProductImage(1, bytes.NewReader([]byte("<svg xmlns='http://www.w3.org/2000/svg'></svg>"))); !errors.Is(err, ErrUnsupported) {
		t.Errorf("svg upload err = %v, want ErrUnsupported", err)
	}
	// truncated PNG (valid signature, invalid body)
	pngBytes := makePNG(t, 20, 20)
	if _, err := svc.SaveProductImage(1, bytes.NewReader(pngBytes[:len(pngBytes)/2])); !errors.Is(err, ErrUnsupported) {
		t.Errorf("truncated png err = %v, want ErrUnsupported", err)
	}
	// oversized file (>1MB)
	big := make([]byte, 1<<20+10)
	if _, err := svc.SaveProductImage(1, bytes.NewReader(big)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("oversized upload err = %v, want ErrTooLarge", err)
	}
}

func TestResolveRejectsTraversal(t *testing.T) {
	svc := New(t.TempDir(), 1<<20)
	for _, bad := range []string{"../secret", "1/../../etc/passwd", "1/abc-1200.webp/../../x", "abc-1200.webp", "1/abc-1200.svg", "1/ABC-1200.webp", ""} {
		if _, ok := svc.Resolve(bad); ok {
			t.Errorf("Resolve(%q) should be rejected", bad)
		}
	}
	if _, ok := svc.Resolve("/1/abc123-1200.webp"); !ok {
		t.Error("valid path should resolve")
	}
}

func TestDeleteAndCleanupOrphans(t *testing.T) {
	dir := t.TempDir()
	svc := New(dir, 10<<20)
	a, _ := svc.SaveProductImage(1, bytes.NewReader(makePNG(t, 800, 600)))
	b, _ := svc.SaveProductImage(1, bytes.NewReader(makePNG(t, 800, 600)))
	// Orphan file that is not referenced anywhere
	orphanBase := filepath.Join("1", "deadbeefdeadbeef")
	_ = os.WriteFile(filepath.Join(dir, orphanBase+"-1200.webp"), []byte("x"), 0o644)
	// Unknown file that must be left untouched
	_ = os.WriteFile(filepath.Join(dir, "README.txt"), []byte("keep"), 0o644)

	if err := svc.Delete(a.BasePath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(a.BasePath+"-1200.webp"))); !os.IsNotExist(err) {
		t.Error("Delete did not remove derivative file")
	}
	removed, err := svc.CleanupOrphans(map[string]bool{b.BasePath: true})
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Errorf("CleanupOrphans removed %d files, want 1 (unreferenced orphan derivative)", removed)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(b.BasePath+"-1200.webp"))); err != nil {
		t.Error("referenced file should be kept")
	}
	if _, err := os.Stat(filepath.Join(dir, "README.txt")); err != nil {
		t.Error("unknown files must not be removed")
	}
}
