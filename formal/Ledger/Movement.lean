import Ledger.Money

namespace Ledger

inductive Currency
  | ars
  | usd
deriving DecidableEq, Repr

inductive MovType
  | expense
  | income
  | transfer
deriving DecidableEq, Repr

structure Movement where
  type : MovType
  amount : Money
  currency : Currency
  account : Option Nat
  tx : Option Nat
deriving DecidableEq, Repr

end Ledger
