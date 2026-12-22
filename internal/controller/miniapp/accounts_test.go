package miniapp

import (
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"lopiibot.com/internal/account"
	"lopiibot.com/internal/constants"
	"lopiibot.com/internal/controller/miniapp/templates"
	"lopiibot.com/internal/currency"
	"lopiibot.com/internal/movement"
	"lopiibot.com/internal/subcategory"
)

type stubMovementsWithAccounts struct {
	stubMovements
	balances map[uint64]decimal.Decimal
	deltas   map[uint64][]movement.MonthlyDelta

	movements  []movement.Movement
	lastOffset *int
}

func (s stubMovementsWithAccounts) ListForAccount(accountID uint64, from, to time.Time, limit, offset int) ([]movement.Movement, error) {
	if s.lastOffset != nil {
		*s.lastOffset = offset
	}
	return s.movements, nil
}

func (s stubMovementsWithAccounts) SumAmountForAccount(accountID uint64) (decimal.Decimal, error) {
	return s.balances[accountID], nil
}

func (s stubMovementsWithAccounts) MonthlyDeltasForAccount(accountID uint64) ([]movement.MonthlyDelta, error) {
	return s.deltas[accountID], nil
}

type stubAccountsWithData struct{}

func (stubAccountsWithData) FindByUserID(userID uint64) ([]account.Account, error) {
	acct := account.Account{Name: "Efectivo", Currency: currency.ARS}
	acct.ID = 1
	return []account.Account{acct}, nil
}

type stubAccountsTwoCurrencies struct{}

func (stubAccountsTwoCurrencies) FindByUserID(userID uint64) ([]account.Account, error) {
	ars := account.Account{Name: "Efectivo", Currency: currency.ARS}
	ars.ID = 1
	usd := account.Account{Name: "Dólares", Currency: currency.USD}
	usd.ID = 2
	return []account.Account{ars, usd}, nil
}

func TestHandleAccounts_NeverMixesCurrencies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{1: decimal.NewFromInt(50000), 2: decimal.NewFromInt(500)},
		deltas: map[uint64][]movement.MonthlyDelta{
			1: {{Month: "2026-07", Delta: decimal.NewFromInt(50000)}},
			2: {{Month: "2026-07", Delta: decimal.NewFromInt(500)}},
		},
	}
	c := NewController(movements, stubAccountsTwoCurrencies{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?c=ARS"))
	body := w.Body.String()

	if !bodyContains(body, "Efectivo") {
		t.Fatal("la cuenta en ARS debe estar")
	}
	if bodyContains(body, "Dólares") {
		t.Fatal("una cuenta en USD no puede compartir eje con una en ARS")
	}
}

func TestHandleAccounts_RendersBalances(t *testing.T) {
	gin.SetMode(gin.TestMode)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{1: decimal.NewFromInt(50000)},
		deltas: map[uint64][]movement.MonthlyDelta{
			1: {{Month: "2026-06", Delta: decimal.NewFromInt(30000)}, {Month: "2026-07", Delta: decimal.NewFromInt(20000)}},
		},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts"))

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if !bodyContains(w.Body.String(), "$50.000") {
		t.Fatal("expected the account balance to render, AR-formatted")
	}
}

func TestHandleAccountLeaf_ReconcilesBalance(t *testing.T) {
	gin.SetMode(gin.TestMode)
	desc := "Compra de dólares"
	accountID := uint64(1)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{1: decimal.NewFromInt(50000)},
		deltas: map[uint64][]movement.MonthlyDelta{

			1: {{Month: "2026-07", Delta: decimal.NewFromInt(80000)}, {Month: "2026-08", Delta: decimal.NewFromInt(-30000)}},
		},

		movements: []movement.Movement{{
			AccountID: &accountID, Date: time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC),
			Type: movement.Transfer, Amount: decimal.NewFromInt(-10000), Currency: currency.ARS,
			Description: &desc,
		}},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=month&m=2026-08&c=ARS&account=1"))
	body := w.Body.String()

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, body)
	}
	if !bodyContains(body, "$80.000") {
		t.Errorf("el saldo de apertura es lo acumulado ANTES de la ventana:\n%s", body)
	}
	if !bodyContains(body, "$50.000") {
		t.Errorf("el cierre es apertura + el acumulado del período (80.000-30.000), nunca la suma de las filas visibles:\n%s", body)
	}
	if bodyContains(body, "$70.000") {
		t.Error("el cierre se calculó sumando las filas listadas: con el tope de filas eso da mal")
	}
	if !bodyContains(body, "Compra de dólares") {
		t.Errorf("una compra de USD tiene que aparecer, es lo que apply escondía:\n%s", body)
	}
}

