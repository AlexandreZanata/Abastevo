import Abastevo.Rules.AccessCatalog
import Abastevo.Rules.Fis3Protocol

/-! B-BR-FIS-250, 252, 253 and 254: who may do what with a stored document, how long it stays, who holds it and what one
package has (`docs/enterprise/fiscal/archive.md`, `internal/modules/fiscalissuance/domain/archive/archive.go`,
`application/archive.go` and `adapters/exports/archive_month.go`). The table of rights is the one of `AccessCatalog`. -/

namespace Abastevo.Fis3Archive

open Lean (Json toJson)
open Abastevo.AccessCatalog (Role table)
open Abastevo.Fis3Protocol (monthDays number)

/-! ### One right for each step -/

/-- The role holds the right for the records of its scope. -/
def may (role : Role) (permission : String) : Bool :=
  (table.find? (·.permission == permission)).any fun row => decide ((row.cell role).coverage = .assigned)

/-- `DocumentPolicy`: the right, the effect and the fresh proof of a step. Nothing for a step that does not exist. -/
def step : String → Option (String × String × Bool)
  | "read" => some ("fiscal.document.read", "READ", false)
  | "prepare" => some ("fiscal.document.prepare", "OPERATIONAL_WRITE", true)
  | "hold" => some ("fiscal.document.approve", "REDUCE_ACCESS", true)
  | _ => none

/-- Reading and preparing belong to the owner, the administrator and finance. Approving and exporting belong to the
owner and the administrator. Issuing and cancelling belong to nobody. -/
@[rule "B-BR-FIS-250"]
theorem each_right_belongs_to_its_roles (role : Role) :
    (may role "fiscal.document.read" = true ↔ role ∈ [Role.owner, .admin, .finance]) ∧
      (may role "fiscal.document.prepare" = true ↔ role ∈ [Role.owner, .admin, .finance]) ∧
      (may role "fiscal.document.approve" = true ↔ role ∈ [Role.owner, .admin]) ∧
      (may role "fiscal.document.export" = true ↔ role ∈ [Role.owner, .admin]) ∧
      may role "fiscal.document.issue" = false ∧ may role "fiscal.document.cancel" = false := by
  cases role <;> decide

/-- Who takes the package of a month may also open its documents and run an export, and who prepares a draft also keeps
the ledger. The auditor has none of these rights. -/
@[rule "B-BR-FIS-250"]
theorem a_step_never_comes_without_the_right_below_it (role : Role) :
    (may role "fiscal.document.export" = true →
      may role "fiscal.document.read" = true ∧ may role "rpt.export.run" = true) ∧
      (may role "fiscal.document.prepare" = true → may role "fiscal.ledger.manage" = true) ∧
      (may role "fiscal.document.approve" = true → may role "fiscal.document.read" = true) ∧
      may .auditor "fiscal.document.read" = false ∧ may .auditor "fiscal.ledger.read" = false ∧
      may .auditor "audit.event.read" = true := by
  cases role <;> decide

/-- No right of Fiscal passes by delegation. -/
@[rule "B-BR-FIS-250"]
theorem no_document_right_is_delegated :
    ∀ row ∈ table, row.permission.toList.take 7 = "fiscal.".toList → row.delegable = false := by decide

/-- Two steps never ask for the same right, and no step asks for issuing or cancelling, whatever its name. -/
@[rule "B-BR-FIS-250"]
theorem no_right_stands_for_another_step (a b : String) (x y : String × String × Bool) (h : step a = some x)
    (k : step b = some y) : (x.1 = y.1 → a = b) ∧ x.1 ≠ "fiscal.document.issue" ∧ x.1 ≠ "fiscal.document.cancel" := by
  unfold step at h k
  split at h <;> split at k <;> simp_all <;> subst h <;> subst k <;> decide

/-! ### Days and terms -/

structure Day where
  y : Nat
  m : Nat
  d : Nat
  deriving DecidableEq, Repr

def Day.key (a : Day) : Nat := a.y * 10000 + a.m * 100 + a.d

def Day.valid (a : Day) : Prop := 1 ≤ a.m ∧ a.m ≤ 12 ∧ 1 ≤ a.d ∧ a.d ≤ monthDays a.y a.m

instance (a : Day) : Decidable a.valid := inferInstanceAs (Decidable (_ ∧ _ ∧ _ ∧ _))

