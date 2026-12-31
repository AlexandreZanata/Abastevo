import Abastevo.Kernel.Contract

/-! The private record of one charge (`docs/product/ev/README.md`, B-BR-EV-16). -/

namespace Abastevo.VehiclesLedger

open Lean

/-- What the owner typed. A number that is not known is `none`, never zero. -/
structure Charge where
  energyWh : Option Int
  totalCentavos : Option Int
  socStart : Option Int
  socEnd : Option Int
  odometerMetres : Option Int
  feesCentavos : Option Int
  tariffId : String
  tariffRevision : String
  deriving DecidableEq

def within (high : Int) : Option Int → Bool
  | none => true
  | some v => decide (0 ≤ v) && decide (v ≤ high)

def isHex (c : Char) : Bool := c.isDigit || ('a' ≤ c && c ≤ 'f')

/-- `validID`: 36 characters with the four dashes, small hexadecimal digits, and not the empty identifier. -/
def isId (s : String) : Bool :=
  let l := s.toList
  let digits := l.filter (· != '-')
  l.length == 36 && [8, 13, 18, 23].all (fun i => l[i]? == some '-') && digits.all isHex &&
    digits.length % 2 == 0 && s != "00000000-0000-0000-0000-000000000000"

/-- `NormalizeCharge` for a record with a valid owner, vehicle, time and note. -/
def keep (c : Charge) : Option Charge :=
  if within 1000000000 c.energyWh && within 1000000000000 c.totalCentavos && within 100 c.socStart &&
      within 100 c.socEnd && within 1000000000 c.odometerMetres && within 1000000000000 c.feesCentavos &&
      ((c.tariffId == "") == (c.tariffRevision == "")) && (c.tariffId == "" || isId c.tariffId)
  then some c else none

/-- A record is kept exactly as it was sent: what is not known stays unknown, and nothing is filled with zero. -/
@[rule "B-BR-EV-16"]
theorem a_charge_is_kept_as_it_was_sent (c kept : Charge) (h : keep c = some kept) : kept = c := by
  unfold keep at h; split at h <;> simp_all

/-- No number is asked for: a charge of which only the car and the time are known is kept. -/
@[rule "B-BR-EV-16"]
theorem every_measurement_may_be_missing : keep ⟨none, none, none, none, none, none, "", ""⟩ ≠ none := by decide

/-- The record names the exact edition of the tariff or no tariff, so that a later price never rewrites it. -/
@[rule "B-BR-EV-16"]
theorem a_tariff_comes_with_its_edition (c kept : Charge) (h : keep c = some kept) :
    kept.tariffId = "" ↔ kept.tariffRevision = "" := by
  have same := a_charge_is_kept_as_it_was_sent c kept h
  subst same
  unfold keep at h; split at h
  · rename_i ok; simp only [Bool.and_eq_true] at ok
    have pair := ok.1.2
    by_cases a : kept.tariffId = "" <;> by_cases b : kept.tariffRevision = "" <;> simp_all
  · simp at h

/-- The level of the battery, when it is known, is a percentage, and no amount or distance is negative. -/
@[rule "B-BR-EV-16"]
theorem the_level_is_a_percentage (c kept : Charge) (v : Int) (h : keep c = some kept)
    (known : kept.socStart = some v ∨ kept.socEnd = some v) : 0 ≤ v ∧ v ≤ 100 := by
  have same := a_charge_is_kept_as_it_was_sent c kept h
  subst same
  unfold keep at h; split at h
  · rename_i ok; simp only [Bool.and_eq_true] at ok
    rcases known with k | k <;> simp_all [within]
  · simp at h

def Charge.json (c : Charge) : Json := Json.mkObj
  [("energy_wh", toJson c.energyWh), ("total_centavos", toJson c.totalCentavos), ("soc_start", toJson c.socStart),
    ("soc_end", toJson c.socEnd), ("odometer_metres", toJson c.odometerMetres),
    ("fees_centavos", toJson c.feesCentavos), ("tariff_id", c.tariffId), ("tariff_revision", c.tariffRevision)]

def cases : Array Json :=
  let empty : Charge := ⟨none, none, none, none, none, none, "", ""⟩
  let full : Charge := ⟨some 38000, some 4200, some 20, some 80, some 12000000, some 300,
    "00000000-0000-4000-8000-000000000001", "revision-1"⟩
  let near (high : Int) : List (Option Int) := [none, some (-1), some 0, some 1, some high, some (high + 1)]
  let ids := ["", "00000000-0000-4000-8000-000000000001", "00000000-0000-0000-0000-000000000000", "tariff",
    "00000000-0000-4000-8000-00000000000A", "00000000-0000-4000-8000-00000000000g",
    "00000000-0000-4000-8000-0000000000011", "00000000-0000-4000-8000-00000000000",
    "0000000000000-4000-8000-000000000001"]
  let all := [empty, full].flatMap fun c =>
    [c] ++ (near 1000000000).map (fun v => { c with energyWh := v }) ++
    (near 1000000000000).map (fun v => { c with totalCentavos := v }) ++
    (near 100).map (fun v => { c with socStart := v }) ++ (near 100).map (fun v => { c with socEnd := v }) ++
    (near 1000000000).map (fun v => { c with odometerMetres := v }) ++
    (near 1000000000000).map (fun v => { c with feesCentavos := v }) ++
    ids.flatMap fun id => ["", "revision-1"].map fun edition => { c with tariffId := id, tariffRevision := edition }
  (all.map fun c => vector c.json (((keep c).map Charge.json).getD Json.null)).toArray

def vectors : List Vectors := [⟨"vehicles/charge-record", ["B-BR-EV-16"], cases⟩]

end Abastevo.VehiclesLedger
