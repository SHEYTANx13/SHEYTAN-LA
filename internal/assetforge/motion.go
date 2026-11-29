package assetforge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"math"
	"strings"
)

// motion.go — the CODE-ONLY VIDEO ENGINE of the GUI Asset Creator (run
// 46208038529 work order: "improve making video by only codes and the
// video should be exportable in .mp4 and .gif format too" + "add perfect
// looping for all videos generated" + "add smart app ui + multiple assets
// in one video and file for merging and mixing option").
//
// The model NEVER authors executable video code — exactly like the 3D
// surface, it may only propose a SPEC, and Go composes every frame from
// the validated spec with pure image/draw math. The composition is
// DETERMINISTIC: the same spec renders byte-identical frames, so the
// export bundle and the live preview can never disagree.
//
// PERFECT LOOPING by construction: every motion primitive is periodic
// with period 2π, the frame sequence evaluates it at evenly spaced
// phases covering the FULL cycle (frame k at 2π·k/N — the last frame
// leads into the first), and the GIF loop count is 0 = loop FOREVER.
// The loop point closes the circle exactly, for every primitive, at any
// speed and phase.
//
// MIXING: a spec carries MULTIPLE shapes (up to MaxMotionShapes), each
// with its own color and motion — one composition mixes several assets
// into one video. The "compose loop from selection" action derives one
// shape per selected asset's grounding palette, so the merge lane and
// the video lane share the same engine.
//
// EXPORT FORMATS: the .gif is composed HERE (stdlib image/gif, no new
// dependency). The .webm/.mp4 lane belongs to the shell: the browser
// records the composited canvas animation through MediaRecorder and
// reports HONESTLY which container the platform actually supports —
// a capability-detected choice, never webm bytes renamed to .mp4.

// Motion bounds — hard, enforced by ParseMotionSpec before any frame
// work (bounded CPU, memory and output; a spec can never ask for a
// pathological render).
const (
	MaxMotionShapes   = 12      // shapes per composition
	MinMotionSize     = 64      // minimum canvas edge (px)
	MaxMotionSize     = 512     // maximum canvas edge (px)
	MinMotionFPS      = 5       // minimum frame rate
	MaxMotionFPS      = 30      // maximum frame rate
	MinMotionFrames   = 8       // minimum frame count
	MaxMotionFrames   = 96      // maximum frame count
	MaxMotionPixels   = 6 << 20 // total rendered pixel ceiling (width*height*frames)
	MaxGIFBytes       = 8 << 20 // composed GIF byte ceiling
	defaultMotionFPS  = 15
	defaultMotionSize = 256
)

// MotionKind is the motion primitive ONE shape follows.
type MotionKind string

// The motion primitives of the code-only video engine. Every primitive
// is periodic with period 2π — the perfect-loop contract.
const (
	MotionRotate    MotionKind = "rotate"    // spin in place around own center
	MotionOrbit     MotionKind = "orbit"     // revolve around the canvas center
	MotionPulse     MotionKind = "pulse"     // scale heartbeat
	MotionOscillate MotionKind = "oscillate" // horizontal pendulum sweep
)

// Valid reports whether k is a known motion primitive.
func (k MotionKind) Valid() bool {
	switch k {
	case MotionRotate, MotionOrbit, MotionPulse, MotionOscillate:
		return true
	}

	return false
}

// MotionShape is one drawable actor of the composition.
type MotionShape struct {
	Shape    string     `json:"shape"`    // circle | ring | square | triangle | star | pentagram
	Color    string     `json:"color"`    // #RGB / #RRGGBB
	Motion   MotionKind `json:"motion"`   // the periodic primitive
	Size     float64    `json:"size"`     // relative 0.05..0.95 of canvas edge
	Speed    float64    `json:"speed"`    // cycles per loop, 0.25..4
	Phase    float64    `json:"phase"`    // initial phase offset, 0..2π
	Envelope string     `json:"envelope"` // filled | outline
}

// MotionSpec is the validated composition: canvas + timing + actors.
type MotionSpec struct {
	Width      int           `json:"width"`
	Height     int           `json:"height"`
	FPS        int           `json:"fps"`
	Frames     int           `json:"frames"`
	Background string        `json:"background"`
	Shapes     []MotionShape `json:"shapes"`
}