/-- A date written as `2026-12-22`, and only one that exists. -/
def readDay (s : String) : Option Day := do
  let cs := s.toList
  let y ← number (cs.take 4)
  let m ← number ((cs.drop 5).take 2)
  let d ← number ((cs.drop 8).take 2)
  if cs.length = 10 ∧ cs.getD 4 ' ' = '-' ∧ cs.getD 7 ' ' = '-' ∧ Day.valid ⟨y, m, d⟩ then some ⟨y, m, d⟩ else none

/-- The month `n` months later. -/
def later (a : Day) (n : Nat) : Nat × Nat := (a.y + (a.m - 1 + n) / 12, (a.m - 1 + n) % 12 + 1)

/-- The same day `n` months later. A month without that day gives the rest to the next month. -/
def addMonths (a : Day) (n : Nat) : Day :=
  let (y, m) := later a n
  if a.d ≤ monthDays y m then ⟨y, m, a.d⟩ else ⟨y, m + 1, a.d - monthDays y m⟩

structure Retention where
  state : String
  last : Option Day
  deriving DecidableEq, Repr

/-- `Decide`, over two days that exist. -/
def retention (start today : Day) (term : Int) (held : Bool) : Option Retention :=
  if term < 0 ∨ 1200 < term then none
  else
    let own : Retention :=
      if term = 0 then ⟨"NO_TERM", none⟩
      else if today.key ≤ (addMonths start term.toNat).key then ⟨"KEPT", some (addMonths start term.toNat)⟩
      else ⟨"TERM_ENDED", some (addMonths start term.toNat)⟩
    some (if held then { own with state := "HELD" } else own)

/-- Without an approved term no document ever ends, on any day. -/
@[rule "B-BR-FIS-252"]
theorem without_a_term_a_document_never_ends (start today : Day) :
    retention start today 0 false = some ⟨"NO_TERM", none⟩ := by simp [retention]

/-- With a term, the last day is still inside: the document is kept up to that day and only reported as ended after it.
-/
@[rule "B-BR-FIS-252"]
theorem the_last_day_of_a_term_is_inside (start today : Day) (term : Int) (r : Retention) (one : 1 ≤ term)
    (h : retention start today term false = some r) :
    r.last = some (addMonths start term.toNat) ∧
      (r.state = "KEPT" ↔ today.key ≤ (addMonths start term.toNat).key) ∧
      (r.state = "TERM_ENDED" ↔ (addMonths start term.toNat).key < today.key) := by
  unfold retention at h
  split at h
  · simp at h
  · have positive : ¬ term = 0 := by omega
    simp only [positive, ite_false, Bool.false_eq_true, Option.some.injEq] at h
    split at h <;> subst h
    · rename_i c
      exact ⟨rfl, ⟨fun _ => c, fun _ => rfl⟩, ⟨fun e => absurd (show "KEPT" = "TERM_ENDED" from e) (by decide),
        fun e => by omega⟩⟩
    · rename_i c
      exact ⟨rfl, ⟨fun e => absurd (show "TERM_ENDED" = "KEPT" from e) (by decide), fun e => absurd e c⟩,
        ⟨fun _ => by omega, fun _ => rfl⟩⟩

theorem monthDays_bounds (y m : Nat) : 28 ≤ monthDays y m ∧ monthDays y m ≤ 31 := by
  unfold monthDays
  repeat' split
  all_goals omega

/-- A term has all of its months: it never ends before the same day of its last month, and the last day exists. -/
@[rule "B-BR-FIS-252"]
theorem a_term_is_never_cut_short (start : Day) (n : Nat) (h : start.valid) :
    (addMonths start n).valid ∧
      (later start n).1 * 10000 + (later start n).2 * 100 + start.d ≤ (addMonths start n).key ∧
      (start.d ≤ monthDays (later start n).1 (later start n).2 →
        addMonths start n = ⟨(later start n).1, (later start n).2, start.d⟩) := by
  obtain ⟨m1, m2, d1, d2⟩ := h
  have b := monthDays_bounds start.y start.m
  have range : 1 ≤ (later start n).2 ∧ (later start n).2 ≤ 12 := by simp only [later]; omega
  generalize e : later start n = t at range
  obtain ⟨y, m⟩ := t
  simp only at range
  have c := monthDays_bounds y m
  simp only [addMonths, e]
  by_cases fits : start.d ≤ monthDays y m
  · rw [ite_eq_left fits]
    exact ⟨⟨range.1, range.2, d1, fits⟩, by simp [Day.key], fun _ => rfl⟩
  · rw [ite_eq_right fits]
    have december : m ≠ 12 := by
      intro x
      subst x
      have : monthDays y 12 = 31 := by simp [monthDays]
      omega
    have next := monthDays_bounds y (m + 1)
    refine ⟨⟨by simp, by simp only; omega, by simp only; omega, by simp only; omega⟩, ?_, fun x => absurd x fits⟩
    simp only [Day.key]
    omega

