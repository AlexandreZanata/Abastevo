import Abastevo.Kernel.Contract

/-! Fiscal: what a signed integration may do (`docs/enterprise/fiscal/clients.md`;
`internal/modules/fiscalissuance/domain/client`). The signature itself has no model. -/

namespace Abastevo.Fis1Client

open Lean

inductive Area | ledger | cash | schedule
  deriving DecidableEq, Repr

structure Scope where
  area : Area
  write : Bool
  deriving DecidableEq, Repr

namespace Scope
def code (s : Scope) : String :=
  (match s.area with | .ledger => "ledger" | .cash => "cash" | .schedule => "schedule") ++
      (if s.write then ".write" else ".read")
def all : List Scope :=
  [⟨.ledger, false⟩, ⟨.ledger, true⟩, ⟨.cash, false⟩, ⟨.cash, true⟩, ⟨.schedule, false⟩, ⟨.schedule, true⟩]
end Scope

inductive Need | any | one (s : Scope)
  deriving DecidableEq, Repr

/-- `RequiredScope`: an action that is not here does not exist for a signed client. -/
def needs (action : String) : Option Need :=
  match action with
  | "operations/read" => some .any
  | "overview/read" | "report/read" | "stock/history" | "stock/read" => some (.one ⟨.ledger, false⟩)
  | "entries/post" | "drafts/create" => some (.one ⟨.ledger, true⟩)
  | "cash/read" | "cash/movements" | "cash/history" => some (.one ⟨.cash, false⟩)
  | "cash/terms" | "cash/agenda" => some (.one ⟨.schedule, false⟩)
  | "cash/schedule" => some (.one ⟨.schedule, true⟩)
  | "cash/record" => some (.one ⟨.cash, true⟩)
  | _ => none

/-- The fourteen routes of the contract, and what each one asks for. -/
def routes : List (String × Need) :=
  [ ("overview/read", .one ⟨.ledger, false⟩), ("report/read", .one ⟨.ledger, false⟩),
    ("stock/read", .one ⟨.ledger, false⟩), ("stock/history", .one ⟨.ledger, false⟩),
    ("entries/post", .one ⟨.ledger, true⟩), ("drafts/create", .one ⟨.ledger, true⟩),
    ("cash/read", .one ⟨.cash, false⟩), ("cash/history", .one ⟨.cash, false⟩), ("cash/movements", .one ⟨.cash, false⟩),
    ("cash/record", .one ⟨.cash, true⟩), ("cash/terms", .one ⟨.schedule, false⟩),
        ("cash/agenda", .one ⟨.schedule, false⟩),
    ("cash/schedule", .one ⟨.schedule, true⟩), ("operations/read", .any) ]

/-- `Allowed`. -/
def allowed (granted : List Scope) (action : String) : Bool :=
  match needs action with
  | none => false
  | some .any => !granted.isEmpty
  | some (.one s) => granted.contains s

/-- `Covers`: may this grant learn that the company recorded such a write? -/
def covers (granted : List Scope) (action : String) : Bool :=
  match needs action with
  | some (.one s) => granted.any (·.area = s.area)
  | _ => false

/-- `ValidGrant`; a scope that is not in the list is `none`. -/
def validGrant (scopes : List (Option Scope)) (days : Int) : Bool :=
  decide (1 ≤ days) && decide (days ≤ 90) && decide (1 ≤ scopes.length) && decide (scopes.length ≤ 6) &&
    scopes.all (·.isSome) && decide scopes.Nodup

/-- `Proof.Current`: 60 seconds of difference to either side. -/
def current (signed now : Int) : Bool :=
  decide (0 < now) && decide (0 < signed) && decide (-60 ≤ signed - now) && decide (signed - now ≤ 60)

structure Activity where
  since : Int
  replays : Int
  refusals : Int
  quota : Int
  rate : Int
  deriving DecidableEq, Repr

def maxSafe : Int := 2 ^ 53 - 1

/-- `Activity.Valid`. -/
def Activity.valid (a : Activity) (start stop : Int) : Bool :=
  if a.since = 0 then decide (a = ⟨0, 0, 0, 0, 0⟩)
  else decide (0 < start) && decide (start ≤ a.since) && decide (a.since < stop) && decide (0 ≤ a.replays) &&
    decide (a.replays ≤ maxSafe) && decide (0 ≤ a.refusals) && decide (a.refusals ≤ maxSafe) && decide (0 ≤ a.quota) &&
    decide (a.quota ≤ a.refusals) && decide (0 ≤ a.rate) && decide (a.rate ≤ a.refusals - a.quota)

