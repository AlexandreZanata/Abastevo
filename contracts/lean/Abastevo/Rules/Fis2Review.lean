import Abastevo.Kernel.Contract

/-! What the review of a service draft names, and what the unsigned preview takes from the company records
(`docs/enterprise/fiscal/nfse-review.md`, `docs/enterprise/fiscal/nfse-preview.md`).
Model of `review.Facts.Findings` and `application.DPSPreviewInput.Snapshot`. -/

namespace Abastevo.Fis2Review

open Lean

/-! ### Real days -/

structure Day where
  year : Nat
  month : Nat
  day : Nat
  deriving DecidableEq, Repr

def leap (y : Nat) : Bool := decide (y % 4 = 0) && (decide (y % 100 ≠ 0) || decide (y % 400 = 0))

def monthDays (y m : Nat) : Nat :=
  if m = 2 then (if leap y then 29 else 28) else if m = 4 ∨ m = 6 ∨ m = 9 ∨ m = 11 then 30 else 31

def Day.real (d : Day) : Bool :=
  decide (1 ≤ d.year) && decide (d.year ≤ 9999) && decide (1 ≤ d.month) && decide (d.month ≤ 12) &&
    decide (1 ≤ d.day) && decide (d.day ≤ monthDays d.year d.month)

/-- The order of the text `yyyy-mm-dd` of real days. -/
def Day.number (d : Day) : Nat := d.year * 10000 + d.month * 100 + d.day

/-! ### Findings -/

inductive Regime | simples | mei | other | unknown
  deriving DecidableEq, Repr

/-- The declared facts. Codes are numbers that the wire writes with leading zeros. -/
structure Facts where
  competence : Day
  regime : Option Regime
  provider : Nat
  service : Nat
  code : Nat
  deriving DecidableEq, Repr

def sorriso : Nat := 5107925

/-- The national system takes this profile from here on. -/
def cutoff : Nat := 20261101

def Facts.valid (f : Facts) : Bool :=
  f.competence.real && decide (2000 ≤ f.competence.year) && decide (f.competence.year ≤ 2099) && f.regime.isSome &&
    decide (0 < f.provider) && decide (f.provider < 10000000) && decide (0 < f.service) &&
    decide (f.service < 10000000) && decide (0 < f.code) && decide (f.code < 1000000)

inductive Finding
  | outside | otherCity | future | regimeUnknown | mei | otherRegime | historical | national
  | classification | taxRules | credentials
  deriving DecidableEq, Repr

/-- The published order. -/
def Finding.rank : Finding → Nat
  | outside => 0 | otherCity => 1 | future => 2 | regimeUnknown => 3 | mei => 3 | otherRegime => 3 | historical => 3
  | national => 4 | classification => 5 | taxRules => 6 | credentials => 7

def profile (f : Facts) : Option Finding :=
  match f.regime with
  | some .unknown => some .regimeUnknown
  | some .mei => some .mei
  | some .other => some .otherRegime
  | some .simples => if f.competence.number < cutoff then some .historical else none
  | none => none

def ordered (city place late : Bool) (profile : Option Finding) : List Finding :=
  (if city then [.outside] else []) ++ (if place then [.otherCity] else []) ++ (if late then [.future] else []) ++
    profile.toList

/-- What keeps the draft out of the exercise. -/
def obstacles (f : Facts) (day : Day) : List Finding :=
  ordered (f.provider != sorriso) (f.service != f.provider) (decide (day.number < f.competence.number)) (profile f)

def reviews : List Finding := [.classification, .taxRules, .credentials]

def findings (f : Facts) (day : Day) : Option (List Finding) :=
  if !f.valid || !day.real then none
  else some ((if obstacles f day = [] then [.national] else obstacles f day) ++ reviews)

/-- An answer exists only for real days and complete codes. -/
@[rule "B-BR-FIS-024"]
theorem unreal_facts_get_no_answer (f : Facts) (day : Day) :
    findings f day = none ↔ f.valid = false ∨ day.real = false := by
  unfold findings
  cases f.valid <;> cases day.real <;> simp

