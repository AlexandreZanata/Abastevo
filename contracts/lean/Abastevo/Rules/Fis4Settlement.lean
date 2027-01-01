import Abastevo.Kernel.Contract

/-!
One bank transaction that settles several accounts, a write-off and the rows
of a synthetic OFX statement. Money is in centavos.
-/

namespace Abastevo.Fis4Settlement

open Lean

def limit : Nat := 1000000000000

/-- What one account takes from the transaction. -/
structure Line where
  account : Nat
  principal : Nat
  interest : Nat
  discount : Nat
  fee : Nat
  deriving DecidableEq

/-- The fee leaves the credit that enters and joins the debit that goes out. -/
def bank (incoming : Bool) (l : Line) : Int :=
  l.principal + l.interest - l.discount + (if incoming then -(l.fee : Int) else l.fee)

def allowed (incoming : Bool) (l : Line) : Bool :=
  0 < l.principal && l.discount ≤ l.principal && 0 < bank incoming l && bank incoming l ≤ limit

/-- An account of the current page that may be settled, with its direction and balance. -/
structure Account where
  id : Nat
  incoming : Bool
  balance : Nat
  deriving DecidableEq

def fits (page : List Account) (incoming : Bool) (l : Line) : Bool :=
  allowed incoming l && page.any fun a => a.id == l.account && a.incoming == incoming && l.principal ≤ a.balance

def total (incoming : Bool) (lines : List Line) : Int := (lines.map (bank incoming)).sum

/-- The whole allocation is recorded or nothing is. -/
def allocate (page : List Account) (incoming : Bool) (amount : Nat) (lines : List Line) : Option (List Line) :=
  if 1 ≤ lines.length ∧ lines.length ≤ 20 ∧ (lines.map (·.account)).Nodup ∧ lines.all (fits page incoming) ∧
      (amount : Int) = total incoming lines then some lines
  else none

@[rule "B-BR-FIS-281"]
theorem one_to_twenty_distinct_open_accounts_add_up_to_the_bank_amount {page : List Account} {incoming : Bool}
    {amount : Nat} {lines sent : List Line} (h : allocate page incoming amount lines = some sent) :
    sent = lines ∧ 1 ≤ sent.length ∧ sent.length ≤ 20 ∧ (sent.map (·.account)).Nodup ∧
      (amount : Int) = total incoming sent := by
  unfold allocate at h
  split at h
  · next ok => injection h with h; subst h; exact ⟨rfl, ok.1, ok.2.1, ok.2.2.1, ok.2.2.2.2⟩
  · contradiction

@[rule "B-BR-FIS-281"]
theorem every_principal_is_positive_and_fits_the_balance_of_its_account {page : List Account} {incoming : Bool}
    {amount : Nat} {lines sent : List Line} (h : allocate page incoming amount lines = some sent) {l : Line}
    (mem : l ∈ sent) : 0 < l.principal ∧ l.discount ≤ l.principal ∧
      ∃ a ∈ page, a.id = l.account ∧ a.incoming = incoming ∧ l.principal ≤ a.balance := by
  unfold allocate at h
  split at h
  · next ok =>
    injection h with h; subst h
    have fit := List.all_eq_true.mp ok.2.2.2.1 l mem
    simp only [fits, allowed, Bool.and_eq_true, decide_eq_true_eq, List.any_eq_true, beq_iff_eq] at fit
    obtain ⟨⟨⟨⟨some', less⟩, -⟩, -⟩, a, here, ⟨same, way⟩, enough⟩ := fit
    exact ⟨some', less, a, here, same, way, enough⟩
  · contradiction

/-! ## A write-off -/

/-- The only reason that each direction accepts. -/
def reasonFor (incoming : Bool) : String := if incoming then "UNCOLLECTIBLE" else "FORGIVEN"

def writeOff (incoming payable : Bool) (balance : Nat) (reason : String) : Option (Nat × String) :=
  if payable = true ∧ 0 < balance ∧ reason = reasonFor incoming then some (balance, reason) else none

@[rule "B-BR-FIS-281"]
theorem a_write_off_closes_the_whole_balance_with_its_reason {incoming payable : Bool} {balance : Nat}
    {reason : String} {sent : Nat × String} (h : writeOff incoming payable balance reason = some sent) :
    sent.1 = balance ∧ sent.2 = reasonFor incoming ∧ 0 < balance := by
  unfold writeOff at h
  split at h
  · next ok => injection h with h; subst h; exact ⟨rfl, ok.2.2, ok.2.1⟩
  · contradiction

@[rule "B-BR-FIS-281"]
theorem a_write_off_without_its_reason_is_refused (incoming payable : Bool) (balance : Nat) :
    writeOff incoming payable balance "" = none := by cases incoming <;> simp [writeOff, reasonFor]

/-! ## The rows of an OFX statement -/

structure Row where
  debit : Bool
  minus : Bool
  whole : Nat
  /-- The digits after the point, none when there is no point. -/
  cents : Option (List Nat)
  reference : String

