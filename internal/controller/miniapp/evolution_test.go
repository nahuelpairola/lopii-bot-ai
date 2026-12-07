package miniapp

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"lopiibot.com/internal/controller/miniapp/templates"
	"lopiibot.com/internal/currency"
	"lopiibot.com/internal/movement"
)

type stubMovementsEvolution struct {
	stubMovementsWithAccounts
	byMonth map[string][]movement.CategorySum
	subs    map[string][]movement.CategorySum
}

func (s stubMovementsEvolution) SumForUser(q movement.MovementQuery, groupBy string) ([]movement.CategorySum, error) {
	if groupBy == movement.GroupBySubcategory && q.Category != nil {
		return s.subs[*q.Category], nil
	}
	if groupBy == movement.GroupByCategory {
		return s.byMonth[q.From.Format("2006-01")], nil
	}
	return nil, nil
}

func d(v int64) decimal.Decimal { return decimal.NewFromInt(v) }

func TestBuildEvolutionRows_SortsByPeriodTotalDesc(t *testing.T) {

	rows := buildEvolutionRows(
		[]string{"Transporte", "Vivienda", "Ocio"},
		map[string][]decimal.Decimal{
			"Transporte": {d(100), d(100)},
			"Vivienda":   {d(400), d(400)},
			"Ocio":       {d(50), d(300)},
		},
		currency.ARS,
	)
	want := []string{"Vivienda", "Ocio", "Transporte"}
	for i, w := range want {
		if rows[i].Label != w {
			t.Errorf("rows[%d] = %q, want %q", i, rows[i].Label, w)
		}
	}
}

func TestBuildEvolutionRows_ShadesAgainstRowAverage(t *testing.T) {
	rows := buildEvolutionRows(
		[]string{"Ocio", "Vivienda", "Salud"},
		map[string][]decimal.Decimal{

			"Ocio": {d(100), d(100), d(100), d(200)},

			"Vivienda": {d(400), d(400), d(400), d(400)},

			"Salud": {d(0), d(30), d(0), d(30)},
		},
		currency.ARS,
	)
	byLabel := map[string]templates.EvolutionRow{}
	for _, r := range rows {
		byLabel[r.Label] = r
	}

	if got := byLabel["Ocio"].Cells[3].Intensity; got != templates.CellHigh {
		t.Errorf("Ocio último mes: Intensity = %q, want %q", got, templates.CellHigh)
	}
	if got := byLabel["Ocio"].Cells[0].Intensity; got != "" {
		t.Errorf("Ocio por debajo de su promedio: Intensity = %q, want vacío", got)
	}
	for i, c := range byLabel["Vivienda"].Cells {
		if c.Intensity != "" {
			t.Errorf("Vivienda es plana, celda %d no debe sombrearse (got %q)", i, c.Intensity)
		}
	}
	for i, c := range byLabel["Salud"].Cells {
		if c.Intensity != "" {
			t.Errorf("Salud está en su promedio, celda %d no debe sombrearse (got %q)", i, c.Intensity)
		}
	}
	if byLabel["Salud"].Cells[0].Value != "·" {
		t.Errorf("un mes sin movimiento se renderiza como punto, got %q", byLabel["Salud"].Cells[0].Value)
	}
}

func TestBuildEvolutionRows_SingleMonthWithDataIsNeverShaded(t *testing.T) {

	rows := buildEvolutionRows([]string{"Viajes"}, map[string][]decimal.Decimal{
		"Viajes": {d(0), d(0), d(900000)},
	}, currency.ARS)
	for i, c := range rows[0].Cells {
		if c.Intensity != "" {
			t.Errorf("celda %d no debe sombrearse: %q", i, c.Intensity)
		}
	}
}

func TestHandleEvolution_RendersTableFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	current := templates.CurrentMonth(nowInART()).Format("2006-01")
	movements := stubMovementsEvolution{byMonth: map[string][]movement.CategorySum{
		current: {{Label: "Alimentación", Total: d(1500)}},
	}}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/evolution?p=6m"))

	body := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, body)
	}
	if !bodyContains(body, "<table") {
		t.Fatal("la matriz mantiene su <table> semántico")
	}
	if !bodyContains(body, "Alimentación") {
		t.Fatal("las filas son categorías, no subcategorías")
	}
}