/-! ### Holds -/

/-- A held document says so whatever the term, and the term is still shown. -/
@[rule "B-BR-FIS-253"]
theorem a_hold_wins_over_every_term (start today : Day) (term : Int) (r : Retention)
    (h : retention start today term true = some r) :
    r.state = "HELD" ∧ ∃ own, retention start today term false = some own ∧ own.last = r.last := by
  unfold retention at h ⊢
  split at h
  · simp at h
  · rename_i c
    rw [ite_eq_right c]
    simp only [ite_true, Option.some.injEq] at h
    subst h
    exact ⟨rfl, _, rfl, rfl⟩

structure Command where
  expected : Int
  action : String
  reason : String
  deriving DecidableEq, Repr

def held (revision : Int) : Bool := decide (revision % 2 = 1)

def reasons : List String := ["TAX_AUDIT", "LITIGATION", "INTERNAL_REVIEW"]

/-- `Next`: the revision after a command, or why there is none. -/
def next (current : Int) (c : Command) : Except String Int :=
  if current < 0 ∨ c.expected < 0 ∨ c.reason ∉ reasons ∨ (c.action ≠ "PLACE" ∧ c.action ≠ "RELEASE") then
    .error "INVALID"
  else if current ≠ c.expected ∨ held current = decide (c.action = "PLACE") then .error "STALE"
  else .ok (current + 1)

/-- A whole history, only when every command was accepted. -/
def history (current : Int) : List Command → Option Int
  | [] => some current
  | c :: rest =>
    match next current c with
    | .ok n => history n rest
    | .error _ => none

theorem next_facts {current n : Int} {c : Command} (h : next current c = .ok n) :
    0 ≤ current ∧ n = current + 1 ∧ c.expected = current ∧ c.reason ∈ reasons ∧
      (c.action = "PLACE" ∧ current % 2 = 0 ∨ c.action = "RELEASE" ∧ current % 2 = 1) := by
  unfold next at h
  split at h
  · simp at h
  · rename_i a
    split at h
    · simp at h
    · rename_i b
      simp only [Except.ok.injEq] at h
      simp only [not_or, Decidable.not_not, not_and, Int.not_lt] at a b
      obtain ⟨a1, _, a3, a4⟩ := a
      obtain ⟨b1, b2⟩ := b
      refine ⟨a1, h.symm, b1.symm, a3, ?_⟩
      by_cases p : c.action = "PLACE"
      · simp only [p, held, decide_true] at b2
        have : ¬ current % 2 = 1 := by simpa using b2
        exact .inl ⟨p, by omega⟩
      · simp only [p, held, decide_false] at b2
        have : current % 2 = 1 := by simpa using b2
        exact .inr ⟨a4 p, this⟩

theorem history_facts (cs : List Command) (current n : Int) (h : history current cs = some n) :
    n = current + cs.length ∧ ∀ (i : Nat) (c : Command), cs[i]? = some c →
      c.expected = current + i ∧ c.reason ∈ reasons ∧
        (c.action = "PLACE" ∧ (current + i) % 2 = 0 ∨ c.action = "RELEASE" ∧ (current + i) % 2 = 1) := by
  induction cs generalizing current with
  | nil => simp [history] at h; simp [h]
  | cons c rest ih =>
    unfold history at h
    split at h
    · rename_i m q
      obtain ⟨_, step, own, why, turn⟩ := next_facts q
      obtain ⟨size, each⟩ := ih m h
      refine ⟨by simp only [List.length_cons]; omega, fun i x at_ => ?_⟩
      cases i with
      | zero =>
        simp only [List.getElem?_cons_zero, Option.some.injEq] at at_
        subst at_
        simpa using ⟨own, why, turn⟩
      | succ i =>
        have z := each i x (by simpa using at_)
        rw [step] at z
        have same : current + 1 + (i : Int) = current + ((i + 1 : Nat) : Int) := by omega
        rw [same] at z
        exact z
    · simp at h

