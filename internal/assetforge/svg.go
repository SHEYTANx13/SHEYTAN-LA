package assetforge

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

// ReviewSVG is the fail-closed safety review every SVG payload must pass
// before it is stored, previewed or exported. The review REJECTS instead
// of rewriting — a silent "sanitized" rewrite could change what the
// operator believes they are shipping.
//
// Refused classes:
//
//   - script elements and unknown foreign content that can host code;
//   - event-handler attributes (on*);
//   - external references: href/xlink:href/src that do not resolve inside
//     the document (#fragment or a bare relative path is allowed; absolute
//     URLs, protocol-relative URLs and javascript:/data: targets are not);
//   - javascript: anywhere in an attribute value.
//
// The document must also be one well-formed XML document rooted at <svg>.
func ReviewSVG(raw []byte) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return fmt.Errorf("%w: empty document", ErrUnsafeSVG)
	}

	if len(raw) > MaxFileBytes {
		return fmt.Errorf("%w: document exceeds the size bound", ErrUnsafeSVG)
	}

	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = true

	depth := 0
	sawSVGRoot := false
	rootClosed := false
	inStyle := false

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}

		if err != nil {
			return fmt.Errorf("%w: not well-formed XML: %v", ErrUnsafeSVG, err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local

			if depth == 0 {
				if sawSVGRoot {
					return fmt.Errorf("%w: content after the closed <svg> root is refused", ErrUnsafeSVG)
				}

				if name != "svg" {
					return fmt.Errorf("%w: root element is %q, want svg", ErrUnsafeSVG, name)
				}

				sawSVGRoot = true
			}

			switch strings.ToLower(name) {
			case "script", "foreignobject", "iframe", "embed", "object", "audio", "video", "animate", "set":
				return fmt.Errorf("%w: <%s> elements are refused", ErrUnsafeSVG, name)
			}

			for _, attr := range t.Attr {
				aname := strings.ToLower(attr.Name.Local)

				if strings.HasPrefix(aname, "on") {
					return fmt.Errorf("%w: event-handler attribute %q is refused", ErrUnsafeSVG, attr.Name.Local)
				}

				val := strings.ToLower(strings.TrimSpace(attr.Value))

				switch aname {
				case "href", "xlink:href", "src", "style", "from", "to", "values":
					if attr.Name.Local == "style" || strings.EqualFold(attr.Name.Local, "style") {
						if strings.Contains(val, "javascript:") || strings.Contains(val, "url(http") || strings.Contains(val, "url(//") {
							return fmt.Errorf("%w: style attribute carries a refused target", ErrUnsafeSVG)
						}

						continue
					}

					if err := reviewRefTarget(val); err != nil {
						return err
					}
				}

				if strings.Contains(val, "javascript:") {
					return fmt.Errorf("%w: attribute %q carries a javascript: target", ErrUnsafeSVG, attr.Name.Local)
				}
			}

			if strings.EqualFold(name, "style") {
				inStyle = true
			}

			depth++
		case xml.CharData:
			if inStyle {
				lowerText := strings.ToLower(string(t))
				for _, banned := range []string{"url(http", "url(//", "@import", "javascript:"} {
					if strings.Contains(lowerText, banned) {
						return fmt.Errorf("%w: <style> content carries a refused target (%s)", ErrUnsafeSVG, banned)
					}
				}
			}
		case xml.EndElement:
			if strings.EqualFold(t.Name.Local, "style") {
				inStyle = false
			}

			depth--
			if depth == 0 && sawSVGRoot {
				rootClosed = true
			}

			if depth < 0 {
				return fmt.Errorf("%w: unbalanced document", ErrUnsafeSVG)
			}
		case xml.ProcInst:
			// <?xml ...?> is fine; anything else stays suspicious but the
			// decoder only surfaces PIs verbatim — refuse non-xml ones.
			if !strings.EqualFold(t.Target, "xml") {
				return fmt.Errorf("%w: processing instruction %q is refused", ErrUnsafeSVG, t.Target)
			}
		}
	}

	if !sawSVGRoot || !rootClosed || depth != 0 {
		return fmt.Errorf("%w: the document is not one complete <svg> root", ErrUnsafeSVG)
	}

	return nil
}

// reviewRefTarget refuses reference targets that leave the document.
func reviewRefTarget(val string) error {
	switch {
	case val == "", val == "#":
		return nil
	case strings.HasPrefix(val, "#"):
		return nil // in-document fragment
	}

	lower := strings.ToLower(val)

	for _, banned := range []string{"http://", "https://", "javascript:", "data:", "//", "file:"} {
		if strings.HasPrefix(lower, banned) {
			return fmt.Errorf("%w: reference target %q leaves the document", ErrUnsafeSVG, val)
		}
	}

	if strings.Contains(lower, "javascript:") || strings.Contains(lower, "data:") {
		return fmt.Errorf("%w: reference target %q carries a refused scheme", ErrUnsafeSVG, val)
	}

	// A bare relative reference to another file is allowed ONLY for
	// multi-file results (ui-kit / web-component); for standalone SVG
	// results the path rules in parse.go keep every file inside the
	// bundle, so the reference stays intra-bundle and the zip stays
	// self-contained.
	return nil
}
