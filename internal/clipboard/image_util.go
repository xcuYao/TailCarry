package clipboard

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

func isImageFileExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".bmp", ".gif", ".webp", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

// readImageFileAsPNG reads a single image file from disk and returns PNG bytes.
// If the file is already PNG, raw bytes are returned without re-encoding.
func readImageFileAsPNG(path string, maxImageBytes int64) ([]byte, error) {
	if !isImageFileExt(path) {
		return nil, ErrEmpty
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return nil, ErrEmpty
	}
	// Guard against reading huge files into memory (allow up to 2x limit before PNG encoding for BMP/TIFF).
	rawLimit := maxImageBytes
	if rawLimit > 0 {
		if strings.ToLower(filepath.Ext(path)) == ".png" {
			if st.Size() > rawLimit {
				return nil, ErrTooLarge
			}
		} else if st.Size() > rawLimit*4 {
			return nil, ErrTooLarge
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if strings.ToLower(filepath.Ext(path)) == ".png" && bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")) {
		if maxImageBytes > 0 && int64(len(raw)) > maxImageBytes {
			return nil, ErrTooLarge
		}
		return raw, nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode image file: %w", err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("encode png: %w", err)
	}
	out := buf.Bytes()
	if maxImageBytes > 0 && int64(len(out)) > maxImageBytes {
		return nil, ErrTooLarge
	}
	return out, nil
}

// pngDimensions returns the pixel width and height of a PNG byte slice.
func pngDimensions(data []byte) (int, int) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// encodeImageToPNG encodes an image.Image to PNG bytes.
func encodeImageToPNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