/-- From a document that nobody held, every accepted command names the revision that its person saw and one of the three
reasons, a hold and its release take turns beginning with a hold, and each adds one row. -/
@[rule "B-BR-FIS-253"]
theorem holds_and_releases_take_turns (cs : List Command) (n : Int) (h : history 0 cs = some n) :
    n = cs.length ∧ ∀ (i : Nat) (c : Command), cs[i]? = some c → c.expected = i ∧
      (c.reason = "TAX_AUDIT" ∨ c.reason = "LITIGATION" ∨ c.reason = "INTERNAL_REVIEW") ∧
        (c.action = "PLACE" ∧ i % 2 = 0 ∨ c.action = "RELEASE" ∧ i % 2 = 1) := by
  obtain ⟨size, each⟩ := history_facts cs 0 n h
  refine ⟨by omega, fun i c at_ => ?_⟩
  obtain ⟨a, b, t⟩ := each i c at_
  refine ⟨by omega, by simpa [reasons] using b, ?_⟩
  rcases t with t | t
  · exact .inl ⟨t.1, by omega⟩
  · exact .inr ⟨t.1, by omega⟩

/-- A document is held exactly when its last command was a hold. -/
@[rule "B-BR-FIS-253"]
theorem an_odd_revision_means_held (cs : List Command) (last : Command) (n : Int)
    (h : history 0 (cs ++ [last]) = some n) : held n = true ↔ last.action = "PLACE" := by
  obtain ⟨size, each⟩ := history_facts _ 0 n h
  obtain ⟨_, _, t⟩ := each cs.length last (by simp)
  simp only [List.length_append, List.length_cons, List.length_nil] at size
  simp only [held, decide_eq_true_eq]
  rcases t with t | t
  · exact ⟨fun _ => t.1, fun _ => by omega⟩
  · constructor
    · intro x; omega
    · intro x
      rw [t.1] at x
      exact absurd x (by decide)

/-! ### The package of a month -/

def nextDay (a : Day) : Day :=
  if a.d < monthDays a.y a.m then { a with d := a.d + 1 } else if a.m < 12 then ⟨a.y, a.m + 1, 1⟩ else ⟨a.y + 1, 1, 1⟩

/-- `parseWindow` over values that were read: the first day inside and the first day after. -/
def window (y m : Nat) (day : Option Day) : Option (Day × Day) :=
  if y < 2000 ∨ 2099 < y ∨ m < 1 ∨ 12 < m then none
  else match day with
    | none => some (⟨y, m, 1⟩, addMonths ⟨y, m, 1⟩ 1)
    | some d => if d.y = y ∧ d.m = m then some (d, nextDay d) else none

def inside (w : Day × Day) (x : Day) : Prop := w.1.key ≤ x.key ∧ x.key < w.2.key

theorem key_order (a b : Day) (ha : a.valid) (hb : b.valid) :
    a.key ≤ b.key ↔ a.y < b.y ∨ a.y = b.y ∧ (a.m < b.m ∨ a.m = b.m ∧ a.d ≤ b.d) := by
  obtain ⟨a1, a2, a3, a4⟩ := ha
  obtain ⟨b1, b2, b3, b4⟩ := hb
  have x := (monthDays_bounds a.y a.m).2
  have y := (monthDays_bounds b.y b.m).2
  unfold Day.key
  omega

/-- The package of a month has every day of that month and no other day. -/
@[rule "B-BR-FIS-254"]
theorem a_month_has_all_of_its_days (y m : Nat) (w : Day × Day) (h : window y m none = some w) (x : Day) (v : x.valid) :
    inside w x ↔ x.y = y ∧ x.m = m := by
  unfold window at h
  split at h
  · simp at h
  · rename_i c
    simp only [Option.some.injEq] at h
    subst h
    have r := (monthDays_bounds x.y x.m).2
    have one := (monthDays_bounds (later ⟨y, m, 1⟩ 1).1 (later ⟨y, m, 1⟩ 1).2).1
    have fits : (1 : Nat) ≤ monthDays (later ⟨y, m, 1⟩ 1).1 (later ⟨y, m, 1⟩ 1).2 := by omega
    have after : addMonths ⟨y, m, 1⟩ 1 = ⟨(later ⟨y, m, 1⟩ 1).1, (later ⟨y, m, 1⟩ 1).2, 1⟩ := by
      simp only [addMonths]
      rw [ite_eq_left fits]
    obtain ⟨v1, v2, v3, v4⟩ := v
    simp only [inside, after, Day.key, later]
    omega

