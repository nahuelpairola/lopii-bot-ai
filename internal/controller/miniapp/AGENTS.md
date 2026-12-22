# internal/controller/miniapp

Telegram Mini App: templ-rendered HTML views, served over HTMX.

## Auth is the Gin route group, and nothing else

`RegisterRoutes` (`controller.go`) builds two groups off the same prefix:

```go
app    := engine.Group(templates.AppPrefix)  // public — static assets only
authed := app.Group("")                      // authInitData middleware
```

Every data view hangs off `authed`. **A route registered on `app.GET(...)` instead of
`authed.GET(...)` compiles, deploys, and serves the user's financial data with no auth check
at all** — the middleware never runs for it. `registerStatic(app)` is deliberately public,
which makes "this one is public too" a precedented mistake.

No type, no naming rule and no test catches this. Adding a view means adding it to `authed`.

## There used to be an admin surface here, and there is not one now

Until 2026-08-25 this package carried `/app/admin` (an invitation-management view), gated by a
second `requireAdmin()` middleware layered on `authed`, reached from the tab bar by an
`hx-swap-oob` anchor the Resumen partial shipped into an empty `<span>` slot the `TabBar`
reserved (`TabBar` renders in the unauthenticated `Shell`, so it cannot itself know who is
viewing). The user asked for it removed entirely, and it is: admin.go, its templates, the
requireAdmin middleware, the AdminPath/RouteAdmin consts and the OOB slot are all gone —
not merely unreachable. `invitation.Repository` still exists and is still wired into
`messagingctrl` for `/start` code redemption in chat; only the Mini App surface for *managing*
invitations went away.

**If a future view needs to depend on the viewer, the OOB-into-a-reserved-slot trick is the
pattern that worked**, with one trap worth carrying forward: **htmx discards an OOB element
whose id is absent from the DOM, with no error anywhere.** Rename one side only and the tab
silently never appears — keep the id as a const and assert both halves in tests, the way this
package used to.

A tab delivered this way also arrives *only* with the partial that carries it. That was fine for
Resumen because the Telegram menu button always opens `EntryPath` (`/app/overview`), so every app
open renders it — but a view that needs its own always-present chrome cannot get it this way.

## The movement leaves end each drill, and only one of them may show everything

Two views end in a list of individual movements: `Cuentas → cuenta` (`AccountLeaf`) and
`Categorías → categoría → subcategoría` (`SubcategoryLeaf`). Both hang off the *existing*
handler via a query param — there is no third route.

They look alike and are deliberately not symmetric:

| | Account leaf | Subcategory leaf |
|---|---|---|
| Source | `ListForAccount` — **bypasses `apply`** | `ListForUser` — goes through `apply` |
| Shows | everything, transfers and reserved rows included | expenses only |
| Amount | **signed** (direction is the point) | `Abs()`, like the rest of the app |
| Row note | `Categoría › Subcategoría` | none — it would repeat on all 50 rows |
| Footer | opening + closing balance | the period total |

**Neither footer is the sum of the visible rows**, and that is the whole point: each page is only
`movementLeafLimit` (50) rows, so summing what is on screen would contradict the figure the user
tapped to get here even after scrolling past the first page. Both come from an aggregate over
*all* rows (`MonthlyDeltasForAccount` / `SumForUser`). Deriving them from `Rows` looks simpler and
is wrong.

## Both leaves paginate by offset, not by loading everything

Past the first `movementLeafLimit` rows, both leaves load more via htmx infinite scroll: a
sentinel (`templates.movementMore`, `id="mov-more"`) with `hx-trigger="revealed"` fetches the next
page and replaces itself. `?offset=` on the same route is the signal, not a new route:
`offset == 0` renders the full leaf (header, balances/total, list, sentinel); `offset > 0` renders
only `templates.MovementFragment` (the next rows, plus the next sentinel unless the query came
back with fewer than `movementLeafLimit`). `parseOffset`/`wholeDaysPage`/`offsetParam`
(`accounts.go`) are shared by both handlers — the second one added does not redeclare them.

**A `offset > 0` request skips the aggregate query its full-page sibling needs but does not
render**: the account leaf skips `MonthlyDeltasForAccount`, the subcategory leaf skips
`SumForUser`. Wiring a page-2 request back through either call is wasted work, not a correctness
bug — but it does mean a future change to either aggregate must be re-checked against the fragment
branch too, since it is easy to update the `offset == 0` branch and forget the early return above
it never reaches it.

**The next offset advances by the rows shown, not by `movementLeafLimit`.** A full page drops its
last day, which may be cut, and the next page starts there. Adding the limit instead skips those
movements in silence.

