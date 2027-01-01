import Abastevo.Kernel.Contract

/-! Access: the commercial data API (`docs/enterprise/modules/commercial-api.md`). Times are seconds. -/

namespace Abastevo.AccessApi

open Lean

/-! ### The key (BR-API-005) -/

inductive KeyState | active | rotating | revoked
  deriving DecidableEq, Repr

def KeyState.code : KeyState → String | active => "ACTIVE" | rotating => "ROTATING" | revoked => "REVOKED"

structure Key where
  state : KeyState := .active
  issued : Nat := 100
  expires : Nat := 900
  /-- The end of the time in which a replaced key still works. -/
  overlap : Nat := 0
  scopes : List String := ["prices.read"]
  deriving Repr

/-- `KeyMetadata.LiveAt`. -/
def Key.live (k : Key) (now : Nat) : Bool :=
  decide (k.issued ≤ now) && decide (now < k.expires)
    && match k.state with | .active => true | .rotating => decide (now < k.overlap) | .revoked => false

structure Request where
  now : Nat := 500
  workspaceActive : Bool := true
  /-- The secret in the header is the one of this key. -/
  rightSecret : Bool := true
  addressAllowed : Bool := true
  key : Key := {}
  /-- Any of these scopes opens the route. -/
  needs : List String := ["prices.read"]
  /-- Calls that the answer consumes: 0, 1 or 5. -/
  cost : Nat := 1
  used : Nat := 0
  monthly : Nat := 1000
  /-- What the route itself answers. -/
  status : Nat := 200
  deriving Repr

inductive Answer | unauthorized | addressRefused | scopeDenied | quotaExceeded | route (status : Nat)
  deriving DecidableEq, Repr

/-- `Store.AuthenticateKey` and `DataHandler.authed`. -/
def answer (q : Request) : Answer :=
  if !q.workspaceActive || !q.rightSecret || !q.key.live q.now then .unauthorized
  else if !q.addressAllowed then .addressRefused
  else if !q.needs.isEmpty && !q.needs.any q.key.scopes.contains then .scopeDenied
  else if 0 < q.cost ∧ q.monthly < q.used + q.cost then .quotaExceeded
  else .route q.status

/-- A revoked key, or a replaced one after its overlap, reads nothing. -/
@[rule "BR-API-005"]
theorem a_revoked_or_replaced_key_reads_nothing (q : Request)
    (h : q.key.state = .revoked ∨ (q.key.state = .rotating ∧ q.key.overlap ≤ q.now)) :
    answer q = .unauthorized := by
  have dead : q.key.live q.now = false := by
    rcases h with h | ⟨h, late⟩
    · simp [Key.live, h]
    · have : ¬ q.now < q.key.overlap := by omega
      simp [Key.live, h, this]
  simp [answer, dead]

/-- A key opens only the routes of its own scopes. -/
@[rule "BR-API-005"]
theorem a_key_opens_only_its_scopes (q : Request) (status : Nat) (asks : q.needs ≠ [])
    (h : answer q = .route status) : ∃ scope ∈ q.needs, scope ∈ q.key.scopes := by
  unfold answer at h
  split at h; · simp at h
  split at h; · simp at h
  split at h; · simp at h
  · rename_i open_
    have : q.needs.isEmpty = false := by simpa using asks
    simpa [this] using open_

/-- `IsSubsetScopes`, which every rotation asks for. -/
def subset (parent child : List String) : Bool := child.all parent.contains

/-- The scopes after any number of rotations; a wider request changes nothing. -/
def rotate (wishes : List (List String)) (scopes : List String) : List String :=
  wishes.foldl (fun held wish => if subset held wish then wish else held) scopes