/-! ### Grants (B-BR-FIS-017) -/

/-- A grant lasts 1 to 90 days and names at least one known permission, none twice. -/
@[rule "B-BR-FIS-017"]
theorem grant_is_short_and_explicit (scopes : List (Option Scope)) (days : Int) :
    validGrant scopes days = true ↔
      1 ≤ days ∧ days ≤ 90 ∧ scopes ≠ [] ∧ scopes.length ≤ 6 ∧ (∀ s ∈ scopes, s ≠ none) ∧ scopes.Nodup := by
  have some_ : 1 ≤ scopes.length ↔ scopes ≠ [] := by cases scopes <;> simp
  have known : scopes.all (·.isSome) = true ↔ ∀ s ∈ scopes, s ≠ none := by
    simp [List.all_eq_true, Option.isSome_iff_ne_none]
  simp only [validGrant, Bool.and_eq_true, decide_eq_true_eq, some_, known, and_assoc]

/-- No permission gives another one: what a route needs is exactly in the grant, so reading never allows writing, and
cash never allows installments. -/
@[rule "B-BR-FIS-017" "B-BR-FIS-018"]
theorem each_permission_is_independent (granted : List Scope) (action : String) (s : Scope)
    (h : needs action = some (.one s)) : allowed granted action = true ↔ s ∈ granted := by
  simp [allowed, h]

/-! ### Calls (B-BR-FIS-018) -/

theorem needs_iff (action : String) (n : Need) : needs action = some n ↔ (action, n) ∈ routes := by
  constructor
  · intro h
    unfold needs at h
    split at h <;> first | (cases h; done) | (injection h with h; subst h; decide)
  · intro h
    simp only [routes, List.mem_cons, List.not_mem_nil, or_false, Prod.mk.injEq] at h
    rcases h with h | h | h | h | h | h | h | h | h | h | h | h | h | h <;> (obtain ⟨a, b⟩ := h; subst a; subst b; rfl)

/-- A signed client reaches the fourteen listed routes and nothing else, whatever it was granted. -/
@[rule "B-BR-FIS-018"]
theorem only_the_listed_routes_answer (granted : List Scope) (action : String) (h : allowed granted action = true) :
    ∃ n, (action, n) ∈ routes := by
  unfold allowed at h
  split at h
  · cases h
  · rename_i e; exact ⟨_, (needs_iff ..).1 e⟩
  · rename_i e; exact ⟨_, (needs_iff ..).1 e⟩

/-- The signature is good for one minute before and after the clock of the database. -/
@[rule "B-BR-FIS-018"]
theorem signature_lives_one_minute (signed now : Int) :
    current signed now = true ↔ 0 < now ∧ 0 < signed ∧ now - 60 ≤ signed ∧ signed ≤ now + 60 := by
  simp only [current, Bool.and_eq_true, decide_eq_true_eq]
  omega

/-! ### Confirming an operation (B-BR-FIS-193) -/

/-- Every grant may ask. It learns about its own area alone, by reading or by writing. -/
@[rule "B-BR-FIS-193"]
theorem every_grant_asks_about_its_own_area (granted : List Scope) (action : String) :
    (allowed granted "operations/read" = true ↔ granted ≠ []) ∧
      (covers granted action = true ↔ ∃ s, needs action = some (.one s) ∧ ∃ g ∈ granted, g.area = s.area) := by
  constructor
  · simp [allowed, needs]
  · unfold covers
    split
    · rename_i s h
      simp only [h, Option.some.injEq, Need.one.injEq, List.any_eq_true, decide_eq_true_eq]
      exact ⟨fun g => ⟨s, rfl, g⟩, fun ⟨_, e, g⟩ => e ▸ g⟩
    · rename_i h
      constructor
      · intro f; cases f
      · intro ⟨s, e, _⟩; exact absurd e (h s)

/-! ### Activity (B-BR-FIS-037) -/

