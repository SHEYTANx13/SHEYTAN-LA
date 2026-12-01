//go:build windows && (amd64 || arm64)

package native

import "unsafe"

// filedialog_size_64.go — compile-time layout guard for the raw
// comdlg32 OPENFILENAMEW struct (v1.11.2 picker fix).
//
// GetOpenFileNameW rejects the whole dialog with CDERR_STRUCTSIZE (1)
// when lStructSize does not match sizeof(OPENFILENAMEW) for the target
// ABI — the exact reported "GetOpenFileNameW failed (code 1)" failure.
// The Go struct must therefore stay byte-identical to the Win32 struct
// (152 bytes when pointers are 8 bytes). This assertion turns any future
// layout drift into a BUILD failure instead of a runtime dialog failure
// on every user machine.
//
// On 64-bit Windows (amd64 and arm64 share the pointer size):
//
//	sizeof(OPENFILENAMEW) == 152
var _ [152]byte = [unsafe.Sizeof(openFilename{})]byte{}