/-- However many rotations follow one another, a key never gains a scope. -/
@[rule "BR-API-005"]
theorem rotations_never_widen_the_scopes (wishes : List (List String)) (scopes : List String) :
    ∀ scope ∈ rotate wishes scopes, scope ∈ scopes := by
  induction wishes generalizing scopes with
  | nil => exact fun _ h => h
  | cons wish rest ih =>
    intro scope mem
    simp only [rotate, List.foldl_cons] at ih mem
    have := ih _ scope mem
    split at this
    · rename_i fits
      simp only [subset, List.all_eq_true] at fits
      simpa using fits scope this
    · exact this

/-- `NewAuthCache`: how long an instance may keep an answer about a key; zero is "not configured". -/
def keepFor (configured : Nat) : Nat := if configured = 0 then 20 else min configured 30

/-- `AuthCache.Get` after one `Put`. -/
def remembers (configured kept now : Nat) (forgotten : Bool) : Bool :=
  !forgotten && decide (now < kept + keepFor configured)

/-- Whatever the configuration says, thirty seconds after a revocation no instance still accepts the key. -/
@[rule "BR-API-005"]
theorem a_revocation_reaches_every_instance_in_thirty_seconds (configured kept revoked now : Nat)
    (before : kept ≤ revoked) (later : revoked + 30 ≤ now) : remembers configured kept now false = false := by
  have short : keepFor configured ≤ 30 := by unfold keepFor; split <;> omega
  have : ¬ now < kept + keepFor configured := by omega
  simp [remembers, this]

/-! ### The monthly quota (BR-API-007) -/

/-- What the workspace consumed after this answer: only a 200 counts. -/
def consumed (q : Request) : Nat := if answer q = .route 200 then q.used + q.cost else q.used

/-- The requests of one month, one behind the other. -/
def month (requests : List Request) (monthly used : Nat) : Nat :=
  requests.foldl (fun used q => consumed { q with monthly, used }) used

theorem served_only_with_room (q : Request) (status : Nat) (h : answer q = .route status) :
    q.cost = 0 ∨ q.used + q.cost ≤ q.monthly := by
  unfold answer at h
  iterate 4 (split at h; · simp at h)
  omega

/-- The month never passes its limit. -/
@[rule "BR-API-007"]
theorem the_month_never_passes_its_limit (requests : List Request) (monthly used : Nat) (start : used ≤ monthly) :
    month requests monthly used ≤ monthly := by
  induction requests generalizing used with
  | nil => exact start
  | cons q rest ih =>
    apply ih
    show consumed { q with monthly, used } ≤ monthly
    unfold consumed
    split
    · rename_i served
      have := served_only_with_room _ _ served
      simp only at this ⊢; omega
    · exact start

/-- An answer that is not a 200 costs nothing. -/
@[rule "BR-API-007"]
theorem only_a_complete_answer_costs (q : Request) (h : q.status ≠ 200) : consumed q = q.used := by
  have : answer q ≠ .route 200 := by
    unfold answer
    repeat (split; · simp)
    simpa using h
  simp [consumed, this]

/-- With the month used up, reading the usage and the sandbox still works: they cost nothing. -/
@[rule "BR-API-007"]
theorem a_free_route_has_no_limit (q : Request) (free : q.cost = 0) : answer q ≠ .quotaExceeded := by
  unfold answer
  repeat (split; · simp)
  split
  · rename_i over; omega
  · simp

/-! ### The paid term (BR-API-011) -/

inductive Contract | active | pastDue | cancelled | other
  deriving DecidableEq, Repr

def Contract.code : Contract → String
  | active => "active" | pastDue => "past_due" | cancelled => "cancelled" | other => "incomplete"

structure Term where
  contract : Contract
  /-- `starter`, `business` or `scale`. -/
  paidPlan : Bool := true
  /-- A provider contract is bound to the workspace. -/
  bound : Bool := true
  /-- The current term; no start is "nothing was paid". -/
  start : Nat := 100
  end_ : Nat := 200
  refunded : Int := 0
  price : Int := 9990
  deriving Repr

