package studio

import "embed"

// The complete viewer is embedded at build time: no CDN, no network
// fetch, no runtime download. The three.js files are the verbatim vendored
// release pinned in doc.go (ThreeJSVersion) with its MIT license text.
var (
	//go:embed view/index.html
	viewIndexHTML string

	//go:embed view/studio.js
	viewStudioJS string

	//go:embed view/studio.css
	viewStudioCSS string

	//go:embed assets/three.core.js
	threeCoreJS []byte

	//go:embed assets/three.module.js
	threeModuleJS []byte

	//go:embed assets/OrbitControls.js
	orbitControlsJS []byte

	//go:embed assets
	assetsFS embed.FS
)

// ThreeAssetNames are the vendored three.js files the shell may serve at
// its /vendor/three/ mount (run 2026-11-29 update: the GUI Asset Creator
// previews and exports 3D scenes through the SAME pinned release — ONE
// vendored copy, ONE version pin, ONE license artifact).
var ThreeAssetNames = []string{"three.core.js", "three.module.js", "OrbitControls.js"}

// ThreeAsset returns one vendored three.js file's bytes. The name must be
// a bare file name (no path separators) listed in ThreeAssetNames; the
// typed not-found answer keeps the mount from becoming a path oracle.
func ThreeAsset(name string) ([]byte, bool) {
	for _, known := range ThreeAssetNames {
		if name == known {
			data, err := assetsFS.ReadFile("assets/" + name)
			if err != nil {
				return nil, false
			}

			return data, true
		}
	}

	return nil, false
}
