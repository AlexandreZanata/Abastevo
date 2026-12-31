import Abastevo.Kernel.Contract

/-! The reporting day of a record (`docs/enterprise/business-rules.md` §5, BR-TIME-004). -/

namespace Abastevo.MoneyDay

open Lean

/-- A zone with one offset, in seconds east of UTC: the zones of Brazil since 2019. -/
structure Zone where
  name : String
  offset : Int
  deriving DecidableEq

/-- The local calendar day, counted from 1970-01-01. Instants are seconds from the same start. -/
def Zone.day (z : Zone) (at_ : Int) : Int := (at_ + z.offset) / 86400

/-- The first instant of a local day. -/
def Zone.start (z : Zone) (day : Int) : Int := day * 86400 - z.offset

structure Attribution where
  day : Int
  zone : Zone
  source : String

/-- `orgtime.AttributeReportingDay`. -/
def attributed (organization : Zone) (unit : Option Zone) (at_ : Int) : Attribution :=
  match unit with
  | some u => ⟨u.day at_, u, "unit"⟩
  | none => ⟨organization.day at_, organization, "organization"⟩

/-- A record is in a day exactly when its instant is from the local midnight that starts the
day, included, to the next one, excluded. The unit decides which midnight, and the
organization only when there is no unit. So each record is in one day and in no other. -/
@[rule "BR-TIME-004"]
theorem a_record_is_in_the_local_day_that_holds_its_instant (organization : Zone) (unit : Option Zone) (at_ day : Int) :
    (attributed organization unit at_).day = day ↔
      (unit.getD organization).start day ≤ at_ ∧ at_ < (unit.getD organization).start (day + 1) := by
  cases unit <;> simp only [attributed, Zone.day, Zone.start, Option.getD_some, Option.getD_none] <;> omega

/-- A day never starts before the one that is before it, so an ordered list stays ordered by day. -/
@[rule "BR-TIME-004"]
theorem a_later_record_is_never_in_an_earlier_day (organization : Zone) (unit : Option Zone) (first second : Int)
    (h : first ≤ second) :
    (attributed organization unit first).day ≤ (attributed organization unit second).day := by
  cases unit <;> simp only [attributed, Zone.day] <;> omega

/-! ### Cases for the code -/

def saoPaulo : Zone := ⟨"America/Sao_Paulo", -10800⟩
def cuiaba : Zone := ⟨"America/Cuiaba", -14400⟩
def rioBranco : Zone := ⟨"America/Rio_Branco", -18000⟩
def noronha : Zone := ⟨"America/Noronha", -7200⟩
def utc : Zone := ⟨"UTC", 0⟩

def dayCase (organization : Zone) (unit : Option Zone) (at_ : Int) : Json :=
  let a := attributed organization unit at_
  vector (Json.mkObj [("organization", organization.name), ("at", toJson at_),
      ("unit", match unit with | some u => Json.str u.name | none => Json.null)])
    (Json.mkObj [("day", toJson a.day), ("zone", a.zone.name), ("source", a.source)])

def dayCases : Array Json :=
  let pairs : List (Zone × Option Zone) := [(saoPaulo, none), (saoPaulo, some cuiaba), (cuiaba, some saoPaulo),
    (saoPaulo, some rioBranco), (rioBranco, some noronha), (noronha, none), (utc, none), (saoPaulo, some saoPaulo)]
  -- 2026-11-14 and 2027-01-01: a second before, at and after the local midnight, and the UTC midnight.
  (pairs.flatMap fun (organization, unit) => ([20771, 20819] : List Int).flatMap fun day =>
    let midnight := (unit.getD organization).start day
    [midnight - 1, midnight, midnight + 1, midnight + 43200, midnight + 86399, midnight + 86400, day * 86400].map
      (dayCase organization unit)).toArray

def vectors : List Vectors := [⟨"money/reporting-day", ["BR-TIME-004"], dayCases⟩]

end Abastevo.MoneyDay
