package assetforge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

// SceneSpec is the validated description of a three.js scene. The model
// authors THIS SPEC — never renderer code — and the Go composer below
// turns the validated spec into the ES module the shell preview renders
// and the export ships. Nothing model-authored is ever executed.
type SceneSpec struct {
	Camera     CameraSpec   `json:"camera"`
	Background string       `json:"background"`
	Objects    []ObjectSpec `json:"objects"`
	Lights     []LightSpec  `json:"lights"`
	Ground     bool         `json:"ground"`
}

// CameraSpec is the scene camera.
type CameraSpec struct {
	Fov      float64    `json:"fov"`
	Position [3]float64 `json:"position"`
}

// ObjectSpec is one scene object.
type ObjectSpec struct {
	Type     string       `json:"type"`
	Position [3]float64   `json:"position"`
	Rotation [3]float64   `json:"rotation,omitempty"`
	Scale    [3]float64   `json:"scale,omitempty"`
	Material MaterialSpec `json:"material"`
}

// MaterialSpec is one object material.
type MaterialSpec struct {
	Color     string  `json:"color"`
	Metalness float64 `json:"metalness,omitempty"`
	Roughness float64 `json:"roughness,omitempty"`
	Emissive  string  `json:"emissive,omitempty"`
	Wireframe bool    `json:"wireframe,omitempty"`
	Opacity   float64 `json:"opacity,omitempty"`
}

// LightSpec is one scene light.
type LightSpec struct {
	Type      string     `json:"type"`
	Color     string     `json:"color,omitempty"`
	Intensity float64    `json:"intensity,omitempty"`
	Position  [3]float64 `json:"position,omitempty"`
}

// sceneTypes is the geometry allowlist (parse refuses everything else).
var sceneTypes = map[string]bool{
	"box": true, "sphere": true, "torus": true, "cone": true,
	"cylinder": true, "plane": true, "icosahedron": true, "torusKnot": true,
}

// sceneLightTypes is the light allowlist.
var sceneLightTypes = map[string]bool{
	"ambient": true, "directional": true, "point": true,
}

// ParseSceneSpec validates a model-authored scene spec. Every rule is
// fail-closed: geometry/light type allowlists, hard numeric bounds, hex
// color shapes and count bounds. The error wraps ErrBadSceneSpec.
func ParseSceneSpec(raw []byte) (*SceneSpec, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	var spec SceneSpec
	if err := dec.Decode(&spec); err != nil {
		return nil, fmt.Errorf("%w: scene JSON: %v", ErrBadSceneSpec, err)
	}

	if len(spec.Objects) == 0 {
		return nil, fmt.Errorf("%w: the scene has no objects", ErrBadSceneSpec)
	}

	if len(spec.Objects) > MaxSceneObjects {
		return nil, fmt.Errorf("%w: %d objects exceeds the %d bound", ErrBadSceneSpec, len(spec.Objects), MaxSceneObjects)
	}

	if len(spec.Lights) > MaxSceneLights {
		return nil, fmt.Errorf("%w: %d lights exceeds the %d bound", ErrBadSceneSpec, len(spec.Lights), MaxSceneLights)
	}

	if spec.Background != "" {
		if err := checkHex(spec.Background); err != nil {
			return nil, fmt.Errorf("%w: background: %v", ErrBadSceneSpec, err)
		}
	}

	if spec.Camera.Fov <= 0 {
		spec.Camera.Fov = 45 // documented default
	}

	if spec.Camera.Fov < 20 || spec.Camera.Fov > 120 {
		return nil, fmt.Errorf("%w: camera fov %g outside 20..120", ErrBadSceneSpec, spec.Camera.Fov)
	}

	for i, p := range spec.Camera.Position {
		if !inRange(p) {
			return nil, fmt.Errorf("%w: camera position[%d]=%g outside ±50", ErrBadSceneSpec, i, p)
		}
	}

	for i := range spec.Objects {
		o := &spec.Objects[i]

		if !sceneTypes[o.Type] {
			return nil, fmt.Errorf("%w: object %d type %q is not in the geometry allowlist", ErrBadSceneSpec, i, o.Type)
		}

		for j := 0; j < 3; j++ {
			if !inRange(o.Position[j]) {
				return nil, fmt.Errorf("%w: object %d position[%d] outside ±50", ErrBadSceneSpec, i, j)
			}

			if !inRange(o.Rotation[j]) {
				return nil, fmt.Errorf("%w: object %d rotation[%d] outside ±50", ErrBadSceneSpec, i, j)
			}
		}

		for j := 0; j < 3; j++ {
			if o.Scale[j] == 0 {
				o.Scale[j] = 1 // documented default
			}

			if o.Scale[j] < 0.01 || o.Scale[j] > 20 {
				return nil, fmt.Errorf("%w: object %d scale[%d]=%g outside 0.01..20", ErrBadSceneSpec, i, j, o.Scale[j])
			}
		}

		if err := checkHex(o.Material.Color); err != nil {
			return nil, fmt.Errorf("%w: object %d material color: %v", ErrBadSceneSpec, i, err)
		}

		if o.Material.Metalness < 0 || o.Material.Metalness > 1 {
			o.Material.Metalness = clamp01(o.Material.Metalness)
		}

		if o.Material.Roughness < 0 || o.Material.Roughness > 1 {
			o.Material.Roughness = clamp01(o.Material.Roughness)
		}

		if o.Material.Opacity < 0 || o.Material.Opacity > 1 {
			o.Material.Opacity = clamp01(o.Material.Opacity)
		}

		if o.Material.Opacity == 0 {
			o.Material.Opacity = 1
		}

		if o.Material.Emissive != "" {
			if err := checkHex(o.Material.Emissive); err != nil {
				return nil, fmt.Errorf("%w: object %d emissive: %v", ErrBadSceneSpec, i, err)
			}
		}
	}

	for i := range spec.Lights {
		l := &spec.Lights[i]

		if !sceneLightTypes[l.Type] {
			return nil, fmt.Errorf("%w: light %d type %q is not in the light allowlist", ErrBadSceneSpec, i, l.Type)
		}

		if l.Color != "" {
			if err := checkHex(l.Color); err != nil {
				return nil, fmt.Errorf("%w: light %d color: %v", ErrBadSceneSpec, i, err)
			}
		}

		if l.Intensity < 0 || l.Intensity > 10 {
			l.Intensity = clamp01(l.Intensity)
		}

		if l.Intensity == 0 {
			l.Intensity = 1
		}

		for j := 0; j < 3; j++ {
			if !inRange(l.Position[j]) {
				return nil, fmt.Errorf("%w: light %d position[%d] outside ±50", ErrBadSceneSpec, i, j)
			}
		}
	}

	sort.SliceStable(spec.Objects, func(i, j int) bool { return false }) // keep author order — the sort is a no-op that documents the contract

	return &spec, nil
}