**The account leaf's search (`applyMovFilter()`, `app.js`) runs in the browser over the rows loaded so
far, and hiding rows moves the sentinel.** Two halves, and dropping either one looks fine on a
desktop with a short list:

- It must run on `htmx:afterSwap` too, or the next page lands unfiltered under the matches. On a
  phone the keyboard's `resize` is what makes htmx check the sentinel.
- It dispatches a `scroll` on `window`, because htmx only checks `revealed` on scroll or resize:
  hiding rows fires neither, and the search would stop at the first page. For the same reason
  "Nada coincide" waits until `#mov-more` is gone.

So a search walks the whole period, one page at a time, until the matches fill the screen.

Consequences worth knowing before touching either:

- The account leaf is the **only place in the app where a transfer or a USD purchase is
  visible at all** — `apply` filters `type = transfer` everywhere else. Routing it back
  through `apply` silently empties it of exactly what it exists to show.
- It is also the only place `PENDING_REVIEW` rows surface, rendered as "Sin clasificar".
  That string never reaches the screen raw.
- The leaf and the index share the `SinglePeriodScope` slot, so walking into a leaf keeps
  the range you were reading. The index used to sit in `TrendScope` (no "Mes") and the leaf
  inherited whatever the index had — a statement is read by month, so it now does.
- **A leaf must call `p.WithDrill(suffix)` or its own period controls throw the user out.**
  `periodQuery` encodes the preset scopes plus `m`/`c` and nothing else, so every header
  link — both arrows, "Hoy", every preset chip, both currency chips — used to rebuild a bare index
  URL and the `?account=`/`?category=`/`?subcategory=` param vanished. `WithDrill` appends
  the suffix to those links only; `Query()` stays bare on purpose, because that is the link
  *back out* (`BackQuery`, and the row `Href`s one level up). Two more things it will not do
  for you: it is **not composable** — the third level builds `&category=X&subcategory=Y` in
  one string, since a second call would repeat the first suffix inside
  `PrevQuery`/`NextQuery`/`TodayQuery` — and it is called only **after** the drill target is validated, so
  a link never echoes an id that turned out not to belong to the user. Evolución's `expand` is
  the exception: a category name, not an id, kept even when the new period has no such row, so it
  reopens on the way back.
- The account leaf also sets `Period.HideCurrency`. An account holds one currency, so the
  chip would render an ARS leaf against a USD period — worse than the bug above. The
  subcategory leaf keeps the chips: a category legitimately spans both.

## The preset has TWO slots, and every link must carry both

`p` is the preset of every view whose window reads as "this period" — Resumen, Categorías,
Cuentas and both leaves. `pt` is Evolución's, and **Evolución is its only member**: it
does not offer "Mes" (a trend of one column says nothing), so it needs a separate memory. It can
still receive one month: "Año" in January, where the template drops the shading legend.
A `PresetScope` (`templates/period.go`) is the triple "which param + which presets +
which default", and `periodFromQuery` resolves **every** scope on every request, not only the
active one — so no unvalidated value ever travels.

They are two because `periodFromQuery` never 400s: a preset the view does not offer falls
silently to that view's default. With a single slot, Evolución's coercion `month → 6m` got
written back into `#app-state`, the tab bar carried it out on the next tap, and Resumen —which
*does* offer `6m`— accepted it as a user choice. The filter changed by itself and stayed
changed, and the accounts index leaked the same way into the account leaf via `p.Query()`.

**Every link carries every scope.** `periodQuery` writes all of `Period.Presets`; a link built
by hand with only the active param erases the other view's memory on the next tab tap, and
nothing fails — the value simply falls to a default that reads like a choice. `WithPreset`
clones the map before writing: `Period` is a value, its map is not.

