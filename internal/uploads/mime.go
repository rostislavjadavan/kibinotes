package uploads

import (
	"bytes"
	"encoding/binary"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"unicode"
)

// inlineSafeMIMEs is the strict allowlist of MIME types that may be served with
// Content-Disposition: inline. Active web content (HTML, SVG, JS, XML) is never inline.
var inlineSafeMIMEs = map[string]bool{
	"image/png":       true,
	"image/jpeg":      true,
	"image/webp":      true,
	"image/gif":       true,
	"image/avif":      true,
	"video/mp4":       true,
	"video/webm":      true,
	"video/ogg":       true,
	"video/quicktime": true,
	"audio/mpeg":      true,
	"audio/wav":       true,
	"audio/ogg":       true,
	"audio/webm":      true,
	"audio/mp4":       true,
	"audio/aac":       true,
	"audio/flac":      true,
	"application/pdf": true,
}

// inlineSafeImageMIMEs is the strict allowlist of raster image MIME types allowed
// for inline rendering and custom uploaded page/workspace icons.
var inlineSafeImageMIMEs = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/webp": true,
	"image/gif":  true,
	"image/avif": true,
}

// IsInlineSafe reports whether the detected MIME type may safely be rendered inline.
func IsInlineSafe(mimeType string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	return inlineSafeMIMEs[base]
}

// IsInlineSafeImage reports whether the detected MIME type is a safe raster image suitable
// for inline display and custom page/workspace icons.
func IsInlineSafeImage(mimeType string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	return inlineSafeImageMIMEs[base]
}

// DetectImageDimensions parses pixel dimensions from PNG, JPEG, GIF, WebP, or AVIF streams
// without decoding full pixel buffers. Returns ok=false if the stream is truncated or unrecognized.
func DetectImageDimensions(r io.Reader, mimeType string) (width, height int, ok bool) {
	base := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch base {
	case "image/png", "image/jpeg", "image/gif":
		cfg, _, err := image.DecodeConfig(r)
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return 0, 0, false
		}
		return cfg.Width, cfg.Height, true
	case "image/webp":
		var buf [32]byte
		n, err := io.ReadFull(r, buf[:])
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return 0, 0, false
		}
		return parseWebPDimensions(buf[:n])
	case "image/avif":
		// Read up to 64 KiB of the ISO BMFF metadata header to locate the ispe box.
		buf, err := io.ReadAll(io.LimitReader(r, 64*1024))
		if err != nil {
			return 0, 0, false
		}
		return parseAVIFDimensions(buf)
	default:
		return 0, 0, false
	}
}

