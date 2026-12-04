// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"strings"
	"testing"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

func TestManifestConformsToV0168WorkbenchContract(t *testing.T) {
	raw, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	var m wire.AddInManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal manifest.json: %v", err)
	}
	if m.ID != "com.oblikovati.elmer" {
		t.Fatalf("manifest.id = %q, want com.oblikovati.elmer", m.ID)
	}
	if m.UITier != types.UITierWorkbench || !m.UITier.Valid() {
		t.Errorf("manifest.uiTier = %q, want %q", m.UITier, types.UITierWorkbench)
	}
	if m.APICompat != "0.168" {
		t.Errorf("manifest.apiCompat = %q, want 0.168", m.APICompat)
	}
	if m.IconSVG != "icon.svg" {
		t.Errorf("manifest.iconSvg = %q, want icon.svg", m.IconSVG)
	}
}

func TestAllIconsAreValidPureSVG11DualTheme(t *testing.T) {
	rootSVG, err := os.ReadFile("../icon.svg")
	if err != nil {
		t.Fatalf("read ../icon.svg: %v", err)
	}
	assertPureDualThemeSVG(t, "icon.svg", string(rootSVG), "0 0 64 64")

	wantViewBox := map[string]string{
		"cmd-elmer-run-32.svg":    "0 0 32 32",
		"cmd-elmer-bc-32.svg":     "0 0 32 32",
		"cmd-elmer-panel-16.svg":  "0 0 16 16",
		"cmd-elmer-tree-16.svg":   "0 0 16 16",
		"cmd-elmer-log-16.svg":    "0 0 16 16",
		"cmd-finish-elmer-32.svg": "0 0 32 32",
	}
	embedded := EmbeddedCommandIcons()
	if len(embedded) != len(wantViewBox) {
		t.Fatalf("EmbeddedCommandIcons count = %d, want %d", len(embedded), len(wantViewBox))
	}
	for name, vb := range wantViewBox {
		svg, ok := embedded[name]
		if !ok {
			t.Fatalf("missing embedded icon %q", name)
		}
		assertPureDualThemeSVG(t, name, svg, vb)
	}
}

func assertPureDualThemeSVG(t *testing.T, name, markup, wantViewBox string) {
	t.Helper()
	forbidden := map[string]bool{
		"style": true, "script": true, "filter": true,
		"linearGradient": true, "radialGradient": true, "image": true, "foreignObject": true,
	}
	dec := xml.NewDecoder(strings.NewReader(markup))
	var sawRoot, sawTitle, sawDesc, sawThemeClass, sawHexPaint bool
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("%s: invalid XML: %v", name, err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if forbidden[se.Name.Local] {
			t.Errorf("%s: forbidden non-Pure-SVG-1.1 element <%s>", name, se.Name.Local)
		}
		switch se.Name.Local {
		case "svg":
			sawRoot = true
			if got := xmlAttr(se, "viewBox"); got != wantViewBox {
				t.Errorf("%s: viewBox = %q, want %q", name, got, wantViewBox)
			}
		case "title":
			sawTitle = true
		case "desc":
			sawDesc = true
		}
		for _, a := range se.Attr {
			if a.Name.Local == "class" && (strings.Contains(a.Value, "f-") || strings.Contains(a.Value, "s-")) {
				sawThemeClass = true
			}
			if (a.Name.Local == "fill" || a.Name.Local == "stroke") && strings.HasPrefix(a.Value, "#") {
				sawHexPaint = true
			}
		}
	}
	if !sawRoot || !sawTitle || !sawDesc || !sawThemeClass || !sawHexPaint {
		t.Errorf("%s: incomplete dual-theme SVG (root=%v title=%v desc=%v class=%v hex=%v)",
			name, sawRoot, sawTitle, sawDesc, sawThemeClass, sawHexPaint)
	}
}

func xmlAttr(se xml.StartElement, key string) string {
	for _, a := range se.Attr {
		if a.Name.Local == key {
			return a.Value
		}
	}
	return ""
}