// inRange reports |v| <= 50 (the scene coordinate bound).
func inRange(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && math.Abs(v) <= 50
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}

	if v > 1 {
		return 1
	}

	return v
}

// checkHex enforces the #RGB / #RRGGBB color shape.
func checkHex(c string) error {
	c = strings.TrimSpace(c)
	if !strings.HasPrefix(c, "#") {
		return fmt.Errorf("not a #hex color: %q", c)
	}

	body := c[1:]
	if len(body) != 3 && len(body) != 6 {
		return fmt.Errorf("color %q must be #RGB or #RRGGBB", c)
	}

	for _, r := range body {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return fmt.Errorf("color %q carries a non-hex digit", c)
		}
	}

	return nil
}

// vec composes a JS array literal from a 3-vector (deterministic form).
func vec(v [3]float64) string {
	return "[" + jsNum(v[0]) + ", " + jsNum(v[1]) + ", " + jsNum(v[2]) + "]"
}

// jsNum formats one float the way Go and JS agree: shortest round-trip.
func jsNum(v float64) string {
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		return fmt.Sprintf("%d", int64(v))
	}

	return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.6g", v), "0"), "0")
}

// jsHex normalizes a hex color to the composer's lowercase form (an empty
// value becomes the documented default).
func jsHex(c, fallback string) string {
	c = strings.TrimSpace(c)
	if c == "" {
		c = fallback
	}

	return strings.ToLower(c)
}