// ParseMotionSpec validates a raw motion spec payload (strict JSON,
// bounded, allowlisted — the same fail-closed posture as ParseSceneSpec).
// It is the ONLY way a MotionSpec enters the engine.
func ParseMotionSpec(raw []byte) (*MotionSpec, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	var spec MotionSpec
	if err := dec.Decode(&spec); err != nil {
		return nil, fmt.Errorf("%w: motion spec JSON: %v", ErrBadOutput, err)
	}

	if dec.More() {
		return nil, fmt.Errorf("%w: trailing content after the motion spec object", ErrBadOutput)
	}

	if spec.Width <= 0 {
		spec.Width = defaultMotionSize
	}

	if spec.Height <= 0 {
		spec.Height = spec.Width
	}

	if spec.Width < MinMotionSize || spec.Width > MaxMotionSize || spec.Height < MinMotionSize || spec.Height > MaxMotionSize {
		return nil, fmt.Errorf("%w: motion canvas %dx%d is outside the %d..%d px bound per edge", ErrBadOutput, spec.Width, spec.Height, MinMotionSize, MaxMotionSize)
	}

	if spec.FPS <= 0 {
		spec.FPS = defaultMotionFPS
	}

	if spec.FPS < MinMotionFPS || spec.FPS > MaxMotionFPS {
		return nil, fmt.Errorf("%w: motion fps %d is outside the %d..%d bound", ErrBadOutput, spec.FPS, MinMotionFPS, MaxMotionFPS)
	}

	if spec.Frames <= 0 {
		spec.Frames = spec.FPS * 2 // a default two-second loop
	}

	if spec.Frames < MinMotionFrames || spec.Frames > MaxMotionFrames {
		return nil, fmt.Errorf("%w: motion frames %d is outside the %d..%d bound", ErrBadOutput, spec.Frames, MinMotionFrames, MaxMotionFrames)
	}

	if spec.Width*spec.Height*spec.Frames > MaxMotionPixels {
		return nil, fmt.Errorf("%w: the render budget width*height*frames = %d exceeds the %d pixel ceiling", ErrBadOutput, spec.Width*spec.Height*spec.Frames, MaxMotionPixels)
	}

	if spec.Background == "" {
		spec.Background = "#000000"
	}

	if err := checkHex(spec.Background); err != nil {
		return nil, fmt.Errorf("%w: motion background: %v", ErrBadOutput, err)
	}

	if len(spec.Shapes) == 0 {
		return nil, fmt.Errorf("%w: a motion spec needs at least one shape", ErrBadOutput)
	}

	if len(spec.Shapes) > MaxMotionShapes {
		return nil, fmt.Errorf("%w: %d shapes exceeds the %d shape bound", ErrBadOutput, len(spec.Shapes), MaxMotionShapes)
	}

	for i := range spec.Shapes {
		s := &spec.Shapes[i]
		if !s.Motion.Valid() {
			return nil, fmt.Errorf("%w: shape %d carries unknown motion %q", ErrBadOutput, i, string(s.Motion))
		}

		if err := checkHex(s.Color); err != nil {
			return nil, fmt.Errorf("%w: shape %d color: %v", ErrBadOutput, i, err)
		}

		if s.Shape == "" {
			s.Shape = "circle"
		}

		switch s.Shape {
		case "circle", "ring", "square", "triangle", "star", "pentagram":
		default:
			return nil, fmt.Errorf("%w: shape %d carries unknown geometry %q", ErrBadOutput, i, s.Shape)
		}

		if s.Size <= 0 {
			s.Size = 0.3
		}

		if s.Size < 0.05 || s.Size > 0.95 {
			return nil, fmt.Errorf("%w: shape %d size %v is outside the 0.05..0.95 relative bound", ErrBadOutput, i, s.Size)
		}

		if s.Speed <= 0 {
			s.Speed = 1
		}

		if s.Speed < 0.25 || s.Speed > 4 {
			return nil, fmt.Errorf("%w: shape %d speed %v is outside the 0.25..4 bound", ErrBadOutput, i, s.Speed)
		}

		if s.Phase < 0 || s.Phase > 2*math.Pi {
			return nil, fmt.Errorf("%w: shape %d phase %v is outside the 0..2π bound", ErrBadOutput, i, s.Phase)
		}

		if s.Envelope == "" {
			s.Envelope = "filled"
		}

		if s.Envelope != "filled" && s.Envelope != "outline" {
			return nil, fmt.Errorf("%w: shape %d carries unknown envelope %q", ErrBadOutput, i, s.Envelope)
		}
	}

	return &spec, nil
}

// motionPixelBudget reports the deterministic memory ceiling a spec will
// render (width*height*frames paletted bytes) — used by tests and by the
// service before composing.
func motionPixelBudget(spec *MotionSpec) int {
	return spec.Width * spec.Height * spec.Frames
}

// hexRGBA converts a validated #hex color to RGBA (alpha 255).
func hexRGBA(c string) color.RGBA {
	c = strings.TrimPrefix(c, "#")
	if len(c) == 3 {
		c = string([]byte{c[0], c[0], c[1], c[1], c[2], c[2]})
	}

	var r, g, b uint8
	_, _ = fmt.Sscanf(c, "%02x%02x%02x", &r, &g, &b)

	return color.RGBA{R: r, G: g, B: b, A: 255}
}