/-- One day of the month can leave alone, with its own documents only: a month over the limit leaves in days. -/
@[rule "B-BR-FIS-254"]
theorem a_day_can_leave_alone (y m : Nat) (d x : Day) (years : 2000 ≤ y ∧ y ≤ 2099) (v : d.valid)
    (own : d.y = y ∧ d.m = m)
    (vx : x.valid) : ∃ w, window y m (some d) = some w ∧ (inside w x ↔ x = d) := by
  have v' := v
  have vx' := vx
  obtain ⟨v1, v2, v3, v4⟩ := v
  obtain ⟨x1, x2, x3, x4⟩ := vx
  refine ⟨(d, nextDay d), ?_, ?_⟩
  · unfold window
    rw [ite_eq_right (by omega)]
    simp [own]
  · have a := (monthDays_bounds d.y d.m).2
    have b := (monthDays_bounds x.y x.m).2
    have eq : x = d ↔ x.y = d.y ∧ x.m = d.m ∧ x.d = d.d := by
      cases x; cases d; simp
    rw [eq]
    have last (h1 : x.y = d.y) (h2 : x.m = d.m) : x.d ≤ monthDays d.y d.m := by rw [← h1, ← h2]; exact x4
    simp only [inside, nextDay]
    have hy : x.y = d.y ∨ x.y ≠ d.y := by omega
    have hm : x.m = d.m ∨ x.m ≠ d.m := by omega
    split
    · simp only [Day.key]; omega
    · split
      · simp only [Day.key]
        rcases hy with hy | hy <;> rcases hm with hm | hm
        · have := last hy hm; omega
        all_goals omega
      · simp only [Day.key]
        rcases hy with hy | hy <;> rcases hm with hm | hm
        · have := last hy hm; omega
        all_goals omega

/-- A day of another month is refused. -/
@[rule "B-BR-FIS-254"]
theorem a_day_of_another_month_is_refused (y m : Nat) (d : Day) (h : ¬(d.y = y ∧ d.m = m)) :
    window y m (some d) = none := by
  unfold window
  split
  · rfl
  · simp [h]

/-- What reaches the file: whole documents or bytes. -/
inductive Part
  | documents (n : Nat) | bytes (n : Nat)
  deriving DecidableEq, Repr

/-- The file while it grows. Nothing means that it failed, and it stays so. -/
def put (file : Option (Nat × Nat)) : Part → Option (Nat × Nat)
  | .documents n => file.bind fun f => if f.1 + n ≤ 5000 then some (f.1 + n, f.2) else none
  | .bytes n => file.bind fun f => if f.2 + n ≤ 16777216 then some (f.1, f.2 + n) else none

def documents : List Part → Nat
  | [] => 0
  | .documents n :: rest => n + documents rest
  | .bytes _ :: rest => documents rest

def size : List Part → Nat
  | [] => 0
  | .bytes n :: rest => n + size rest
  | .documents _ :: rest => size rest

theorem put_none (parts : List Part) : parts.foldl put none = none := by
  induction parts with
  | nil => rfl
  | cons p rest ih => cases p <;> simpa [put] using ih

theorem put_all (parts : List Part) (n b : Nat) (hn : n ≤ 5000) (hb : b ≤ 16777216) :
    parts.foldl put (some (n, b)) =
      if n + documents parts ≤ 5000 ∧ b + size parts ≤ 16777216 then some (n + documents parts, b + size parts)
      else none := by
  induction parts generalizing n b with
  | nil => simp [documents, size, hn, hb]
  | cons p rest ih =>
    cases p with
    | documents k =>
      have more : documents (.documents k :: rest) = k + documents rest := rfl
      have same : size (.documents k :: rest) = size rest := rfl
      rw [more, same, List.foldl_cons]
      simp only [put, Option.bind_some]
      by_cases c : n + k ≤ 5000
      · rw [ite_eq_left c, ih _ _ c hb, Nat.add_assoc]
      · rw [ite_eq_right c, put_none, ite_eq_right (by omega)]
    | bytes k =>
      have more : size (.bytes k :: rest) = k + size rest := rfl
      have same : documents (.bytes k :: rest) = documents rest := rfl
      rw [more, same, List.foldl_cons]
      simp only [put, Option.bind_some]
      by_cases c : b + k ≤ 16777216
      · rw [ite_eq_left c, ih _ _ hn c, Nat.add_assoc]
      · rw [ite_eq_right c, put_none, ite_eq_right (by omega)]

