import Ledger.Movement

namespace Ledger

inductive GuardError
  | zeroAmount
  | noAccountForCurrency
  | currencyMismatch
  | transferLeg
deriving DecidableEq, Repr

structure Accounts where
  currencyOf : Nat → Option Currency
  defaultFor : Currency → Option Nat

def applySign (m : Movement) : Money :=
  match m.type with
  | .expense => -m.amount.abs
  | .income => m.amount.abs
  | .transfer => m.amount

def resolveAccount (accs : Accounts) (m : Movement) : Option Nat :=
  match m.account with
  | some a => some a
  | none => accs.defaultFor m.currency

def normalizeOne (accs : Accounts) (m : Movement) : Except GuardError Movement :=
  if m.amount.cents = 0 then .error .zeroAmount
  else
    match resolveAccount accs m with
    | none => .error .noAccountForCurrency
    | some a =>
      if accs.currencyOf a = some m.currency then
        .ok { m with account := some a, amount := applySign m }
      else .error .currencyMismatch

def normalizeAll (accs : Accounts) : List Movement → Except GuardError (List Movement)
  | [] => .ok []
  | m :: ms =>
    match normalizeOne accs m with
    | .error e => .error e
    | .ok m' =>
      match normalizeAll accs ms with
      | .error e => .error e
      | .ok ms' => .ok (m' :: ms')

def sumCents (ms : List Movement) : Int := (ms.map (·.amount.cents)).sum

def legsOf (movs : List Movement) (t : Nat) : List Movement :=
  movs.filter (fun m => m.type == .transfer && m.tx == some t)

def oneOutOneIn : List Movement → Bool
  | [a, b] =>
    (decide (a.amount.cents < 0) && decide (0 < b.amount.cents)) ||
      (decide (0 < a.amount.cents) && decide (b.amount.cents < 0))
  | _ => false

def groupOk : List Movement → Bool
  | [a, b] =>
    a.account != b.account && oneOutOneIn [a, b] &&
      (a.currency != b.currency || sumCents [a, b] == 0)
  | _ => false

def legOk (movs : List Movement) (m : Movement) : Bool :=
  match m.type, m.tx, m.account with
  | .transfer, some t, some _ => groupOk (legsOf movs t)
  | .transfer, _, _ => false
  | _, _, _ => true

def transferGroupsOk (movs : List Movement) : Bool := movs.all (legOk movs)

def normalize (accs : Accounts) (movs : List Movement) : Except GuardError (List Movement) :=
  match normalizeAll accs movs with
  | .error e => .error e
  | .ok out => if transferGroupsOk out then .ok out else .error .transferLeg

def balance (acc : Nat) (movs : List Movement) : Money :=
  ⟨sumCents (movs.filter (·.account == some acc))⟩

end Ledger
