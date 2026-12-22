package miniapp

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"lopiibot.com/internal/account"
	"lopiibot.com/internal/constants"
	"lopiibot.com/internal/controller/miniapp/templates"
	"lopiibot.com/internal/currency"
	"lopiibot.com/internal/flow"
	"lopiibot.com/internal/movement"
)

const accountParam = "account"

func (c *controller) handleAccounts(ctx *gin.Context) {
	userID := ctx.GetUint64(contextUserIDKey)

	if raw := ctx.Query(accountParam); raw != "" {
		c.handleAccountLeaf(ctx, userID, raw)
		return
	}

	p := periodFromQuery(ctx, templates.SinglePeriodScope)

	accounts, err := c.accounts.FindByUserID(userID)
	if err != nil {
		ctx.AbortWithStatus(http.StatusInternalServerError)
		return
	}

	accounts = slices.DeleteFunc(accounts, func(a account.Account) bool {
		return a.Currency != p.Currency
	})

	sortAccounts(accounts)

	data := templates.AccountsData{Period: p, Empty: len(accounts) == 0}
	months := p.MonthKeys()
	var datasets []templates.TrendDataset
	total := decimal.Zero

	for i, a := range accounts {
		bal, err := c.movements.SumAmountForAccount(uint64(a.ID))
		if err != nil {
			ctx.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		total = total.Add(bal)
		data.Snapshots = append(data.Snapshots, templates.AccountSnapshot{
			Name:      a.Name,
			Balance:   templates.FormatMoney(bal, a.Currency),
			IsDefault: a.IsDefault,
			Href:      p.Query() + "&" + accountParam + "=" + strconv.FormatUint(uint64(a.ID), 10),
		})

		deltas, err := c.movements.MonthlyDeltasForAccount(uint64(a.ID))
		if err != nil {
			ctx.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		color := templates.AccountSlotColors[i%len(templates.AccountSlotColors)]
		datasets = append(datasets, templates.TrendDataset{
			Label: a.Name, Data: closingBalances(deltas, months), BackgroundColor: color,
		})
	}

	data.Total = templates.FormatMoney(total, p.Currency)
	data.TrendChart = templates.TrendChartData{Labels: months, Datasets: datasets}

	ctx.Status(http.StatusOK)
	templates.Accounts(data).Render(ctx.Request.Context(), ctx.Writer)
}

func sortAccounts(accounts []account.Account) {
	sortKey := func(name string) string { return flow.FoldAccents(strings.ToLower(name)) }
	slices.SortFunc(accounts, func(a, b account.Account) int {
		if a.IsDefault != b.IsDefault {
			if a.IsDefault {
				return -1
			}
			return 1
		}
		return cmp.Or(strings.Compare(sortKey(a.Name), sortKey(b.Name)), cmp.Compare(a.ID, b.ID))
	})
}

func closingBalances(deltas []movement.MonthlyDelta, months []string) []float64 {
	out := make([]float64, len(months))
	for i, m := range months {
		out[i], _ = sumDeltas(deltas, func(month string) bool { return month <= m }).Float64()
	}
	return out
}

const movementLeafLimit = 50

const msgUnclassified = "Sin clasificar"

const offsetParam = "offset"

func parseOffset(ctx *gin.Context) int {
	n, err := strconv.Atoi(ctx.Query(offsetParam))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func wholeDaysPage(base string, offset int, rows []templates.MovementRow) ([]templates.MovementRow, string) {
	if len(rows) < movementLeafLimit {
		return rows, ""
	}
	if groups := templates.GroupRowsByDay(rows); len(groups) > 1 {
		rows = rows[:len(rows)-len(groups[len(groups)-1].Rows)]
	}
	return rows, base + "&" + offsetParam + "=" + strconv.Itoa(offset+len(rows))
}

func (c *controller) handleAccountLeaf(ctx *gin.Context, userID uint64, raw string) {

	p := periodFromQuery(ctx, templates.SinglePeriodScope)
	offset := parseOffset(ctx)

	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		ctx.AbortWithStatus(http.StatusNotFound)
		return
	}

	accounts, err := c.accounts.FindByUserID(userID)
	if err != nil {
		ctx.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	idx := slices.IndexFunc(accounts, func(a account.Account) bool { return uint64(a.ID) == id })
	if idx < 0 {
		ctx.AbortWithStatus(http.StatusNotFound)
		return
	}
	acc := accounts[idx]

	p = p.WithDrill("&" + accountParam + "=" + strconv.FormatUint(id, 10))
	p.HideCurrency = true

	movs, err := c.movements.ListForAccount(id, p.From, p.To, movementLeafLimit, offset)
	if err != nil {
		ctx.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	base := p.Query() + "&" + accountParam + "=" + strconv.FormatUint(id, 10)
	rows, next := wholeDaysPage(base, offset, movementRows(movs, acc.Currency))

	if offset > 0 {
		ctx.Status(http.StatusOK)
		templates.MovementFragment(rows, next).Render(ctx.Request.Context(), ctx.Writer)
		return
	}

	deltas, err := c.movements.MonthlyDeltasForAccount(id)
	if err != nil {
		ctx.AbortWithStatus(http.StatusInternalServerError)
		return
	}

	fromKey, toKey := p.From.Format("2006-01"), p.To.Format("2006-01")
	opening := sumDeltas(deltas, func(month string) bool { return month < fromKey })
	inWindow := sumDeltas(deltas, func(month string) bool {
		return month >= fromKey && month <= toKey
	})

	data := templates.AccountLeafData{
		Period:       p,
		AccountName:  acc.Name,
		OpeningLabel: "Saldo al " + p.From.Format("02/01"),
		Opening:      templates.FormatMoney(opening, acc.Currency),
		ClosingLabel: "Saldo al " + p.To.Format("02/01"),
		Closing:      templates.FormatMoney(opening.Add(inWindow), acc.Currency),
		BackQuery:    p.Query(),
		Rows:         rows,
		MoreHref:     next,
		Empty:        len(movs) == 0,
	}

	ctx.Status(http.StatusOK)
	templates.AccountLeaf(data).Render(ctx.Request.Context(), ctx.Writer)
}

func sumDeltas(deltas []movement.MonthlyDelta, keep func(month string) bool) decimal.Decimal {
	sum := decimal.Zero
	for _, d := range deltas {
		if keep(d.Month) {
			sum = sum.Add(d.Delta)
		}
	}
	return sum
}

func movementRows(movs []movement.Movement, cur currency.Currency) []templates.MovementRow {
	rows := make([]templates.MovementRow, 0, len(movs))
	for _, m := range movs {
		subName, category := "", ""
		if m.Subcategory != nil {
			subName, category = m.Subcategory.Subcategory, m.Subcategory.Category
		}
		title := templates.RowTitle(m.Description, subName)
		rows = append(rows, templates.MovementRow{
			Icon:   movement.IconForType(m.Type),
			Title:  title,
			Date:   templates.RowDate(m.Date),
			Note:   taxonomyNote(category, subName, title),
			Amount: templates.FormatMoney(m.Amount, cur),
		})
	}
	return rows
}

func taxonomyNote(category, subcategory, title string) string {
	if category == constants.PendingReview {
		return msgUnclassified
	}
	if subcategory == "" || subcategory == title {
		return category
	}
	if category == "" {
		return subcategory
	}
	return category + " › " + subcategory
}
