module github.com/SHEYTANx13/SHEYTAN-LA

go 1.26.0

// One formatter everywhere (agent, CI, contributors): GOTOOLCHAIN=auto now
// converges on this exact Go release, whose gofmt is also the one the
// preflight gate runs. Keep "go" as the minimum language version.
toolchain go1.27.5

require (
	github.com/anthonynsimon/bild v0.17.1
	github.com/chromedp/cdproto v0.161.9
	github.com/chromedp/chromedp v0.24.8
	github.com/gorilla/websocket v1.5.3
	github.com/tc-hib/winres v0.3.1
	github.com/wailsapp/wails/v3 v3.1.0
	go.yaml.in/yaml/v3 v3.0.6
	golang.org/x/image v0.49.0
	golang.org/x/net v0.65.0
	golang.org/x/sys v0.51.0
)

require (
	github.com/coder/websocket v1.8.16 // indirect
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/go-json-experiment/json v1.27.2 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/godbus/dbus/v5 v5.2.4 // indirect
	github.com/nfnt/resize v0.0.0-20180221191011-83c6a9932646 // indirect
	github.com/stretchr/testify v1.12.1 // indirect
	golang.org/x/term v0.49.0 // indirect
)