/-- `SubscriptionAccess`: whether the paid plan is open, and the state that the console shows. -/
def access (t : Term) (now : Nat) : Bool × String :=
  let shown := t.contract.code
  if !t.paidPlan ∨ t.price ≤ 0 ∨ t.contract = .other then (false, shown)
  else if !t.bound ∨ t.start = 0 ∨ now < t.start ∨ t.end_ ≤ now then
    (false, if t.contract = .active then "processing" else shown)
  else if t.price ≤ t.refunded then (false, if t.contract ≠ .cancelled then "reversed" else shown)
  else (decide (0 ≤ t.refunded), shown)

/-- Only a bound contract with a paid term that runs now and is not given back opens a paid plan. -/
@[rule "BR-API-011"]
theorem a_paid_plan_needs_a_paid_term_that_runs_now (t : Term) (now : Nat) (h : (access t now).1 = true) :
    t.bound = true ∧ t.start ≠ 0 ∧ t.start ≤ now ∧ now < t.end_ ∧ 0 ≤ t.refunded ∧ t.refunded < t.price := by
  unfold access at h
  simp only at h
  split at h; · simp at h
  split at h; · simp at h
  split at h; · simp at h
  · rename_i _ runs whole
    simp only [decide_eq_true_eq] at h
    simp only [Bool.not_eq_eq_eq_not, Bool.not_true, not_or] at runs
    refine ⟨by simpa using runs.1, runs.2.1, by omega, by omega, h, by omega⟩

/-- A full refund closes the paid plan at once, in every state of the contract. -/
@[rule "BR-API-011"]
theorem a_full_refund_closes_the_plan (t : Term) (now : Nat) (h : t.price ≤ t.refunded) :
    (access t now).1 = false := by
  simp only [access, h, ↓reduceIte]
  split
  · rfl
  · split <;> rfl

/-- Who cancels keeps the days that they paid for, up to the last one. -/
@[rule "BR-API-011"]
theorem a_cancellation_keeps_the_paid_days (t : Term) (now : Nat) (contract : t.contract = .cancelled)
    (paid : t.paidPlan = true ∧ t.bound = true) (term : t.start ≠ 0 ∧ t.start ≤ now ∧ now < t.end_)
    (kept : 0 ≤ t.refunded ∧ t.refunded < t.price) : (access t now).1 = true := by
  have a : ¬ t.price ≤ 0 := by omega
  have b : ¬ t.price ≤ t.refunded := by omega
  have c : ¬ now < t.start := by omega
  have d : ¬ t.end_ ≤ now := by omega
  simp [access, contract, paid.1, paid.2, term.1, a, b, c, d, kept.1]

/-! ### How far back a plan reads (BR-API-012) -/

structure Day where
  year : Nat
  month : Nat
  day : Nat
  deriving DecidableEq, Repr

def leap (y : Nat) : Bool := y % 4 == 0 && (y % 100 != 0 || y % 400 == 0)

def daysIn (year month : Nat) : Nat :=
  if month = 2 then (if leap year then 29 else 28)
  else if month = 4 ∨ month = 6 ∨ month = 9 ∨ month = 11 then 30 else 31

/-- Months since the year zero. -/
def Day.index (d : Day) : Nat := d.year * 12 + (d.month - 1)

/-- `time.AddDate` with months: a day that the month does not have falls into the next one. -/
def monthsBefore (today : Day) (n : Nat) : Day :=
  let index := today.index - n
  let year := index / 12
  let month := index % 12 + 1
  let days := daysIn year month
  if today.day ≤ days then ⟨year, month, today.day⟩ else ⟨year, month + 1, today.day - days⟩

/-- Four weeks before. -/
def fourWeeksBefore (today : Day) : Day :=
  if 28 < today.day then { today with day := today.day - 28 }
  else
    let index := today.index - 1
    let year := index / 12
    let month := index % 12 + 1
    ⟨year, month, today.day + daysIn year month - 28⟩

inductive Plan | developer | starter | business | scale
  deriving DecidableEq, Repr