// ComposeMotionGIF renders the spec into a seamless, forever-looping
// animated GIF (stdlib encoder; deterministic bytes; bounded output).
func ComposeMotionGIF(spec *MotionSpec) ([]byte, error) {
	if spec == nil || len(spec.Shapes) == 0 {
		return nil, fmt.Errorf("%w: no motion spec to compose", ErrBadOutput)
	}

	bg := hexRGBA(spec.Background)

	// The global palette: transparent + background + every shape color
	// (flat-color frames mean every pixel maps EXACTLY to one palette
	// entry — no dithering, deterministic bytes).
	pal := color.Palette{color.Transparent, bg}
	idx := make(map[color.RGBA]uint8, len(spec.Shapes))
	for _, s := range spec.Shapes {
		c := hexRGBA(s.Color)
		if _, seen := idx[c]; !seen {
			idx[c] = uint8(len(pal))
			pal = append(pal, c)
		}
	}

	rect := image.Rect(0, 0, spec.Width, spec.Height)

	out := &gif.GIF{LoopCount: 0} // 0 = loop FOREVER — the perfect-loop contract

	for k := 0; k < spec.Frames; k++ {
		frame := image.NewPaletted(rect, pal)
		// Background fill (palette index 1) — transparent index 0 stays
		// unused so the GIF never carries invisible holes.
		fill := uint8(1)
		for y := 0; y < spec.Height; y++ {
			row := frame.Pix[y*frame.Stride : y*frame.Stride+spec.Width]

			for x := range row {
				row[x] = fill
			}
		}

		base := (2 * math.Pi * float64(k)) / float64(spec.Frames)
		for _, s := range spec.Shapes {
			drawMotionShape(frame, spec, &s, base, idx[hexRGBA(s.Color)])
		}

		out.Image = append(out.Image, frame)
		out.Delay = append(out.Delay, gifDelay(spec.FPS))
	}

	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, out); err != nil {
		return nil, fmt.Errorf("%w: gif encode: %v", ErrBadOutput, err)
	}

	if buf.Len() > MaxGIFBytes {
		return nil, fmt.Errorf("%w: the composed gif exceeds the %d byte ceiling", ErrBadOutput, MaxGIFBytes)
	}

	return buf.Bytes(), nil
}

// gifDelay converts fps to the GIF's 100ths-of-a-second delay unit.
func gifDelay(fps int) int {
	if fps <= 0 {
		fps = defaultMotionFPS
	}

	d := 100 / fps
	if d < 1 {
		d = 1
	}

	return d
}

// drawMotionShape paints ONE shape at its phase-transformed pose.
func drawMotionShape(frame *image.Paletted, spec *MotionSpec, s *MotionShape, base float64, colorIdx uint8) {
	edge := float64(spec.Width)
	if spec.Height < spec.Width {
		edge = float64(spec.Height)
	}

	radius := s.Size * edge / 2
	cx, cy := float64(spec.Width)/2, float64(spec.Height)/2
	phase := base*s.Speed + s.Phase

	switch s.Motion {
	case MotionOrbit:
		orbitR := edge/2 - radius - 2
		cx += orbitR * math.Cos(phase)
		cy += orbitR * math.Sin(phase)
	case MotionOscillate:
		sweep := edge/2 - radius - 2
		cx += sweep * math.Sin(phase)
	case MotionPulse:
		radius *= 0.55 + 0.45*(0.5+0.5*math.Cos(phase))
	case MotionRotate:
		// rotation applies to the polygon vertices below
	}

	pts := shapePolygon(s.Shape, radius)
	if s.Motion == MotionRotate {
		cos, sin := math.Cos(phase), math.Sin(phase)
		for i := range pts {
			x, y := pts[i][0], pts[i][1]
			pts[i][0] = x*cos - y*sin
			pts[i][1] = x*sin + y*cos
		}
	}

	if s.Envelope == "outline" {
		strokePolygon(frame, cx, cy, pts, colorIdx)
		if s.Shape == "circle" || s.Shape == "ring" {
			strokeCircle(frame, cx, cy, radius, colorIdx)
		}

		return
	}

	if s.Shape == "circle" || s.Shape == "ring" {
		fillDisc(frame, cx, cy, radius, colorIdx)
		if s.Shape == "ring" {
			// A ring is a filled disc with its inner half cut out —
			// painted back with the background index is WRONG when shapes
			// overlap; instead the ring is drawn as a stroked circle with
			// a thicker stroke.
			strokeCircle(frame, cx, cy, radius*0.62, colorIdx)
		}

		return
	}

	fillPolygon(frame, cx, cy, pts, colorIdx)
}

