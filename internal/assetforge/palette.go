package assetforge

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg" // the two reference-image formats the creator accepts
	_ "image/png"
	"sort"

	xdraw "golang.org/x/image/draw"
)

// ImageInfo is the deterministic grounding read of one reference picture.
type ImageInfo struct {
	Width    int      `json:"width"`
	Height   int      `json:"height"`
	Palette  []string `json:"palette"`  // dominant colors, most frequent first (hex)
	Dominant string   `json:"dominant"` // the single most frequent color (hex)
}

// ExtractPalette decodes a PNG or JPEG reference image and extracts the
// dominant palette — the honest grounding signal the creator sends to the
// model. The image is downscaled to a bounded sample first (at most 64
// pixels on the long edge) so the cost stays constant for any input.
// Pure function — deterministic across runs.
func ExtractPalette(raw []byte) (*ImageInfo, error) {
	if len(raw) > MaxImageBytes {
		return nil, ErrImageTooLarge
	}

	src, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrImageUndecodable, err)
	}

	if format != "png" && format != "jpeg" {
		return nil, fmt.Errorf("%w: unsupported format %q", ErrImageUndecodable, format)
	}

	b := src.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return nil, fmt.Errorf("%w: empty image", ErrImageUndecodable)
	}

	// Bounded sample: long edge <= 64 px (aspect preserved).
	const longEdge = 64
	w, h := b.Dx(), b.Dy()
	if w > h {
		if w > longEdge {
			h = max(1, h*longEdge/w)
			w = longEdge
		}
	} else if h > longEdge {
		w = max(1, w*longEdge/h)
		h = longEdge
	}

	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)

	// 4-bits-per-channel bucket histogram: 4096 buckets, exact uint64
	// counts, no float rounding anywhere.
	buckets := make(map[uint32]uint64, 512)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := dst.RGBAAt(x, y)
			if c.A < 32 {
				continue // transparent pixels carry no scheme
			}

			key := uint32(c.R&0xF0)<<8 | uint32(c.G&0xF0)<<4 | uint32(c.B&0xF0)
			buckets[key]++
		}
	}

	type entry struct {
		key   uint32
		count uint64
	}

	entries := make([]entry, 0, len(buckets))
	var total uint64
	for k, v := range buckets {
		entries = append(entries, entry{k, v})
		total += v
	}

	if total == 0 {
		return nil, fmt.Errorf("%w: the image carries no opaque pixels", ErrImageUndecodable)
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].count != entries[j].count {
			return entries[i].count > entries[j].count
		}

		return entries[i].key < entries[j].key
	})

	if len(entries) > MaxPalette {
		entries = entries[:MaxPalette]
	}

	info := &ImageInfo{Width: b.Dx(), Height: b.Dy(), Palette: make([]string, 0, len(entries))}

	for _, e := range entries {
		info.Palette = append(info.Palette, bucketHex(e.key, e.count, total))
	}

	info.Dominant = info.Palette[0]

	return info, nil
}

// bucketHex renders one histogram bucket as a hex color. The bucket
// already lost the low 4 bits per channel; the value is extended toward
// the bucket's center so the hex is representative of the bucket rather
// than its floor.
func bucketHex(key uint32, count, total uint64) string {
	r := int((key >> 8) & 0xF0)
	g := int((key >> 4) & 0xF0)
	b := int(key & 0xF0)

	lift := 0x08
	if total > 0 && float64(count)/float64(total) < 0.10 {
		lift = 0x04 // sparse buckets stay closer to their floor
	}

	return "#" + padHex(r+lift) + padHex(g+lift) + padHex(b+lift)
}

// padHex formats one channel as two uppercase hex digits.
func padHex(v int) string {
	const digits = "0123456789ABCDEF"

	if v < 0 {
		v = 0
	}

	if v > 255 {
		v = 255
	}

	return string([]byte{digits[(v>>4)&0xF], digits[v&0xF]})
}
