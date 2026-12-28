package appstore

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"path"
	"strings"
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}

// extractIconPrefixesFromInfoPlist collects primary icon base names declared in Info.plist
// (CFBundleIcons, CFBundleIcons~ipad, CFBundleIconFiles, CFBundleIconFile).
func extractIconPrefixesFromInfoPlist(info map[string]interface{}) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(raw string) {
		name := strings.TrimSpace(raw)
		name = strings.TrimSuffix(name, ".png")
		name = strings.TrimSuffix(name, ".PNG")
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		if !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}

	addList := func(v interface{}) {
		switch items := v.(type) {
		case []interface{}:
			for _, it := range items {
				if s, ok := it.(string); ok {
					add(s)
				}
			}
		case []string:
			for _, s := range items {
				add(s)
			}
		}
	}

	for _, iconsKey := range []string{"CFBundleIcons", "CFBundleIcons~ipad"} {
		if dict, ok := info[iconsKey].(map[string]interface{}); ok {
			if primary, ok := dict["CFBundlePrimaryIcon"].(map[string]interface{}); ok {
				addList(primary["CFBundleIconFiles"])
				if name, ok := primary["CFBundleIconName"].(string); ok {
					add(name)
				}
			}
		}
	}
	addList(info["CFBundleIconFiles"])
	if s, ok := info["CFBundleIconFile"].(string); ok {
		add(s)
	}
	return out
}

// findMainAppIconFile selects the best loose PNG app icon inside Payload/<App>.app/.
func findMainAppIconFile(files []*zip.File, appDir string, iconPrefixes []string) *zip.File {
	dirPrefix := strings.TrimSuffix(appDir, "/") + "/"
	var best *zip.File
	bestScore := 0

	for _, f := range files {
		if !strings.HasPrefix(f.Name, dirPrefix) {
			continue
		}
		rel := strings.TrimPrefix(f.Name, dirPrefix)
		// Only direct children inside the .app bundle root
		if strings.Contains(rel, "/") {
			continue
		}
		lower := strings.ToLower(rel)
		if !strings.HasSuffix(lower, ".png") {
			continue
		}
		if f.UncompressedSize64 == 0 || f.UncompressedSize64 > 512*1024 {
			continue
		}

		score := 0
		matchedPrefix := false
		for _, pref := range iconPrefixes {
			if strings.HasPrefix(lower, pref) {
				matchedPrefix = true
				score += 1000
				break
			}
		}
		if !matchedPrefix {
			if strings.HasPrefix(lower, "appicon") {
				score += 600
			} else if strings.HasPrefix(lower, "icon-") || strings.HasPrefix(lower, "icon_") || strings.HasPrefix(lower, "icon60") || strings.HasPrefix(lower, "icon76") || lower == "icon.png" || lower == "icon@2x.png" {
				score += 400
			} else {
				continue
			}
		}

		switch {
		case strings.Contains(lower, "60x60@2x"):
			score += 140
		case strings.Contains(lower, "60x60@3x"):
			score += 130
		case strings.Contains(lower, "76x76@2x"):
			score += 120
		case strings.Contains(lower, "@2x"):
			score += 90
		case strings.Contains(lower, "@3x"):
			score += 80
		case strings.Contains(lower, "120") || strings.Contains(lower, "180"):
			score += 70
		}

		if strings.Contains(lower, "~ipad") {
			score -= 5
		}

		if score > bestScore {
			bestScore = score
			best = f
		}
	}

	return best
}

// ExtractIPAIconDataURI extracts and normalizes the primary app icon PNG from a local IPA's
// Payload/<App>.app/ bundle (converting Apple CgBI / iDOT PNGs into standard browser PNGs).
func ExtractIPAIconDataURI(zipReader *zip.Reader, infoPlistPath string, info map[string]interface{}) string {
	return readVersionIconDataURI(nil, zipReader, infoPlistPath, info)
}

