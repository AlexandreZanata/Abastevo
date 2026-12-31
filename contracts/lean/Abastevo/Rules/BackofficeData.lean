import Abastevo.Kernel.Contract

/-! Backoffice: the account directory, Premium for some days (`docs/product/admin-accounts.md`) and the
workbook of enforcement (`docs/backend/anp-ingestion.md`). -/

namespace Abastevo.BackofficeData

open Lean

/-! ### The account directory (B-BR-ADM-13) -/

inductive Who | owner | reader | other
  deriving DecidableEq, Repr

def Who.code : Who → String | owner => "owner" | reader => "reader" | other => "other"

/-- `search` is how many characters the text has without the spaces around it, one byte each. -/
structure Page where
  who : Who
  search : Nat
  status : String
  access : String
  limit : Option Int

inductive Listed | forbidden | invalid | page (size : Int)
  deriving DecidableEq, Repr

/-- `Handler.RequireSession`, `Handler.searchAccounts` and `Service.ListAccounts`. -/
def list (p : Page) : Listed :=
  let size := p.limit.getD 20
  if p.who = .other then .forbidden
  else if size < 1 ∨ 100 < size then .invalid
  else if p.who ≠ .owner ∧ p.search = 0 then .invalid
  else if p.search ≠ 0 ∧ (p.search < 3 ∨ 254 < p.search) then .invalid
  else if p.status ∉ ["", "active", "suspended", "deleted"] then .invalid
  else if p.access ∉ ["", "paid", "granted", "none"] then .invalid
  else .page size

/-- An employee never browses: every page they read answers a search of three characters or more,
whatever the filters and the size that they ask for. -/
@[rule "ADM-13" "B-BR-ADM-13"]
theorem an_employee_reads_only_what_they_search (p : Page) (size : Int) (h : list p = .page size)
    (employee : p.who ≠ .owner) : p.who = .reader ∧ 3 ≤ p.search ∧ p.search ≤ 254 := by
  unfold list at h
  dsimp only at h
  split at h; · cases h
  split at h; · cases h
  split at h; · cases h
  split at h; · cases h
  rename_i a _ b c
  have : p.search ≠ 0 := fun e => b ⟨employee, e⟩
  refine ⟨?_, by omega, by omega⟩
  cases w : p.who
  · exact absurd w employee
  · rfl
  · exact absurd w a

/-- One page never has more than 100 accounts, for the owner too. -/
@[rule "ADM-13" "B-BR-ADM-13"]
theorem a_page_has_1_to_100_accounts (p : Page) (size : Int) (h : list p = .page size) : 1 ≤ size ∧ size ≤ 100 := by
  unfold list at h
  dsimp only at h
  split at h; · cases h
  split at h; · cases h
  split at h; · cases h
  split at h; · cases h
  split at h; · cases h
  split at h; · cases h
  injection h with h
  omega

/-! ### Premium for some days (B-BR-ADM-14). Times are seconds. -/

def day : Int := 86400
def longest : Int := 1825 * day

inductive Tier | pro | contributor | enterprise
  deriving DecidableEq, Repr

def Tier.code : Tier → String | pro => "PRO" | contributor => "CONTRIBUTOR" | enterprise => "ENTERPRISE"

/-- `grantWindow` for a request with days or with an end: the end that is stored, if accepted. -/
def grantEnd (now : Int) (tier : Tier) (days : Option Int) (until_ : Option Int) : Option (Option Int) :=
  match days with
  | some n => if tier ≠ .pro ∨ until_ ≠ none ∨ n < 1 ∨ 1825 < n then none else some (some (now + n * day))
  | none =>
    match until_ with
    | none => some none
    | some e => if now + 3600 ≤ e ∧ e ≤ now + longest then some (some e) else none

/-- Days are full days of the server clock, 1 to 1,825 of them, for Premium only and never next to
an end written by hand. -/
@[rule "B-BR-ADM-14"]
theorem days_become_full_days_of_premium (now n : Int) (tier : Tier) (until_ stored : Option Int)
    (h : grantEnd now tier (some n) until_ = some stored) :
    tier = .pro ∧ until_ = none ∧ stored = some (now + n * 86400) ∧ 1 ≤ n ∧ n ≤ 1825 := by
  unfold grantEnd at h
  dsimp only at h
  split at h
  · cases h
  · rename_i a
    injection h with h
    have ⟨p, b⟩ := not_or.mp a
    have ⟨q, r⟩ := not_or.mp b
    exact ⟨Decidable.not_not.mp p, Decidable.not_not.mp q, by rw [← h]; rfl, by omega, by omega⟩