theorem profile_mem (f : Facts) (h : f.valid = true) (x : Finding) : x ∈ (profile f).toList ↔
    x = .regimeUnknown ∧ f.regime = some .unknown ∨ x = .mei ∧ f.regime = some .mei ∨
    x = .otherRegime ∧ f.regime = some .other ∨
    x = .historical ∧ f.regime = some .simples ∧ f.competence.number < cutoff := by
  have some' : f.regime.isSome = true := by simp only [Facts.valid, Bool.and_eq_true] at h; exact h.1.1.1.1.1.1.2
  unfold profile
  split <;> simp_all
  exact ⟨fun h => ⟨h.2.symm, h.1⟩, fun h => ⟨h.2, h.1.symm⟩⟩

/-- Each obstacle is named exactly when it is there, so an answer never leaves one out. -/
@[rule "B-BR-FIS-024"]
theorem every_obstacle_is_named (f : Facts) (day : Day) (l : List Finding) (h : findings f day = some l) :
    (.outside ∈ l ↔ f.provider ≠ sorriso) ∧ (.otherCity ∈ l ↔ f.service ≠ f.provider) ∧
    (.future ∈ l ↔ day.number < f.competence.number) ∧ (.regimeUnknown ∈ l ↔ f.regime = some .unknown) ∧
    (.mei ∈ l ↔ f.regime = some .mei) ∧ (.otherRegime ∈ l ↔ f.regime = some .other) ∧
    (.historical ∈ l ↔ f.regime = some .simples ∧ f.competence.number < cutoff) := by
  unfold findings at h
  split at h
  · cases h
  · rename_i ok
    have valid : f.valid = true := by simp at ok; exact ok.1
    simp only [Option.some.injEq] at h
    have key : ∀ x : Finding, x ≠ .national → x ∉ reviews → (x ∈ l ↔ x ∈ obstacles f day) := by
      intro x hn hr
      subst h
      by_cases e : obstacles f day = []
      · simp [e, hn, hr]
      · simp [e, hr]
    refine ⟨?_, ?_, ?_, ?_, ?_, ?_, ?_⟩ <;> rw [key _ (by decide) (by decide)] <;>
      simp [obstacles, ordered, profile_mem f valid] <;> split <;> simp_all

