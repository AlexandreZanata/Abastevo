import Abastevo.Kernel.Contract

/-! EMP-NOTIF-001: what a notice to a member may say, and what each person who should get it gets
(`docs/enterprise/contract.md`, `internal/modules/orgnotify/domain/notice.go`). -/

namespace Abastevo.Emp2Notice

open Lean (Json toJson)

/-! ### The request of a producer (B-BR-EMP-215) -/

/-- The four types that a parameter may have. -/
inductive Param
  | id
  | code (values : List String)
  | count
  | date

/-- A value as it comes: one of the four kinds of reference, or any other text. The cases say how each is written. -/
inductive Value
  | id (person : Nat)
  | code (word : String)
  | count (n : Nat)
  | date
  | text (words : String)
  deriving DecidableEq

/-- `validValue`. -/
def Param.accepts : Param → Value → Bool
  | .id, .id _ => true
  | .code values, .code word => values.contains word
  | .count, .count n => decide (n ≤ 1000000000)
  | .date, .date => true
  | _, _ => false

structure Kind where
  templates : List String
  params : List (String × Param)
  /-- The parameter in the relative link `/reports/{…}`, when the kind has a link. -/
  link : Option String

structure Request where
  kind : Option Kind
  key : List Char
  template : String
  params : List (String × Value)
  /-- Identifiers of memberships; 0 is a text that is not one. -/
  recipients : List Nat

structure Prepared where
  params : List (String × Value)
  link : Option Value
  recipients : List Nat

def keyStart (c : Char) : Bool := (97 ≤ c.toNat && c.toNat ≤ 122) || (48 ≤ c.toNat && c.toNat ≤ 57)
def keyOk : List Char → Bool
  | [] => false
  | c :: rest => decide (rest.length < 128) && keyStart c && rest.all fun c => keyStart c || "._:-".toList.contains c

def lookup (name : String) (sent : List (String × Value)) : Option Value := (sent.find? (·.1 == name)).map (·.2)

/-- Every declared parameter with its value, or nothing when one is missing or has another type. -/
def typed (sent : List (String × Value)) : List (String × Param) → Option (List (String × Value))
  | [] => some []
  | (name, p) :: rest => do
    let v ← lookup name sent
    if p.accepts v then return (name, v) :: (← typed sent rest) else none

/-- `Catalog.Prepare`. A map has each name once, so equal lengths and every declared name leave no other name. -/
def prepare (r : Request) : Option Prepared := do
  let k ← r.kind
  if !keyOk r.key || !k.templates.contains r.template || r.params.length ≠ k.params.length ||
      r.recipients = [] || 50 < r.recipients.length then none
  let params ← typed r.params k.params
  if !(decide r.recipients.Nodup && r.recipients.all (0 < ·)) then none
  return ⟨params, k.link.bind (lookup · params), r.recipients.mergeSort⟩

