import Abastevo.Kernel.Contract

/-! The history of fuel quality (`docs/product/stations/fuel-quality.md`, and B-BR-PMQC-04 of
`docs/backend/anp-ingestion.md`): which station a record belongs to, which file gives a month its samples, what is
counted for each fuel, and what a report of a person can change. -/

namespace Abastevo.PricesQuality

open Lean (Json toJson)

/-! ### The station of a record -/

/-- What the directory knows of one CNPJ. Number 0 is a row without a station. -/
structure Evidence where
  cnpj : Nat
  station : Nat
  current : Bool
  active : Bool
  deriving DecidableEq, Repr

inductive Kind | bound | unmatched | ambiguous | otherBranch | succession
  deriving DecidableEq, Repr

def Kind.code : Kind → String
  | bound => "bound" | unmatched => "unmatched" | ambiguous => "ambiguous" | otherBranch => "wrong_branch"
  | succession => "succession_review"

/-- The rows of exactly this CNPJ. -/
def same (cnpj : Nat) (rows : List Evidence) : List Evidence :=
  rows.filter fun r => decide (r.cnpj = cnpj ∧ r.station ≠ 0)

/-- `ResolveCurrentIdentity`. The CNPJ is none when its form is wrong; `branch` says that another one of the same
company is known. The second answer is the station of an active link. -/
def bind (cnpj : Option Nat) (days : Bool) (rows : List Evidence) (branch : Bool) : Kind × Option Nat :=
  match days, cnpj with
  | true, some c =>
    match ((same c rows).map Evidence.station).eraseDups with
    | [] => (if branch then .otherBranch else .unmatched, none)
    | [s] => if (same c rows).any fun r => r.current && r.active then (.bound, some s) else (.succession, none)
    | _ => (.ambiguous, none)
  | _, _ => (.unmatched, none)

/-- Only a row of the same full CNPJ, current and active, binds a record, and no other station has that CNPJ. -/
@[rule "B-BR-FQ-02"]
theorem a_record_is_bound_by_its_full_cnpj (cnpj : Option Nat) (days branch : Bool) (rows : List Evidence)
    (k : Kind) (s : Nat) (h : bind cnpj days rows branch = (k, some s)) :
    k = .bound ∧ days = true ∧ (∃ r ∈ rows, some r.cnpj = cnpj ∧ r.station = s ∧ r.current = true ∧ r.active = true) ∧
      ∀ r ∈ rows, some r.cnpj = cnpj → r.station ≠ 0 → r.station = s := by
  unfold bind at h
  split at h
  · next c =>
    split at h
    · cases h
    · next q e =>
      have all : ∀ r ∈ same c rows, r.station = q := by
        intro r m
        have : r.station ∈ ((same c rows).map Evidence.station).eraseDups :=
          List.mem_eraseDups.2 (List.mem_map.2 ⟨r, m, rfl⟩)
        rw [e] at this; simpa using this
      split at h
      · next a =>
        simp only [Prod.mk.injEq, Option.some.injEq] at h
        obtain ⟨rfl, rfl⟩ := h
        obtain ⟨r, m, t⟩ := List.any_eq_true.1 a
        have f := List.mem_filter.1 m
        simp only [decide_eq_true_eq, Bool.and_eq_true] at f t
        refine ⟨rfl, rfl, ⟨r, f.1, by rw [f.2.1], all r m, t.1, t.2⟩, fun x mx ex nx => ?_⟩
        exact all x (List.mem_filter.2 ⟨mx, by simp only [Option.some.injEq] at ex; simp [ex, nx]⟩)
      · cases h
    · cases h
  · cases h

/-- Every other case waits for a person, with its reason: another branch of the company never binds. -/
@[rule "B-BR-FQ-02"]
theorem another_branch_never_binds (c : Nat) (days branch : Bool) (rows : List Evidence)
    (h : ∀ r ∈ rows, r.cnpj ≠ c) : (bind (some c) days rows branch).2 = none ∧
      (days = true → (bind (some c) days rows branch).1 = if branch then .otherBranch else .unmatched) := by
  have n : same c rows = [] := List.filter_eq_nil_iff.2 fun r m => by simp [h r m]
  cases days <;> simp [bind, n]