func parseWebPDimensions(b []byte) (int, int, bool) {
	if len(b) < 20 || !bytes.Equal(b[:4], []byte("RIFF")) || !bytes.Equal(b[8:12], []byte("WEBP")) {
		return 0, 0, false
	}
	switch string(b[12:16]) {
	case "VP8X":
		if len(b) < 30 {
			return 0, 0, false
		}
		w := 1 + (int(b[24]) | int(b[25])<<8 | int(b[26])<<16)
		h := 1 + (int(b[27]) | int(b[28])<<8 | int(b[29])<<16)
		return w, h, w > 0 && h > 0
	case "VP8L":
		if len(b) < 25 || b[20] != 0x2f {
			return 0, 0, false
		}
		bits := binary.LittleEndian.Uint32(b[21:25])
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		return w, h, w > 0 && h > 0
	case "VP8 ":
		if len(b) < 30 || b[23] != 0x9d || b[24] != 0x01 || b[25] != 0x2a {
			return 0, 0, false
		}
		w := int(binary.LittleEndian.Uint16(b[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(b[28:30]) & 0x3fff)
		return w, h, w > 0 && h > 0
	default:
		return 0, 0, false
	}
}

func parseAVIFDimensions(b []byte) (int, int, bool) {
	tag := []byte("ispe")
	search := b
	for {
		idx := bytes.Index(search, tag)
		if idx < 0 {
			return 0, 0, false
		}
		if idx >= 4 && len(search) >= idx+16 {
			boxSize := binary.BigEndian.Uint32(search[idx-4 : idx])
			verFlags := binary.BigEndian.Uint32(search[idx+4 : idx+8])
			if boxSize == 20 && verFlags == 0 {
				w := int(binary.BigEndian.Uint32(search[idx+8 : idx+12]))
				h := int(binary.BigEndian.Uint32(search[idx+12 : idx+16]))
				if w > 0 && h > 0 && w <= 65536 && h <= 65536 {
					return w, h, true
				}
			}
		}
		search = search[idx+4:]
	}
}

// DetectMIME determines the MIME type purely from the file's magic bytes (with extension
// used only to disambiguate container formats like Ogg/WebM/MP4 audio vs video).
// It never promotes arbitrary files to an inline-safe type based on extension alone.
func DetectMIME(header []byte, filename string) string {
	ext := SafeExtension(filename)

	// Images
	if len(header) >= 8 && bytes.Equal(header[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}) {
		return "image/png"
	}
	if len(header) >= 3 && header[0] == 0xff && header[1] == 0xd8 && header[2] == 0xff {
		return "image/jpeg"
	}
	if len(header) >= 6 && (bytes.HasPrefix(header, []byte("GIF87a")) || bytes.HasPrefix(header, []byte("GIF89a"))) {
		return "image/gif"
	}
	if len(header) >= 12 && bytes.Equal(header[:4], []byte("RIFF")) && bytes.Equal(header[8:12], []byte("WEBP")) {
		return "image/webp"
	}

	// PDF
	if len(header) >= 5 && bytes.HasPrefix(header, []byte("%PDF-")) {
		return "application/pdf"
	}

	// ISO Base Media File Format (AVIF, MP4, MOV, M4A)
	if len(header) >= 12 && bytes.Equal(header[4:8], []byte("ftyp")) {
		brand := string(header[8:12])
		switch brand {
		case "avif", "avis":
			return "image/avif"
		case "qt  ":
			return "video/quicktime"
		case "M4A ", "M4B ":
			return "audio/mp4"
		case "mp41", "mp42", "isom", "iso2", "avc1", "M4V ", "f4v ", "3gp4", "3gp5":
			if ext == ".m4a" {
				return "audio/mp4"
			}
			return "video/mp4"
		}
	}

	// EBML / WebM
	if len(header) >= 4 && bytes.Equal(header[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}) {
		searchWindow := header
		if len(searchWindow) > 64 {
			searchWindow = searchWindow[:64]
		}
		if bytes.Contains(bytes.ToLower(searchWindow), []byte("webm")) {
			if ext == ".weba" {
				return "audio/webm"
			}
			return "video/webm"
		}
	}

	// Ogg container
	if len(header) >= 4 && bytes.Equal(header[:4], []byte("OggS")) {
		if ext == ".ogv" || bytes.Contains(header, []byte("theora")) {
			return "video/ogg"
		}
		return "audio/ogg"
	}

	// Audio formats
	if len(header) >= 12 && bytes.Equal(header[:4], []byte("RIFF")) && bytes.Equal(header[8:12], []byte("WAVE")) {
		return "audio/wav"
	}
	if len(header) >= 4 && bytes.Equal(header[:4], []byte("fLaC")) {
		return "audio/flac"
	}
	if len(header) >= 3 && bytes.Equal(header[:3], []byte("ID3")) {
		return "audio/mpeg"
	}
	if len(header) >= 2 && header[0] == 0xff {
		switch header[1] & 0xf6 {
		case 0xf2: // MPEG Layer 3 sync (0xFF 0xFB / 0xFA / 0xF3 / 0xF2)
			if header[1] == 0xfb || header[1] == 0xfa || header[1] == 0xf3 || header[1] == 0xf2 {
				return "audio/mpeg"
			}
		case 0xf0: // AAC ADTS sync (0xFF 0xF1 / 0xF9)
			if header[1] == 0xf1 || header[1] == 0xf9 {
				return "audio/aac"
			}
		}
	}

	detected := http.DetectContentType(header)
	base := strings.ToLower(strings.TrimSpace(strings.Split(detected, ";")[0]))
	if base == "" {
		return "application/octet-stream"
	}
	// Never return an inline-safe type from http.DetectContentType if our explicit magic
	// checks didn't already confirm it (defense-in-depth).
	if base == "audio/wave" {
		return "audio/wav"
	}
	if base == "text/plain" || base == "text/html" || base == "text/xml" || base == "application/octet-stream" {
		return base
	}
	return base
}

// SanitizeFilename strips path separators and control characters and caps length.
func SanitizeFilename(raw string) string {
	cleaned := strings.ReplaceAll(raw, "\\", "/")
	cleaned = filepath.Base(cleaned)
	cleaned = strings.TrimSpace(cleaned)

	var b strings.Builder
	for _, r := range cleaned {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	out = strings.Trim(out, ".")
	if out == "" {
		return "file"
	}
	if len(out) > 200 {
		ext := SafeExtension(out)
		maxBase := 200 - len(ext)
		if maxBase < 1 {
			return out[:200]
		}
		out = out[:maxBase] + ext
	}
	return out
}

// SafeExtension returns a lowercase ASCII alphanumeric extension like ".png" or "" if unsafe/absent.
func SafeExtension(filename string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	if len(ext) < 2 || len(ext) > 17 || ext[0] != '.' {
		return ""
	}
	for _, r := range ext[1:] {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			return ""
		}
	}
	return ext
}

// ContentDisposition builds a safe RFC 6266 Content-Disposition header value.
func ContentDisposition(dispositionType, filename string) string {
	safe := SanitizeFilename(filename)
	formatted := mime.FormatMediaType(dispositionType, map[string]string{"filename": safe})
	if formatted == "" {
		return dispositionType
	}
	return formatted
}