func TestHandleAccountLeaf_RejectsAnotherUsersAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{},
		deltas:   map[uint64][]movement.MonthlyDelta{},
	}

	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?account=99"))

	if w.Code != 404 {
		t.Fatalf("una cuenta que no es del usuario tiene que dar 404, dio %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleAccountLeaf_LabelsUnclassified(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accountID := uint64(1)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{1: decimal.Zero},
		deltas:   map[uint64][]movement.MonthlyDelta{1: {}},
		movements: []movement.Movement{{
			AccountID: &accountID, Date: time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC),
			Type: movement.Expense, Amount: decimal.NewFromInt(-1500), Currency: currency.ARS,
			Subcategory: &subcategory.Subcategory{Category: constants.PendingReview, Subcategory: "algo"},
		}},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=month&m=2026-08&c=ARS&account=1"))
	body := w.Body.String()

	if !bodyContains(body, "Sin clasificar") {
		t.Errorf("un movimiento sin clasificar mueve el saldo: hay que mostrarlo como tal:\n%s", body)
	}
	if bodyContains(body, constants.PendingReview) {
		t.Errorf("PENDING_REVIEW es jerga interna, no puede llegar a la pantalla:\n%s", body)
	}
}

func TestHandleAccountLeaf_SurvivesNilSubcategory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accountID := uint64(1)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{1: decimal.Zero},
		deltas:   map[uint64][]movement.MonthlyDelta{1: {}},
		movements: []movement.Movement{{
			AccountID: &accountID, Date: time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC),
			Type: movement.Expense, Amount: decimal.NewFromInt(-1500), Currency: currency.ARS,
		}},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=month&m=2026-08&c=ARS&account=1"))

	if w.Code != 200 {
		t.Fatalf("una fila sin descripción ni subcategoría no puede tumbar la vista, dio %d", w.Code)
	}
	if !bodyContains(w.Body.String(), templates.RowFallbackTitle) {
		t.Error("esa fila tiene que rendir con el título genérico")
	}
}

func TestTaxonomyNote(t *testing.T) {
	cases := []struct {
		name        string
		category    string
		subcategory string
		title       string
		want        string
	}{
		{"el par completo", "Alimentación", "Supermercado", "Coto", "Alimentación › Supermercado"},
		{"sin clasificar gana sobre todo lo demás", constants.PendingReview, "algo", "Coto", msgUnclassified},
		{"no repite la subcategoría cuando ya es el título", "Alimentación", "Supermercado", "Supermercado", "Alimentación"},
		{"sin subcategoría queda la categoría", "Alimentación", "", "Coto", "Alimentación"},
		{"sin taxonomía no inventa nada", "", "", "Coto", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := taxonomyNote(c.category, c.subcategory, c.title); got != c.want {
				t.Errorf("taxonomyNote = %q, want %q", got, c.want)
			}
		})
	}
}

func leafKeepsDrill(body, drill string) bool {
	return bodyContains(strings.ReplaceAll(body, "&amp;", "&"), "p=6m&pt=6m"+drill)
}

func TestHandleAccountLeaf_PeriodChipsKeepTheAccount(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accountID := uint64(1)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{1: decimal.NewFromInt(50000)},
		deltas:   map[uint64][]movement.MonthlyDelta{1: {{Month: "2026-07", Delta: decimal.NewFromInt(50000)}}},
		movements: []movement.Movement{{
			AccountID: &accountID, Date: time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC),
			Type: movement.Expense, Amount: decimal.NewFromInt(-1000), Currency: currency.ARS,
		}},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?account=1&p=month&m=2026-07"))

	if !leafKeepsDrill(w.Body.String(), "&account=1") {
		t.Error("cambiar el rango dentro de la hoja pierde account=1 y vuelve al índice")
	}
}