def validReference (r : String) : Bool :=
  let plain := fun (c : Char) => c.isUpper || c.isDigit
  match r.toList with
  | [] => false
  | first :: rest => plain first && 5 ≤ rest.length && rest.length ≤ 63 &&
      rest.all fun c => plain c || c == '-' || c == '_'

/-- `5` after the point is fifty centavos. -/
def centavos (r : Row) : Option Nat :=
  match r.cents with
  | none => some (r.whole * 100)
  | some [a] => some (r.whole * 100 + a * 10)
  | some [a, b] => some (r.whole * 100 + a * 10 + b)
  | some _ => none

structure Entry where
  line : Nat
  incoming : Bool
  amount : Nat
  reference : String

def readRow (line : Nat) (r : Row) : Option Entry :=
  match centavos r with
  | none => none
  | some amount =>
    if r.debit = r.minus ∧ 1 ≤ amount ∧ amount ≤ limit ∧ validReference r.reference = true then
      some ⟨line, !r.minus, amount, r.reference⟩
    else none

/-- The rows are numbered from two, as below the header of the equivalent CSV. -/
def readFrom : Nat → List Row → Option (List Entry)
  | _, [] => some []
  | line, r :: rest => (readRow line r).bind fun e => (readFrom (line + 1) rest).map (e :: ·)

def readRows (rows : List Row) : Option (List Entry) :=
  if 1 ≤ rows.length ∧ rows.length ≤ 500 ∧ (rows.map (·.reference)).Nodup then readFrom 2 rows else none

theorem readRow_ok {line : Nat} {r : Row} {e : Entry} (h : readRow line r = some e) :
    e.line = line ∧ e.incoming = !r.minus ∧ r.debit = r.minus ∧ centavos r = some e.amount ∧ 1 ≤ e.amount ∧
      e.amount ≤ limit ∧ e.reference = r.reference := by
  unfold readRow at h
  split at h
  · contradiction
  · next amount found =>
    split at h
    · next ok => injection h with h; subst h; exact ⟨rfl, rfl, ok.1, found, ok.2.1, ok.2.2.1, rfl⟩
    · contradiction

theorem readFrom_at {line : Nat} {rows : List Row} {out : List Entry} (h : readFrom line rows = some out) :
    out.length = rows.length ∧ ∀ i (hi : i < out.length) (hr : i < rows.length),
      readRow (line + i) rows[i] = some out[i] := by
  induction rows generalizing line out with
  | nil => simp only [readFrom, Option.some.injEq] at h; subst h; simp
  | cons r rest ih =>
    simp only [readFrom, Option.bind_eq_some_iff, Option.map_eq_some_iff] at h
    obtain ⟨e, first, tail, more, rfl⟩ := h
    obtain ⟨size, each⟩ := ih more
    refine ⟨by simp [size], ?_⟩
    intro i hi hr
    cases i with
    | zero => simpa using first
    | succ i =>
      have := each i (by simpa using hi) (by simpa using hr)
      simpa [Nat.add_assoc, Nat.add_comm 1 i] using this

@[rule "B-BR-FIS-283"]
theorem a_statement_has_one_to_five_hundred_rows_with_their_own_references {rows : List Row} {out : List Entry}
    (h : readRows rows = some out) :
    out.length = rows.length ∧ 1 ≤ out.length ∧ out.length ≤ 500 ∧ (rows.map (·.reference)).Nodup := by
  unfold readRows at h
  split at h
  · next ok => have size := (readFrom_at h).1; exact ⟨size, by omega, by omega, ok.2.2⟩
  · contradiction

@[rule "B-BR-FIS-283"]
theorem rows_are_numbered_from_two_and_only_a_debit_has_a_minus {rows : List Row} {out : List Entry}
    (h : readRows rows = some out) (i : Nat) (hi : i < out.length) (hr : i < rows.length) :
    out[i].line = i + 2 ∧ rows[i].debit = rows[i].minus ∧ out[i].incoming = !rows[i].debit ∧
      centavos rows[i] = some out[i].amount ∧ 1 ≤ out[i].amount := by
  unfold readRows at h
  split at h
  · obtain ⟨line, way, sign, exact', some', -, -⟩ := readRow_ok ((readFrom_at h).2 i hi hr)
    exact ⟨by omega, sign, by rw [way, sign], exact', some'⟩
  · contradiction

/-! ## Cases -/

def lineJson (l : Line) : Json := toJson [l.account, l.principal, l.interest, l.discount, l.fee]

def page : List Account := [⟨1, true, 1000⟩, ⟨2, true, 500⟩, ⟨3, false, 1000⟩, ⟨4, false, 1⟩]
  ++ (List.range 21).map fun i => ⟨10 + i, true, 100⟩

