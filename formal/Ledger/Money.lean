namespace Ledger

@[ext] structure Money where
  cents : Int
deriving DecidableEq, Repr

namespace Money

instance : Add Money := ⟨fun a b => ⟨a.cents + b.cents⟩⟩
instance : Neg Money := ⟨fun a => ⟨-a.cents⟩⟩
instance : Sub Money := ⟨fun a b => ⟨a.cents - b.cents⟩⟩
instance : OfNat Money 0 := ⟨⟨0⟩⟩

def abs (a : Money) : Money := if a.cents < 0 then ⟨-a.cents⟩ else a

@[simp] theorem cents_add (a b : Money) : (a + b).cents = a.cents + b.cents := rfl
@[simp] theorem cents_neg (a : Money) : (-a).cents = -a.cents := rfl
@[simp] theorem cents_sub (a b : Money) : (a - b).cents = a.cents - b.cents := rfl
@[simp] theorem cents_zero : (0 : Money).cents = 0 := rfl

theorem cents_abs (a : Money) : a.abs.cents = if a.cents < 0 then -a.cents else a.cents := by
  unfold abs
  split <;> rfl

end Money

end Ledger
