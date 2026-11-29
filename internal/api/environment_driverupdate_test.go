package api

// 2026-11-29 (run 46245169979): regression coverage for the driver-update
// affordance on the Environment Centre's GPU cards. The mapping must stay
// HONEST: only vendors with a stable official download surface carry a
// URL; anything unmatched (and Apple, whose GPU drivers ship inside macOS
// software updates) carries the guidance note without an invented link.

import (
	"encoding/json"
	"testing"

	"github.com/SHEYTANx13/SHEYTAN-LA/internal/hardware"
)

func TestDriverUpdateForKnownVendors(t *testing.T) {
	cases := []struct {
		name      string
		gpu       hardware.GPU
		wantURL   string
		wantNoURL bool
	}{
		{
			name:    "nvidia by vendor",
			gpu:     hardware.GPU{Vendor: "NVIDIA Corporation", Name: "GeForce RTX 4070"},
			wantURL: "https://www.nvidia.com/en-us/drivers/",
		},
		{
			name:    "nvidia by name only",
			gpu:     hardware.GPU{Vendor: "", Name: "NVIDIA GeForce RTX 3080"},
			wantURL: "https://www.nvidia.com/en-us/drivers/",
		},
		{
			name:    "amd by full vendor string",
			gpu:     hardware.GPU{Vendor: "Advanced Micro Devices, Inc.", Name: "Radeon RX 7800 XT"},
			wantURL: "https://www.amd.com/en/support",
		},
		{
			name:    "amd by radeon name",
			gpu:     hardware.GPU{Vendor: "", Name: "AMD Radeon Graphics"},
			wantURL: "https://www.amd.com/en/support",
		},
		{
			name:    "intel by name",
			gpu:     hardware.GPU{Vendor: "", Name: "Intel(R) Arc(TM) Graphics"},
			wantURL: "https://www.intel.com/content/www/us/en/download-center/home.html",
		},
		{
			name:      "apple carries guidance only",
			gpu:       hardware.GPU{Vendor: "Apple", Name: "Apple M3 Pro"},
			wantNoURL: true,
		},
		{
			name:      "unknown vendor carries guidance only",
			gpu:       hardware.GPU{Vendor: "Acme Graphics", Name: "Acme GPU 9000"},
			wantNoURL: true,
		},
		{
			name:      "empty adapter carries guidance only",
			gpu:       hardware.GPU{},
			wantNoURL: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			du := driverUpdateFor(tc.gpu)
			if du == nil {
				t.Fatalf("driverUpdateFor(%+v) = nil, want a guidance entry", tc.gpu)
			}
			if du.Note == "" {
				t.Fatalf("note is empty — the operator always needs the honest guidance line")
			}
			if tc.wantNoURL && du.URL != "" {
				t.Fatalf("URL = %q, want none for %s", du.URL, tc.name)
			}
			if !tc.wantNoURL && du.URL != tc.wantURL {
				t.Fatalf("URL = %q, want %q", du.URL, tc.wantURL)
			}
		})
	}
}

func TestGPUViewsPassthroughAndEnrichment(t *testing.T) {
	out := gpuViews([]hardware.GPU{
		{Vendor: "NVIDIA Corporation", Name: "GeForce RTX 4070", DriverVer: "566.36", VRAMBytes: 12 << 30},
	})
	if len(out) != 1 {
		t.Fatalf("gpuViews length = %d, want 1", len(out))
	}
	if out[0].DriverVer != "566.36" || out[0].VRAMBytes != 12<<30 {
		t.Fatalf("embedded GPU facts lost: %+v", out[0].GPU)
	}
	if out[0].DriverUpdate == nil || out[0].DriverUpdate.URL == "" {
		t.Fatalf("driverUpdate enrichment missing: %+v", out[0])
	}
	// An empty probe stays an empty list (never nil-padded).
	if got := gpuViews(nil); len(got) != 0 {
		t.Fatalf("gpuViews(nil) length = %d, want 0", len(got))
	}
}

func TestGPUViewJSONKeepsFieldShape(t *testing.T) {
	// The shell renders gpus[].vendor / name / driverVer / vramBytes from
	// the SAME keys as before (the embedded struct must flatten, not nest),
	// plus the new driverUpdate object beside them.
	b, err := json.Marshal(gpuView{
		GPU:          hardware.GPU{Vendor: "NVIDIA Corporation", Name: "GeForce RTX 4070", DriverVer: "566.36", VRAMBytes: 12 << 30},
		DriverUpdate: driverUpdateFor(hardware.GPU{Vendor: "NVIDIA Corporation"}),
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"vendor", "name", "driverVer", "vramBytes", "driverUpdate"} {
		if _, ok := m[key]; !ok {
			t.Fatalf("JSON key %q missing — the shell contract broke: %s", key, b)
		}
	}
	if _, nested := m["GPU"]; nested {
		t.Fatalf("embedded struct nested under \"GPU\" — the payload shape changed: %s", b)
	}
}
