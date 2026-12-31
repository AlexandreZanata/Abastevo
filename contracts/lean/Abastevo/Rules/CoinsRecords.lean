import Abastevo.Kernel.Contract

/-! Public official records: which company a record may name (`docs/product/vehicles-and-occurrences.md`,
B-BR-MEX-11). A wrong link would put an infraction on the page of an innocent station, so the proof is about what can
never bind. -/

namespace Abastevo.CoinsRecords

open Lean

/-! ### The company of a record (B-BR-MEX-11) -/

/-- One row of the Directory. The number stands for a full CNPJ. -/
structure Evidence where
  company : Nat
  station : Option Nat
  current : Bool
  active : Bool
  deriving DecidableEq, Repr

/-- A record of the source. `company` is `none` when its CNPJ is missing or badly written. -/
structure Record where
  company : Option Nat
  /-- The days of the observation and of the decision are real days. -/
  dated : Bool

inductive Decision | bound (station : Nat) | unmatched | ambiguous | wrongBranch | succession
  deriving DecidableEq, Repr

/-- The Directory rows of exactly this CNPJ that name a station. -/
def exact (company : Nat) (rows : List Evidence) : List Evidence :=
  rows.filter fun r => r.company = company && r.station.isSome

/-- `ResolveCurrentIdentity`. `otherBranch` says that the Directory knows another branch of the same company. -/
def resolve (record : Record) (rows : List Evidence) (otherBranch : Bool) : Decision :=
  match record.dated, record.company with
  | true, some c =>
    match exact c rows with
    | [] => if otherBranch then .wrongBranch else .unmatched
    | r :: rest =>
      if rest.all (·.station = r.station) then
        if (r :: rest).any (fun x => x.current && x.active) then .bound (r.station.getD 0) else .succession
      else .ambiguous
  | _, _ => .unmatched

/-- A record names a station only when the Directory has that station under the same full CNPJ, current and active. -/
@[rule "B-BR-MEX-11"]
theorem a_link_needs_the_full_current_identity (record : Record) (rows : List Evidence) (o : Bool) (s : Nat)
    (h : resolve record rows o = .bound s) :
    ∃ c, record.company = some c ∧ ∃ r ∈ rows, r.company = c ∧ r.station = some s ∧ r.current = true ∧
      r.active = true := by
  unfold resolve at h
  split at h
  · rename_i c _ hc
    refine ⟨c, hc, ?_⟩
    split at h
    · split at h <;> contradiction
    · rename_i r rest e
      split at h
      · rename_i same
        split at h
        · rename_i live
          injection h with h
          obtain ⟨x, m, p⟩ := List.any_eq_true.mp live
          simp only [Bool.and_eq_true] at p
          have first : r ∈ exact c rows := by rw [e]; simp
          have one : r.station.isSome := by
            have := (List.mem_filter.mp first).2
            simp only [Bool.and_eq_true] at this; exact this.2
          have q : r.station = some s := by
            obtain ⟨v, hv⟩ := Option.isSome_iff_exists.mp one
            rw [hv] at h ⊢; simpa using h
          have w : x ∈ exact c rows := by rw [e]; exact m
          have f := List.mem_filter.mp w
          simp only [Bool.and_eq_true, decide_eq_true_eq] at f
          refine ⟨x, f.1, f.2.1, ?_, p.1, p.2⟩
          rcases List.mem_cons.mp m with k | k
          · rw [k]; exact q
          · have := List.all_eq_true.mp same x k
            simp only [decide_eq_true_eq] at this
            rw [this]; exact q
        · contradiction
      · contradiction
  · contradiction

/-- Two stations under one CNPJ need a person: the record names none of them. -/
@[rule "B-BR-MEX-11"]
theorem two_stations_never_bind (record : Record) (rows : List Evidence) (o : Bool) (c : Nat) (a b : Evidence)
    (h : record.company = some c) (ha : a ∈ rows) (hb : b ∈ rows) (ca : a.company = c) (cb : b.company = c)
    (sa : a.station.isSome) (sb : b.station.isSome) (n : a.station ≠ b.station) (s : Nat) :
    resolve record rows o ≠ .bound s := by
  intro k
  have ma : a ∈ exact c rows := List.mem_filter.mpr ⟨ha, by simp [ca, sa]⟩
  have mb : b ∈ exact c rows := List.mem_filter.mpr ⟨hb, by simp [cb, sb]⟩
  unfold resolve at k
  rw [h] at k
  split at k
  · rename_i c' _ hc
    injection hc with hc; subst hc
    split at k
    · split at k <;> contradiction
    · rename_i r rest e
      rw [e] at ma mb
      split at k
      · rename_i same
        have all : ∀ x ∈ r :: rest, x.station = r.station := by
          intro x m
          rcases List.mem_cons.mp m with q | q
          · rw [q]
          · simpa using List.all_eq_true.mp same x q
        exact n ((all a ma).trans (all b mb).symm)
      · contradiction
  · contradiction