/-- A package is whole, with every document and every byte that was put in it, or there is none: one document over 5,000
or one byte over 16 MiB leaves nothing, wherever it came in the order. -/
@[rule "B-BR-FIS-254"]
theorem a_package_is_whole_or_does_not_exist (parts : List Part) :
    parts.foldl put (some (0, 0)) =
      if documents parts ≤ 5000 ∧ size parts ≤ 16 * 1024 * 1024 then some (documents parts, size parts) else none := by
  have h := put_all parts 0 0 (by omega) (by omega)
  simpa using h

/-! ### Cases for the code -/

def steps : List String := ["read", "prepare", "hold", "issue", "cancel", "approve", "export", "", "READ"]

def stepCases : Array Json := (steps.map fun s => vector (toJson s) (match step s with
  | some (permission, effect, fresh) =>
    Json.mkObj [("permission", permission), ("effect", effect), ("fresh", fresh)]
  | none => Json.mkObj [("permission", ""), ("effect", ""), ("fresh", false)])).toArray

def rights : List String :=
  ["fiscal.document.read", "fiscal.document.prepare", "fiscal.document.approve", "fiscal.document.export",
   "fiscal.document.issue", "fiscal.document.cancel", "fiscal.ledger.read", "fiscal.ledger.manage", "rpt.export.run",
   "audit.event.read"]

/-- One case for each right: the roles that hold it, and whether it may be delegated. -/
def rightCases : Array Json := (rights.map fun p => vector (toJson p) (Json.mkObj
  [("roles", toJson ((Role.all.filter (may · p)).map Role.code)),
    ("delegable", (table.find? (·.permission == p)).any (·.delegable))])).toArray

def Day.text (a : Day) : String :=
  let two (n : Nat) : String := (if n < 10 then "0" else "") ++ toString n
  toString a.y ++ "-" ++ two a.m ++ "-" ++ two a.d

def answer (start today : String) (term : Int) (held : Bool) : Option Retention := do
  let a ← readDay start
  let b ← readDay today
  retention a b term held

def starts : List String :=
  ["2026-12-22", "2026-01-31", "2026-08-31", "2024-02-29", "2025-02-28", "2026-12-31", "2023-10-31", "2099-12-31",
   "2026-01-29"]

def terms : List Int := [0, 1, 2, 3, 6, 11, 12, 13, 24, 60, 1199, 1200]

/-- The last day of each term, the day after it and a day far away. -/
def turning : List (String × String × Int) := starts.flatMap fun s => terms.flatMap fun t =>
  let last := ((readDay s).map (addMonths · t.toNat)).getD ⟨2026, 1, 1⟩
  [s, last.text, (nextDay last).text, "2099-01-01"].map fun today => (s, today, t)

def wrong : List (String × String × Int) :=
  [("", "2026-01-01", 1), ("2026-02-30", "2026-03-01", 1), ("2026-01-01", "", 1), ("2026-01-01", "2026-02-29", 1),
   ("2026-01-01", "2026-01-01", -1), ("2026-01-01", "2026-01-01", 1201), ("2026-1-01", "2026-01-01", 0),
   ("2026-01-01", "2026-01-1", 0), ("2026-13-01", "2026-01-01", 0), ("2026-00-01", "2026-01-01", 0),
   ("2026-01-00", "2026-01-01", 0), ("2026-01-32", "2026-01-01", 0), ("2026/01/01", "2026-01-01", 0),
   ("2026-01-01T00:00:00Z", "2026-01-01", 0), ("20260101", "2026-01-01", 0)]

/-- One table: each question once without a hold and once with it. The answer is the state and the last day. -/
def retentionCases : Array Json :=
  let all := turning ++ wrong
  let ask (h : Bool) : Json := toJson (all.map fun (q : String × String × Int) =>
    match answer q.1 q.2.1 q.2.2 h with
    | some r => r.state ++ " " ++ (r.last.map Day.text).getD ""
    | none => "")
  #[vector (Json.mkObj [("starts", toJson (all.map (·.1))), ("days", toJson (all.map (·.2.1))),
    ("terms", toJson (all.map (·.2.2)))]) (Json.mkObj [("free", ask false), ("held", ask true)])]