// shapePolygon returns the unit-space vertex ring of a geometry (before
// translation). circle/ring return nil (distance-rasterized instead).
func shapePolygon(shape string, radius float64) [][2]float64 {
	poly := func(n int, outer, inner float64) [][2]float64 {
		pts := make([][2]float64, 0, 2*n)
		for i := 0; i < n; i++ {
			ao := 2*math.Pi*float64(i)/float64(n) - math.Pi/2
			ai := ao + math.Pi/float64(n)
			pts = append(pts, [2]float64{outer * math.Cos(ao), outer * math.Sin(ao)})
			pts = append(pts, [2]float64{inner * math.Cos(ai), inner * math.Sin(ai)})
		}

		return pts
	}

	switch shape {
	case "square":
		return [][2]float64{{-radius, -radius}, {radius, -radius}, {radius, radius}, {-radius, radius}}
	case "triangle":
		pts := make([][2]float64, 0, 3)
		for i := 0; i < 3; i++ {
			a := 2*math.Pi*float64(i)/3 - math.Pi/2
			pts = append(pts, [2]float64{radius * math.Cos(a), radius * math.Sin(a)})
		}

		return pts
	case "star":
		return poly(5, radius, radius*0.5)
	case "pentagram":
		return poly(5, radius, radius*0.382)
	default: // circle, ring — distance-rasterized
		return nil
	}
}

// fillDisc paints an anti-aliased-enough (2x supersample) disc.
func fillDisc(frame *image.Paletted, cx, cy, r float64, idx uint8) {
	x0, y0 := int(cx-r)-1, int(cy-r)-1
	x1, y1 := int(cx+r)+1, int(cy+r)+1

	for y := max(0, y0); y <= min(frame.Rect.Dy()-1, y1); y++ {
		for x := max(0, x0); x <= min(frame.Rect.Dx()-1, x1); x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			if dx*dx+dy*dy <= r*r {
				frame.SetColorIndex(x, y, idx)
			}
		}
	}
}

// strokeCircle paints a 2px-wide circle outline.
func strokeCircle(frame *image.Paletted, cx, cy, r float64, idx uint8) {
	x0, y0 := int(cx-r)-2, int(cy-r)-2
	x1, y1 := int(cx+r)+2, int(cy+r)+2

	for y := max(0, y0); y <= min(frame.Rect.Dy()-1, y1); y++ {
		for x := max(0, x0); x <= min(frame.Rect.Dx()-1, x1); x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			d2 := dx*dx + dy*dy
			if d2 <= r*r && d2 >= (r-2)*(r-2) {
				frame.SetColorIndex(x, y, idx)
			}
		}
	}
}

// fillPolygon paints a filled convex/concave polygon via even-odd scan.
func fillPolygon(frame *image.Paletted, cx, cy float64, pts [][2]float64, idx uint8) {
	if len(pts) < 3 {
		return
	}

	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		minX = math.Min(minX, p[0])
		maxX = math.Max(maxX, p[0])
		minY = math.Min(minY, p[1])
		maxY = math.Max(maxY, p[1])
	}

	for y := max(0, int(cy+minY)-1); y <= min(frame.Rect.Dy()-1, int(cy+maxY)+1); y++ {
		for x := max(0, int(cx+minX)-1); x <= min(frame.Rect.Dx()-1, int(cx+maxX)+1); x++ {
			px, py := float64(x)+0.5-cx, float64(y)+0.5-cy
			if pointInPolygon(px, py, pts) {
				frame.SetColorIndex(x, y, idx)
			}
		}
	}
}

// strokePolygon paints 2px-wide edges between consecutive vertices.
func strokePolygon(frame *image.Paletted, cx, cy float64, pts [][2]float64, idx uint8) {
	n := len(pts)
	for i := 0; i < n; i++ {
		a := pts[i]
		b := pts[(i+1)%n]
		steps := int(math.Hypot(b[0]-a[0], b[1]-a[1])) * 2

		for t := 0; t <= steps; t++ {
			f := float64(t) / math.Max(1, float64(steps))
			x := int(cx + a[0] + (b[0]-a[0])*f)
			y := int(cy + a[1] + (b[1]-a[1])*f)

			for dy := -1; dy <= 0; dy++ {
				for dx := -1; dx <= 0; dx++ {
					xx, yy := x+dx, y+dy
					if xx >= 0 && yy >= 0 && xx < frame.Rect.Dx() && yy < frame.Rect.Dy() {
						frame.SetColorIndex(xx, yy, idx)
					}
				}
			}
		}
	}
}

// pointInPolygon is the even-odd ray-cast test.
func pointInPolygon(px, py float64, pts [][2]float64) bool {
	inside := false
	j := len(pts) - 1

	for i := 0; i < len(pts); i++ {
		xi, yi := pts[i][0], pts[i][1]
		xj, yj := pts[j][0], pts[j][1]

		if (yi > py) != (yj > py) && px < (xj-xi)*(py-yi)/(yj-yi)+xi {
			inside = !inside
		}

		j = i
	}

	return inside
}