func TestHandleEvolution_ExpandShowsSubcategories(t *testing.T) {
	gin.SetMode(gin.TestMode)
	current := templates.CurrentMonth(nowInART()).Format("2006-01")
	movements := stubMovementsEvolution{
		byMonth: map[string][]movement.CategorySum{
			current: {{Label: "Alimentación", Total: d(1500)}},
		},
		subs: map[string][]movement.CategorySum{
			"Alimentación": {{Label: "Supermercado", Total: d(1200)}},
		},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/evolution?p=6m&expand=Alimentaci%C3%B3n"))

	if !bodyContains(w.Body.String(), "Supermercado") {
		t.Fatal("expandir una categoría debe mostrar sus subcategorías")
	}
}

func TestHandleEvolution_AppStateKeepsTheSinglePeriodScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	current := templates.CurrentMonth(nowInART()).Format("2006-01")
	movements := stubMovementsEvolution{byMonth: map[string][]movement.CategorySum{
		current: {{Label: "Alimentación", Total: d(1500)}},
	}}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/evolution?p=month&pt=6m"))

	body := w.Body.String()
	if !appStateHas(body, "pt", "6m") {
		t.Error("Evolución debe publicar su propio preset en #app-state")
	}
	if !appStateHas(body, "p", "month") {
		t.Error("Evolución pisó el preset de las vistas de un período: ése es el bug")
	}
}

type stubMovementsRecordingWindows struct {
	stubMovementsWithAccounts
	windows *[]string
}

func (s stubMovementsRecordingWindows) SumForUser(q movement.MovementQuery, groupBy string) ([]movement.CategorySum, error) {
	*s.windows = append(*s.windows, q.From.Format("2006-01-02")+"/"+q.To.Format("2006-01-02"))
	return nil, nil
}

func TestHandleEvolution_CalendarYearReadsJanuaryToDecember(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var windows []string
	c := NewController(stubMovementsRecordingWindows{windows: &windows}, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	router.ServeHTTP(httptest.NewRecorder(), authedHTMXRequest(t, "/app/evolution?pt=year&m=2025-07"))

	const monthsInYear = 12
	if len(windows) != monthsInYear {
		t.Fatalf("ventanas = %v, want 12", windows)
	}
	if windows[0] != "2025-01-01/2025-01-31" || windows[monthsInYear-1] != "2025-12-01/2025-12-31" {
		t.Errorf("ventanas = %v, want enero a diciembre de 2025", windows)
	}
}

func TestHandleEvolution_OpenCategorySurvivesEveryHeaderLink(t *testing.T) {
	gin.SetMode(gin.TestMode)
	movements := stubMovementsEvolution{byMonth: map[string][]movement.CategorySum{
		"2025-07": {{Label: "Deudas / préstamos", Total: d(1500)}},
	}}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	const expand = "&amp;expand=Deudas+%2F+pr%C3%A9stamos"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/evolution?pt=year&m=2025-07&expand=Deudas+%2F+pr%C3%A9stamos"))
	body := w.Body.String()

	for name, link := range map[string]string{
		"flecha anterior":  "c=ARS&amp;m=2024-12&amp;p=month&amp;pt=year",
		"flecha siguiente": "c=ARS&amp;m=" + nextYearAnchor() + "&amp;p=month&amp;pt=year",
		"preset":           "c=ARS&amp;m=2025-07&amp;p=month&amp;pt=12m",
		"moneda":           "c=USD&amp;m=2025-07&amp;p=month&amp;pt=year",
	} {
		if !bodyContains(body, `href="/app/evolution?`+link+expand+`"`) {
			t.Errorf("%s cierra la categoría abierta", name)
		}
	}
	if !bodyContains(body, `class="row-link" href="/app/evolution?c=ARS&amp;m=2025-07&amp;p=month&amp;pt=year"`) {
		t.Error("tocar la fila abierta tiene que cerrarla")
	}
}

func nextYearAnchor() string {
	current := templates.CurrentMonth(nowInART())
	if current.Year() == 2026 {
		return current.Format("2006-01")
	}
	return "2026-12"
}
