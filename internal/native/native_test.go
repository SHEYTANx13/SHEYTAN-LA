package native

import (
	"strings"
	"testing"
)

// TestCommDlgErrorText pins the human-readable cause for the codes the
// picker can actually surface (v1.11.2). The reported defect shipped as
// "GetOpenFileNameW failed (code 1)" — code 1 is CDERR_STRUCTSIZE, and
// the message must now say so.
func TestCommDlgErrorText(t *testing.T) {
	cases := []struct {
		code uintptr
		want string
	}{
		{0x0001, "struct size mismatch"},
		{0x0002, "initialization failure"},
		{0x3003, "path buffer is too small"},
		{0x1234, "common-dialog error"},
	}

	for _, c := range cases {
		got := CommDlgErrorText(c.code)
		if got == "" {
			t.Fatalf("CommDlgErrorText(0x%X) returned an empty cause", c.code)
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("CommDlgErrorText(0x%X) = %q, want it to contain %q", c.code, got, c.want)
		}
	}
}

// TestParseMultiSelBufRegression covers the decode path the picker uses
// after a successful selection: single-select full path, multi-select
// dir-joined paths, and all-NUL cancel padding.
func TestParseMultiSelBufRegression(t *testing.T) {
	enc := func(parts ...string) []uint16 {
		var buf []uint16
		for _, p := range parts {
			for _, r := range p {
				buf = append(buf, uint16(r))
			}
			buf = append(buf, 0)
		}
		buf = append(buf, 0)
		return buf
	}

	single := ParseMultiSelBuf(enc(`D:\models\gemma.gguf`))
	if len(single) != 1 || single[0] != `D:\models\gemma.gguf` {
		t.Errorf("single select decode = %v, want one full path", single)
	}

	multi := ParseMultiSelBuf(enc(`D:\models`, `a.gguf`, `b.gguf`))
	if len(multi) != 2 || multi[0] != `D:\models\a.gguf` || multi[1] != `D:\models\b.gguf` {
		t.Errorf("multi select decode = %v, want dir-joined paths", multi)
	}

	if got := ParseMultiSelBuf(make([]uint16, 16)); got != nil {
		t.Errorf("all-NUL buffer decode = %v, want nil (cancel)", got)
	}
}
