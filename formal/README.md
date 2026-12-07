# formal — the money guard, proved in Lean 4

A balance here is `SUM(amount)` over an account's movements, so the sign stored on each movement
*is* the accounting. `internal/movement/guard.go` is what decides that sign before anything is
written. This directory is a hand copy of that guard in [Lean 4](https://lean-lang.org), with
the accounting rules stated as theorems and proved for **every** input, not for a handful of
test cases.

| Theorem (`Ledger/Theorems.lean`) | What it guarantees |
|---|---|
| `normalize_expense_is_negative` | an accepted expense is stored negative: money leaves the account |
| `normalize_income_is_positive` | an accepted income is stored positive: money enters the account |
| `accepted_sameCurrency_transfer_sums_zero` | a transfer within one currency neither creates nor destroys money |
| `accepted_transfer_has_one_out_and_one_in` | every accepted transfer has one leg out and one in, whatever the currencies |
| `update_changes_balance_by_new_minus_old` | replacing movements (delete + insert) moves a balance by exactly new − old |
| `cross_currency_transfer_with_both_legs_in_is_rejected` | the counterexample Lean found, now refused |

The fourth one did not hold when it was first stated: the guard accepted a dollar purchase with
both legs positive, which would have credited both accounts. Lean produced the counterexample, a
Go test reproduced it, and the guard was fixed. The story is in
[docs/decisions.md](../docs/decisions.md) § The money model.

## Run it

```bash
bash formal/check.sh    # builds every proof, then fails on any axiom beyond Lean's standard three
```

The axiom audit is what makes a green meaningful: a `sorry` or a `native_decide` would still
build, and `Audit.lean` is where it gets caught. Installing Lean: [docs/dev-setup.md](../docs/dev-setup.md#tests).
To see the proof state step by step, open this directory in VS Code with the `lean4` extension.

## What it does not model

Amounts are whole cents: no rounding and no `numeric(15,2)` overflow. And it is a **copy**: a
change to `guard.go` that is not mirrored here leaves every proof green about a guard that no
longer exists.
