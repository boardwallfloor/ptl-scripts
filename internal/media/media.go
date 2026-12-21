// Package media validates uploaded images and stores optimized derivatives:
// -1200.webp (main), -400.webp (thumbnail) and -og.jpg (1200x630 social card).
package media

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/disintegration/imaging"
	"github.com/gen2brain/webp"
)

var (
	ErrUnsupported = errors.New("unsupported image format (allowed: JPEG, PNG, WebP)")
	ErrTooLarge    = errors.New("file size exceeds limit")
	ErrDimensions  = errors.New("image dimensions too large")
)

const (
	maxSidePx  = 8000
	maxPixels  = 30_000_000
	webpMainQ  = 80
	jpegOGQ    = 82
	mainEdge   = 1200
	thumbEdge  = 400
	ogW, ogH   = 1200, 630
	derivExt   = `-(?:1200\.webp|400\.webp|og\.jpg)`
	subdirMode = 0o750
	fileMode   = 0o644
)

// Stored describes persisted derivatives.
type Stored struct {
	BasePath string // relative base, e.g. "12/ab12cd34ef56"
	Width    int
	Height   int
}

// Service processes and stores product images under Dir.
type Service struct {
	Dir            string
	MaxUploadBytes int64
	sem            chan struct{}
}

// New creates a media service (max two concurrent image conversions).
func New(dir string, maxUploadBytes int64) *Service {
	if maxUploadBytes <= 0 {
		maxUploadBytes = 10 << 20
	}
	return &Service{Dir: dir, MaxUploadBytes: maxUploadBytes, sem: make(chan struct{}, 2)}
}

// URL returns the public URL for a derivative of basePath.
// size is one of "1200", "400" or "og".
func URL(basePath, size string) string {
	if basePath == "" {
		return ""
	}
	switch size {
	case "og":
		return "/media/" + basePath + "-og.jpg"
	case "400":
		return "/media/" + basePath + "-400.webp"
	default:
		return "/media/" + basePath + "-1200.webp"
	}
}

var (
	fileRe        = regexp.MustCompile(`^\d+/[a-z0-9]+` + derivExt + `$`)
	derivSuffixRe = regexp.MustCompile(derivExt + `$`)
)

// Resolve validates a /media/... relative path and returns the absolute file path.
func (s *Service) Resolve(rel string) (string, bool) {
	rel = strings.TrimPrefix(rel, "/")
	if !fileRe.MatchString(rel) {
		return "", false
	}
	abs := filepath.Join(s.Dir, filepath.FromSlash(rel))
	if !strings.HasPrefix(abs, filepath.Clean(s.Dir)+string(os.PathSeparator)) {
		return "", false
	}
	return abs, true
}

// SaveProductImage reads, validates, decodes and stores derivatives for a product.
func (s *Service) SaveProductImage(productID int64, r io.Reader) (Stored, error) {
	data, err := io.ReadAll(io.LimitReader(r, s.MaxUploadBytes+1))
	if err != nil {
		return Stored{}, err
	}
	if int64(len(data)) > s.MaxUploadBytes {
		return Stored{}, ErrTooLarge
	}
	ct := http.DetectContentType(data)
	switch ct {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return Stored{}, ErrUnsupported
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Stored{}, ErrUnsupported
	}
	if cfg.Width > maxSidePx || cfg.Height > maxSidePx || cfg.Width*cfg.Height > maxPixels {
		return Stored{}, ErrDimensions
	}

	var img image.Image
	if ct == "image/webp" {
		img, err = webp.Decode(bytes.NewReader(data))
	} else {
		// AutoOrientation applies EXIF orientation; re-encoding then strips all metadata.
		img, err = imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	}
	if err != nil {
		return Stored{}, ErrUnsupported
	}
	return s.SaveDerivatives(productID, img)
}

// SaveDerivatives writes the three derivatives for an already-decoded image.
func (s *Service) SaveDerivatives(productID int64, img image.Image) (Stored, error) {
	s.sem <- struct{}{}
	defer func() { <-s.sem }()

	mainImg := imaging.Fit(img, mainEdge, mainEdge, imaging.Lanczos)
	thumbImg := imaging.Fit(img, thumbEdge, thumbEdge, imaging.Lanczos)
	ogImg := imaging.Fill(img, ogW, ogH, imaging.Center, imaging.Lanczos)

	var mainBuf, thumbBuf, ogBuf bytes.Buffer
	if err := webp.Encode(&mainBuf, mainImg, webp.Options{Quality: webpMainQ}); err != nil {
		return Stored{}, fmt.Errorf("encode main webp: %w", err)
	}
	if err := webp.Encode(&thumbBuf, thumbImg, webp.Options{Quality: webpMainQ}); err != nil {
		return Stored{}, fmt.Errorf("encode thumbnail webp: %w", err)
	}
	if err := jpeg.Encode(&ogBuf, ogImg, &jpeg.Options{Quality: jpegOGQ}); err != nil {
		return Stored{}, fmt.Errorf("encode og jpeg: %w", err)
	}

	rb := make([]byte, 8)
	if _, err := rand.Read(rb); err != nil {
		return Stored{}, err
	}
	name := hex.EncodeToString(rb)
	relDir := strconv.FormatInt(productID, 10)
	absDir := filepath.Join(s.Dir, relDir)
	if err := os.MkdirAll(absDir, subdirMode); err != nil {
		return Stored{}, err
	}
	base := relDir + "/" + name
	files := []struct {
		suffix string
		data   []byte
	}{
		{"-1200.webp", mainBuf.Bytes()},
		{"-400.webp", thumbBuf.Bytes()},
		{"-og.jpg", ogBuf.Bytes()},
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(s.Dir, filepath.FromSlash(base+f.suffix)), f.data, fileMode); err != nil {
			return Stored{}, err
		}
	}
	b := mainImg.Bounds()
	return Stored{BasePath: base, Width: b.Dx(), Height: b.Dy()}, nil
}

// Delete removes all derivatives of a base path (ignores missing files).
func (s *Service) Delete(basePath string) error {
	if basePath == "" {
		return nil
	}
	for _, suffix := range []string{"-1200.webp", "-400.webp", "-og.jpg"} {
		if err := os.Remove(filepath.Join(s.Dir, filepath.FromSlash(basePath+suffix))); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// CleanupOrphans removes derivative files whose base path is not in referenced.
func (s *Service) CleanupOrphans(referenced map[string]bool) (int, error) {
	removed := 0
	err := filepath.WalkDir(s.Dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(s.Dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !fileRe.MatchString(rel) {
			return nil // unknown files are left untouched
		}
		base := derivSuffixRe.ReplaceAllString(rel, "")
		if referenced[base] {
			return nil
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		removed++
		return nil
	})
	return removed, err
}