namespace Plan
def all : List Plan := [.developer, .starter, .business, .scale]
def code : Plan → String
  | developer => "developer" | starter => "starter" | business => "business" | scale => "scale"
end Plan

/-- `Plan.HistoryFloor`: the oldest day that the plan reads; nothing is "all of it". -/
def floor (today : Day) : Plan → Option Day
  | .developer => some (fourWeeksBefore today)
  | .starter => some (monthsBefore today 6)
  | .business => some (monthsBefore today 24)
  | .scale => none

/-- The day is not before the same day `n` months ago. -/
theorem months_before_is_never_too_old (today : Day) (n : Nat) :
    let f := monthsBefore today n
    today.index - n < f.index ∨ (f.index = today.index - n ∧ f.day = today.day) := by
  intro f
  generalize same : today.index - n = index at *
  have split_ := Nat.div_add_mod index 12
  by_cases fits : today.day ≤ daysIn (index / 12) (index % 12 + 1)
  · have eq : f = ⟨index / 12, index % 12 + 1, today.day⟩ := by simp [f, monthsBefore, same, fits]
    rw [eq]
    exact Or.inr ⟨by simp only [Day.index]; omega, rfl⟩
  · have eq : f = ⟨index / 12, index % 12 + 1 + 1, today.day - daysIn (index / 12) (index % 12 + 1)⟩ := by
      simp [f, monthsBefore, same, fits]
    rw [eq]
    exact Or.inl (by simp only [Day.index]; omega)

/-- A paid plan never reads a week older than its six or twenty-four months. -/
@[rule "BR-API-012"]
theorem a_plan_never_reads_past_its_months (today : Day) (plan : Plan) (n : Nat)
    (depth : (plan = .starter ∧ n = 6) ∨ (plan = .business ∧ n = 24)) :
    ∃ f, floor today plan = some f
      ∧ (today.index - n < f.index ∨ (f.index = today.index - n ∧ f.day = today.day)) := by
  rcases depth with ⟨p, h⟩ | ⟨p, h⟩ <;> subst p <;> subst h <;>
    exact ⟨_, rfl, months_before_is_never_too_old today _⟩

/-- The free plan reads exactly the last twenty-eight days, also across the end of a month. -/
@[rule "BR-API-012"]
theorem the_free_plan_reads_twenty_eight_days (today : Day) :
    ∃ f, floor today .developer = some f ∧
      ((f.year = today.year ∧ f.month = today.month ∧ f.day + 28 = today.day) ∨
       (f.index = today.index - 1 ∧ f.day + 28 = today.day + daysIn f.year f.month)) := by
  refine ⟨_, rfl, ?_⟩
  unfold fourWeeksBefore
  split
  · exact Or.inl ⟨rfl, rfl, by simp only; omega⟩
  · refine Or.inr ⟨?_, ?_⟩
    · have := Nat.div_add_mod (today.index - 1) 12
      simp only [Day.index] at *
      omega
    · have : 28 ≤ daysIn ((today.index - 1) / 12) ((today.index - 1) % 12 + 1) := by
        unfold daysIn; repeat (split <;> try omega)
      simp only
      omega

/-! ### Page cursors (BR-API-015) -/

structure Cursor where
  /-- The number of the filters that made it; zero is none. -/
  filter : Nat
  made : Nat
  /-- The signature is right. -/
  genuine : Bool := true
  deriving Repr

/-- `httpapi.Open`: the place that the next page starts from, or an error. -/
def openCursor (c : Cursor) (filter now : Nat) : Bool :=
  c.genuine && c.filter != 0 && c.filter == filter && decide (now < c.made + 15 * 60)

/-- A cursor continues only the list that made it, and for fifteen minutes. -/
@[rule "BR-API-015"]
theorem a_cursor_only_continues_its_own_list (c : Cursor) (filter now : Nat) (h : openCursor c filter now = true) :
    c.genuine = true ∧ c.filter = filter ∧ now < c.made + 900 := by
  simp only [openCursor, Bool.and_eq_true, beq_iff_eq] at h
  exact ⟨h.1.1.1, h.1.2, by have := of_decide_eq_true h.2; omega⟩

