package templates

import (
	"context"
	"encoding/json"
	"html"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestShell_HtmxNeverSettlesCanvasSizeAttributes(t *testing.T) {
	meta := regexp.MustCompile(`<meta name="htmx-config" content=(?:"([^"]*)"|'([^']*)')`).FindStringSubmatch(renderShell(t))
	if meta == nil {
		t.Fatal("el shell no trae htmx-config: htmx asienta style/width/height y deforma el grafico al cambiar de periodo")
	}

	var config struct {
		AttributesToSettle []string `json:"attributesToSettle"`
	}
	if err := json.Unmarshal([]byte(html.UnescapeString(meta[1]+meta[2])), &config); err != nil {
		t.Fatalf("htmx-config no es JSON valido y htmx lo ignora: %v", err)
	}
	if config.AttributesToSettle == nil {
		t.Fatal("htmx-config no define attributesToSettle: queda el default, que incluye style/width/height")
	}
	for _, attr := range []string{"style", "width", "height"} {
		if slices.Contains(config.AttributesToSettle, attr) {
			t.Errorf("htmx asienta %q: se lo borra al canvas despues de que Chart.js lo puso", attr)
		}
	}
}

func renderShell(t *testing.T) string {
	t.Helper()

	var sb strings.Builder
	if err := Shell(TabOverview, RouteOverview).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	return sb.String()
}

func TestShell_DoesNotShipChartJSOnEveryView(t *testing.T) {
	html := renderShell(t)

	if strings.Contains(html, `<script defer src="`+AppPrefix+`/static/chart.umd.min.js`) {
		t.Error("chart.umd.min.js vuelve a cargarse en el shell: son 204 KB que Evolucion paga sin tener ningun grafico")
	}
	if !strings.Contains(html, `data-chart-src=`) {
		t.Error("el shell no publica data-chart-src, asi que app.js no tiene de donde cargar la libreria bajo demanda")
	}
}

func TestShell_DefersEveryScript(t *testing.T) {
	html := renderShell(t)

	for i := 0; ; {
		at := strings.Index(html[i:], "<script")
		if at < 0 {
			break
		}
		at += i
		end := strings.Index(html[at:], ">")
		if end < 0 {
			t.Fatalf("tag <script> sin cerrar:\n%s", html)
		}
		tag := html[at : at+end]
		if !strings.Contains(tag, "defer") {
			t.Errorf("%s bloquea el parseo del HTML", tag)
		}
		i = at + end
	}
}

func TestShell_VersionsEveryLocalAsset(t *testing.T) {
	html := renderShell(t)

	for _, name := range []string{"pico.min.css", "app.css", "htmx.min.js", "app.js", "chart.umd.min.js"} {
		want := AppPrefix + "/static/" + name + "?" + AssetVersionParam + "="
		if !strings.Contains(html, want) {
			t.Errorf("%s no viaja versionado: sin cache-busting el webview se queda con la copia vieja para siempre", name)
		}
	}
	if strings.Contains(html, `"`+AppPrefix+`/static/app.css"`) {
		t.Error("quedo una URL de asset sin el parametro de version")
	}
}