func readVersionIconDataURI(reader *httpRangeReaderAt, zipReader *zip.Reader, infoPlistPath string, info map[string]interface{}) string {
	appDir := path.Dir(infoPlistPath)
	prefixes := extractIconPrefixesFromInfoPlist(info)
	iconFile := findMainAppIconFile(zipReader.File, appDir, prefixes)
	if iconFile == nil {
		return ""
	}

	if reader != nil {
		reader.mu.Lock()
		expected := int64(iconFile.CompressedSize64) + int64(len(iconFile.Name)) + 4096
		reader.readAhead = min(rangeReaderReadAhead, max(expected, 16<<10))
		reader.mu.Unlock()
	}

	rc, err := iconFile.Open()
	if err != nil {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(rc, 512*1024))
	rc.Close()
	if err != nil || len(raw) < len(pngSignature) {
		return ""
	}

	stdPNG, err := NormalizeApplePNG(raw)
	if err != nil || len(stdPNG) == 0 {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(stdPNG)
}

// inflateCgBIIDATs decompresses Apple CgBI IDAT payloads, supporting both single raw-deflate
// streams and Apple iDOT multi-stream parallel-decode PNGs (where Xcode splits top and bottom
// halves into independent raw-deflate IDAT streams).
func inflateCgBIIDATs(chunks [][]byte, expectedSize int) ([]byte, error) {
	if len(chunks) == 0 {
		return nil, errors.New("no IDAT chunks")
	}

	// 1. Standard CgBI: single raw deflate stream across concatenated IDAT chunks.
	joined := bytes.Join(chunks, nil)
	fr := flate.NewReader(bytes.NewReader(joined))
	single, err := io.ReadAll(io.LimitReader(fr, int64(expectedSize)+4096))
	_ = fr.Close()
	if len(single) >= expectedSize {
		return single[:expectedSize], nil
	}

	// 2. Apple iDOT split-stream CgBI: each IDAT chunk (or sequential group) is its own
	// independent raw deflate stream. Try decompressing each IDAT chunk sequentially first.
	if len(chunks) > 1 {
		var combined bytes.Buffer
		for _, ch := range chunks {
			r := flate.NewReader(bytes.NewReader(ch))
			part, _ := io.ReadAll(io.LimitReader(r, int64(expectedSize)+4096))
			_ = r.Close()
			if len(part) > 0 {
				combined.Write(part)
			}
		}
		if combined.Len() >= expectedSize {
			return combined.Bytes()[:expectedSize], nil
		}
	}

	// 3. Fallback: sequential raw deflate streams packed inside the joined IDAT byte stream.
	br := bufio.NewReader(bytes.NewReader(joined))
	var seq bytes.Buffer
	for seq.Len() < expectedSize {
		if _, peekErr := br.Peek(1); peekErr != nil {
			break
		}
		r := flate.NewReader(br)
		part, _ := io.ReadAll(io.LimitReader(r, int64(expectedSize-seq.Len())+4096))
		_ = r.Close()
		if len(part) == 0 {
			break
		}
		seq.Write(part)
	}
	if seq.Len() >= expectedSize {
		return seq.Bytes()[:expectedSize], nil
	}

	if err != nil {
		return nil, err
	}
	return nil, errors.New("truncated CgBI PNG pixel data")
}

// NormalizeApplePNG converts an Apple Xcode-crushed CgBI PNG (raw deflate + BGRA premultiplied,
// including iDOT multi-stream PNGs) into a standard RGBA PNG readable by browsers and WebViews.
// Standard PNGs are returned unchanged.
func NormalizeApplePNG(raw []byte) ([]byte, error) {
	if len(raw) < 8 || !bytes.Equal(raw[:8], pngSignature) {
		return nil, errors.New("not a PNG image")
	}

	pos := 8
	isCgBI := false
	var width, height int
	var bitDepth, colorType, interlace byte
	var idatChunks [][]byte
	var palette []byte
	var trns []byte

	for pos+12 <= len(raw) {
		chunkLen := int(binary.BigEndian.Uint32(raw[pos : pos+4]))
		chunkType := string(raw[pos+4 : pos+8])
		dataStart := pos + 8
		dataEnd := dataStart + chunkLen
		if chunkLen < 0 || dataEnd+4 > len(raw) {
			break
		}
		chunkData := raw[dataStart:dataEnd]

		switch chunkType {
		case "CgBI":
			isCgBI = true
		case "IHDR":
			if len(chunkData) >= 13 {
				width = int(binary.BigEndian.Uint32(chunkData[0:4]))
				height = int(binary.BigEndian.Uint32(chunkData[4:8]))
				bitDepth = chunkData[8]
				colorType = chunkData[9]
				interlace = chunkData[12]
			}
		case "PLTE":
			palette = append([]byte(nil), chunkData...)
		case "tRNS":
			trns = append([]byte(nil), chunkData...)
		case "IDAT":
			if isCgBI {
				idatChunks = append(idatChunks, chunkData)
			}
		case "IEND":
			pos = len(raw)
		}

		if pos < len(raw) {
			pos = dataEnd + 4
		}
	}

	if !isCgBI {
		// Standard PNG: verify decodable and return as-is.
		if _, err := png.DecodeConfig(bytes.NewReader(raw)); err != nil {
			return nil, err
		}
		return raw, nil
	}

	if width <= 0 || height <= 0 || width > 2048 || height > 2048 {
		return nil, errors.New("invalid CgBI PNG dimensions")
	}
	if bitDepth != 8 || interlace != 0 {
		return nil, errors.New("unsupported CgBI PNG bit depth or interlace")
	}

	var bpp int
	switch colorType {
	case 0, 3:
		bpp = 1
	case 2:
		bpp = 3
	case 4:
		bpp = 2
	case 6:
		bpp = 4
	default:
		return nil, errors.New("unsupported CgBI PNG color type")
	}

	stride := width * bpp
	expectedSize := height * (stride + 1)

	inflated, err := inflateCgBIIDATs(idatChunks, expectedSize)
	if err != nil {
		return nil, err
	}

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	prevRow := make([]byte, stride)
	curRow := make([]byte, stride)

	for y := 0; y < height; y++ {
		rowStart := y * (stride + 1)
		filterType := inflated[rowStart]
		copy(curRow, inflated[rowStart+1:rowStart+1+stride])

		switch filterType {
		case 0: // None
		case 1: // Sub
			for i := bpp; i < stride; i++ {
				curRow[i] += curRow[i-bpp]
			}
		case 2: // Up
			for i := 0; i < stride; i++ {
				curRow[i] += prevRow[i]
			}
		case 3: // Average
			for i := 0; i < stride; i++ {
				var left byte
				if i >= bpp {
					left = curRow[i-bpp]
				}
				curRow[i] += byte((int(left) + int(prevRow[i])) / 2)
			}
		case 4: // Paeth
			for i := 0; i < stride; i++ {
				var left, upLeft byte
				if i >= bpp {
					left = curRow[i-bpp]
					upLeft = prevRow[i-bpp]
				}
				curRow[i] += paethPredictor(left, prevRow[i], upLeft)
			}
		default:
			return nil, errors.New("unknown PNG scanline filter")
		}

		switch colorType {
		case 6: // BGRA premultiplied
			for x := 0; x < width; x++ {
				o := x * 4
				b, g, r, a := curRow[o], curRow[o+1], curRow[o+2], curRow[o+3]
				if a == 0 {
					r, g, b = 0, 0, 0
				} else if a < 255 {
					r = uint8(min(255, int(r)*255/int(a)))
					g = uint8(min(255, int(g)*255/int(a)))
					b = uint8(min(255, int(b)*255/int(a)))
				}
				img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: a})
			}
		case 2: // BGR
			for x := 0; x < width; x++ {
				o := x * 3
				b, g, r := curRow[o], curRow[o+1], curRow[o+2]
				img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
			}
		case 4: // Grayscale + Alpha
			for x := 0; x < width; x++ {
				o := x * 2
				g, a := curRow[o], curRow[o+1]
				if a == 0 {
					g = 0
				} else if a < 255 {
					g = uint8(min(255, int(g)*255/int(a)))
				}
				img.SetNRGBA(x, y, color.NRGBA{R: g, G: g, B: g, A: a})
			}
		case 0: // Grayscale
			for x := 0; x < width; x++ {
				g := curRow[x]
				img.SetNRGBA(x, y, color.NRGBA{R: g, G: g, B: g, A: 255})
			}
		case 3: // Indexed palette
			for x := 0; x < width; x++ {
				idx := int(curRow[x])
				var r, g, b byte
				a := byte(255)
				if idx*3+2 < len(palette) {
					r, g, b = palette[idx*3], palette[idx*3+1], palette[idx*3+2]
				}
				if idx < len(trns) {
					a = trns[idx]
				}
				img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: a})
			}
		}

		copy(prevRow, curRow)
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func paethPredictor(a, b, c byte) byte {
	ia, ib, ic := int(a), int(b), int(c)
	p := ia + ib - ic
	pa := p - ia
	if pa < 0 {
		pa = -pa
	}
	pb := p - ib
	if pb < 0 {
		pb = -pb
	}
	pc := p - ic
	if pc < 0 {
		pc = -pc
	}
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}