def lastOf (rows : List Nat) : Nat := rows.getLastD 0

/-- One page: the rows after the last one, in the order of the whole key. -/
def page (rows : List Nat) (after : Nat) (limit : Nat) : List Nat := (rows.filter (after < ·)).take limit

/-- There is a cursor when rows are left behind the page; it is the last row that was given. -/
def more (rows : List Nat) (after limit : Nat) : Bool := decide (limit < (rows.filter (after < ·)).length)

/-- Follow the cursor until an answer has none. -/
def walk (rows : List Nat) (limit : Nat) : Nat → Nat → List Nat
  | 0, _ => []
  | steps + 1, after => page rows after limit ++
      if more rows after limit then walk rows limit steps (lastOf (page rows after limit)) else []

theorem last_is_there (l : List Nat) (h : l ≠ []) : lastOf l ∈ l := by
  rw [lastOf, List.getLastD_eq_getLast?, List.getLast?_eq_some_getLast h]
  exact List.getLast_mem h

theorem last_is_the_greatest (l : List Nat) (sorted : l.Pairwise (· < ·)) : ∀ x ∈ l, x ≤ lastOf l := by
  induction l with
  | nil => simp
  | cons a rest ih =>
    intro x mem
    rw [List.pairwise_cons] at sorted
    cases rest with
    | nil => simp_all [lastOf]
    | cons b more =>
      have eq : lastOf (a :: b :: more) = lastOf (b :: more) := by simp [lastOf, List.getLastD]
      rw [eq]
      rcases List.mem_cons.mp mem with same | later
      · subst same
        have := sorted.1 b List.mem_cons_self
        have := ih sorted.2 b List.mem_cons_self
        omega
      · exact ih sorted.2 x later

theorem rest_after_page (rows : List Nat) (sorted : rows.Pairwise (· < ·)) (limit after : Nat)
    (nonempty : page rows after limit ≠ []) :
    rows.filter (lastOf (page rows after limit) < ·) = (rows.filter (after < ·)).drop limit := by
  have last := last_is_there _ nonempty
  have newer : after < lastOf (page rows after limit) := by
    simpa using (List.mem_filter.mp (List.mem_of_mem_take last)).2
  have greatest := last_is_the_greatest (page rows after limit) ((sorted.filter _).sublist (List.take_sublist ..))
  have left := sorted.filter (after < ·)
  have cut := List.take_append_drop limit (rows.filter (after < ·))
  generalize lastOf (page rows after limit) = top at *
  have whole : rows.filter (top < ·) = (rows.filter (after < ·)).filter (top < ·) := by
    rw [List.filter_filter]
    apply List.filter_congr
    intro x _
    by_cases y : top < x
    · have : after < x := by omega
      simp [y, this]
    · simp [y]
  rw [← cut, List.pairwise_append] at left
  have old : (List.take limit (rows.filter (after < ·))).filter (top < ·) = [] := by
    apply List.filter_eq_nil_iff.mpr
    intro x mem
    have := greatest x mem
    simp only [decide_eq_true_eq, Nat.not_lt]; exact this
  have fresh : (List.drop limit (rows.filter (after < ·))).filter (top < ·)
      = List.drop limit (rows.filter (after < ·)) := by
    apply List.filter_eq_self.mpr
    intro x mem
    simpa using left.2.2 _ last x mem
  rw [whole]
  conv => lhs; rw [← cut]
  rw [List.filter_append, old, fresh, List.nil_append]