/-- Two stations with one CNPJ are ambiguous, also when only one of them is current. -/
@[rule "B-BR-FQ-02"]
theorem two_stations_of_one_cnpj_wait_for_a_person (c : Nat) (branch : Bool) (rows : List Evidence) (a b : Evidence)
    (ma : a ∈ rows) (mb : b ∈ rows) (ca : a.cnpj = c) (cb : b.cnpj = c) (na : a.station ≠ 0) (nb : b.station ≠ 0)
    (d : a.station ≠ b.station) : bind (some c) true rows branch = (.ambiguous, none) := by
  have ia : a.station ∈ ((same c rows).map Evidence.station).eraseDups :=
    List.mem_eraseDups.2 (List.mem_map.2 ⟨a, List.mem_filter.2 ⟨ma, by simp [ca, na]⟩, rfl⟩)
  have ib : b.station ∈ ((same c rows).map Evidence.station).eraseDups :=
    List.mem_eraseDups.2 (List.mem_map.2 ⟨b, List.mem_filter.2 ⟨mb, by simp [cb, nb]⟩, rfl⟩)
  unfold bind; simp only
  split
  · next e => rw [e] at ia; cases ia
  · next s e =>
    rw [e] at ia ib
    simp only [List.mem_singleton] at ia ib; exact absurd (ia.trans ib.symm) d
  · rfl

/-! ### The file of a month -/

/-- `FromAnnualArchive`. -/
def fromYear (months listed recorded : List Nat) : List Nat :=
  months.filter fun m => !(decide (m ∈ recorded)) || !(decide (m ∈ listed))

