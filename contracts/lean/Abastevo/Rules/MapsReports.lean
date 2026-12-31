import Abastevo.Kernel.Contract

/-! What a person may say about a charger (`docs/product/map/reports-routing-guidance.md`, B-BR-MAP21-01 and 02): a
dated observation about the site, one equipment or one connector. That the connection group is of this site and has one
unit is checked by the database, with its own tests. -/

namespace Abastevo.MapsReports

open Lean (Json toJson)

/-- An identity as it came: absent, not a UUID or one. -/
inductive Id | absent | malformed | uuid
  deriving DecidableEq, Repr

/-- `OperationalEvent`. The instants are seconds of one clock. -/
structure Event where
  event : String := "WORKED"
  scope : String := "SITE"
  group : Id := .absent
  at_ : Int := 0
  deriving DecidableEq

def seen : List String := ["WORKED", "DID_NOT_WORK", "IN_USE", "ACCESS_RESTRICTED"]

/-- `ValidateOperationalEvent`. A report of a price or an experience has no event. -/
def accepted (event : Option Event) (place : Id) (now : Int) : Bool :=
  match event with
  | none => true
  | some e =>
    place == .uuid && seen.contains e.event &&
      (if e.scope = "SITE" then e.group == .absent
        else if e.scope = "EQUIPMENT" ∨ e.scope = "CONNECTOR" then e.group == .uuid
        else false) &&
      decide (e.at_ ≤ now)

/-- Only the four things that a person can see are accepted, never "available" or another promise, and never about the
future. A report does not expire: what was accepted once is accepted at any later time, with the same date. A report
without an event is not touched. -/
@[rule "B-BR-MAP21-01"]
theorem a_report_is_a_dated_observation (e : Event) (place : Id) (now later : Int) (after : now ≤ later) :
    (accepted (some e) place now = true → e.event ∈ seen ∧ e.at_ ≤ now ∧ accepted (some e) place later = true) ∧
      accepted none place now = true := by
  refine ⟨fun h => ?_, rfl⟩
  simp only [accepted, Bool.and_eq_true, List.contains_iff_mem, decide_eq_true_eq] at h ⊢
  exact ⟨h.1.1.2, h.2, h.1, by omega⟩

/-- A report always names a real charging place. About the site it names no part of it; about an equipment or a
connector it names the group of the source. Nothing else can be reported about. -/
@[rule "B-BR-MAP21-02"]
theorem a_report_names_what_was_seen (e : Event) (place : Id) (now : Int) (h : accepted (some e) place now = true) :
    place = .uuid ∧ e.at_ ≤ now ∧
      (e.scope = "SITE" ∧ e.group = .absent ∨ (e.scope = "EQUIPMENT" ∨ e.scope = "CONNECTOR") ∧ e.group = .uuid) := by
  simp only [accepted, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at h
  obtain ⟨⟨⟨place_, _⟩, scope⟩, time⟩ := h
  refine ⟨place_, time, ?_⟩
  split at scope
  · rename_i site; exact .inl ⟨site, by simpa using scope⟩
  · split at scope
    · rename_i part; exact .inr ⟨part, by simpa using scope⟩
    · cases scope

/-! ### Cases for the code -/

def Id.code : Id → String
  | absent => "ABSENT" | malformed => "MALFORMED" | uuid => "UUID"

def cases : Array Json :=
  let one (event : Option Event) (place : Id) (now : Int) :=
    let written := match event with
      | none => Json.null
      | some e => Json.mkObj [("event", e.event), ("scope", e.scope), ("group", e.group.code), ("at", toJson e.at_)]
    vector (Json.mkObj [("event", written), ("place", place.code), ("now", toJson now)]) (accepted event place now)
  let ids := [Id.absent, .malformed, .uuid]
  let base : Event := {}
  let events := (seen ++ ["", "AVAILABLE", "worked", "RESERVED"]).map fun event => one (some { base with event })
      .uuid 100
  let scopes := ["SITE", "EQUIPMENT", "CONNECTOR", "", "STATION", "site"].flatMap fun scope => ids.flatMap fun group =>
    ids.map fun place => one (some { base with scope, group }) place 100
  let times := [-315360000, 0, 99, 100, 101, 86400].map fun at_ => one (some { base with at_ }) .uuid 100
  (ids.map (one none · 100) ++ events ++ scopes ++ times).toArray

def vectors : List Vectors := [⟨"maps/charger-report", ["B-BR-MAP21-01", "B-BR-MAP21-02"], cases⟩]

end Abastevo.MapsReports