/-- Whoever follows the cursors to the end gets every row once, in order, for every size of page. -/
@[rule "BR-API-015"]
theorem following_the_cursors_gives_every_row_once (rows : List Nat) (sorted : rows.Pairwise (· < ·)) (limit : Nat)
    (some_ : 0 < limit) (steps after : Nat) (enough : (rows.filter (after < ·)).length ≤ steps) :
    walk rows limit steps after = rows.filter (after < ·) := by
  induction steps generalizing after with
  | zero =>
    have : rows.filter (after < ·) = [] := List.eq_nil_of_length_eq_zero (by omega)
    simp [walk, this]
  | succ steps ih =>
    unfold walk
    split
    · rename_i left
      have left : limit < (rows.filter (after < ·)).length := of_decide_eq_true left
      have nonempty : page rows after limit ≠ [] := by
        intro none_
        simp only [page, List.take_eq_nil_iff] at none_
        rcases none_ with z | z
        · omega
        · simp [z] at left
      have next := rest_after_page rows sorted limit after nonempty
      have shorter : (rows.filter (lastOf (page rows after limit) < ·)).length ≤ steps := by
        rw [next, List.length_drop]
        omega
      rw [ih _ shorter, next]
      exact List.take_append_drop limit _
    · rename_i done
      have done : (rows.filter (after < ·)).length ≤ limit := by simpa [more] using done
      simp [page, List.take_of_length_le done]

/-! ### Cases -/

def Request.json (q : Request) : Json := Json.mkObj [("now", q.now), ("workspaceActive", q.workspaceActive),
  ("rightSecret", q.rightSecret), ("addressAllowed", q.addressAllowed), ("state", q.key.state.code),
  ("issued", q.key.issued), ("expires", q.key.expires), ("overlap", q.key.overlap), ("scopes", toJson q.key.scopes),
  ("needs", toJson q.needs), ("cost", q.cost), ("used", q.used), ("monthly", q.monthly), ("status", q.status)]

def Answer.json : Answer → Json
  | .unauthorized => "401 api.unauthorized" | .addressRefused => "403 api.ip_not_allowed"
  | .scopeDenied => "403 api.scope_denied" | .quotaExceeded => "429 api.quota_exceeded" | .route s => s!"{s}"

def doorCases : Array Json := Id.run do
  let mut out := #[]
  let add (q : Request) : Json := vector q.json (Json.mkObj [("answer", (answer q).json), ("used", consumed q)])
  for state in [KeyState.active, .rotating, .revoked] do
    for now in [99, 100, 499, 500, 501, 899, 900] do
      for overlap in [0, 500] do
        out := out.push (add { now, key := { state, overlap } })
  for workspaceActive in [true, false] do
    for rightSecret in [true, false] do
      for addressAllowed in [true, false] do
        for scopes in [["prices.read"], ["stations.read"]] do
          for used in [0, 1000] do
            out := out.push (add { workspaceActive, rightSecret, addressAllowed, key := { scopes }, used })
  for needs in [["prices.read"], ["prices.read", "stations.read"], ["roads.read"], []] do
    for scopes in [["prices.read"], ["stations.read"], ["roads.read", "usage.read"]] do
      out := out.push (add { needs, key := { scopes } })
  for cost in [0, 1, 5] do
    for used in [0, 994, 995, 996, 999, 1000, 1001] do
      for status in [200, 304, 400, 503] do
        out := out.push (add { cost, used, status })
  return out

def scopeCases : Array Json := Id.run do
  let sets : List (List String) := [["prices.read"], ["stations.read"], ["prices.read", "stations.read"],
    ["history.read", "prices.read", "stations.read"], []]
  let mut out := #[]
  for parent in sets do
    for child in sets do
      out := out.push (vector (Json.mkObj [("parent", toJson parent), ("child", toJson child)])
        (toJson (subset parent child)))
  return out

def cacheCases : Array Json := Id.run do
  let mut out := #[]
  for configured in [0, 1, 20, 30, 31, 3600] do
    for forgotten in [true, false] do
      for now in [100, 101, 119, 120, 129, 130, 131] do
        out := out.push (vector (Json.mkObj [("configured", (configured : Nat)), ("kept", 100), ("now", (now : Nat)),
          ("forgotten", forgotten)]) (toJson (remembers configured 100 now forgotten)))
  return out