/-- Before the first observation every counter is zero. After it, the calls refused for the allowance and for the
repeat limit are separate parts of all refusals. This is only the check of a row that was read; that every signed
request adds exactly one outcome belongs to the database, so the theorem does not carry the rule. -/
theorem refusals_hold_two_separate_parts (a : Activity) (start stop : Int) (h : a.valid start stop = true) :
    0 ≤ a.quota ∧ 0 ≤ a.rate ∧ a.quota + a.rate ≤ a.refusals ∧
      (a.since = 0 → a.replays = 0 ∧ a.refusals = 0) ∧ (a.since ≠ 0 → start ≤ a.since ∧ a.since < stop) := by
  unfold Activity.valid at h
  split at h
  · rename_i z
    have := of_decide_eq_true h
    subst this
    simp
  · rename_i z
    simp only [Bool.and_eq_true, decide_eq_true_eq] at h
    exact ⟨by omega, by omega, by omega, fun t => absurd t z, fun _ => by omega⟩

/-! ### Cases for the code -/

def actions : List String := routes.map (·.1) ++
  ["", "any", "clients/list", "clients/grant", "checkout", "cash/compare", "cash/reconcile", "parties/read",
      "operations/reads"]

/-- Every permission alone, none, two pairs and all of them. -/
def grants : List (List Scope) :=
  [] :: Scope.all.map (fun s => [s]) ++ [[⟨.ledger, false⟩, ⟨.cash, true⟩], [⟨.schedule, true⟩, ⟨.schedule, false⟩],
      Scope.all]

def accessCases : List Json := grants.flatMap fun g => actions.map fun (a : String) =>
  vector (Json.mkObj [("granted", toJson (g.map Scope.code)), ("action", a)])
    (Json.mkObj [("allowed", allowed g a), ("covers", covers g a)])

def grantCases : List Json :=
  let case (scopes : List (Option Scope)) (days : Int) : Json :=
    vector (Json.mkObj [("scopes", toJson (scopes.map fun s => s.elim "ledger" Scope.code)), ("days", days)])
      (validGrant scopes days)
  let one : List (Option Scope) := [some ⟨.ledger, false⟩]
  let six := Scope.all.map some
  (([-1, 0, 1, 2, 89, 90, 91, 365] : List Int).map (case one)) ++ Scope.all.map (fun s => case [some s] 30) ++
  [ case [] 30, case [none] 30, case (one ++ one) 30, case (one ++ [none]) 30, case six 90, case (six ++ one) 90,
    case (six.take 5 ++ one) 90, case (six.take 5) 90, case (six ++ [none]) 90 ]

def currentCases : List Json :=
  let runs : List (Int × Int) := (([-61, -60, -59, 0, 59, 60, 61] : List Int).map fun d => (1000 + d, 1000)) ++
    [(0, 0), (0, 30), (-1, 30), (30, 0), (30, -1), (1, 1), (1, 61), (1, 62)]
  runs.map fun ((signed, now) : Int × Int) =>
    vector (Json.mkObj [("signed", signed), ("now", now)]) (current signed now)

def activityCases : List Json :=
  let one (a : Activity) (start stop : Int) : Json :=
    vector (Json.mkObj [("n", toJson [a.since, a.replays, a.refusals, a.quota, a.rate]), ("start", start),
        ("end", stop)])
      (a.valid start stop)
  let a : Activity := ⟨150, 3, 9, 4, 5⟩
  ([a, ⟨0, 0, 0, 0, 0⟩, ⟨0, 1, 0, 0, 0⟩, ⟨0, 0, 1, 0, 0⟩, { a with rate := 6 }, { a with rate := 4 },
      { a with quota := 5 },
    { a with quota := 9, rate := 0 }, { a with quota := 10, rate := 0 }, { a with rate := -1 }, { a with quota := -1 },
    { a with replays := -1 }, { a with refusals := -1 }, { a with replays := maxSafe },
        { a with replays := maxSafe + 1 },
    { a with refusals := maxSafe }, { a with refusals := maxSafe + 1 }, { a with since := 99 }, { a with since := 100 },
    { a with since := 199 }, { a with since := 200 }, { a with since := -1 }] : List Activity).map (one · 100 200) ++
  [one a 0 200, one a (-5) 200, one ⟨0, 0, 0, 0, 0⟩ 0 0]

def vectors : List Vectors :=
  [ ⟨"fis1/client-access", ["B-BR-FIS-017", "B-BR-FIS-018", "B-BR-FIS-193"], accessCases.toArray⟩,
    ⟨"fis1/client-grant", ["B-BR-FIS-017"], grantCases.toArray⟩,
    ⟨"fis1/client-signature-age", ["B-BR-FIS-018"], currentCases.toArray⟩,
    ⟨"fis1/client-activity", ["B-BR-FIS-037"], activityCases.toArray⟩ ]

end Abastevo.Fis1Client
