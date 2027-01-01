import Abastevo.Kernel.Contract

/-! What the phone of a driver measures and types (`docs/product/driver-suite/README.md`, B-BR-DRV-02 and -10, and
"Typed numbers" of `mobile-hub.md`). Positions are whole metres along one meridian. -/

namespace Abastevo.VehiclesDevice

open Lean

/-! ### Typed money and km (B-BR-DRV-02) -/

def isMark (c : Char) : Bool := c == ',' || c == '.'
def other (c : Char) : Char := if c == ',' then '.' else ','
def number (digits : List Char) : Nat := digits.foldl (fun n c => 10 * n + (c.toNat - 48)) 0

/-- What is before the last sign, the sign and what is after it. -/
def splitLast : List Char → Option (List Char × Char × List Char)
  | [] => none
  | c :: cs => match splitLast cs with
    | some (before, sign, after) => some (c :: before, sign, after)
    | none => if isMark c then some ([], c, cs) else none

def groups (sign : Char) : List Char → List (List Char)
  | [] => [[]]
  | c :: cs => if c = sign then [] :: groups sign cs else match groups sign cs with
    | g :: gs => (c :: g) :: gs
    | [] => [[c]]

/-- Complete groups of three after a first group of one to three digits without a leading zero. -/
def grouped (text : List Char) (sign : Char) : Bool := match groups sign text with
  | first :: rest => !rest.isEmpty && decide (1 ≤ first.length ∧ first.length ≤ 3) && first.head? != some '0' &&
      first.all Char.isDigit && rest.all fun g => g.all Char.isDigit && g.length == 3
  | [] => false

def bounded (maximum n : Nat) : Option Nat := if maximum < n then none else some n

/-- Whole part and decimals: too many decimals and groups that are not complete are refused. -/
def read (decimals maximum : Nat) (before : List Char) (sign : Char) (after : List Char) : Option Nat :=
  if decimals < after.length then none
  else if before.all Char.isDigit || grouped before (other sign) then
    bounded maximum (number (before.filter Char.isDigit) * 10 ^ decimals +
      number after * 10 ^ (decimals - after.length))
  else none

/-- `DriverWorkInput.scaled` after the spaces are taken away. -/
def typed (decimals maximum : Nat) (region : Char) (text : List Char) : Option Nat :=
  if 32 < text.length ∨ !text.any Char.isDigit then none
  else if !text.all fun c => c.isDigit || isMark c then none
  else match splitLast text with
    | none => bounded maximum (number text * 10 ^ decimals)
    | some (before, sign, after) =>
      if sign = region ∨ text.contains ',' && text.contains '.' then read decimals maximum before sign after
      else if grouped text sign then bounded maximum (number (text.filter Char.isDigit) * 10 ^ decimals)
      else read decimals maximum before sign after

theorem digit_is_no_mark {c : Char} (h : c.isDigit = true) : isMark c = false := by
  cases k : isMark c with
  | false => rfl
  | true =>
    simp only [isMark, Bool.or_eq_true, beq_iff_eq] at k
    rcases k with e | e <;> subst e <;> exact absurd h (by decide)

theorem splitLast_digits (text : List Char) (h : text.all Char.isDigit = true) : splitLast text = none := by
  induction text with
  | nil => rfl
  | cons c cs ih =>
    simp only [List.all_cons, Bool.and_eq_true] at h
    simp [splitLast, ih h.2, digit_is_no_mark h.1]

theorem splitLast_one_sign (before after : List Char) (sign : Char) (s : isMark sign = true)
    (a : after.all Char.isDigit = true) :
    splitLast (before ++ sign :: after) = some (before, sign, after) := by
  induction before with
  | nil => simp [splitLast, splitLast_digits after a, s]
  | cons c cs ih => simp [splitLast, ih]