/-- The annual archive gives a month only while nothing of it is recorded, or when it has no file of its own. -/
@[rule "B-BR-PMQC-04"]
theorem the_year_never_replaces_a_month_with_its_own_file (months listed recorded : List Nat) (m : Nat) :
    m ∈ fromYear months listed recorded ↔ m ∈ months ∧ (m ∈ listed → m ∉ recorded) := by
  simp only [fromYear, List.mem_filter, Bool.or_eq_true, Bool.not_eq_true', decide_eq_false_iff_not]
  constructor
  · rintro ⟨a, b⟩; exact ⟨a, fun l r => b.elim (· r) (· l)⟩
  · rintro ⟨a, b⟩
    refine ⟨a, ?_⟩
    by_cases l : m ∈ listed
    · exact .inl (b l)
    · exact .inr l

/-- A month without a file of its own follows the annual archive, also when it changes. -/
@[rule "B-BR-PMQC-04"]
theorem a_month_without_its_own_file_follows_the_year (months listed recorded : List Nat) (m : Nat) (h : m ∈ months)
    (n : m ∉ listed) : m ∈ fromYear months listed recorded :=
  (the_year_never_replaces_a_month_with_its_own_file _ _ _ _).2 ⟨h, fun l => absurd l n⟩

/-- One month on the page: its bytes, 0 while nobody read them. -/
structure Entry where
  label : Nat
  address : Bool := true
  bytes : Nat
  deriving DecidableEq, Repr

structure Recorded where
  label : Nat
  bytes : List Nat
  deriving DecidableEq, Repr

inductive Action | new | replay | correct | alias | skip
  deriving DecidableEq, Repr

def Action.code : Action → String
  | new => "import_new" | replay => "replay_stable" | correct => "correct" | alias => "alias" | skip => "skip_missing"

/-- The first recorded month that has these bytes. -/
def owner (recorded : List Recorded) (bytes : Nat) : Option Nat :=
  if bytes = 0 then none else (recorded.find? fun r => decide (bytes ∈ r.bytes)).map Recorded.label

/-- `PlanBackfill`, for one month. -/
def plan (recorded : List Recorded) (e : Entry) : Action × Option Nat :=
  if e.address = false then (.skip, none)
  else match recorded.find? fun r => decide (r.label = e.label) with
    | none => match owner recorded e.bytes with
      | some o => (.alias, some o)
      | none => (.new, none)
    | some r =>
      if e.bytes = 0 ∨ e.bytes ∈ r.bytes then (.replay, none)
      else match owner recorded e.bytes with
        | some o => (.alias, some o)
        | none => (.correct, none)

/-- The same bytes are never imported twice, under this month or under another one. -/
@[rule "B-BR-FQ-04"]
theorem recorded_bytes_are_never_imported_again (recorded : List Recorded) (e : Entry) (r : Recorded) (m : r ∈ recorded)
    (n : e.bytes ≠ 0) (h : e.bytes ∈ r.bytes) :
    (plan recorded e).1 ≠ .new ∧ (plan recorded e).1 ≠ .correct := by
  have o : ∃ x, owner recorded e.bytes = some x := by
    have : (recorded.find? fun r => decide (e.bytes ∈ r.bytes)).isSome = true :=
      List.find?_isSome.2 ⟨r, m, by simp [h]⟩
    obtain ⟨x, q⟩ := Option.isSome_iff_exists.1 this
    exact ⟨x.label, by simp [owner, n, q]⟩
  obtain ⟨x, o⟩ := o
  unfold plan
  split
  · simp
  · split
    · simp [o]
    · split
      · simp
      · simp [o]

/-- New bytes of a known month are a correction beside what is recorded, and never a silent replacement. -/
@[rule "B-BR-FQ-04"]
theorem new_bytes_of_a_known_month_are_a_correction (recorded : List Recorded) (e : Entry) (r : Recorded)
    (a : e.address = true) (f : recorded.find? (fun r => decide (r.label = e.label)) = some r) (n : e.bytes ≠ 0)
    (h : ∀ x ∈ recorded, e.bytes ∉ x.bytes) : plan recorded e = (.correct, none) := by
  have o : owner recorded e.bytes = none := by
    have : (recorded.find? fun r => decide (e.bytes ∈ r.bytes)) = none :=
      List.find?_eq_none.2 fun x m => by simp [h x m]
    simp [owner, this]
  have m : r ∈ recorded := List.mem_of_find?_eq_some f
  simp [plan, a, f, n, h r m, o]

/-- A month that nobody recorded is always taken, however late its file comes. -/
@[rule "B-BR-FQ-04"]
theorem a_late_month_is_never_skipped (recorded : List Recorded) (e : Entry) (a : e.address = true)
    (l : ∀ r ∈ recorded, r.label ≠ e.label) (h : ∀ r ∈ recorded, e.bytes ∉ r.bytes) :
    plan recorded e = (.new, none) := by
  have f : (recorded.find? fun r => decide (r.label = e.label)) = none :=
    List.find?_eq_none.2 fun x m => by simp [l x m]
  have o : owner recorded e.bytes = none := by
    have : (recorded.find? fun r => decide (e.bytes ∈ r.bytes)) = none :=
      List.find?_eq_none.2 fun x m => by simp [h x m]
    simp [owner, this]
  simp [plan, a, f, o]

/-! ### What is counted for each fuel -/

inductive Verdict | conforming | nonconforming | unresolved
  deriving DecidableEq, Repr

structure Sample where
  fuel : Nat
  station : Nat
  /-- A sample without the day of its collection counts and makes no visit. -/
  day : Option Nat
  verdict : Verdict
  /-- Without the identity of the source it does not count. -/
  identified : Bool := true
  deriving DecidableEq, Repr

structure Coverage where
  samples : Nat
  visits : Nat
  conforming : Nat
  nonconforming : Nat
  unresolved : Nat
  oldest : Option Nat
  newest : Option Nat
  deriving DecidableEq, Repr

def ofFuel (fuel : Nat) (l : List Sample) : List Sample := l.filter fun s => s.identified && decide (s.fuel = fuel)

def visit (s : Sample) : Option (Nat × Nat) := s.day.map fun d => (s.station, d)

/-- One line of `ProjectFuelDimensions`. -/
def coverage (fuel : Nat) (l : List Sample) : Coverage :=
  let own := ofFuel fuel l
  let days := own.filterMap Sample.day
  ⟨own.length, (own.filterMap visit).eraseDups.length, own.countP (·.verdict = .conforming),
    own.countP (·.verdict = .nonconforming), own.countP (·.verdict = .unresolved), days.min?, days.max?⟩

/-- Samples of another fuel say nothing of this one. -/
@[rule "B-BR-FQ-13"]
theorem another_fuel_says_nothing_of_this_one (fuel : Nat) (s : Sample) (l : List Sample) (h : s.fuel ≠ fuel) :
    coverage fuel (s :: l) = coverage fuel l := by simp [coverage, ofFuel, h]

/-- A fuel without a sample shows that it has none, and not the figures of the station. -/
@[rule "B-BR-FQ-13"]
theorem a_fuel_without_a_sample_has_an_empty_coverage (fuel : Nat) (l : List Sample) (h : ∀ s ∈ l, s.fuel ≠ fuel) :
    coverage fuel l = ⟨0, 0, 0, 0, 0, none, none⟩ := by
  have : ofFuel fuel l = [] := List.filter_eq_nil_iff.2 fun s m => by simp [h s m]
  simp [coverage, this]

theorem nodup_eraseDups {α} [BEq α] [LawfulBEq α] : ∀ (n : Nat) (l : List α), l.length ≤ n → l.eraseDups.Nodup
  | _, [], _ => by simp
  | 0, _ :: _, h => by simp at h
  | n + 1, a :: l, h => by
    rw [List.eraseDups_cons, List.nodup_cons]
    refine ⟨fun m => ?_, nodup_eraseDups n _ ?_⟩
    · have := (List.mem_filter.1 (List.mem_eraseDups.1 m)).2
      simp at this
    · have := List.length_filter_le (fun b => !b == a) l
      simp only [List.length_cons] at h; omega

theorem perm_eraseDups_length {α} [BEq α] [LawfulBEq α] {l₁ l₂ : List α} (p : l₁.Perm l₂) :
    l₁.eraseDups.length = l₂.eraseDups.length := by
  refine List.Perm.length_eq (List.perm_iff_count.2 fun a => ?_)
  rw [(nodup_eraseDups _ l₁ (Nat.le_refl _)).count, (nodup_eraseDups _ l₂ (Nat.le_refl _)).count]
  simp only [List.mem_eraseDups, p.mem_iff]

theorem perm_min {l₁ l₂ : List Nat} (p : l₁.Perm l₂) : l₁.min? = l₂.min? := by
  cases h : l₂.min? with
  | none =>
    have e : l₂ = [] := List.min?_eq_none_iff.1 h
    rw [e] at p; rw [p.eq_nil]; rfl
  | some a =>
    rw [List.min?_eq_some_iff] at *
    exact ⟨p.mem_iff.2 h.1, fun b m => h.2 b (p.mem_iff.1 m)⟩

theorem perm_max {l₁ l₂ : List Nat} (p : l₁.Perm l₂) : l₁.max? = l₂.max? := by
  cases h : l₂.max? with
  | none =>
    have e : l₂ = [] := List.max?_eq_none_iff.1 h
    rw [e] at p; rw [p.eq_nil]; rfl
  | some a =>
    rw [List.max?_eq_some_iff] at *
    exact ⟨p.mem_iff.2 h.1, fun b m => h.2 b (p.mem_iff.1 m)⟩

/-- The same samples give the same figures in any order. -/
@[rule "B-BR-FQ-12"]
theorem the_order_of_the_samples_changes_nothing (fuel : Nat) (l₁ l₂ : List Sample) (p : l₁.Perm l₂) :
    coverage fuel l₁ = coverage fuel l₂ := by
  have q : (ofFuel fuel l₁).Perm (ofFuel fuel l₂) := p.filter _
  simp only [coverage, q.length_eq, q.countP_eq, perm_eraseDups_length (q.filterMap visit),
    perm_min (q.filterMap Sample.day), perm_max (q.filterMap Sample.day)]

/-- A nonconforming sample always stays in the count, whatever else was collected. -/
@[rule "B-BR-FQ-12"]
theorem a_nonconforming_sample_is_never_hidden (fuel : Nat) (l : List Sample) (s : Sample) (m : s ∈ l)
    (i : s.identified = true) (f : s.fuel = fuel) (v : s.verdict = .nonconforming) :
    0 < (coverage fuel l).nonconforming := by
  refine List.countP_pos_iff.2 ⟨s, List.mem_filter.2 ⟨m, by simp [i, f]⟩, by simp [v]⟩

/-! ### Reports of people -/

inductive Status | pending | reviewed | hidden
  deriving DecidableEq, Repr

def Status.code : Status → String
  | pending => "PENDING_REVIEW" | reviewed => "REVIEWED" | hidden => "HIDDEN"

/-- One report; account 0 is a report without one. -/
structure Claim where
  account : Nat
  status : Status
  active : Bool := true
  superseded : Bool := false
  deriving DecidableEq, Repr

def Claim.counts (c : Claim) : Bool := decide (c.account ≠ 0) && c.active && !c.superseded

structure Signal where
  accounts : Nat
  repeated : Nat
  pending : Nat
  excluded : Nat
  deriving DecidableEq, Repr

def reviewed (l : List Claim) : List Nat := (l.filter fun c => c.counts && decide (c.status = .reviewed)).map
    (·.account)

/-- `ReviewOnlySignal`. -/
def signal (l : List Claim) : Signal :=
  ⟨(reviewed l).eraseDups.length, (reviewed l).length - (reviewed l).eraseDups.length,
    l.countP fun c => c.counts && decide (c.status = .pending),
    l.countP fun c => !c.counts || decide (c.status = .hidden)⟩

theorem eraseDups_length_le {α} [BEq α] [LawfulBEq α] : ∀ (n : Nat) (l : List α), l.length ≤ n →
    l.eraseDups.length ≤ l.length
  | _, [], _ => by simp
  | 0, _ :: _, h => by simp at h
  | n + 1, a :: l, h => by
    have f := List.length_filter_le (fun b => !b == a) l
    simp only [List.length_cons] at h
    have := eraseDups_length_le n (l.filter fun b => !b == a) (by omega)
    rw [List.eraseDups_cons]; simp only [List.length_cons]; omega

/-- One more report of an account that already counts adds no support. -/
@[rule "B-BR-FQ-10"]
theorem an_account_counts_once (l : List Claim) (c : Claim) (h : c.account ∈ reviewed l) :
    (signal (c :: l)).accounts = (signal l).accounts := by
  have m : ∀ a, a ∈ reviewed (c :: l) ↔ a ∈ reviewed l := by
    intro a
    by_cases k : (c.counts && decide (c.status = .reviewed)) = true
    · have e : reviewed (c :: l) = c.account :: reviewed l := by
        simp only [reviewed, List.filter_cons, k, ite_true, List.map_cons]
      rw [e, List.mem_cons]
      exact ⟨fun | .inl q => q ▸ h | .inr m => m, .inr⟩
    · have e : reviewed (c :: l) = reviewed l := by simp only [reviewed, List.filter_cons, ite_eq_right k]
      rw [e]
  refine List.Perm.length_eq (List.perm_iff_count.2 fun a => ?_)
  rw [(nodup_eraseDups _ _ (Nat.le_refl _)).count, (nodup_eraseDups _ _ (Nat.le_refl _)).count]
  simp only [List.mem_eraseDups, m]

/-- Every report has one place in the count, so nothing disappears in it. -/
@[rule "B-BR-FQ-10"]
theorem every_report_has_one_place (l : List Claim) :
    (signal l).accounts + (signal l).repeated + (signal l).pending + (signal l).excluded = l.length := by
  have e := eraseDups_length_le _ (reviewed l) (Nat.le_refl _)
  have s : (reviewed l).length + (l.countP fun c => c.counts && decide (c.status = .pending)) +
      (l.countP fun c => !c.counts || decide (c.status = .hidden)) = l.length := by
    clear e
    induction l with
    | nil => rfl
    | cons c l ih =>
      simp only [reviewed, List.length_map, List.filter_cons, List.countP_cons, List.length_cons] at *
      cases c.counts <;> cases c.status <;> simp <;> omega
  simp only [signal]; omega

inductive Act | review | resolve | dismiss | invalidate | other
  deriving DecidableEq, Repr

def Act.code : Act → String
  | review => "REVIEW" | resolve => "RESOLVE" | dismiss => "DISMISS" | invalidate => "INVALIDATE" | other => "APPROVE"

inductive Reason | triage | recorded | duplicate | insufficient | unsupported | abuse | privacy | other
  deriving DecidableEq, Repr

def Reason.code : Reason → String
  | triage => "TRIAGE" | recorded => "CLAIM_RECORDED" | duplicate => "DUPLICATE"
  | insufficient => "INSUFFICIENT_EVIDENCE" | unsupported => "UNSUPPORTED_LINK" | abuse => "ABUSE"
  | privacy => "PRIVACY" | other => ""

/-- `DecideReportReview`: the new visibility of the report and whether its text is erased; nothing when refused. -/
def decideReview : Act → Reason → Option (String × Bool)
  | .review, .triage => some ("", false)
  | .resolve, .recorded => some ("REVIEWED", false)
  | .dismiss, .duplicate | .dismiss, .insufficient | .dismiss, .unsupported => some ("HIDDEN", false)
  | .invalidate, .abuse => some ("HIDDEN", false)
  | .invalidate, .privacy => some ("HIDDEN", true)
  | _, _ => none

/-- A review only changes who sees a report: it stays as it was, is reviewed or is hidden. No answer of it is a finding
of ANP or a checked purchase. -/
@[rule "B-BR-FQ-15"]
theorem a_review_changes_only_the_visibility (a : Act) (r : Reason) (s : String) (erased : Bool)
    (h : decideReview a r = some (s, erased)) : s = "" ∨ s = "REVIEWED" ∨ s = "HIDDEN" := by
  cases a <;> cases r <;> simp_all [decideReview]

/-- Every decision has one of its own reasons, and text is erased for privacy alone. -/
@[rule "B-BR-FQ-15"]
theorem every_decision_has_its_reason (a : Act) (r : Reason) (h : (decideReview a r).isSome = true) :
    r ≠ .other ∧ a ≠ .other ∧ ((decideReview a r).map (·.2) = some true ↔ a = .invalidate ∧ r = .privacy) := by
  cases a <;> cases r <;> simp_all [decideReview]

/-! ### Cases for the code -/

def optionJson (o : Option Nat) : Json := (o.map toJson).getD Json.null

def bindCase (cnpj : Option Nat) (days : Bool) (rows : List Evidence) (branch : Bool) : Json :=
  let r := bind cnpj days rows branch
  vector (Json.mkObj [("cnpj", optionJson cnpj), ("days", days), ("branch", branch),
      ("rows", Json.arr (rows.map fun (e : Evidence) => Json.mkObj [("cnpj", e.cnpj), ("station", e.station),
        ("current", e.current), ("active", e.active)]).toArray)])
    (Json.mkObj [("kind", r.1.code), ("station", optionJson r.2)])

def bindCases : Array Json :=
  let bools := [true, false]
  let one := bools.flatMap fun c => bools.map fun a => [Evidence.mk 1 5 c a]
  let two := bools.flatMap fun c => bools.map fun a => [Evidence.mk 1 5 true true, Evidence.mk 1 6 c a]
  let same_ := bools.map fun c => [Evidence.mk 1 5 false true, Evidence.mk 1 5 c true]
  let others := [[], [Evidence.mk 2 5 true true], [Evidence.mk 1 0 true true],
    [Evidence.mk 2 6 true true, Evidence.mk 1 5 true true], [Evidence.mk 2 5 true true, Evidence.mk 1 5 false false]]
  let sets := one ++ two ++ same_ ++ others
  ([some 1, some 2, none].flatMap fun (c : Option Nat) => bools.flatMap fun d => bools.flatMap fun b =>
    sets.map fun rows => bindCase c d rows b).toArray

def yearCases : Array Json :=
  let sets := [[], [1], [2], [1, 2], [3, 1]]
  ([[], [1], [1, 2, 3]].flatMap fun (m : List Nat) => sets.flatMap fun (l : List Nat) => sets.map fun (r : List Nat) =>
    vector (Json.mkObj [("months", toJson m), ("listed", toJson l), ("recorded", toJson r)])
      (toJson (fromYear m l r))).toArray

def planCase (recorded : List Recorded) (e : Entry) : Json :=
  let p := plan recorded e
  vector (Json.mkObj [("label", e.label), ("address", e.address), ("bytes", e.bytes),
      ("recorded", Json.arr (recorded.map fun (r : Recorded) =>
        Json.mkObj [("label", r.label), ("bytes", toJson r.bytes)]).toArray)])
    (Json.mkObj [("action", p.1.code), ("alias_of", optionJson p.2)])

def planCases : Array Json :=
  let sets : List (List Recorded) := [[], [⟨1, [10]⟩], [⟨2, [20]⟩, ⟨1, [10]⟩], [⟨1, [10, 11]⟩, ⟨3, [30]⟩],
    [⟨2, [10]⟩, ⟨3, [10]⟩], [⟨1, []⟩]]
  (sets.flatMap fun s => [true, false].flatMap fun a => [1, 2, 4].flatMap fun (l : Nat) =>
    [0, 10, 11, 20, 30, 99].map fun (b : Nat) => planCase s ⟨l, a, b⟩).toArray

def coverageCase (l : List Sample) : Json :=
  vector (Json.mkObj [("samples", Json.arr (l.map fun (s : Sample) => Json.mkObj [("fuel", s.fuel),
      ("station", s.station), ("day", optionJson s.day), ("identified", s.identified),
      ("verdict", match s.verdict with
        | .conforming => "CONFORMING" | .nonconforming => "NONCONFORMING" | .unresolved => "UNRESOLVED")]).toArray)])
    (Json.arr (([0, 1, 2].map fun (f : Nat) =>
      let c := coverage f l
      Json.mkObj [("samples", c.samples), ("visits", c.visits), ("conforming", c.conforming),
        ("nonconforming", c.nonconforming), ("unresolved", c.unresolved), ("oldest", optionJson c.oldest),
        ("newest", optionJson c.newest)])).toArray)

def coverageCases : Array Json :=
  let a : Sample := ⟨0, 1, some 5, .conforming, true⟩
  let sets := [[], [a], [a, a], [a, { a with station := 2 }], [a, { a with day := some 6 }],
    [a, { a with day := none }],
    [{ a with day := none }], [a, { a with fuel := 1, verdict := .nonconforming }], [{ a with identified := false }],
    [a, { a with verdict := .nonconforming }, { a with verdict := .unresolved, day := some 2 }]]
  let many := (List.range 12).map fun (i : Nat) => (List.range (2 + i)).map fun (j : Nat) =>
    Sample.mk ((i + j * j) % 3) (1 + (i * j) % 2) (if (i + j) % 5 = 0 then none else some (1 + (7 * j + i) % 9))
      (if j % 3 = 0 then .nonconforming else if j % 4 = 1 then .unresolved else .conforming) ((i * j) % 7 != 6)
  ((sets ++ many ++ many.map List.reverse).map coverageCase).toArray

def signalCase (l : List Claim) : Json :=
  let s := signal l
  vector (Json.mkObj [("claims", Json.arr (l.map fun (c : Claim) => Json.mkObj [("account", c.account),
      ("status", c.status.code), ("active", c.active), ("superseded", c.superseded)]).toArray)])
    (Json.mkObj [("accounts", s.accounts), ("repeated", s.repeated), ("pending", s.pending), ("excluded", s.excluded)])

def signalCases : Array Json :=
  let bools := [true, false]
  let one := [0, 1].flatMap fun (o : Nat) => [Status.pending, .reviewed, .hidden].flatMap fun s =>
    bools.flatMap fun a => bools.map fun p => [Claim.mk o s a p]
  let r (o : Nat) : Claim := ⟨o, .reviewed, true, false⟩
  let more := [[], [r 1, r 1], [r 1, r 2], [r 1, r 2, r 1, r 1], [r 1, { r 1 with status := .pending }],
    [{ r 1 with active := false }, r 1], [{ r 1 with superseded := true }, r 1, r 1],
    [r 3, { r 2 with status := .hidden }, r 2, { r 0 with status := .pending }, r 3]]
  ((one ++ more).map signalCase).toArray

def reviewCases : Array Json :=
  ([Act.review, .resolve, .dismiss, .invalidate, .other].flatMap fun a =>
    [Reason.triage, .recorded, .duplicate, .insufficient, .unsupported, .abuse, .privacy, .other].map fun r =>
      vector (Json.mkObj [("action", a.code), ("reason", r.code)])
        (match decideReview a r with
          | some (s, e) => Json.mkObj [("status", s), ("erased", e)]
          | none => Json.null)).toArray

def vectors : List Vectors :=
  [⟨"prices/record-station", ["B-BR-FQ-02"], bindCases⟩,
   ⟨"prices/annual-archive", ["B-BR-PMQC-04"], yearCases⟩,
   ⟨"prices/quality-plan", ["B-BR-FQ-04"], planCases⟩,
   ⟨"prices/fuel-coverage", ["B-BR-FQ-12", "B-BR-FQ-13"], coverageCases⟩,
   ⟨"prices/community-signal", ["B-BR-FQ-10"], signalCases⟩,
   ⟨"prices/report-review", ["B-BR-FQ-15"], reviewCases⟩]

end Abastevo.PricesQuality
