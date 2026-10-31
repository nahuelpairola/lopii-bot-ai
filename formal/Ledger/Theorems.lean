import Ledger.Guard

namespace Ledger

theorem normalizeOne_ok {accs : Accounts} {m m' : Movement}
    (h : normalizeOne accs m = .ok m') :
    m.amount.cents ≠ 0 ∧ m'.type = m.type ∧ m'.amount = applySign m ∧
      m'.currency = m.currency ∧ m'.tx = m.tx ∧ m'.account.isSome = true := by
  unfold normalizeOne at h
  split at h
  · cases h
  · rename_i hz
    split at h
    · cases h
    · split at h
      · cases h
        exact ⟨hz, rfl, rfl, rfl, rfl, rfl⟩
      · cases h

theorem normalizeAll_ok {accs : Accounts} :
    ∀ {ms out : List Movement}, normalizeAll accs ms = .ok out →
      ∀ x ∈ out, ∃ m, normalizeOne accs m = .ok x
  | [], out, h => by
    unfold normalizeAll at h
    cases h
    intro x hx
    cases hx
  | m :: ms, out, h => by
    unfold normalizeAll at h
    split at h
    · cases h
    · rename_i m' hm
      split at h
      · cases h
      · rename_i ms' hms
        cases h
        intro x hx
        cases hx with
        | head => exact ⟨m, hm⟩
        | tail _ hx => exact normalizeAll_ok hms x hx

theorem normalize_ok {accs : Accounts} {movs out : List Movement}
    (h : normalize accs movs = .ok out) :
    normalizeAll accs movs = .ok out ∧ transferGroupsOk out = true := by
  unfold normalize at h
  split at h
  · cases h
  · rename_i out' hall
    split at h
    · cases h
      exact ⟨hall, by assumption⟩
    · cases h

theorem normalize_expense_is_negative {accs : Accounts} {movs out : List Movement}
    (h : normalize accs movs = .ok out) {m : Movement} (hm : m ∈ out)
    (ht : m.type = .expense) : m.amount.cents < 0 := by
  obtain ⟨src, hsrc⟩ := normalizeAll_ok (normalize_ok h).1 m hm
  obtain ⟨hz, htype, hamt, -⟩ := normalizeOne_ok hsrc
  rw [hamt]
  unfold applySign
  rw [← htype, ht]
  simp only [Money.cents_neg, Money.cents_abs]
  split <;> omega

theorem normalize_income_is_positive {accs : Accounts} {movs out : List Movement}
    (h : normalize accs movs = .ok out) {m : Movement} (hm : m ∈ out)
    (ht : m.type = .income) : 0 < m.amount.cents := by
  obtain ⟨src, hsrc⟩ := normalizeAll_ok (normalize_ok h).1 m hm
  obtain ⟨hz, htype, hamt, -⟩ := normalizeOne_ok hsrc
  rw [hamt]
  unfold applySign
  rw [← htype, ht]
  simp only [Money.cents_abs]
  split <;> omega

theorem legsOf_mem {movs : List Movement} {t : Nat} {m : Movement}
    (h : m ∈ legsOf movs t) : m ∈ movs ∧ m.type = .transfer ∧ m.tx = some t := by
  unfold legsOf at h
  simp at h
  exact ⟨h.1, h.2.1, h.2.2⟩

theorem groupOk_of_legOk {movs : List Movement} {m : Movement} {t : Nat}
    (h : legOk movs m = true) (ht : m.type = .transfer) (htx : m.tx = some t) :
    groupOk (legsOf movs t) = true := by
  unfold legOk at h
  cases hacc : m.account with
  | none => simp [ht, htx, hacc] at h
  | some a => simpa [ht, htx, hacc] using h

theorem groupOk_of_accepted {accs : Accounts} {movs out : List Movement}
    (h : normalize accs movs = .ok out) {t : Nat} (hne : legsOf out t ≠ []) :
    groupOk (legsOf out t) = true := by
  obtain ⟨m, hm⟩ := List.exists_mem_of_ne_nil _ hne
  obtain ⟨hmo, hmt, hmtx⟩ := legsOf_mem hm
  exact groupOk_of_legOk (List.all_eq_true.mp (normalize_ok h).2 m hmo) hmt hmtx

theorem groupOk_sameCurrency_sums_zero :
    ∀ {legs : List Movement}, groupOk legs = true →
      (∀ a ∈ legs, ∀ b ∈ legs, a.currency = b.currency) → sumCents legs = 0
  | [], hg, _ => by cases hg
  | [_], hg, _ => by cases hg
  | [a, b], hg, hcur => by
    have hab : a.currency = b.currency := hcur a (by simp) b (by simp)
    simp [groupOk, hab] at hg
    exact hg.2
  | _ :: _ :: _ :: _, hg, _ => by cases hg

theorem accepted_sameCurrency_transfer_sums_zero {accs : Accounts} {movs out : List Movement}
    (h : normalize accs movs = .ok out) (t : Nat)
    (hcur : ∀ a ∈ legsOf out t, ∀ b ∈ legsOf out t, a.currency = b.currency) :
    sumCents (legsOf out t) = 0 := by
  by_cases hne : legsOf out t = []
  · rw [hne]
    rfl
  · exact groupOk_sameCurrency_sums_zero (groupOk_of_accepted h hne) hcur

theorem sumCents_append (xs ys : List Movement) :
    sumCents (xs ++ ys) = sumCents xs + sumCents ys := by
  simp [sumCents, List.sum_append]

theorem balance_append (a : Nat) (xs ys : List Movement) :
    balance a (xs ++ ys) = balance a xs + balance a ys := by
  ext
  simp [balance, List.filter_append, sumCents_append]

theorem update_changes_balance_by_new_minus_old (a : Nat) (rest olds news : List Movement) :
    balance a (rest ++ news) - balance a (rest ++ olds) = balance a news - balance a olds := by
  ext
  simp only [balance_append, Money.cents_sub, Money.cents_add]
  omega

theorem groupOk_has_one_out_and_one_in :
    ∀ {legs : List Movement}, groupOk legs = true → oneOutOneIn legs = true
  | [], hg => by cases hg
  | [_], hg => by cases hg
  | [_, _], hg => by
    simp only [groupOk, Bool.and_eq_true] at hg
    exact hg.1.2
  | _ :: _ :: _ :: _, hg => by cases hg

theorem accepted_transfer_has_one_out_and_one_in {accs : Accounts} {movs out : List Movement}
    (h : normalize accs movs = .ok out) (t : Nat) (hne : legsOf out t ≠ []) :
    oneOutOneIn (legsOf out t) = true :=
  groupOk_has_one_out_and_one_in (groupOk_of_accepted h hne)

def witnessAccounts : Accounts where
  currencyOf := fun n => if n = 1 then some .ars else if n = 2 then some .usd else none
  defaultFor := fun _ => none

def witnessLegs : List Movement :=
  [⟨.transfer, ⟨179135500⟩, .ars, some 1, some 7⟩,
   ⟨.transfer, ⟨112900⟩, .usd, some 2, some 7⟩]

theorem cross_currency_transfer_with_both_legs_in_is_rejected :
    normalize witnessAccounts witnessLegs = .error .transferLeg := by
  rfl

end Ledger
