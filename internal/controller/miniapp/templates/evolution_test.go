package templates

import (
	"context"
	"strings"
	"testing"

	"lopiibot.com/internal/currency"
)

func TestEvolution_ExplainsBothShadingsAboveTheTable(t *testing.T) {
	data := EvolutionData{
		Period: Period{Currency: currency.ARS},
		Months: []string{"2026-07", "2026-08"},
		Rows: []EvolutionRow{{
			Label: "Alimentación",
			Cells: []EvolutionCell{{Value: "60"}, {Value: "20", Intensity: CellHigh}},
		}},
		Totals: []EvolutionCell{{Value: "60"}, {Value: "20"}},
	}

	var sb strings.Builder
	if err := Evolution(data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	html := sb.String()

	legend := strings.Index(html, "legend-swatch")
	table := strings.Index(html, "<table")
	if legend < 0 {
		t.Fatalf("no hay leyenda con muestras de color:\n%s", html)
	}
	if legend > table {
		t.Errorf("la leyenda sigue abajo de la tabla:\n%s", html)
	}
	for _, class := range []string{CellMild, CellHigh} {
		if !strings.Contains(html, "legend-swatch "+class) {
			t.Errorf("la leyenda no muestra el paso %q, y el sombreado tiene dos:\n%s", class, html)
		}
	}
	if !strings.Contains(html, "en miles de $") {
		t.Errorf("la escala se perdio al salir del titulo:\n%s", html)
	}
	if strings.Contains(html, "Gasto por categoría ·") {
		t.Errorf("el titulo se quedo con la escala adentro:\n%s", html)
	}
}

func TestEvolution_DropsTheScaleSegmentForUSD(t *testing.T) {
	data := EvolutionData{
		Period: Period{Currency: currency.USD},
		Months: []string{"2026-08"},
		Rows:   []EvolutionRow{{Label: "Ocio", Cells: []EvolutionCell{{Value: "20"}}}},
		Totals: []EvolutionCell{{Value: "20"}},
	}

	var sb strings.Builder
	if err := Evolution(data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	if html := sb.String(); strings.Contains(html, "en miles de") {
		t.Errorf("USD no se escala y la leyenda igual lo dice:\n%s", html)
	}
}

func TestEvolution_OneMonthHasNoShadingToExplain(t *testing.T) {
	data := EvolutionData{
		Period: Period{Currency: currency.ARS, Months: 1},
		Months: []string{"2027-01"},
		Rows:   []EvolutionRow{{Label: "Ocio", Cells: []EvolutionCell{{Value: "20"}}}},
		Totals: []EvolutionCell{{Value: "20"}},
	}

	var sb strings.Builder
	if err := Evolution(data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	html := sb.String()
	if strings.Contains(html, "legend-swatch") {
		t.Error("con un solo mes nada se sombrea, y la leyenda explica un color que no está")
	}
	if !strings.Contains(html, "en miles de $") || !strings.Contains(html, "Tocá una categoría") {
		t.Errorf("la escala y la ayuda siguen valiendo con un mes:\n%s", html)
	}
}