def holdQuestions : List (Int × Command) :=
  let turns := ([-1, 0, 1, 2, 3, 4, 1000001] : List Int).flatMap fun current =>
    ([current, current - 1, current + 1, 0] : List Int).flatMap fun expected =>
      ["PLACE", "RELEASE", "REMOVE", ""].map fun action => (current, Command.mk expected action "TAX_AUDIT")
  turns ++ (reasons ++ ["", "case 123", "tax_audit", "TAX_AUDIT ", "OTHER"]).map fun r => (0, ⟨0, "PLACE", r⟩)

def holdCases : Array Json := (holdQuestions.map fun (q : Int × Command) => vector
  (Json.mkObj [("current", toJson q.1), ("expected", toJson q.2.expected), ("action", q.2.action),
    ("reason", q.2.reason)])
  (match next q.1 q.2 with
    | .ok n => Json.mkObj [("revision", toJson n), ("held", held n), ("error", "")]
    | .error e => Json.mkObj [("revision", toJson (0 : Int)), ("held", false), ("error", e)])).toArray

def readMonth (s : String) : Option (Nat × Nat) := (readDay (s ++ "-01")).map fun d => (d.y, d.m)

def months : List String :=
  ["2026-12", "2026-02", "2024-02", "2000-01", "2099-12", "1999-12", "2100-01", "2026-13", "2026-00", "2026-1", "",
   "2026-12-01"]

def days : List (Option String) :=
  none :: ["2026-12-01", "2026-12-22", "2026-12-31", "2026-11-30", "2027-01-01", "2026-02-28", "2026-02-29",
    "2024-02-29", "2099-12-31", "2000-01-01", "", "2026-12-1", "2026-12-32", "2025-12-22"].map some

/-- The first day inside and the first day after, or two empty texts. -/
def windowCases : Array Json := ((months.flatMap fun m => days.map fun d => (m, d)).map
  fun (q : String × Option String) =>
    let w := do
      let m ← readMonth q.1
      match q.2 with
      | none => window m.1 m.2 none
      | some text => window m.1 m.2 (some (← readDay text))
    vector (Json.mkObj (("month", toJson q.1) :: (q.2.map fun d => ("day", toJson d)).toList))
      (toJson (match w with
        | some (a, b) => [a.text, b.text]
        | none => ["", ""]))).toArray

/-- A step with documents above zero puts that many of them, any other puts its bytes. -/
def Part.json : Part → Json
  | .documents n => Json.mkObj [("documents", n), ("bytes", (0 : Nat))]
  | .bytes n => Json.mkObj [("documents", (0 : Nat)), ("bytes", n)]

def packages : List (List Part) :=
  let limit := 16777216
  [[.documents 5000, .bytes 100], [.documents 5001, .bytes 100], [.documents 4999, .bytes 1, .documents 1, .bytes 1],
   [.documents 4999, .bytes 1, .documents 2, .bytes 1], [.documents 1, .bytes limit],
   [.documents 1, .bytes (limit + 1)],
   [.documents 1, .bytes (limit - 1), .documents 1, .bytes 1],
   [.documents 1, .bytes (limit - 1), .documents 1, .bytes 2], [.documents 1, .bytes (limit - 1), .bytes 2, .bytes 1],
   [.documents 5001, .bytes 1, .bytes 1], [.documents 2, .bytes 10, .bytes 20], [.bytes 7]]

def packageCases : Array Json := (packages.map fun (parts : List Part) =>
  vector (toJson (parts.map Part.json)) (match parts.foldl put (some (0, 0)) with
    | some (n, b) => Json.mkObj [("whole", true), ("documents", n), ("bytes", b)]
    | none => Json.mkObj [("whole", false), ("documents", (0 : Nat)), ("bytes", (0 : Nat))])).toArray

def vectors : List Vectors :=
  [⟨"fis3/document-step", ["B-BR-FIS-250"], stepCases⟩, ⟨"fis3/document-rights", ["B-BR-FIS-250"], rightCases⟩,
   ⟨"fis3/retention", ["B-BR-FIS-252", "B-BR-FIS-253"], retentionCases⟩, ⟨"fis3/legal-hold", ["B-BR-FIS-253"],
    holdCases⟩,
   ⟨"fis3/archive-window", ["B-BR-FIS-254"], windowCases⟩, ⟨"fis3/archive-package", ["B-BR-FIS-254"], packageCases⟩]

end Abastevo.Fis3Archive