theorem prepared {r : Request} {p : Prepared} (h : prepare r = some p) : ∃ k, r.kind = some k ∧
    k.templates.contains r.template = true ∧ r.params.length = k.params.length ∧ r.recipients ≠ [] ∧
    r.recipients.length ≤ 50 ∧ typed r.params k.params = some p.params ∧ r.recipients.Nodup ∧
    (∀ m ∈ r.recipients, 0 < m) ∧ p.recipients = r.recipients.mergeSort ∧
    p.link = k.link.bind (lookup · p.params) := by
  unfold prepare at h
  cases kind : r.kind with
  | none => simp [kind] at h
  | some k =>
    refine ⟨k, rfl, ?_⟩
    simp only [kind, Option.bind_eq_bind, Option.bind_some] at h
    split at h
    · cases h
    · rename_i shape
      simp only [Bool.or_eq_true, not_or, Bool.not_eq_true, Bool.not_eq_false', decide_eq_false_iff_not, ne_eq,
        Decidable.not_not, Nat.not_lt] at shape
      simp only [Option.pure_def, Option.bind_eq_some_iff] at h
      obtain ⟨params, ok, h⟩ := h
      split at h
      · simp at h
      · rename_i people
        simp only [Bool.not_eq_true, Bool.not_eq_false', Bool.and_eq_true, decide_eq_true_eq, List.all_eq_true]
          at people
        cases h
        exact ⟨shape.1.1.1.2, shape.1.1.2, shape.1.2, shape.2, ok, people.1, people.2, rfl, rfl⟩

theorem typed_all (sent : List (String × Value)) (declared : List (String × Param)) (out : List (String × Value))
    (h : typed sent declared = some out) : out.map (·.1) = declared.map (·.1) ∧
      ∀ entry ∈ out, ∃ p, (entry.1, p) ∈ declared ∧ p.accepts entry.2 = true ∧ lookup entry.1 sent = some entry.2 := by
  induction declared generalizing out with
  | nil => simp only [typed, Option.some.injEq] at h; subst h; simp
  | cons d rest ih =>
    obtain ⟨name, p⟩ := d
    simp only [typed, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.ite_none_right_eq_some, Option.pure_def,
      Option.some.injEq] at h
    obtain ⟨v, found, fits, tail, more, rfl⟩ := h
    obtain ⟨names, all⟩ := ih tail more
    refine ⟨by simp [names], ?_⟩
    intro entry mem
    rcases List.mem_cons.mp mem with rfl | later
    · exact ⟨p, by simp, fits, found⟩
    · obtain ⟨q, declared, ok, same⟩ := all entry later
      exact ⟨q, by simp [declared], ok, same⟩

/-- A stored notice says only references: it has exactly the parameters of its kind, and each value is an identifier,
a word of the list, a count up to a thousand million or a date. No other text passes, in whatever parameter. -/
@[rule "B-BR-EMP-215"]
theorem a_notice_says_only_typed_references (r : Request) (p : Prepared) (h : prepare r = some p) :
    ∃ k, r.kind = some k ∧ p.params.map (·.1) = k.params.map (·.1) ∧ ∀ entry ∈ p.params,
      (∃ n, entry.2 = .id n) ∨ (∃ word values, entry.2 = .code word ∧ (entry.1, .code values) ∈ k.params ∧
        word ∈ values) ∨ (∃ n, entry.2 = .count n ∧ n ≤ 1000000000) ∨ entry.2 = .date := by
  obtain ⟨k, kind, _, _, _, _, ok, _⟩ := prepared h
  obtain ⟨names, all⟩ := typed_all _ _ _ ok
  refine ⟨k, kind, names, ?_⟩
  intro entry mem
  obtain ⟨param, declared, fits, _⟩ := all entry mem
  obtain ⟨name, value⟩ := entry
  cases param <;> cases value <;> simp_all [Param.accepts]
  exact ⟨_, declared, fits⟩

/-- One free text among the parameters is enough to refuse the whole request. -/
@[rule "B-BR-EMP-215"]
theorem free_text_is_refused (r : Request) (name words : String) (k : Kind) (kind : r.kind = some k)
    (declared : name ∈ k.params.map (·.1)) (sent : lookup name r.params = some (.text words)) :
    prepare r = none := by
  cases h : prepare r with
  | none => rfl
  | some p =>
    obtain ⟨k', kind', _, _, _, _, ok, _⟩ := prepared h
    rw [kind] at kind'; cases kind'
    obtain ⟨names, all⟩ := typed_all _ _ _ ok
    rw [← names, List.mem_map] at declared
    obtain ⟨entry, mem, rfl⟩ := declared
    obtain ⟨param, _, fits, found⟩ := all entry mem
    rw [sent] at found
    cases found' : entry.2 <;> simp_all [Param.accepts] <;> cases param <;> simp_all [Param.accepts]

/-- A request reaches 1 to 50 people, each once, and all of them are the ones that the producer named. -/
@[rule "B-BR-EMP-215"]
theorem a_request_names_one_to_fifty_people_once (r : Request) (p : Prepared) (h : prepare r = some p) :
    1 ≤ p.recipients.length ∧ p.recipients.length ≤ 50 ∧ p.recipients.Nodup ∧
      ∀ m, m ∈ p.recipients ↔ m ∈ r.recipients := by
  obtain ⟨_, _, _, _, some_, few, _, once, _, sorted, _⟩ := prepared h
  have perm := List.mergeSort_perm r.recipients (fun a b => decide (a ≤ b))
  rw [sorted]
  refine ⟨?_, by rw [perm.length_eq]; exact few, perm.symm.nodup once, fun m => perm.mem_iff⟩
  rw [perm.length_eq]; exact List.length_pos_iff.mpr some_

/-- The order in which a producer names the people is not content: a repeated request in another order is the same. -/
@[rule "B-BR-EMP-215"]
theorem the_order_of_the_people_is_not_content (r : Request) (people : List Nat) (same : people.Perm r.recipients) :
    prepare { r with recipients := people } = prepare r := by
  have empty : (people = []) = (r.recipients = []) := by
    apply propext; constructor <;> intro h
    · subst h; exact List.nil_perm.mp same
    · rw [h] at same; exact List.perm_nil.mp same
  have once : (decide people.Nodup) = decide r.recipients.Nodup := by simp [same.nodup_iff]
  have real : (people.all (0 < ·)) = r.recipients.all (0 < ·) := by
    rw [Bool.eq_iff_iff]; simp only [List.all_eq_true]
    exact ⟨fun h x m => h x (same.mem_iff.mpr m), fun h x m => h x (same.mem_iff.mp m)⟩
  have sorted : people.mergeSort = r.recipients.mergeSort := by
    have ordered (l : List Nat) : (l.mergeSort).Pairwise fun a b => a ≤ b := by
      have := List.pairwise_mergeSort (le := fun a b : Nat => decide (a ≤ b)) (by simp; omega) (by simp; omega) l
      simpa using this
    refine List.Perm.eq_of_pairwise (le := (· ≤ ·)) ?_ (ordered _) (ordered _) ?_
    · intro a b _ _ h k; exact Nat.le_antisymm h k
    · exact ((List.mergeSort_perm _ _).trans same).trans (List.mergeSort_perm _ _).symm
  simp only [prepare, empty, once, real, sorted, same.length_eq]

/-! ### What each person gets (B-BR-EMP-217) -/

inductive Outcome | delivered | ineligible | muted | limited
  deriving DecidableEq, Repr

structure Person where
  mandatory : Bool
  eligible : Bool
  muted : Bool
  deriving Repr

def hourly : Nat := 20

/-- `Screen`: the right to get the notice comes before the preference. -/
def screen (p : Person) : Option Outcome :=
  if !p.eligible then some .ineligible else if p.muted && !p.mandatory then some .muted else none

/-- One person and one kind in one hour. `used` is the row that `ConsumeBudget` counts in the database. -/
def settle (used : Nat) (p : Person) : Outcome × Nat :=
  match screen p with
  | some outcome => (outcome, used)
  | none => if used < hourly then (.delivered, used + 1) else (.limited, used)

def hour : Nat → List Person → List Outcome
  | _, [] => []
  | used, p :: rest => (settle used p).1 :: hour (settle used p).2 rest

/-- Nobody is forgotten in silence: there is one outcome for each person that was asked about. -/
@[rule "B-BR-EMP-217"]
theorem every_person_has_one_outcome (used : Nat) (people : List Person) :
    (hour used people).length = people.length := by
  induction people generalizing used with
  | nil => rfl
  | cons p rest ih => simp [hour, ih]

/-- However many requests come in one hour, at most twenty of a kind are delivered to a person. -/
@[rule "B-BR-EMP-217"]
theorem at_most_twenty_of_a_kind_in_an_hour (used : Nat) (people : List Person) (start : used ≤ hourly) :
    used + (hour used people).count .delivered ≤ 20 := by
  induction people generalizing used with
  | nil => simpa [hour, hourly] using start
  | cons p rest ih =>
    simp only [hour, settle]
    cases s : screen p with
    | some outcome =>
      have other : outcome ≠ .delivered := by
        unfold screen at s; split at s
        · cases s; decide
        · split at s
          · cases s; decide
          · cases s
      simpa [List.count_cons, other] using ih used start
    | none =>
      by_cases room : used < hourly
      · have := ih (used + 1) (by omega)
        simp only [room, ite_true, List.count_cons, beq_self_eq_true]; omega
      · simpa [room, List.count_cons] using ih used start

/-- A person without the right gets nothing, and the preference is not even looked at. A kind that is mandatory is
never lost to a preference, and a kind that is not mandatory is never delivered against one. -/
@[rule "B-BR-EMP-217"]
theorem the_right_comes_first_and_the_preference_counts_only_for_optional_kinds (used : Nat) (p : Person) :
    (p.eligible = false → (settle used p).1 = .ineligible) ∧
      (p.mandatory = true → (settle used p).1 ≠ .muted) ∧
      (p.eligible = true → p.mandatory = false → p.muted = true → (settle used p).1 = .muted) ∧
      ((settle used p).1 = .delivered → (settle used p).2 = used + 1 ∧ p.eligible = true) ∧
      ((settle used p).1 ≠ .delivered → (settle used p).2 = used) := by
  obtain ⟨mandatory, eligible, muted⟩ := p
  by_cases room : used < hourly <;> cases mandatory <;> cases eligible <;> cases muted <;> simp [settle, screen, room]

/-! ### Cases -/

def Value.json : Value → Json
  | .id n => Json.mkObj [("type", "id"), ("n", n)]
  | .code word => Json.mkObj [("type", "code"), ("text", word)]
  | .count n => Json.mkObj [("type", "count"), ("n", n)]
  | .date => Json.mkObj [("type", "date")]
  | .text words => Json.mkObj [("type", "text"), ("text", words)]

def report : Kind :=
  { templates := ["test.report.ready.v1", "test.report.ready.v2"], link := some "report_id",
    params := [("report_id", .id), ("format", .code ["CSV", "PDF"]), ("rows", .count), ("day", .date)] }
def access : Kind := { templates := ["test.access.changed.v1"], params := [], link := none }

def sent : List (String × Value) :=
  [("report_id", .id 900), ("format", .code "CSV"), ("rows", .count 42), ("day", .date)]
def ask : Request :=
  { kind := some report, key := "report:900".toList, template := "test.report.ready.v1", params := sent,
    recipients := [2, 1] }

def requestCase (kind : String) (r : Request) : Json :=
  vector (Json.mkObj [("kind", kind), ("key", String.ofList r.key), ("template", r.template),
      ("params", Json.mkObj (r.params.map fun (name, v) => (name, v.json))), ("recipients", toJson r.recipients)])
    (match prepare r with
      | none => Json.mkObj [("ok", false)]
      | some p => Json.mkObj [("ok", true), ("link", (p.link.map Value.json).getD Json.null),
          ("recipients", toJson p.recipients), ("params", p.params.length)])

def requestCases : Array Json := Id.run do
  let mut out := #[requestCase "test.report.ready" ask]
  let values : List Value := [.id 7, .code "CSV", .code "PDF", .code "XLSX", .count 0, .count 1000000000,
    .count 1000000001, .date, .text "", .text "Synthetic words", .text "-1", .text "042", .text "4.2", .text "csv",
    .text "2026-02-30", .text "2026-11-14T10:00:00Z", .text "00000000-0000-0000-0000-000000000000",
    .text "7B0E2A54-0000-4000-8000-0000000000AB", .text "-15.6,-56.0", .text "CSV\n"]
  for (name, _) in sent do
    for v in values do
      out := out.push (requestCase "test.report.ready"
        { ask with params := sent.map fun e => if e.1 = name then (name, v) else e })
    out := out.push (requestCase "test.report.ready" { ask with params := sent.filter (·.1 ≠ name) })
    out := out.push (requestCase "test.report.ready"
      { ask with params := (sent.filter (·.1 ≠ name)) ++ [("latitude", .count 1)] })
  out := out.push (requestCase "test.report.ready" { ask with params := sent ++ [("attachment", .id 7)] })
  for people in [[], [0], [1, 0], [1, 1], [3, 1, 2], [2, 3, 1], [1, 2, 1], (List.range 50).map (· + 1),
      (List.range 51).map (· + 1)] do
    out := out.push (requestCase "test.report.ready" { ask with recipients := people })
  let long (n : Nat) := String.ofList (List.replicate n 'k')
  for key in ["", "a", "9", "A", "-a", ":a", "a-._:9", "a b", "a/b", "á", "aB", long 127, long 128, long 129] do
    out := out.push (requestCase "test.report.ready" { ask with key := key.toList })
  for template in ["test.report.ready.v2", "test.report.ready.v3", "test.access.changed.v1", ""] do
    out := out.push (requestCase "test.report.ready" { ask with template })
  let bare : Request := { ask with kind := some access, template := "test.access.changed.v1", params := [] }
  out := out.push (requestCase "test.access.changed" bare)
  out := out.push (requestCase "test.access.changed" { bare with params := [("rows", .count 1)] })
  out := out.push (requestCase "test.unknown.kind" { ask with kind := none })
  return out

def personCases : Array Json := Id.run do
  let mut out := #[]
  for mandatory in [false, true] do
    for eligible in [false, true] do
      for muted in [false, true] do
        for used in [0, 1, 18, 19, 20, 21] do
          let (outcome, next) := settle used ⟨mandatory, eligible, muted⟩
          let (reason, text) := match outcome with
            | .delivered => ("", "DELIVERED") | .ineligible => ("INELIGIBLE", "SUPPRESSED")
            | .muted => ("MUTED", "SUPPRESSED") | .limited => ("LIMITED", "SUPPRESSED")
          out := out.push (vector (Json.mkObj [("mandatory", mandatory), ("eligible", eligible), ("muted", muted),
            ("used", (used : Nat))]) (Json.mkObj [("outcome", text), ("reason", reason), ("used", next)]))
  return out

def vectors : List Vectors :=
  [ ⟨"emp2/notice-request", ["B-BR-EMP-215"], requestCases⟩,
    ⟨"emp2/notice-outcome", ["B-BR-EMP-217"], personCases⟩ ]

end Abastevo.Emp2Notice