/-- However the end is written, no grant that has one passes five years, nor is over already. -/
@[rule "B-BR-ADM-14"]
theorem an_end_is_ahead_and_within_five_years (now e : Int) (tier : Tier) (days until_ : Option Int)
    (h : grantEnd now tier days until_ = some (some e)) : now < e ∧ e ≤ now + 5 * 365 * 86400 := by
  cases days with
  | some n =>
    obtain ⟨_, _, s, low, high⟩ := days_become_full_days_of_premium now n tier until_ (some e) h
    injection s with s
    omega
  | none =>
    unfold grantEnd at h
    dsimp only at h
    split at h
    · cases h
    · split at h
      · rename_i c; injection h with h; injection h with h; unfold longest day at c; omega
      · cases h

/-! ### The workbook of enforcement (B-BR-ENF-02) -/

/-- `application.CheckEnforcementFall`. -/
def held (published rows : Nat) : Bool := !decide (published * 4 ≤ rows * 5)

/-- The edition is held exactly when it lost over a fifth of the published rows. -/
@[rule "B-BR-ENF-02"]
theorem held_when_over_a_fifth_is_missing (published rows : Nat) :
    held published rows = true ↔ published < 5 * (published - rows) := by
  simp only [held, Bool.not_eq_true', decide_eq_false_iff_not]
  omega

/-- A cumulative workbook that only grew always goes out, and so does the first one. -/
@[rule "B-BR-ENF-02"]
theorem a_workbook_that_grew_is_never_held (published rows : Nat) (grew : published ≤ rows) :
    held published rows = false := by
  simp only [held, Bool.not_eq_false', decide_eq_true_eq]
  omega

/-! ### Cases for the code -/

def listCases : Array Json :=
  let one (p : Page) : Json :=
    let (status, size) : Nat × Int := match list p with
      | .forbidden => (403, 0) | .invalid => (400, 0) | .page size => (200, size)
    vector (Json.mkObj [("who", p.who.code), ("search", p.search), ("status", p.status), ("access", p.access),
      ("limit", toJson p.limit)]) (Json.mkObj [("status", status), ("size", toJson size)])
  let people := [Who.owner, .reader, .other]
  (people.flatMap (fun who =>
      ([0, 1, 2, 3, 254, 255].map fun n => one ⟨who, n, "", "", none⟩) ++
      ([0, 1, 100, 101, -1].flatMap fun (limit : Int) => [0, 3].map fun n => one ⟨who, n, "", "", some limit⟩) ++
      (["active", "suspended", "deleted", "paid"].flatMap fun s =>
        ["", "paid", "granted", "none", "active"].flatMap fun a =>
          [0, 3].map fun n => one ⟨who, n, s, a, some 50⟩))).toArray

def grantCases : Array Json :=
  let now : Int := 1000000000
  let ends : List (Option Int) := [none, some 0, some 3599, some 3600, some day, some longest, some (longest + 1)]
  let lengths : List (Option Int) :=
    [none, some (-1), some 0, some 1, some 30, some 1825, some 1826, some 1000000000]
  ([Tier.pro, .contributor, .enterprise].flatMap fun tier => lengths.flatMap fun days =>
      ends.map fun e =>
        let answer := grantEnd now tier days (e.map (now + ·))
        vector (Json.mkObj [("tier", tier.code), ("days", toJson days), ("ends_in", toJson e)])
          (Json.mkObj [("accepted", answer.isSome), ("ends_in", toJson ((answer.getD none).map (· - now)))])).toArray

def fallCases : Array Json :=
  let pairs : List (Nat × Nat) :=
    [(0, 0), (0, 1), (1, 0), (1, 1), (4, 3), (5, 4), (5, 3), (6, 5), (6, 4), (100, 100), (100, 101), (100, 81),
      (100, 80), (100, 79), (100, 0), (101, 81), (101, 80), (99, 80), (99, 79), (500000, 400000), (500000, 399999)]
  (pairs.map fun (published, rows) =>
    vector (Json.mkObj [("published", published), ("rows", rows)]) (held published rows)).toArray

def vectors : List Vectors :=
  [ ⟨"backoffice/directory", ["ADM-13", "B-BR-ADM-13"], listCases⟩,
    ⟨"backoffice/grant-window", ["B-BR-ADM-14"], grantCases⟩,
    ⟨"backoffice/enforcement-fall", ["B-BR-ENF-02"], fallCases⟩ ]

end Abastevo.BackofficeData