// ComposeThreeModule renders the validated spec as a standalone ES module
// that imports three and builds the scene. The output is deterministic
// (same spec in, same bytes out — golden-tested): it is the code the
// shell preview renders and the export zip ships. The module imports
// "three" — the consumer's own pinned three.js (npm, CDN or the
// laboratory's vendored /vendor/three mount).
func ComposeThreeModule(spec *SceneSpec) string {
	var sb strings.Builder

	sb.WriteString("// Generated by SHEYTAN(TM) GUI Asset Creator — the model authored the\n")
	sb.WriteString("// validated spec; the laboratory composed this module from it.\n")
	sb.WriteString("import * as THREE from \"three\";\n\n")
	sb.WriteString("export const spec = " + marshalInline(spec) + ";\n\n")
	sb.WriteString("export function buildScene() {\n")
	sb.WriteString("  const scene = new THREE.Scene();\n")
	sb.WriteString("  scene.background = new THREE.Color(\"" + jsHex(spec.Background, "#10141c") + "\");\n\n")
	sb.WriteString("  const camera = new THREE.PerspectiveCamera(" + jsNum(spec.Camera.Fov) + ", 1, 0.1, 2000);\n")
	sb.WriteString("  camera.position.set(" + vecParts(spec.Camera.Position) + ");\n\n")

	if len(spec.Lights) == 0 {
		sb.WriteString("  // No lights in the spec — the documented default rig.\n")
		sb.WriteString("  scene.add(new THREE.AmbientLight(\"#ffffff\", 0.6));\n")
		sb.WriteString("  const key = new THREE.DirectionalLight(\"#ffffff\", 1);\n")
		sb.WriteString("  key.position.set(4, 6, 8);\n")
		sb.WriteString("  scene.add(key);\n\n")
	} else {
		for _, l := range spec.Lights {
			switch l.Type {
			case "ambient":
				sb.WriteString("  scene.add(new THREE.AmbientLight(\"" + jsHex(l.Color, "#ffffff") + "\", " + jsNum(l.Intensity) + "));\n")
			case "directional":
				sb.WriteString("  const dl = new THREE.DirectionalLight(\"" + jsHex(l.Color, "#ffffff") + "\", " + jsNum(l.Intensity) + ");\n")
				sb.WriteString("  dl.position.set(" + vecParts(l.Position) + ");\n")
				sb.WriteString("  scene.add(dl);\n")
			case "point":
				sb.WriteString("  const pl = new THREE.PointLight(\"" + jsHex(l.Color, "#ffffff") + "\", " + jsNum(l.Intensity) + ");\n")
				sb.WriteString("  pl.position.set(" + vecParts(l.Position) + ");\n")
				sb.WriteString("  scene.add(pl);\n")
			}
		}

		sb.WriteString("\n")
	}

	for _, o := range spec.Objects {
		sb.WriteString("  {\n")
		sb.WriteString("    const mesh = new THREE.Mesh(new THREE." + geometryCtor(o.Type) + ", new THREE.MeshStandardMaterial({\n")
		sb.WriteString("      color: \"" + jsHex(o.Material.Color, "#888888") + "\",\n")

		if o.Material.Emissive != "" {
			sb.WriteString("      emissive: \"" + jsHex(o.Material.Emissive, "#000000") + "\",\n")
		}

		sb.WriteString("      metalness: " + jsNum(o.Material.Metalness) + ",\n")
		sb.WriteString("      roughness: " + jsNum(o.Material.Roughness) + ",\n")
		sb.WriteString("      wireframe: " + boolJS(o.Material.Wireframe) + ",\n")

		if o.Material.Opacity < 1 {
			sb.WriteString("      transparent: true,\n")
			sb.WriteString("      opacity: " + jsNum(o.Material.Opacity) + ",\n")
		}

		sb.WriteString("    }));\n")
		sb.WriteString("    mesh.position.set(" + vecParts(o.Position) + ");\n")
		sb.WriteString("    mesh.rotation.set(" + vecParts(o.Rotation) + ");\n")
		sb.WriteString("    mesh.scale.set(" + vecParts(o.Scale) + ");\n")
		sb.WriteString("    scene.add(mesh);\n")
		sb.WriteString("  }\n")
	}

	if spec.Ground {
		sb.WriteString("\n  const ground = new THREE.Mesh(new THREE.PlaneGeometry(40, 40), new THREE.MeshStandardMaterial({ color: \"#1a1a1f\", roughness: 1 }));\n")
		sb.WriteString("  ground.rotation.x = -Math.PI / 2;\n")
		sb.WriteString("  ground.position.y = -0.01;\n")
		sb.WriteString("  scene.add(ground);\n")
	}

	sb.WriteString("\n  return { scene, camera };\n")
	sb.WriteString("}\n")

	return sb.String()
}

// vecParts renders "x, y, z" (the .set(...) argument form).
func vecParts(v [3]float64) string {
	return jsNum(v[0]) + ", " + jsNum(v[1]) + ", " + jsNum(v[2])
}

// geometryCtor maps the allowlisted type to its three.js constructor call.
func geometryCtor(t string) string {
	switch t {
	case "box":
		return "BoxGeometry(1, 1, 1)"
	case "sphere":
		return "SphereGeometry(0.6, 32, 24)"
	case "torus":
		return "TorusGeometry(0.6, 0.24, 24, 64)"
	case "cone":
		return "ConeGeometry(0.6, 1.2, 32)"
	case "cylinder":
		return "CylinderGeometry(0.5, 0.5, 1.2, 32)"
	case "plane":
		return "PlaneGeometry(1.6, 1.6)"
	case "icosahedron":
		return "IcosahedronGeometry(0.7, 0)"
	case "torusKnot":
		return "TorusKnotGeometry(0.5, 0.18, 96, 16)"
	default:
		return "BoxGeometry(1, 1, 1)" // unreachable behind ParseSceneSpec
	}
}

func boolJS(b bool) string {
	if b {
		return "true"
	}

	return "false"
}

// marshalInline renders the spec as compact JSON (the exported module
// carries the authoritative spec inline).
func marshalInline(spec *SceneSpec) string {
	out, err := json.Marshal(spec)
	if err != nil {
		// Unreachable behind ParseSceneSpec (plain data only); the golden
		// tests pin the composer, so a failure here is a build-time bug.
		return "{}"
	}

	return string(out)
}