def allocationCases : Array Json := Id.run do
  let many := fun (n : Nat) => (List.range n).map fun i => (⟨10 + i, 100, 0, 0, 0⟩ : Line)
  let lists : List (Bool × List Line) := [
    (true, []), (true, [⟨1, 1000, 0, 0, 0⟩]), (true, [⟨1, 1001, 0, 0, 0⟩]), (true, [⟨1, 999, 10, 5, 3⟩]),
    (false, [⟨3, 999, 10, 5, 3⟩]), (true, [⟨3, 10, 0, 0, 0⟩]), (false, [⟨1, 10, 0, 0, 0⟩]), (true, [⟨9, 10, 0, 0, 0⟩]),
    (true, [⟨1, 0, 10, 0, 0⟩]), (true, [⟨1, 100, 0, 100, 0⟩]), (false, [⟨3, 100, 0, 100, 1⟩]),
    (true, [⟨1, 100, 5, 101, 0⟩]), (true, [⟨1, 100, 0, 99, 0⟩]), (true, [⟨1, 100, 0, 0, 100⟩]),
    (true, [⟨1, 100, 0, 0, 99⟩]), (true, [⟨1, 100, 0, 0, 0⟩, ⟨1, 50, 0, 0, 0⟩]),
    (true, [⟨1, 100, 1, 2, 3⟩, ⟨2, 500, 7, 0, 0⟩]), (true, [⟨2, 500, 7, 0, 0⟩, ⟨1, 100, 1, 2, 3⟩]),
    (true, [⟨1, 100, 0, 0, 0⟩, ⟨3, 100, 0, 0, 0⟩]), (false, [⟨3, 100, 0, 0, 7⟩, ⟨4, 1, 0, 0, 0⟩]),
    (false, [⟨4, 1, limit - 1, 0, 0⟩]), (false, [⟨4, 1, limit, 0, 0⟩]), (true, many 20), (true, many 21)]
  let mut out := #[]
  for (incoming, lines) in lists do
    let sum := (total incoming lines).toNat
    for amount in ([sum, sum + 1, sum - 1] : List Nat) do
      if 0 < amount && amount ≤ limit then
        let answer := match allocate page incoming amount lines with
          | none => Json.str "invalid"
          | some sent => Json.arr (sent.map lineJson).toArray
        out := out.push <| vector (Json.mkObj [("incoming", incoming), ("amount", amount),
          ("page", Json.arr (page.map fun a => Json.mkObj [("id", a.id), ("incoming", a.incoming),
            ("balance", a.balance)]).toArray), ("lines", Json.arr (lines.map lineJson).toArray)]) answer
  return out

def writeOffCases : Array Json := Id.run do
  let mut out := #[]
  for incoming in [true, false] do
    for payable in [true, false] do
      for balance in ([1, 1000] : List Nat) do
        for reason in ["UNCOLLECTIBLE", "FORGIVEN", "", "OTHER"] do
          let answer := match writeOff incoming payable balance reason with
            | none => Json.str "invalid"
            | some (amount, reason) => Json.mkObj [("amount", amount), ("reason", reason)]
          out := out.push <| vector (Json.mkObj [("incoming", incoming), ("payable", payable), ("balance", balance),
            ("reason", reason)]) answer
  return out

def rowJson (r : Row) : Json :=
  Json.mkObj [("debit", r.debit), ("minus", r.minus), ("whole", r.whole), ("cents", toJson r.cents),
    ("reference", r.reference)]

def statementCases : Array Json := Id.run do
  let good : Row := ⟨false, false, 12, some [3, 4], "SINTETICO-1"⟩
  let paid : Row := ⟨true, true, 7, none, "SINTETICO-2"⟩
  let cents : List (Option (List Nat)) := [none, some [], some [0], some [5], some [0, 0], some [0, 1], some [5, 0],
      some [1, 2, 3]]
  let mut lists : List (List Row) := [[], [good], [paid], [good, paid], [paid, good], [good, good],
    [good, { paid with reference := good.reference }], [good, { paid with minus := false }, paid]]
  for debit in [true, false] do
    for minus in [true, false] do
      for whole in ([0, 1, 9999999999, 10000000000] : List Nat) do
        for c in cents do
          lists := lists ++ [[{ good with debit, minus, whole, cents := c }]]
  for reference in ["A2345", "A23456", "a23456", "A2345b", "-A23456", "_23456", "0_----", "A 23456", "A.23456",
      String.ofList (List.replicate 64 'Z'), String.ofList (List.replicate 65 'Z')] do
    lists := lists ++ [[{ good with reference }], [paid, { good with reference }]]
  for n in ([500, 501] : List Nat) do
    lists := lists ++ [(List.range n).map fun i => ⟨false, false, 1, none, "LINHA-" ++ toString i⟩]
  let mut out := #[]
  for rows in lists do
    let answer := match readRows rows with
      | none => Json.str "invalid"
      | some found => Json.arr (found.map fun e =>
          Json.arr #[toJson e.line, toJson (if e.incoming then "IN" else "OUT"), toJson e.amount,
              toJson e.reference]).toArray
    out := out.push <| vector (Json.mkObj [("rows", Json.arr (rows.map rowJson).toArray)]) answer
  return out

def vectors : List Vectors := [
  ⟨"fis4/bank-allocation", ["B-BR-FIS-281"], allocationCases⟩,
  ⟨"fis4/write-off", ["B-BR-FIS-281"], writeOffCases⟩,
  ⟨"fis4/ofx-rows", ["B-BR-FIS-283"], statementCases⟩]

end Abastevo.Fis4Settlement