/-- Rows of another company, a branch of the same company included, change nothing: the same base, a similar name or a
near address is never a link. -/
@[rule "B-BR-MEX-11"]
theorem another_company_changes_nothing (record : Record) (rows other : List Evidence) (o : Bool)
    (h : ∀ r ∈ other, record.company ≠ some r.company) : resolve record (rows ++ other) o = resolve record rows o := by
  unfold resolve
  split
  · rename_i c _ hc
    have : exact c (rows ++ other) = exact c rows := by
      have none_ : exact c other = [] := by
        unfold exact
        rw [List.filter_eq_nil_iff]
        intro r m
        have := h r m
        simp only [hc, ne_eq, Option.some.injEq] at this
        simp [Ne.symm this]
      have both : exact c (rows ++ other) = exact c rows ++ exact c other := List.filter_append ..
      rw [both, none_, List.append_nil]
    simp only [this]
  · rfl

/-- A retired station is not the company of today: the record waits for a review instead of naming it. -/
@[rule "B-BR-MEX-11"]
theorem a_retired_station_is_not_named (record : Record) (rows : List Evidence) (o : Bool)
    (h : ∀ r ∈ rows, (r.current && r.active) = false) (s : Nat) : resolve record rows o ≠ .bound s := by
  intro k
  obtain ⟨c, _, r, m, _, _, x, y⟩ := a_link_needs_the_full_current_identity record rows o s k
  have := h r m
  simp [x, y] at this

/-! ### Cases for the code -/

def Decision.code : Decision → String × Option Nat
  | .bound s => ("bound", some s) | .unmatched => ("unmatched", none) | .ambiguous => ("ambiguous", none)
  | .wrongBranch => ("wrong_branch", none) | .succession => ("succession_review", none)

def optional (n : Option Nat) : Json := (n.map (toJson : Nat → Json)).getD Json.null

def evidenceJson (r : Evidence) : Json :=
  Json.mkObj [("company", toJson r.company), ("station", optional r.station), ("current", toJson r.current),
    ("active", toJson r.active)]

def resolveCase (record : Record) (rows : List Evidence) (o : Bool) : Json :=
  let d := (resolve record rows o).code
  vector (Json.mkObj [("company", optional record.company), ("dated", toJson record.dated),
      ("evidence", Json.arr (rows.map evidenceJson).toArray), ("other_branch", toJson o)])
    (Json.mkObj [("kind", toJson d.1), ("station", optional d.2)])

def resolveCases : Array Json :=
  let live : Evidence := ⟨1, some 1, true, true⟩
  let flags := [true, false].flatMap fun c => [true, false].map fun a => { live with current := c, active := a }
  let lists : List (List Evidence) := [[], [{ live with station := none }], [live, live],
    [live, { live with station := some 2 }], [live, { live with station := some 2, current := false }],
    [{ live with current := false }, live], [{ live with current := false }, { live with active := false }],
    [{ live with company := 2 }], [{ live with company := 3 }], [{ live with company := 2 }, live],
    [live, { live with company := 2, station := some 2 }], [live, { live with station := none }],
    [{ live with station := none, company := 2 }, { live with station := some 3 }]] ++ flags.map fun f => [f]
  let records : List Record := [⟨some 1, true⟩, ⟨some 1, false⟩, ⟨none, true⟩, ⟨some 2, true⟩]
  (records.flatMap fun r => lists.flatMap fun l => [true, false].map fun o => resolveCase r l o).toArray

def vectors : List Vectors :=
  [⟨"coins/record-company", ["B-BR-MEX-11"], resolveCases⟩]

end Abastevo.CoinsRecords