func TestHandleAccountLeaf_HidesTheCurrencyChips(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accountID := uint64(1)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{1: decimal.NewFromInt(50000)},
		deltas:   map[uint64][]movement.MonthlyDelta{1: {{Month: "2026-07", Delta: decimal.NewFromInt(50000)}}},
		movements: []movement.Movement{{
			AccountID: &accountID, Date: time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC),
			Type: movement.Expense, Amount: decimal.NewFromInt(-1000), Currency: currency.ARS,
		}},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?account=1&p=month&m=2026-07"))

	if bodyContains(strings.ReplaceAll(w.Body.String(), "&amp;", "&"), "c=USD") {
		t.Error("la hoja de una cuenta no debe ofrecer cambiar de moneda")
	}
}

func TestHandleAccounts_SharesThePeriodOfOverview(t *testing.T) {
	gin.SetMode(gin.TestMode)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{1: decimal.NewFromInt(50000)},
		deltas: map[uint64][]movement.MonthlyDelta{
			1: {{Month: "2026-06", Delta: decimal.NewFromInt(30000)}, {Month: "2026-07", Delta: decimal.NewFromInt(20000)}},
		},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=month&pt=year"))
	body := w.Body.String()

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, body)
	}
	if !appStateHas(body, "p", "month") {
		t.Error("Cuentas debe leer el slot de un período, no el de tendencia")
	}
	if !bodyContains(body, "$50.000") {
		t.Error("las tarjetas son saldo de hoy: no dependen del período")
	}
	if bodyContains(body, "cuentas-trend") {
		t.Error("con ventana de un mes el gráfico es un punto suelto: no se dibuja")
	}

	w = httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=6m"))
	if !bodyContains(w.Body.String(), "cuentas-trend") {
		t.Error("con 6M el gráfico de tendencia tiene que estar")
	}
}

type stubAccountsTwoARS struct{}

func (stubAccountsTwoARS) FindByUserID(userID uint64) ([]account.Account, error) {
	efectivo := account.Account{Name: "Efectivo", Currency: currency.ARS}
	efectivo.ID = 1
	banco := account.Account{Name: "Banco", Currency: currency.ARS}
	banco.ID = 2
	return []account.Account{efectivo, banco}, nil
}

func TestHandleAccounts_TotalsTheBalancesItShows(t *testing.T) {
	gin.SetMode(gin.TestMode)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{
			1: decimal.NewFromInt(50000),
			2: decimal.NewFromInt(25500),
		},
	}
	c := NewController(movements, stubAccountsTwoARS{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts"))

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !bodyContains(body, "$75.500") {
		t.Errorf("falta el total $75.500 (50.000 + 25.500), que es lo que hace que la pantalla cierre:\n%s", body)
	}
}

func TestHandleAccountLeaf_ForwardsOffsetToRepository(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accountID := uint64(1)
	var gotOffset int
	movements := stubMovementsWithAccounts{
		balances:   map[uint64]decimal.Decimal{1: decimal.Zero},
		deltas:     map[uint64][]movement.MonthlyDelta{1: {}},
		lastOffset: &gotOffset,
		movements: []movement.Movement{{
			AccountID: &accountID, Date: time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC),
			Type: movement.Expense, Amount: decimal.NewFromInt(-1500), Currency: currency.ARS,
		}},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=month&m=2026-08&c=ARS&account=1&offset=50"))

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if gotOffset != 50 {
		t.Errorf("offset = %d, want 50", gotOffset)
	}
}

func TestHandleAccountLeaf_OffsetRequestRendersOnlyFragment(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accountID := uint64(1)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{1: decimal.Zero},
		deltas:   map[uint64][]movement.MonthlyDelta{1: {}},
		movements: []movement.Movement{{
			AccountID: &accountID, Date: time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC),
			Type: movement.Expense, Amount: decimal.NewFromInt(-1500), Currency: currency.ARS,
		}},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=month&m=2026-08&c=ARS&account=1&offset=50"))
	body := w.Body.String()

	if strings.Contains(body, "<h1>") {
		t.Errorf("un pedido de más filas no debe repetir el encabezado de la hoja:\n%s", body)
	}
	if strings.Contains(body, "Volver a Cuentas") {
		t.Errorf("un pedido de más filas no debe repetir el link de volver:\n%s", body)
	}
}