**`Anchor` is not the end of the window.** It is the month the user was on, kept so Mes → Año →
Mes comes back to it. In the rolling presets the two coincide; in the calendar year they do not:
`m=2025-07` with "Año" runs to December. Bounding anything by `AnchorKey()` compiles, passes every
rolling test and drops the rest of the year (the account leaf's closing balance did exactly that).
Use `To` or `MonthKeys()`.

**"Hoy" (`TodayQuery`) has two visibility rules, and merging them breaks one side.** Where "Mes"
exists it shows when `Anchor` is not the current month, even if the window already includes today
("Año" reached from July), because the "Mes" chip would go to July. Evolución keeps its preset, so
the same rule there gives a button that does nothing: it compares the window's end instead.

**The accounts index pays for being in the single-period scope**, and `accounts.templ` is
where. Its balance cards are today's balance (`SumAmountForAccount`) and ignore the period
entirely; the period only sets the trend chart's window, via `closingBalances(deltas, p.MonthKeys())`.
At `Months == 1` that chart is one floating dot per account, so the template renders it only
`if data.Period.Months > 1`. A new period-driven element on that page has to decide the same
thing for itself — nothing above the template enforces it.

## The shell must forward the query string, or every deep link lands on the default

`authInitData`'s non-HTMX branch renders `Shell(active, loadPath)`, and `loadPath` is what
`#content` self-loads over HTMX. It used to be `c.Request.URL.Path` alone, so
`/app/overview?p=month&m=2026-07` reached the shell and left it as a bare `/app/overview`: the
period params were dropped before any handler saw them, and the view opened on the current
month. Nothing failed — the app just ignored where it was told to go.

`activeFromPath` still receives the **path only**. It picks the highlighted tab and must not
see the query.

This is what the monthly summary's WebApp button depends on: it deep-links the reported month
(`?p=month&m=YYYY-MM`). Any future entry point that carries params depends on it too.

## Two smaller traps

- `categoryParam` is a **query param, not a path segment**, because category names contain
  slashes ("Deudas / préstamos"). A "RESTful cleanup" to `/categories/:category` silently
  breaks every category with one.
- Reserved categories are excluded **inside `movement.SumForUser`**, not per view. They used to
  be a post-filter each view had to remember, which is exactly how `overview` came to report
  balance adjustments as real spending while `categories` and `evolution` hid them. A new view
  inherits the exclusion for free; set `MovementQuery.OnlyReserved` to get *only* those rows,
  which is what the overview's "Variación de saldos" line does.

Chart math and period arithmetic are self-explanatory and tested — nothing about them here.

## htmx must not settle `style`, `width` or `height`

When a swap brings an element whose id was already on the page, htmx puts those attributes back to
the server's HTML 20 ms after `htmx:afterSwap`, erasing whatever JS set in between. A period tap
re-renders the same canvas id, so it wiped Chart.js's size and left the chart cropped and blurry; a
tab tap changes the id and looked fine.

The fix is one line in `shell.templ`: the `htmx-config` meta carries `{"attributesToSettle":["class"]}`,
where htmx's default is `class`, `style`, `width` and `height`. `app.js` did not change: charts are
still created on `htmx:afterSwap`, and that is only safe because of the meta.

- The meta **replaces** the default list, it does not add to it. Removing it, or writing invalid
  JSON, brings the default back with nothing visible on a desktop at a slow tap.
  `TestShell_HtmxNeverSettlesCanvasSizeAttributes` guards both.
- It lives in the shell, so it covers every view. An open Mini App keeps the old shell until it is
  fully closed and reopened.

Why, with the measurements: `docs/decisions.md`, **The Mini App**.

## `role="group"` makes pico restyle the chips

Pico treats any `[role=group]` as an input group: it squares the inner corners of its children and
stretches them. The chip row needs the role for its accessible name, so `app.css` undoes both. A
new direct child of `.chips` needs its own `flex: none`, or it stretches and ignores `margin: auto`.

## The palette is not ours

**This package's code carries no comments** (2026-08-29): the code is the source of truth for
behaviour, and everything a number in `app.css` used to explain lives in
[DESIGN.md](../../../DESIGN.md) at the repo root — the type ramp, the 44px rule, the token
mapping, the measured contrasts. Read it before changing anything visual, and regenerate it with
`/impeccable document` after you do; it is derived from the shipped artifact and
`.impeccable/design.json` is its sidecar.

The rule it turns on: **the app does not own its palette — Telegram does.** Which colours are
remapped, which few stay fixed and why, are `DESIGN.md`'s to state; below is only what will bite
you in this code.

**A new mapping goes in all three selector blocks, or it silently half-works.** `app.css` carries
light, `prefers-color-scheme: dark` and `[data-theme=dark]` separately. One block either loses to
pico on specificity or wins everywhere and drags one theme's fallbacks over the other's palette —
nothing fails, it just looks wrong outside Telegram.

**Two tests are the whole guard, and one of them is a hand-written list.**
`TestAppCSS_EveryTelegramVarHasFallback` catches a missing fallback on its own, but
`TestAppCSS_MapsPicoTokensToTelegramTheme` only checks the tokens named in
`picoTokensMappedToTelegram` (`theme_test.go`). **Using a new pico colour in `app.css` without
adding it to that map is invisible**: the token keeps pico's own hardcoded value and the suite
stays green. That is exactly how `--pico-primary-focus` and `--pico-table-border-color` each went
months unmapped — the focus ring and the table hairlines were pico azure and grey on every theme.

**Never send a colour from Go to a chart.** Chart.js cannot read CSS variables, so Go sends a
**role** (`RoleExpense`/`RoleIncome`) and `colorForRole()` in `app.js` resolves it from the
computed style. A hex crossing that boundary is a colour that stops following the theme.

Why: `docs/decisions.md`, section **The money model**.