/-- An empty field, a word, a minus sign or an amount above the limit is refused; nothing is read as zero and nothing
is cut down to the limit. -/
@[rule "B-BR-DRV-02"]
theorem what_is_not_a_number_is_refused (decimals maximum : Nat) (region : Char) (text : List Char) (n : Nat)
    (h : typed decimals maximum region text = some n) :
    n ≤ maximum ∧ (∃ c ∈ text, c.isDigit = true) ∧ ∀ c ∈ text, c.isDigit = true ∨ isMark c = true := by
  unfold typed at h
  split at h; · contradiction
  rename_i some_
  split at h; · contradiction
  rename_i only
  have limit : ∀ m, bounded maximum m = some n → n ≤ maximum := by
    intro m e; unfold bounded at e; split at e; · contradiction
    simp only [Option.some.injEq] at e; omega
  have part : ∀ b s a, read decimals maximum b s a = some n → n ≤ maximum := by
    intro b s a e; unfold read at e; split at e; · contradiction
    split at e
    · exact limit _ e
    · contradiction
  refine ⟨?_, ?_, ?_⟩
  · split at h
    · exact limit _ h
    · split at h
      · exact part _ _ _ h
      · split at h
        · exact limit _ h
        · exact part _ _ _ h
  · simp only [not_or, Bool.not_eq_true', Bool.not_eq_false] at some_
    exact List.any_eq_true.1 some_.2
  · simp only [Bool.not_eq_true', Bool.not_eq_false, List.all_eq_true, Bool.or_eq_true] at only
    exact only

/-- One sign alone, with digits around it. The sign of the region is the decimal mark, always. The other sign is too,
unless it makes complete groups of three. So "12.50" is 12,50 in Brazil and never 1.250,00, and a third decimal of a
real is refused instead of dropped. -/
@[rule "B-BR-DRV-02"]
theorem one_sign_alone_is_decimal_unless_it_makes_groups (decimals maximum : Nat) (region sign : Char)
    (before after : List Char) (s : isMark sign = true) (b : before.all Char.isDigit = true)
    (a : after.all Char.isDigit = true) (short : before.length + after.length ≤ 31)
    (some_ : before ≠ [] ∨ after ≠ []) (k : sign = region ∨ grouped (before ++ sign :: after) sign = false) :
    typed decimals maximum region (before ++ sign :: after) =
      if decimals < after.length then none
      else bounded maximum (number before * 10 ^ decimals + number after * 10 ^ (decimals - after.length)) := by
  have digits : (before ++ sign :: after).any Char.isDigit = true := by
    rw [List.any_eq_true]
    rcases some_ with e | e
    · obtain ⟨c, cs, rfl⟩ := List.exists_cons_of_ne_nil e
      exact ⟨c, by simp, List.all_eq_true.1 b c (by simp)⟩
    · obtain ⟨c, cs, rfl⟩ := List.exists_cons_of_ne_nil e
      exact ⟨c, by simp, List.all_eq_true.1 a c (by simp)⟩
  have only : ((before ++ sign :: after).all fun c => c.isDigit || isMark c) = true := by
    rw [List.all_eq_true]; intro c m
    rcases List.mem_append.1 m with m | m
    · simp [List.all_eq_true.1 b c m]
    · rcases List.mem_cons.1 m with m | m
      · subst m; simp [s]
      · simp [List.all_eq_true.1 a c m]
  have length : ¬(32 < (before ++ sign :: after).length ∨
      (!(before ++ sign :: after).any Char.isDigit) = true) := by
    rw [digits]; simp; omega
  have whole : before.filter Char.isDigit = before := List.filter_eq_self.2 (List.all_eq_true.1 b)
  have part : read decimals maximum before sign after = if decimals < after.length then none
      else bounded maximum (number before * 10 ^ decimals + number after * 10 ^ (decimals - after.length)) := by
    unfold read; rw [whole, b]; simp
  unfold typed; rw [ite_eq_right length, only, splitLast_one_sign before after sign s a]
  simp only [Bool.not_true, Bool.false_eq_true, ite_false]
  split
  · exact part
  · rename_i no
    rcases k with k | k
    · exact absurd (.inl k) no
    · rw [k]; simpa using part

/-! ### Distance from the positions of the phone (B-BR-DRV-10) -/

structure Policy where
  accuracy : Nat := 30
  age : Nat := 10000
  gap : Nat := 10000
  /-- Metres per second. -/
  speed : Nat := 100
  drift : Nat := 5
  deriving Repr

structure Fix where
  valid : Bool := true
  at_ : Int
  accuracy : Nat := 5
  boot : Nat := 1
  time : Nat
  deriving DecidableEq, Repr

structure Track where
  last : Option Fix := none
  anchor : Int := 0
  total : Nat := 0
  accepted : Nat := 0
  rejected : List String := []
  gap : Bool := false
  deriving Repr

def distance (a b : Int) : Nat := (b - a).natAbs

/-- Why a position cannot be used by itself, whatever came before it. -/
def bad (p : Policy) (f : Fix) (boot now : Nat) : Option String :=
  if !f.valid then some "invalid-fix"
  else if f.boot ≠ boot then some "fix-boot-mismatch"
  else if now < f.time then some "future-fix"
  else if p.age < now - f.time then some "stale-fix"
  else if p.accuracy < f.accuracy then some "poor-accuracy"
  else none

def Track.refuse (t : Track) (boot : Nat) (reason : String) : Track :=
  { t with rejected := t.rejected ++ [reason], gap := t.gap || t.last.any fun l => l.boot != boot }

/-- `DriverGpsQuality.append`; `boot` and `now` are the clock of the phone when the position arrives. -/
def Track.append (p : Policy) (t : Track) (f : Fix) (boot now : Nat) : Track :=
  match bad p f boot now with
  | some reason => t.refuse boot reason
  | none =>
    let fresh (gap : Bool) : Track :=
      { t with last := some f, anchor := f.at_, accepted := t.accepted + 1, gap := gap }
    match t.last with
    | none => fresh t.gap
    | some l =>
      if l.boot ≠ f.boot then fresh true
      else if f.time ≤ l.time then t.refuse boot "out-of-order"
      else if p.gap < f.time - l.time then fresh true
      else if p.speed * (f.time - l.time) < distance l.at_ f.at_ * 1000 then t.refuse boot "impossible-jump"
      else if distance t.anchor f.at_ ≤ p.drift then
        { t with last := some f, accepted := t.accepted + 1 }
      else { fresh t.gap with total := t.total + distance t.anchor f.at_ }

/-- Distance grows only with a valid, recent and precise position, after another one of the same start of the phone,
without a gap between them, at a possible speed and beyond the drift of a car that stands still. -/
@[rule "B-BR-DRV-10"]
theorem distance_comes_only_from_good_positions (p : Policy) (t : Track) (f : Fix) (boot now : Nat)
    (h : (t.append p f boot now).total ≠ t.total) :
    f.valid = true ∧ f.boot = boot ∧ f.time ≤ now ∧ now ≤ f.time + p.age ∧ f.accuracy ≤ p.accuracy ∧
      p.drift < distance t.anchor f.at_ ∧ ∃ l, t.last = some l ∧ l.boot = f.boot ∧ l.time < f.time ∧
        f.time ≤ l.time + p.gap ∧ distance l.at_ f.at_ * 1000 ≤ p.speed * (f.time - l.time) := by
  unfold Track.append at h
  split at h; · exact absurd rfl h
  rename_i ok
  have good : f.valid = true ∧ f.boot = boot ∧ f.time ≤ now ∧ now ≤ f.time + p.age ∧ f.accuracy ≤ p.accuracy := by
    unfold bad at ok
    split at ok; · contradiction
    split at ok; · contradiction
    split at ok; · contradiction
    split at ok; · contradiction
    split at ok; · contradiction
    rename_i a b c d e
    exact ⟨by simpa using a, by simpa using b, by omega, by omega, by omega⟩
  simp only at h
  split at h; · exact absurd rfl h
  rename_i l before
  split at h; · exact absurd rfl h
  split at h; · exact absurd rfl h
  split at h; · exact absurd rfl h
  split at h; · exact absurd rfl h
  split at h; · exact absurd rfl h
  rename_i same later close slow far
  exact ⟨good.1, good.2.1, good.2.2.1, good.2.2.2.1, good.2.2.2.2, by omega, l, before, by simpa using same, by omega,
    by omega, by omega⟩

/-- Nothing is lost in silence: a position is either accepted or refused with its reason, a gap that was seen stays,
and the distance never goes down. -/
@[rule "B-BR-DRV-10"]
theorem every_position_is_counted_and_a_gap_stays (p : Policy) (t : Track) (f : Fix) (boot now : Nat) :
    let u := t.append p f boot now
    u.accepted + u.rejected.length = t.accepted + t.rejected.length + 1 ∧ (t.gap = true → u.gap = true) ∧
      t.total ≤ u.total := by
  have refused : ∀ r, (t.refuse boot r).accepted + (t.refuse boot r).rejected.length =
      t.accepted + t.rejected.length + 1 ∧ (t.gap = true → (t.refuse boot r).gap = true) ∧
      t.total ≤ (t.refuse boot r).total := by
    intro r; refine ⟨by simp [Track.refuse]; omega, fun g => by simp [Track.refuse, g], Nat.le_refl _⟩
  intro u; simp only [u]; unfold Track.append
  split; · exact refused _
  simp only
  split; · exact ⟨by simp only; omega, id, Nat.le_refl _⟩
  split; · exact ⟨by simp only; omega, fun _ => rfl, Nat.le_refl _⟩
  split; · exact refused _
  split; · exact ⟨by simp only; omega, fun _ => rfl, Nat.le_refl _⟩
  split; · exact refused _
  split
  · exact ⟨by simp only; omega, id, Nat.le_refl _⟩
  · exact ⟨by simp only; omega, id, by simp only; omega⟩

/-- How far the last accepted position is from the point where the distance was counted. -/
def Track.pending (t : Track) : Nat := match t.last with
  | none => 0
  | some l => distance t.anchor l.at_

/-- No position can add more road than the highest speed allows in the time since the last one. A tunnel, a restart of
the phone or a jump therefore never becomes kilometres. -/
@[rule "B-BR-DRV-10"]
theorem no_position_adds_more_than_the_highest_speed (p : Policy) (t : Track) (f : Fix) (boot now : Nat) :
    let u := t.append p f boot now
    let time := match t.last with
      | none => 0
      | some l => f.time - l.time
    1000 * (u.total + u.pending) ≤ 1000 * (t.total + t.pending) + p.speed * time := by
  intro u time; simp only [u, time]; unfold Track.append
  have refused : ∀ r, 1000 * ((t.refuse boot r).total + (t.refuse boot r).pending) = 1000 * (t.total + t.pending) := by
    intro r; rfl
  split; · rw [refused]; omega
  simp only
  split
  · rename_i start; simp [Track.pending, distance, start]
  · rename_i l before
    have was : t.pending = distance t.anchor l.at_ := by simp [Track.pending, before]
    rw [was]
    split; · simp only [Track.pending, distance]; omega
    split; · rw [refused, was]; omega
    split; · simp only [Track.pending, distance]; omega
    split; · rw [refused, was]; omega
    rename_i slow
    have way : distance t.anchor f.at_ ≤ distance t.anchor l.at_ + distance l.at_ f.at_ := by
      unfold distance; omega
    split
    · simp only [Track.pending]; omega
    · have zero : distance f.at_ f.at_ = 0 := by simp [distance]
      simp only [Track.pending, zero]; omega

/-! ### Cases for the code -/

def optNat : Option Nat → Json
  | none => Json.null
  | some n => n

def typedCases : Array Json :=
  let one (kind : String) (region : Char) (text : String) :=
    let clean := text.toList.filter fun c => !c.isWhitespace
    vector (Json.mkObj [("kind", kind), ("region", String.singleton region), ("text", text)])
      (optNat (if kind = "MONEY" then typed 2 1000000000000 region clean else typed 3 10000000000 region clean))
  let texts : List String :=
    [ "", " ", "0", "7", "12,50", "12.50", "12,5", "12.5", "12,505", "12.505", "12.5050", "1.250", "1,250", "1.250,00",
      "1,250.00", "1.250.000", "1,250,000", "1.25.000", "10.000", "10,000", "0.500", "0,500", "01.000", "1000.000",
      ",5", ".5", "5,", "5.", ",", ".", "-5", "+5", "1e3", "12a", "R$ 5", " 1 250,30 ", "1.250.00", "1,2,3", "1.2,3",
      "1.234.567,89", "1,234,567.89", "12.34.567,8", "1.234,567,8", "1234.567,8", "0.123,4", "00012,3",
      "10000000000", "10000000000,00", "10000000000,01", "9999999999,99", "10000000", "10000000,000", "10000000,001",
      "9.999.999,999", "99999999999999999999999999999999", "000000000000000000000000000000001", "1,234.567.890" ]
  (["MONEY", "KM"].flatMap fun k => [',', '.'].flatMap fun r => texts.map (one k r)).toArray

def trackCases : Array Json :=
  let one (fixes : List (Fix × Nat × Nat)) :=
    let t := fixes.foldl (fun t (f, boot, now) => t.append {} f boot now) ({} : Track)
    vector (Json.mkObj [("fixes", Json.arr (fixes.map fun (f, boot, now) => Json.mkObj
        [("valid", f.valid), ("at", f.at_), ("accuracy", f.accuracy), ("boot", f.boot), ("time", f.time),
         ("now_boot", boot), ("now", now)]).toArray)])
      (Json.mkObj [("distance", t.total), ("accepted", t.accepted), ("gap", t.gap),
        ("complete", !t.gap && t.rejected.isEmpty),
        ("rejected", Json.mkObj (t.rejected.eraseDups.map fun r => (r, (t.rejected.count r : Json))))])
  let good (m : Int) (time : Nat) : Fix × Nat × Nat := ({ at_ := m, time := time }, 1, time)
  let start : List (Fix × Nat × Nat) := [good 0 0, good 100 2000]
  let more (f : Fix) (boot now : Nat) := one (start ++ [(f, boot, now), good 200 6000])
  ([ one [], one [good 0 0], one start, one (start ++ [good 104 3000]), one (start ++ [good 105 3000]),
     one (start ++ [good 106 3000]), one (start ++ [good 103 3000, good 106 4000, good 100 5000]),
     one (start ++ [good 200 3000]), one (start ++ [good 201 3000]), one (start ++ [good 201 3000, good 201 3010]),
     one (start ++ [good 0 3000]), one (start ++ [good (-1) 3000]), one (start ++ [good 1099 11999]),
     one (start ++ [good 1100 12000]), one (start ++ [good 1100 12001]),
     one (start ++ [good 90000 12001, good 90100 13001]), one (start ++ [good 110 2000]),
     one (start ++ [good 110 1999]), one (start ++ [good 110 1999, good 120 1998, good 9000 2100, good 150 3000]),
     more { at_ := 150, time := 3000, valid := false } 1 3000, more { at_ := 150, time := 3000, accuracy := 30 } 1 3000,
     more { at_ := 150, time := 3000, accuracy := 31 } 1 3000, more { at_ := 150, time := 3000, accuracy := 0 } 1 3000,
     more { at_ := 150, time := 3000 } 1 13000, more { at_ := 150, time := 3000 } 1 13001,
     more { at_ := 150, time := 3000 } 1 2999, more { at_ := 150, time := 3000 } 1 3001,
     more { at_ := 150, time := 3000 } 2 3000, more { at_ := 150, time := 3000, boot := 2 } 1 3000,
     more { at_ := 150, time := 0, boot := 2 } 2 0, more { at_ := 150, time := 0, boot := 2, valid := false } 2 0,
     one (start ++ [({ at_ := 5000, time := 0, boot := 2 }, 2, 0),
       ({ at_ := 5050, time := 1000, boot := 2 }, 2, 1000)]),
     one [({ at_ := 0, time := 0, valid := false }, 1, 0), good 10 1000, good 60 2000] ]).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/typed-number", ["B-BR-DRV-02"], typedCases⟩,
    ⟨"vehicles/gps-track", ["B-BR-DRV-10"], trackCases⟩ ]

end Abastevo.VehiclesDevice