func TestHandleAccountLeaf_MarksMoreWhenPageIsFull(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accountID := uint64(1)
	full := make([]movement.Movement, movementLeafLimit)
	for i := range full {
		full[i] = movement.Movement{
			AccountID: &accountID, Date: time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC),
			Type: movement.Expense, Amount: decimal.NewFromInt(-100), Currency: currency.ARS,
		}
	}
	movements := stubMovementsWithAccounts{
		balances:  map[uint64]decimal.Decimal{1: decimal.Zero},
		deltas:    map[uint64][]movement.MonthlyDelta{1: {}},
		movements: full,
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=month&m=2026-08&c=ARS&account=1"))
	body := w.Body.String()

	if !strings.Contains(body, "offset="+strconv.Itoa(movementLeafLimit)) {
		t.Errorf("con la página llena el sentinel tiene que apuntar al offset siguiente:\n%s", body)
	}
}

func TestHandleAccountLeaf_DayCutByThePageMovesWholeToTheNextOne(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accountID := uint64(1)
	full := make([]movement.Movement, 50)
	for i := range full {
		day := 10
		if i >= 48 {
			day = 9
		}
		full[i] = movement.Movement{
			AccountID: &accountID, Date: time.Date(2026, 10, day, 0, 0, 0, 0, time.UTC),
			Type: movement.Expense, Amount: decimal.NewFromInt(-100), Currency: currency.ARS,
		}
	}
	movements := stubMovementsWithAccounts{
		balances:  map[uint64]decimal.Decimal{1: decimal.Zero},
		deltas:    map[uint64][]movement.MonthlyDelta{1: {}},
		movements: full,
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=month&m=2026-10&c=ARS&account=1"))
	body := w.Body.String()

	if got := strings.Count(body, `class="mov-row"`); got != 48 {
		t.Errorf("filas = %d, want 48: las 2 del 9 oct van enteras en la página siguiente", got)
	}
	if strings.Contains(body, "9 oct") {
		t.Error("el 9 oct quedó cortado por la página: no tiene que aparecer todavía")
	}
	if !strings.Contains(body, `offset=48"`) {
		t.Error("el sentinel tiene que seguir en offset=48, la primera fila no mostrada")
	}
}

func TestHandleAccountLeaf_NoMoreWhenPageIsShort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accountID := uint64(1)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{1: decimal.Zero},
		deltas:   map[uint64][]movement.MonthlyDelta{1: {}},
		movements: []movement.Movement{{
			AccountID: &accountID, Date: time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC),
			Type: movement.Expense, Amount: decimal.NewFromInt(-1500), Currency: currency.ARS,
		}},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=month&m=2026-08&c=ARS&account=1"))
	body := w.Body.String()

	if strings.Contains(body, `id="mov-more"`) {
		t.Errorf("con una sola fila no puede haber más para cargar:\n%s", body)
	}
}