def termCases : Array Json := Id.run do
  let mut out := #[]
  let add (t : Term) (now : Nat) : Json :=
    vector (Json.mkObj [("contract", t.contract.code), ("paidPlan", t.paidPlan), ("bound", t.bound),
      ("start", t.start), ("end", t.end_), ("refunded", toJson t.refunded), ("price", toJson t.price), ("now", now)])
      (Json.mkObj [("active", (access t now).1), ("state", (access t now).2)])
  for contract in [Contract.active, .pastDue, .cancelled, .other] do
    for now in [99, 100, 199, 200] do
      for refunded in ([0, 9989, 9990, 9991, -1] : List Int) do
        out := out.push (add { contract, refunded } now)
    for t in [{ contract, bound := false }, { contract, start := 0 }, { contract, price := 0 },
        { contract, paidPlan := false }, { contract, price := -1 }] do
      out := out.push (add t 150)
  return out

def dayText (d : Day) : String :=
  let two (n : Nat) := if n < 10 then s!"0{n}" else s!"{n}"
  s!"{d.year}-{two d.month}-{two d.day}"

def floorCases : Array Json := Id.run do
  let mut out := #[]
  for (y, m, d) in ([(2026, 12, 30), (2026, 12, 28), (2026, 12, 29), (2026, 1, 1), (2026, 1, 28), (2026, 1, 29),
      (2026, 3, 1), (2024, 3, 1), (2024, 2, 29), (2024, 8, 29), (2025, 8, 29), (2026, 8, 31), (2026, 6, 30),
      (2026, 5, 31), (2026, 7, 31), (2026, 11, 30), (2000, 3, 28), (2028, 2, 29), (2026, 10, 31)]
      : List (Nat × Nat × Nat)) do
    for plan in Plan.all do
      let today : Day := ⟨y, m, d⟩
      out := out.push (vector (Json.mkObj [("today", dayText today), ("plan", plan.code)])
        (match floor today plan with | none => "" | some f => dayText f))
  return out

def cursorCases : Array Json := Id.run do
  let mut out := #[]
  for genuine in [true, false] do
    for (made, asked) in ([(1, 1), (1, 2), (0, 0), (0, 1)] : List (Nat × Nat)) do
      for now in [1000, 1899, 1900, 1901] do
        let c : Cursor := { filter := made, made := 1000, genuine }
        out := out.push (vector (Json.mkObj [("made", made), ("asked", asked), ("at", 1000), ("now", (now : Nat)),
          ("genuine", genuine)]) (toJson (openCursor c asked now)))
  return out

/-- One answer of a list: its rows and the cursor; zero is none. -/
def pageCases : Array Json := Id.run do
  let mut out := #[]
  for rows in ([[], [3], [1, 2, 3], [2, 4, 6, 8], [1, 2, 3, 4, 5, 6, 7]] : List (List Nat)) do
    for after in [0, 1, 3, 5, 8] do
      for limit in [1, 2, 3, 4, 7] do
        let got := page rows after limit
        out := out.push (vector (Json.mkObj [("rows", toJson rows), ("after", (after : Nat)), ("limit", (limit : Nat))])
          (Json.mkObj [("page", toJson got), ("next", if more rows after limit then lastOf got else 0)]))
  return out

def vectors : List Vectors := [
  ⟨"access/api-door", ["BR-API-005", "BR-API-007"], doorCases⟩,
  ⟨"access/api-scopes", ["BR-API-005"], scopeCases⟩,
  ⟨"access/api-cache", ["BR-API-005"], cacheCases⟩,
  ⟨"access/api-term", ["BR-API-011"], termCases⟩,
  ⟨"access/api-history", ["BR-API-012"], floorCases⟩,
  ⟨"access/api-cursor", ["BR-API-015"], cursorCases⟩,
  ⟨"access/api-page", ["BR-API-015"], pageCases⟩]

end Abastevo.AccessApi
