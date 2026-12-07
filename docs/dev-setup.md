# Local Dev Setup — lopii-finance-bot

**Prerequisites:** Go 1.26+, Docker (for local Postgres), devtunnel or ngrok (public HTTPS URL for Telegram webhooks).

### Start Postgres
```bash
docker compose up -d
```
Postgres 16 on `:5432`. Credentials: DB=`lopiibot`, user=`lopiibot`, pass=`lopiibot`. Data stored in `./db-data/` (git-ignored).

### Configure before first run

```bash
cp .env.example .env    # fill in TELEGRAM_TOKEN (@BotFather) and GROQ_APIKEY (console.groq.com)
bash init.sh            # says what is missing, and starts nothing until it is not
```

The `.env` carries **three** variables and no more: `config/local.toml` already holds the whole
`[database]` block matching Docker Compose. What the toml deliberately leaves **empty** is
`telegram.token` and `groq.apiKey` — no secret is ever committed. Viper fills them from the
environment via `AutomaticEnv`, so the `.env` has to be **exported** into the shell before
`go run`; `go run` does not read it on its own.

`init.sh` checks Postgres, the `.env` (presence, CRLF and the three secrets) and the admin
migration. **What it cannot check for you:**

**1. The tunnel host in `config/local.toml`:**
```toml
[server]
baseHost = "https://<your-tunnel>.devtunnels.ms"
```

**2. The working directory.** It has to be `cmd/server/`: the config path resolves as
`../../config/{ENV}.toml`, relative to the process's cwd. From the repo root the file is simply
not there.

**3. That the tunnel is alive.** The server starts fine and serves localhost, but Telegram never
reaches the webhook and the bot receives nothing. A devtunnel URL changes when the tunnel
restarts.

### Run

```bash
docker ps --filter name=postgres --format '{{.Names}} {{.Status}}'   # 1. Postgres up?
cd cmd/server && set -a && . ../../.env && set +a && go run .        # 2. start
```

Then check it came up, in another shell:

```bash
curl -s http://localhost/health/internal          # "OK" — server + DB
curl -sI "$(awk -F'"' '/baseHost/{print $2}' ../../config/local.toml)/health/external"
                                                  # 200 — the tunnel reaches this server
```

Migrations run automatically at startup.

**Three ways this fails silently — `cmd/server/main.go` discards both startup errors and
exits 1 with no message, so a bad start looks identical to a crash:**

1. **Wrong working directory.** It must be `cmd/server/`; the config path resolves as
   `../../config/{ENV}.toml`, relative to the process's cwd. From the repo root the file is
   simply not found.
2. **`.env` not exported.** `go run` does not read `.env`. Without `set -a && . ../../.env`,
   `ENV` is unset, so the config path becomes `../../config/.toml`. The `set -a` matters:
   plain `.` sources the file but does not export, and Viper only reads exported vars.
   If your `.env` was saved with Windows line endings, every value carries a trailing `\r`
   and the token is rejected by Telegram — source it as
   `. <(tr -d '\r' < ../../.env)` instead.
3. **Tunnel down.** The server starts fine and serves localhost, but Telegram cannot reach
   the webhook, so the bot silently receives nothing. That is what the second curl catches —
   a devtunnel URL changes when the tunnel restarts, and `baseHost` then points nowhere.

### Create a new migration
```bash
goose create <descriptive_name> sql -dir ./migrations
```

### Tests

```bash
bash check.sh    # build + vet + errcheck + the default suite
```

Unit tests mock the package's own local interfaces — no real Postgres outside the `integration`
tag. Four build tags gate the suites that need Postgres or a Groq key. **None run in CI**: they
run when someone runs them.

CI (`.github/workflows/check.yml`, job `check`) runs on every pull request and every push to
`main`, on Linux: `bash check.sh`, then `govulncheck@v1.8.0 ./...`. Either one failing fails the
job. It runs the untagged suite only — no Postgres, no Groq key, no secrets. A newly published
vulnerability in code the bot reaches turns CI red on an unrelated PR; the fix is to bump to the
"Fixed in" version, not to skip the step.

| Tag | Needs | Notes |
|---|---|---|
| `integration` | local Postgres (`docker compose up -d`) | 11 files. Drains and writes real rows |
| `conv_test` | local Postgres (`docker compose up -d`) | 4 files. Skips itself when Postgres is down |
| `llm_eval` | `GROQ_APIKEY` | 4 files: 3 in `internal/orchestrator`, 1 in `internal/agent` (transfer-leg account) |
| `query_eval` | `GROQ_APIKEY` **and** Postgres | 1 file |

Both eval suites **fail loudly when `GROQ_APIKEY` is unset** rather than skipping in silence: the
tag is asked for by hand, so a skip was a green that proved nothing. They spend real Groq quota,
shared with production. `GROQ_APIKEY` is the only name that works — `GROQ_API_KEY` is exported by
nothing, which is why the evals had never once run.

**The Lean proofs (`formal/`)** model `internal/movement/guard.go` and prove the accounting model.
Install elan once (Windows: `elan-init.ps1` from the elan repo, `-DefaultToolchain stable`; Linux:
`elan-init.sh`); `lean-toolchain` pins the version. `bash formal/check.sh` builds every proof and
fails on any axiom beyond Lean's three standard ones, which is what catches a `sorry` or a
`native_decide`. `check.sh` runs it as a gate when `lake` is installed and skips it otherwise; the
CI job `formal` always runs it.

`errcheck` runs inside `check.sh` as **information, not a gate**: the tree carries ~215 pre-existing
findings (~38 outside tests, nearly all unchecked `bot.SendMessage`). Read the ones in your own
diff, ignore the rest.

### Public mirror

`scripts/public-mirror/publish-public.sh` regenerates the public repo from `origin/main` and runs
on every push to `main` (`.github/workflows/publish-public.yml`, deploy key in the
`PUBLIC_MIRROR_DEPLOY_KEY` secret). By hand: without arguments it is a dry run, `--push` publishes.
It needs `git-filter-repo` 2.47.0 and `gitleaks` 8.30.1 on the path; `bash
scripts/public-mirror/test.sh` exercises every refusal against scratch repos.

**A real person's name in a test, doc or commit message needs a rule in
`scripts/public-mirror/replace-text.txt` (and `replace-message.txt`) in the same PR** — the
tests here are written from real production cases, and nothing else stops the name from
publishing. Why the rules live in this repo and what breaks a sync: `docs/decisions.md`.