/-- A possible route needs the city, the place, the date and the profile, all four. -/
@[rule "B-BR-FIS-024"]
theorem route_only_without_an_obstacle (f : Facts) (day : Day) (l : List Finding) (h : findings f day = some l) :
    .national ∈ l ↔ f.provider = sorriso ∧ f.service = f.provider ∧ f.competence.number ≤ day.number ∧
      f.regime = some .simples ∧ cutoff ≤ f.competence.number := by
  unfold findings at h
  split at h
  · cases h
  · rename_i ok
    have valid : f.valid = true := by simp at ok; exact ok.1
    have some' : f.regime.isSome = true := by
      simp only [Facts.valid, Bool.and_eq_true] at valid; exact valid.1.1.1.1.1.1.2
    simp only [Option.some.injEq] at h
    have none' : obstacles f day = [] ↔ f.provider = sorriso ∧ f.service = f.provider ∧
        f.competence.number ≤ day.number ∧ f.regime = some .simples ∧ cutoff ≤ f.competence.number := by
      unfold obstacles ordered profile
      match r : f.regime with
      | none => simp [r] at some'
      | some .simples => simp [Nat.not_lt]
      | some .mei => simp
      | some .other => simp
      | some .unknown => simp
    rw [← none']
    subst h
    by_cases e : obstacles f day = []
    · simp [e]
    · have : Finding.national ∉ obstacles f day := by
        simp only [obstacles, ordered, List.mem_append, profile_mem f valid]
        rintro (((h | h) | h) | h) <;> revert h <;> (try split) <;> simp
      simp [e, this, reviews]

/-- No answer is an authorization: three reviews always remain, and they close the list. -/
@[rule "B-BR-FIS-024"]
theorem three_reviews_always_remain (f : Facts) (day : Day) (l : List Finding) (h : findings f day = some l) :
    ∃ first, first ≠ [] ∧ l = first ++ reviews := by
  unfold findings at h
  split at h
  · cases h
  · simp only [Option.some.injEq] at h
    subst h
    by_cases e : obstacles f day = []
    · exact ⟨[.national], by simp, by simp [e]⟩
    · exact ⟨obstacles f day, e, by simp [e]⟩

theorem ordered_in_order (a b c : Bool) (p : Option Finding) (h : ∀ x, p = some x → x.rank = 3) :
    ((if ordered a b c p = [] then [.national] else ordered a b c p) ++ reviews).Pairwise
      (fun a b => a.rank < b.rank) := by
  match p with
  | none => cases a <;> cases b <;> cases c <;> decide
  | some x =>
    have := h x rfl
    cases x <;> simp [Finding.rank] at this <;> cases a <;> cases b <;> cases c <;> decide

/-- The order is the published one. It has no repeated code and at most one finding about the profile. -/
@[rule "B-BR-FIS-024"]
theorem findings_are_in_order (f : Facts) (day : Day) (l : List Finding) (h : findings f day = some l) :
    l.Pairwise (fun a b => a.rank < b.rank) := by
  unfold findings at h
  split at h
  · cases h
  · simp only [Option.some.injEq] at h
    subst h
    have rank : ∀ x, profile f = some x → x.rank = 3 := by
      intro x hx
      unfold profile at hx
      split at hx <;> (try split at hx) <;> simp at hx <;> subst hx <;> rfl
    exact ordered_in_order _ _ _ _ rank

/-! ### The preview -/

/-- The request. The six flags say whether a value is the one of the locked records. -/
structure Ask where
  /-- Canonical identifiers and positive revisions. -/
  refs : Bool
  entity : Bool
  establishment : Bool
  sale : Bool
  draft : Bool
  entityRevision : Bool
  establishmentRevision : Bool
  facts : Facts
  /-- Seconds between the declared instant and the database clock. -/
  early : Int
  /-- Hours from UTC in the declared instant. -/
  zone : Int
  deriving DecidableEq, Repr

structure Record where
  amount : Int
  company : String
  city : Nat
  day : Day
  blocked : Bool
  clock : Bool
  deriving DecidableEq, Repr

inductive Refusal | invalid | missing | conflict | unavailable
  deriving DecidableEq, Repr

structure Bound where
  gross : Int
  provider : String
  early : Int
  deriving DecidableEq, Repr

def maxValue : Int := 1000000000000

/-- The clock of the model shows 22:00 of the review day in Sorriso. -/
def sinceMidnight : Int := 79200

def Day.before (d : Day) : Day :=
  if 1 < d.day then { d with day := d.day - 1 }
  else if 1 < d.month then ⟨d.year, d.month - 1, monthDays d.year (d.month - 1)⟩
  else ⟨d.year - 1, 12, 31⟩

/-- The local day of the declared instant. -/
def issueDay (day : Day) (early : Int) : Day :=
  ((early - sinceMidnight + 86399) / 86400).toNat.repeat Day.before day

/-- From this day on the document needs the group of IBS and CBS. The requests of the model have none. -/
def groupFrom : Nat := 20270301

def bind (a : Ask) (r : Record) : Except Refusal Bound :=
  if !a.refs || !a.facts.valid then .error .invalid
  else if !(a.entity && a.establishment && a.sale && a.draft) then .error .missing
  else if !(a.entityRevision && a.establishmentRevision) then .error .conflict
  else match findings a.facts r.day with
    | none => .error .unavailable
    | some l =>
      if !r.blocked || !r.clock then .error .unavailable
      else if l.head? ≠ some .national ∨ r.city ≠ a.facts.provider then .error .invalid
      else if a.early < 0 then .error .invalid
      else if a.zone ≠ -4 ∨ (issueDay r.day a.early).number < a.facts.competence.number ∨
          groupFrom ≤ a.facts.competence.number ∨ a.facts.code / 10000 = 99 ∨ r.amount < 1 ∨ maxValue < r.amount then
        .error .invalid
      else .ok ⟨r.amount, r.company, a.early⟩

theorem bind_ok (a : Ask) (r : Record) (b : Bound) (h : bind a r = .ok b) :
    (a.refs = true ∧ a.facts.valid = true) ∧ (a.entity = true ∧ a.establishment = true ∧ a.sale = true ∧
      a.draft = true) ∧ (a.entityRevision = true ∧ a.establishmentRevision = true) ∧
    (∃ l, findings a.facts r.day = some l ∧ l.head? = some .national) ∧ r.city = a.facts.provider ∧
    (0 ≤ a.early ∧ a.facts.competence.number ≤ (issueDay r.day a.early).number) ∧
    b = ⟨r.amount, r.company, a.early⟩ := by
  unfold bind at h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  rename_i h1 h2 h3 _ l hl h4 h5 h6 h7
  simp only [not_or, Decidable.not_not] at h5 h7
  cases h
  simp only [Bool.or_eq_true, Bool.not_eq_true', not_or, Bool.not_eq_false, Bool.and_eq_true] at h1 h2 h3
  exact ⟨h1, ⟨h2.1.1.1, h2.1.1.2, h2.1.2, h2.2⟩, h3, ⟨l, hl, h5.1⟩, h5.2, by omega, rfl⟩

/-- Two requests that both pass on the same records show the same amount and the same company. -/
@[rule "B-BR-FIS-027"]
theorem request_never_sets_the_amount (a a' : Ask) (r : Record) (b b' : Bound) (h : bind a r = .ok b)
    (h' : bind a' r = .ok b') : b.gross = r.amount ∧ b.gross = b'.gross ∧ b.provider = b'.provider := by
  have e := (bind_ok a r b h).2.2.2.2.2.2
  have e' := (bind_ok a' r b' h').2.2.2.2.2.2
  subst e; subst e'
  exact ⟨rfl, rfl, rfl⟩

/-- A preview exists only for the exact records, at their current revisions. -/
@[rule "B-BR-FIS-027"]
theorem preview_binds_every_record (a : Ask) (r : Record) (b : Bound) (h : bind a r = .ok b) :
    a.entity = true ∧ a.establishment = true ∧ a.sale = true ∧ a.draft = true ∧ a.entityRevision = true ∧
      a.establishmentRevision = true :=
  have k := bind_ok a r b h
  ⟨k.2.1.1, k.2.1.2.1, k.2.1.2.2.1, k.2.1.2.2.2, k.2.2.1.1, k.2.2.1.2⟩

/-- An unrelated record gives the same answer whatever its revision, its state or the rest of the request says. -/
@[rule "B-BR-FIS-027"]
theorem unrelated_record_is_only_missing (a : Ask) (r : Record) (refs : a.refs = true) (facts : a.facts.valid = true)
    (other : a.entity = false ∨ a.establishment = false ∨ a.sale = false ∨ a.draft = false) :
    bind a r = .error .missing := by
  rcases other with h | h | h | h <;> simp [bind, refs, facts, h]

/-- The preview exists only for a possible national route. Its instant is not after the clock, and the service was
not later than the day of that instant. -/
@[rule "B-BR-FIS-027" "B-BR-FIS-024"]
theorem preview_only_for_a_possible_route (a : Ask) (r : Record) (b : Bound) (h : bind a r = .ok b) :
    a.facts.provider = sorriso ∧ a.facts.service = sorriso ∧ a.facts.regime = some .simples ∧
      cutoff ≤ a.facts.competence.number ∧ a.facts.competence.number ≤ r.day.number ∧ 0 ≤ b.early ∧
      a.facts.competence.number ≤ (issueDay r.day b.early).number := by
  have ⟨_, _, _, ⟨l, hl, first⟩, _, early, e⟩ := bind_ok a r b h
  have k := (route_only_without_an_obstacle a.facts r.day l hl).mp (List.mem_of_mem_head? (by simp [first]))
  subst e
  exact ⟨k.1, by rw [k.2.1, k.1], k.2.2.2.1, k.2.2.2.2, k.2.2.1, early.1, early.2⟩

/-! ### Cases -/

def width (w n : Nat) : String :=
  let s := toString n
  String.ofList (List.replicate (w - s.length) '0') ++ s

def Day.text (d : Day) : String := width 4 d.year ++ "-" ++ width 2 d.month ++ "-" ++ width 2 d.day

def regimeCode : Option Regime → String
  | some .simples => "SIMPLES_ME_EPP" | some .mei => "MEI" | some .other => "OTHER" | some .unknown => "UNKNOWN"
  | none => "SIMPLES"

def Finding.code : Finding → String
  | outside => "OUTSIDE_SORRISO" | otherCity => "OTHER_SERVICE_CITY" | future => "FUTURE_COMPETENCE"
  | regimeUnknown => "REGIME_UNKNOWN" | mei => "MEI_REVIEW" | otherRegime => "OTHER_REGIME"
  | historical => "HISTORICAL_ROUTE" | national => "NATIONAL_REVIEW" | classification => "VERIFY_CLASSIFICATION"
  | taxRules => "VERIFY_TAX_RULES" | credentials => "VERIFY_CREDENTIALS"

def Facts.json (f : Facts) : Json :=
  Json.mkObj [("competence", f.competence.text), ("regime", regimeCode f.regime), ("provider", width 7 f.provider),
    ("service", width 7 f.service), ("code", width 6 f.code)]

def regimes : List (Option Regime) := [some .simples, some .mei, some .other, some .unknown, none]

def base : Facts := ⟨⟨2026, 11, 1⟩, some .simples, sorriso, sorriso, 140101⟩

def findingCases : Array Json :=
  let answer (f : Facts) (day : Day) : Json :=
    vector (Json.mkObj [("facts", f.json), ("day", day.text)])
      (match findings f day with
        | none => Json.null
        | some l => Json.arr (l.map fun x => (x.code : Json)).toArray)
  let today : Day := ⟨2026, 12, 1⟩
  let days : List Day := [⟨2026, 10, 31⟩, ⟨2026, 11, 1⟩, ⟨2026, 11, 30⟩, ⟨2026, 11, 31⟩, ⟨2026, 12, 1⟩, ⟨2026, 12, 2⟩,
    ⟨2026, 13, 1⟩, ⟨2026, 0, 1⟩, ⟨2026, 12, 0⟩, ⟨2026, 12, 32⟩, ⟨2026, 2, 29⟩, ⟨2028, 2, 29⟩, ⟨2028, 2, 30⟩,
    ⟨2000, 2, 29⟩, ⟨2100, 2, 29⟩, ⟨2099, 12, 31⟩, ⟨2100, 1, 1⟩, ⟨1999, 12, 31⟩, ⟨2000, 1, 1⟩, ⟨0, 1, 1⟩]
  let places : List (Nat × Nat) := [(sorriso, sorriso), (sorriso, 1), (1, sorriso), (1, 1), (9999999, 9999999)]
  ((regimes.flatMap fun r => places.flatMap fun (p, s) =>
      [(⟨2026, 10, 31⟩ : Day), ⟨2026, 11, 1⟩, ⟨2026, 12, 2⟩].map fun d =>
        answer { base with regime := r, provider := p, service := s, competence := d } today) ++
    (days.map fun d => answer { base with competence := d } today) ++ (days.map fun d => answer base d) ++
    ([0, 1, 999999, 1000000].map fun c => answer { base with code := c } today) ++
    ([0, 10000000].map fun c => answer { base with provider := c } today) ++
    ([0, 10000000].map fun c => answer { base with service := c } today)).toArray

def Refusal.code : Refusal → String
  | invalid => "INVALID" | missing => "MISSING" | conflict => "CONFLICT" | unavailable => "UNAVAILABLE"

def bindingCases : Array Json :=
  let today : Day := ⟨2026, 11, 1⟩
  let a : Ask := ⟨true, true, true, true, true, true, true, base, 0, -4⟩
  let r : Record := ⟨16500, "ZZTEST00000101", sorriso, today, true, true⟩
  let answer (a : Ask) (r : Record) : Json :=
    vector (Json.mkObj [("refs", a.refs), ("entity", a.entity), ("establishment", a.establishment), ("sale", a.sale),
        ("draft", a.draft), ("entityRevision", a.entityRevision), ("establishmentRevision", a.establishmentRevision),
        ("facts", a.facts.json), ("early", a.early), ("zone", a.zone), ("amount", r.amount), ("company", r.company),
        ("city", width 7 r.city), ("day", r.day.text), ("blocked", r.blocked), ("clock", r.clock)])
      (match bind a r with
        | .error e => Json.mkObj [("error", e.code), ("gross", (0 : Nat)), ("provider", ""), ("early", (0 : Nat))]
        | .ok b => Json.mkObj [("error", ""), ("gross", b.gross), ("provider", b.provider), ("early", b.early)])
  let wrong : List Ask := [{ a with refs := false }, { a with entity := false }, { a with establishment := false },
    { a with sale := false }, { a with draft := false }, { a with entityRevision := false },
    { a with establishmentRevision := false }]
  let facts : List Facts := (regimes.map fun x => { base with regime := x }) ++
    ([(⟨2026, 10, 31⟩ : Day), ⟨2026, 11, 2⟩, ⟨2026, 2, 30⟩].map fun d => { base with competence := d }) ++
    [{ base with provider := 5103403 }, { base with service := 5103403 },
     { base with provider := 5103403, service := 5103403 }, { base with code := 990101 }, { base with code := 989999 },
     { base with code := 0 }]
  let later : List Json :=
    ([(1, 0), (1, 79201), (1, 2592000 + 79200), (1, 2592000 + 79201), (15, 1461600), (15, 1461601), (30, 79200),
      (30, 86400 + 79200), (30, 86400 + 79201), (30, -1)] : List (Nat × Int)).map fun (d, e) =>
      answer { a with facts := { base with competence := ⟨2026, 11, d⟩ }, early := e }
        { r with day := ⟨2026, 12, 1⟩ }
  let march : List Json :=
    ([⟨2026, 12, 31⟩, ⟨2027, 1, 1⟩, ⟨2027, 2, 28⟩, ⟨2027, 3, 1⟩, ⟨2027, 3, 2⟩] : List Day).flatMap fun d =>
      ([0, 79201] : List Int).map fun e =>
        answer { a with facts := { base with competence := d }, early := e } { r with day := ⟨2027, 3, 1⟩ }
  let year : List Json := ([0, 79200, 79201] : List Int).map fun e =>
    answer { a with facts := { base with competence := ⟨2027, 1, 1⟩ }, early := e } { r with day := ⟨2027, 1, 1⟩ }
  (later ++ march ++ year ++ [answer a r] ++ (wrong.map fun x => answer x r) ++
    (wrong.map fun x => answer { x with entityRevision := false } { r with blocked := false }) ++
    (wrong.map fun x => answer { x with facts := { base with regime := some .mei }, early := -1 } r) ++
    (facts.map fun f => answer { a with facts := f } r) ++
    ([1, 3600, 79199, 79200, 79201, -1, -3600].map fun e => answer { a with early := e } r) ++
    ([-3, -5, 0].map fun z => answer { a with zone := z } r) ++
    ([1, 2, 5500, maxValue, 0, -1, maxValue + 1].map fun n => answer a { r with amount := n }) ++
    [answer a { r with blocked := false }, answer a { r with clock := false }, answer a { r with city := 5103403 },
     answer a { r with company := "ZZOTHER0000104" }, answer a { r with day := ⟨2026, 2, 30⟩ },
     answer a { r with day := ⟨2026, 10, 31⟩ }]).toArray

def vectors : List Vectors :=
  [ ⟨"fis2/service-findings", ["B-BR-FIS-024"], findingCases⟩,
    ⟨"fis2/preview-binding", ["B-BR-FIS-024", "B-BR-FIS-027"], bindingCases⟩ ]

end Abastevo.Fis2Review