func TestClosingBalances_MonthWithoutMovementsKeepsPreviousBalance(t *testing.T) {
	deltas := []movement.MonthlyDelta{
		{Month: "2026-08", Delta: decimal.NewFromInt(24000000)},
		{Month: "2026-09", Delta: decimal.NewFromInt(1700000)},
		{Month: "2026-11", Delta: decimal.NewFromInt(-733480)},
	}
	got := closingBalances(deltas, []string{"2026-07", "2026-08", "2026-09", "2026-10", "2026-11"})
	want := []float64{0, 24000000, 25700000, 25700000, 24966520}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestHandleAccounts_TrendMonthsAreChronologicalWhenFirstAccountSkipsOne(t *testing.T) {
	gin.SetMode(gin.TestMode)
	movements := stubMovementsWithAccounts{
		balances: map[uint64]decimal.Decimal{1: decimal.NewFromInt(300), 2: decimal.NewFromInt(500)},
		deltas: map[uint64][]movement.MonthlyDelta{
			1: {{Month: "2026-07", Delta: decimal.NewFromInt(100)}, {Month: "2026-09", Delta: decimal.NewFromInt(200)}},
			2: {{Month: "2026-07", Delta: decimal.NewFromInt(100)}, {Month: "2026-08", Delta: decimal.NewFromInt(400)}},
		},
	}
	c := NewController(movements, stubAccountsTwoARS{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=3m&m=2026-09&c=ARS"))

	if !bodyContains(w.Body.String(), `"labels":["2026-07","2026-08","2026-09"]`) {
		t.Fatalf("expected chronological trend labels, got: %s", w.Body.String())
	}
}

func TestHandleAccounts_TrendFollowsThePeriodAndCarriesEarlierHistory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	movements := stubMovementsWithAccounts{
		deltas: map[uint64][]movement.MonthlyDelta{
			1: {
				{Month: "2024-11", Delta: decimal.NewFromInt(100)},
				{Month: "2025-02", Delta: decimal.NewFromInt(50)},
				{Month: "2026-05", Delta: decimal.NewFromInt(900)},
			},
		},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=3m&m=2025-03&c=ARS"))
	body := w.Body.String()

	if !bodyContains(body, `"labels":["2025-01","2025-02","2025-03"]`) {
		t.Errorf("el gráfico ignora las flechas:\n%s", body)
	}
	if !bodyContains(body, `"data":[100,150,150]`) {
		t.Errorf("enero arranca con lo acumulado antes de la ventana:\n%s", body)
	}
}

func TestHandleAccountLeaf_CalendarYearClosesInDecemberNotAtTheAnchor(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accountID := uint64(1)
	movements := stubMovementsWithAccounts{
		movements: []movement.Movement{{
			AccountID: &accountID, Date: time.Date(2025, 10, 10, 0, 0, 0, 0, time.UTC),
			Type: movement.Expense, Amount: decimal.NewFromInt(-30000), Currency: currency.ARS,
		}},
		deltas: map[uint64][]movement.MonthlyDelta{
			1: {{Month: "2025-03", Delta: decimal.NewFromInt(80000)}, {Month: "2025-10", Delta: decimal.NewFromInt(-30000)}},
		},
	}
	c := NewController(movements, stubAccountsWithData{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?p=year&m=2025-07&c=ARS&account=1"))
	body := w.Body.String()

	if !bodyContains(body, "Saldo al 31/12") || !bodyContains(body, "$50.000") {
		t.Errorf("el cierre de 2025 incluye octubre aunque el ancla sea julio:\n%s", body)
	}
}

type stubAccountsUnsorted struct{}

func (stubAccountsUnsorted) FindByUserID(userID uint64) ([]account.Account, error) {
	accounts := []account.Account{
		{Name: "Uala", Currency: currency.ARS},
		{Name: "Dólar Wise", Currency: currency.USD},
		{Name: "inversión", Currency: currency.ARS},
		{Name: "Mercado Pago", Currency: currency.ARS, IsDefault: true},
		{Name: "Payoneer", Currency: currency.USD, IsDefault: true},
		{Name: "Ícaro", Currency: currency.ARS},
		{Name: "FCI", Currency: currency.ARS},
		{Name: "Binance", Currency: currency.USD},
	}
	for i := range accounts {
		accounts[i].ID = uint(i + 1)
	}
	return accounts, nil
}

func TestHandleAccounts_DefaultFirstThenByName(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c := NewController(stubMovementsWithAccounts{}, stubAccountsUnsorted{}, stubIcons{}, stubUsers{}, testBotToken, testBotUsername)
	router := gin.New()
	c.RegisterRoutes(router)

	for cur, want := range map[string][]string{
		"ARS": {"Mercado Pago", "FCI", "Ícaro", "inversión", "Uala"},
		"USD": {"Payoneer", "Binance", "Dólar Wise"},
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, authedHTMXRequest(t, "/app/accounts?c="+cur))
		body := w.Body.String()

		last := -1
		for _, name := range want {
			at := strings.Index(body, "<article><p>"+name)
			if at <= last {
				t.Errorf("%s: %q fuera de orden, want %v", cur, name, want)
			}
			last = at
		}
	}
}
