module github.com/SHEYTANx13/SHEYTAN-LA

go 1.26.0

// One formatter everywhere (agent, CI, contributors): GOTOOLCHAIN=auto now
// converges on this exact Go release, whose gofmt is also the one the
// preflight gate runs. Keep "go" as the minimum language version.
toolchain go1.27.4

require (
	github.com/anthonynsimon/bild v0.17.1
	github.com/chromedp/cdproto v0.160.13
	github.com/chromedp/chromedp v0.24.5
	github.com/gorilla/websocket v1.5.3
	github.com/tc-hib/winres v0.3.1
	golang.org/x/image v0.48.0
	golang.org/x/net v0.63.0
	golang.org/x/sys v0.50.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/coder/websocket v1.8.14 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/kr/text v0.2.0 // indirect
	github.com/niemeyer/pretty v0.0.0-20200227124842-a10e7caefd8e // indirect
	golang.org/x/term v0.48.0 // indirect
	gopkg.in/check.v1 v1.0.0-20200227125254-8fa46927fb4f // indirect
)

require (
	github.com/ebitengine/purego v0.11.3 // indirect
	github.com/go-json-experiment/json v0.0.0-20260623181947-01eb4420fa68 // indirect
	github.com/godbus/dbus/v5 v5.2.4 // indirect
	github.com/nfnt/resize v0.0.0-20180221191011-83c6a9932646 // indirect
	github.com/stretchr/testify v1.12.1 // indirect
	github.com/wailsapp/wails/v3 v3.1.0
)
