import Abastevo.Rules.Emp1Review

/-! Work that phones send to the server: a batch of operations and the answers to reviewed ones
(`docs/enterprise/contract.md`, B-BR-EMP-108, 109, 111 to 113, 163, 165 and 166). -/

namespace Abastevo.Emp1Intake

open Lean
open Emp1Review (Text Runs text runsJson longest)

inductive Refusal | binding | digest | invalid | limit | budget | denied
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String
  | binding => "BINDING" | digest => "DIGEST" | invalid => "INVALID" | limit => "LIMIT" | budget => "BUDGET"
  | denied => "DENIED"

/-! ### A batch (B-BR-EMP-108, 109, 111, 112, 113) -/

/-- What is wrong with an operation before anybody reads its content. -/
inductive Damage | none | broken | digest | company | member | device
  deriving DecidableEq, Repr

def Damage.refusal : Damage → Option Refusal
  | none => .none | broken => some .invalid | digest => some .digest | company | member | device => some .binding

/-- What the store does with one operation: a final answer, one that waits for another operation, the answer of another
operation, a fault, or the news that the sender lost the right to send. -/
inductive Stored | final | waits | foreign | fault | denied
  deriving DecidableEq, Repr

structure Item where
  id : Nat
  damage : Damage := .none
  /-- The server has a producer for this type of operation. -/
  installed : Bool := true
  store : Stored := .final
  deriving DecidableEq, Repr

structure Batch where
  /-- The proof in the body is the one of the request. -/
  proof : Bool := true
  budget : Bool := true
  items : List Item := []
  deriving Repr

inductive Reply | final | waits | unavailable
  deriving DecidableEq, Repr

/-- What the sender gets, what was charged to the budget and which operations reached the store. -/
structure Result where
  answer : Except Refusal (List Reply)
  charged : Option Nat := none
  called : List Nat := []

/-- One operation as if it came alone; nothing when the right to send is gone. -/
def Item.reply (i : Item) : Option Reply :=
  if !i.installed then some .unavailable else
  match i.store with
  | .final => some .final | .waits => some .waits | .foreign | .fault => some .unavailable | .denied => none

/-- The loop of `Service.intake`: which operations reach the store, and the answers. -/
def work : List Item → List Nat × Option (List Reply)
  | [] => ([], some [])
  | i :: rest =>
    let called := if i.installed then [i.id] else []
    match i.reply with
    | none => (called, none)
    | some r => let (more, all) := work rest; (called ++ more, all.map (r :: ·))

/-- A body that says one identifier twice is refused by the reader of the body, before anything else. -/
def twice (items : List Item) : Bool :=
  let ids := (items.filter (·.damage ≠ .broken)).map (·.id)
  ids.length ≠ ids.eraseDups.length

/-- `ParseBatch` and `Preflight`: why a body is refused before any work. -/
def refused (b : Batch) : Option Refusal :=
  if twice b.items then some .invalid else if !b.proof then some .binding else
  b.items.findSome? (·.damage.refusal)

/-- `Service.Intake`. -/
def run (b : Batch) : Result :=
  match refused b with
  | some r => { answer := .error r }
  | none =>
    if !b.budget then { answer := .error .budget, charged := some (max 1 b.items.length) } else
    { answer := match (work b.items).2 with | none => .error .denied | some l => .ok l,
      charged := some (max 1 b.items.length), called := (work b.items).1 }

theorem sound (b : Batch) (h : refused b = none) : b.proof = true ∧ ∀ i ∈ b.items, i.damage = .none := by
  unfold refused at h
  repeat (split at h; · simp at h)
  rename_i proof
  refine ⟨by simpa using proof, fun i hi => ?_⟩
  have := List.findSome?_eq_none_iff.mp h i hi
  revert this
  cases i.damage <;> simp [Damage.refusal]

/-- One damaged operation, or a proof that is not the one of the request, refuses the whole body, wherever it is in the
list: nothing is charged and no operation reaches the store. -/
@[rule "B-BR-EMP-108"]
theorem a_damaged_body_leaves_nothing_behind (b : Batch)
    (h : b.proof = false ∨ ∃ i ∈ b.items, i.damage ≠ .none) :
    (∃ r, (run b).answer = .error r) ∧ (run b).charged = none ∧ (run b).called = [] := by
  cases r : refused b with
  | some x => simp [run, r]
  | none =>
    have ok := sound b r
    rcases h with h | ⟨i, hi, bad⟩
    · simp [h] at ok
    · exact absurd (ok.2 i hi) bad

/-- What reached the store came from a body without a fault, whose sender had paid for all of it. -/
@[rule "B-BR-EMP-108" "B-BR-EMP-113"]
theorem the_store_sees_only_a_sound_and_paid_body (b : Batch) (h : (run b).called ≠ []) :
    b.proof = true ∧ b.budget = true ∧ (∀ i ∈ b.items, i.damage = .none) ∧ (run b).charged = some b.items.length := by
  cases r : refused b with
  | some x => simp [run, r] at h
  | none =>
    cases paid : b.budget with
    | false => simp [run, r, paid] at h
    | true =>
      have some_ : 1 ≤ b.items.length := by
        cases e : b.items with
        | nil => simp [run, r, paid, e, work] at h
        | cons _ _ => simp
      refine ⟨(sound b r).1, rfl, (sound b r).2, ?_⟩
      simp [run, r, paid]
      omega

/-- The budget is charged once and for the whole body, also for an empty one; without it nothing starts. -/
@[rule "B-BR-EMP-113"]
theorem the_budget_is_charged_once_for_the_whole_body (b : Batch) (n : Nat) (h : (run b).charged = some n) :
    n = max 1 b.items.length ∧ 1 ≤ n ∧ (b.budget = false → (run b).called = [] ∧ (run b).answer = .error .budget) := by
  cases r : refused b with
  | some x => simp [run, r] at h
  | none =>
    have e : n = max 1 b.items.length := by
      cases paid : b.budget <;> simp [run, r, paid] at h <;> exact h.symm
    exact ⟨e, by omega, fun poor => by simp [run, r, poor]⟩

theorem work_all (items : List Item) (l : List Reply) (h : (work items).2 = some l) :
    items.map Item.reply = l.map some := by
  induction items generalizing l with
  | nil => simp [work] at h; subst h; rfl
  | cons i rest ih =>
    simp only [work] at h
    cases r : i.reply with
    | none => simp [r] at h
    | some one =>
      simp only [r, Option.map_eq_some_iff] at h
      obtain ⟨more, e, rfl⟩ := h
      simp [r, ih more e]

theorem run_ok (b : Batch) (l : List Reply) (h : (run b).answer = .ok l) :
    b.proof = true ∧ b.budget = true ∧ (∀ i ∈ b.items, i.damage = .none) ∧ b.items.map Item.reply = l.map some := by
  cases r : refused b with
  | some x => simp [run, r] at h
  | none =>
    cases paid : b.budget with
    | false => simp [run, r, paid] at h
    | true =>
      refine ⟨(sound b r).1, rfl, (sound b r).2, work_all _ _ ?_⟩
      cases w : (work b.items).2 with
      | none => simp [run, r, paid, w] at h
      | some m => simp [run, r, paid, w] at h; rw [h]

/-- Each operation gets the answer that it would get in a body of its own: a fault, a wait or a type that the server
does not know changes no other answer, and none is missing. -/
@[rule "B-BR-EMP-109"]
theorem each_operation_is_answered_as_if_it_came_alone (b : Batch) (l : List Reply) (h : (run b).answer = .ok l) :
    l.length = b.items.length
      ∧ ∀ k (hk : k < b.items.length) (hl : k < l.length),
          (run { b with items := [b.items[k]] }).answer = .ok [l[k]] := by
  obtain ⟨proof, budget, sound, all⟩ := run_ok b l h
  have size : l.length = b.items.length := by simpa using (congrArg List.length all).symm
  refine ⟨size, fun k hk hl => ?_⟩
  have one : (b.items[k]).reply = some l[k] := by
    have := congrArg (·[k]?) all
    simpa [hk, hl] using this
  have good := sound _ (List.getElem_mem hk)
  simp [run, refused, twice, proof, budget, good, Damage.refusal, work, one, List.eraseDups_cons]

/-- A final answer is always the one that the store gave for this very operation; the answer of another operation, a
fault or an unknown type never becomes one. -/
@[rule "B-BR-EMP-109"]
theorem a_final_answer_is_the_stored_one (b : Batch) (l : List Reply) (h : (run b).answer = .ok l) (k : Nat)
    (hk : k < b.items.length) (hl : k < l.length) :
    l[k] = .final ↔ b.items[k].installed = true ∧ b.items[k].store = .final := by
  have all := (run_ok b l h).2.2.2
  have one : (b.items[k]).reply = some l[k] := by
    have := congrArg (·[k]?) all
    simpa [hk, hl] using this
  unfold Item.reply at one
  revert one
  cases b.items[k].installed <;> cases b.items[k].store <;> simp <;> intro e <;> simp [← e]

theorem work_denied (before after : List Item) (i : Item) (gone : i.reply = none)
    (well : ∀ j ∈ before, j.reply ≠ none) :
    work (before ++ i :: after) = (((before ++ [i]).filter (·.installed)).map (·.id), none) := by
  induction before with
  | nil =>
    have : i.installed = true := by
      cases e : i.installed with
      | true => rfl
      | false => simp [Item.reply, e] at gone
    simp [work, gone, this]
  | cons j rest ih =>
    have := well j List.mem_cons_self
    cases r : j.reply with
    | none => exact absurd r this
    | some one =>
      simp only [List.cons_append, work, r, ih fun x hx => well x (List.mem_cons_of_mem _ hx)]
      cases on : j.installed <;> simp [on]

/-- When the sender loses the right in the middle of a body, no answer is given, not even the ones of the operations
before, and none of the operations after it is tried. -/
@[rule "B-BR-EMP-112"]
theorem lost_authority_withholds_every_answer (b : Batch) (before after : List Item) (i : Item)
    (split_ : b.items = before ++ i :: after) (gone : i.reply = none) (well : ∀ j ∈ before, j.reply ≠ none)
    (started : (run b).charged ≠ none) (paid : b.budget = true) :
    (run b).answer = .error .denied ∧ (run b).called = ((before ++ [i]).filter (·.installed)).map (·.id) := by
  have w := work_denied before after i gone well
  cases r : refused b with
  | some x => simp [run, r] at started
  | none => simp only [run, r, paid, split_, w]; simp

/-! ### The answers to reviewed operations (B-BR-EMP-165, 166) -/

structure Selector where
  operation : Nat
  digest : Nat := 1
  deriving DecidableEq, Repr

structure Decision where
  about : Selector
  item : Nat
  outcome : String := "ACCEPTED"
  revision : Option Int := some 1
  reviewRevision : Int := 2
  reason : Text := []
  deriving DecidableEq, Repr

structure Slot where
  selector : Selector
  decision : Option Decision := none
  deriving DecidableEq, Repr

structure Exchange where
  asked : List Selector
  /-- The review that the phone keeps for each operation. -/
  reviews : List Nat
  sameSource : Bool := true
  /-- The request, the account, the server, the organization, the member and the device of the answer. -/
  sameHeader : Bool := true
  slots : List Slot
  deriving Repr

/-- `NewReviewResolution`: one decision of a review, always the second revision of its item. -/
def Decision.valid (d : Decision) : Bool :=
  decide (d.reviewRevision = 2) && d.reason.clean && decide (d.reason.length ≤ longest)
    && (d.reason.says || (d.reason.isEmpty && d.outcome != "REFUSED"))
    && ((d.outcome == "ACCEPTED" && d.revision.any (decide <| 1 ≤ ·)) || (d.outcome == "REFUSED" && d.revision.isNone))

def compare (a b : Selector) : Option Refusal :=
  if a.operation ≠ b.operation then some .binding else if a.digest ≠ b.digest then some .digest else none

/-- One slot against the question in the same place. -/
def Slot.refusal (s : Slot) (want : Selector) (review : Nat) : Option Refusal :=
  (compare s.selector want).or <| s.decision.bind fun d =>
    if !d.valid then some .invalid
    else (compare d.about s.selector).or (if d.item ≠ review then some .binding else none)

def scan : List Slot → List Selector → List Nat → Option Refusal
  | s :: slots, want :: asked, review :: reviews => (s.refusal want review).or (scan slots asked reviews)
  | _, _, _ => none

/-- `NewReviewResultsRequest` and `ParseReviewResultsResponse`. -/
def Exchange.read (e : Exchange) : Except Refusal (List Slot) :=
  if 50 < e.asked.length then .error .limit else
  if !decide (e.asked.map (·.operation)).Nodup then .error .invalid else
  if !e.sameSource || e.reviews.length ≠ e.asked.length || !e.sameHeader || e.slots.length ≠ e.asked.length then
    .error .binding
  else match scan e.slots e.asked e.reviews with | some r => .error r | none => .ok e.slots

theorem compare_ok {a b : Selector} (h : compare a b = none) : a = b := by
  unfold compare at h
  repeat (split at h; · simp at h)
  rename_i x y
  cases a; cases b
  simp only [ne_eq, Decidable.not_not] at x y
  simp only [x, y]

theorem scan_ok (slots : List Slot) (asked : List Selector) (reviews : List Nat) (h : scan slots asked reviews = none)
    (a : slots.length = asked.length) (b : reviews.length = asked.length) (k : Nat) (hs : k < slots.length)
    (ha : k < asked.length) (hr : k < reviews.length) : slots[k].refusal asked[k] reviews[k] = none := by
  induction slots generalizing asked reviews k with
  | nil => simp at hs
  | cons s slots ih =>
    cases asked with
    | nil => simp at a
    | cons want asked =>
      cases reviews with
      | nil => simp at b
      | cons review reviews =>
        simp only [scan, Option.or_eq_none_iff] at h
        cases k with
        | zero => exact h.1
        | succ k =>
          exact ih asked reviews h.2 (by simpa using a) (by simpa using b) k (by simpa using hs) (by simpa using ha)
            (by simpa using hr)

theorem read_ok (e : Exchange) (l : List Slot) (h : e.read = .ok l) :
    l = e.slots ∧ e.asked.length ≤ 50 ∧ e.sameSource = true ∧ e.sameHeader = true ∧ e.slots.length = e.asked.length
      ∧ e.reviews.length = e.asked.length ∧ scan e.slots e.asked e.reviews = none := by
  unfold Exchange.read at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · split at h
        · simp at h
        · rename_i few _ same _ clean
          simp at h
          simp only [ne_eq, Bool.or_eq_true, Bool.not_eq_eq_eq_not, Bool.not_true, decide_eq_true_eq, not_or,
            Bool.not_eq_false, Decidable.not_not] at same
          exact ⟨h.symm, by omega, same.1.1.1, same.1.2, same.2, same.1.1.2, clean⟩

/-- The answer has one place for each question, in the order of the questions and for the same content: none is left
out, added or moved, and it is of the same person, device and company that asked. -/
@[rule "B-BR-EMP-165"]
theorem every_question_has_one_answer_in_its_place (e : Exchange) (l : List Slot) (h : e.read = .ok l) :
    l.map (·.selector) = e.asked ∧ l.length ≤ 50 ∧ e.sameSource = true ∧ e.sameHeader = true := by
  obtain ⟨rfl, few, source, header, size, reviews, clean⟩ := read_ok e l h
  refine ⟨List.ext_getElem (by simpa using size) fun k hk ha => ?_, by omega, source, header⟩
  have hk' : k < e.slots.length := by simpa using hk
  have := scan_ok _ _ _ clean size reviews k hk' ha (by omega)
  simp only [Slot.refusal, Option.or_eq_none_iff] at this
  simpa using compare_ok this.1

/-- A decision that the phone stores is of the operation, the content and the review that it asked about. One that is
of another refuses the whole answer, also what was right in it. -/
@[rule "B-BR-EMP-166"]
theorem a_decision_is_of_the_review_that_was_asked (e : Exchange) (k : Nat) (d : Decision) (hs : k < e.slots.length)
    (ha : k < e.asked.length) (hr : k < e.reviews.length) (here : e.slots[k].decision = some d) :
    (∀ l, e.read = .ok l → d.about = e.asked[k] ∧ d.item = e.reviews[k] ∧ d.valid = true)
      ∧ (d.about ≠ e.asked[k] ∨ d.item ≠ e.reviews[k] → ∃ r, e.read = .error r) := by
  have ok : ∀ l, e.read = .ok l → d.about = e.asked[k] ∧ d.item = e.reviews[k] ∧ d.valid = true := by
    intro l h
    obtain ⟨_, _, _, _, size, reviews, clean⟩ := read_ok e l h
    have := scan_ok _ _ _ clean size reviews k hs ha hr
    simp only [Slot.refusal, here, Option.bind_some, Option.or_eq_none_iff] at this
    obtain ⟨a, b⟩ := this
    split at b
    · simp at b
    · rename_i valid
      simp only [Option.or_eq_none_iff] at b
      refine ⟨(compare_ok b.1).trans (compare_ok a), ?_, by simpa using valid⟩
      have := b.2
      split at this
      · simp at this
      · rename_i same; simpa using same
  refine ⟨ok, fun wrong => ?_⟩
  cases r : e.read with
  | error x => exact ⟨x, rfl⟩
  | ok l =>
    have := ok l r
    rcases wrong with w | w
    · exact absurd this.1 w
    · exact absurd this.2.1 w

/-- A refusal always says why and has no record; an acceptance names the record that it made and may be silent. A
reason keeps to one line and to 280 characters. -/
theorem a_decision_says_what_was_done (d : Decision) (h : d.valid = true) :
    (d.outcome = "REFUSED" ↔ d.revision = none) ∧ (d.outcome = "REFUSED" → d.reason.says = true)
      ∧ (d.outcome = "ACCEPTED" ↔ ∃ n, d.revision = some n ∧ 1 ≤ n) ∧ d.reason.length ≤ longest
      ∧ d.reason.clean = true ∧ d.reviewRevision = 2 := by
  simp only [Decision.valid, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq, beq_iff_eq, bne_iff_ne] at h
  obtain ⟨⟨⟨⟨second, clean⟩, short⟩, says⟩, kind⟩ := h
  refine ⟨?_, ?_, ?_, short, clean, second⟩
  · rcases kind with ⟨o, r⟩ | ⟨o, r⟩
    · cases v : d.revision with
      | none => simp [v] at r
      | some _ => simp [o]
    · simpa [o] using r
  · intro refused
    rcases says with s | s
    · exact s
    · exact absurd refused s.2
  · rcases kind with ⟨o, r⟩ | ⟨o, r⟩
    · cases v : d.revision with
      | none => simp [v] at r
      | some n => simpa [o, v] using r
    · have : d.revision = none := by simpa using r
      simp [o, this]

/-! ### Cases for the code -/

def Damage.name : Damage → String
  | none => "" | broken => "BROKEN" | digest => "DIGEST" | company => "COMPANY" | member => "MEMBER"
  | device => "DEVICE"
def Stored.name : Stored → String
  | final => "FINAL" | waits => "WAITS" | foreign => "FOREIGN" | fault => "FAULT" | denied => "DENIED"
def Reply.name : Reply → String
  | final => "REJECTED" | waits => "DEPENDENCY_PENDING" | unavailable => "UNAVAILABLE"

def batchCase (b : Batch) : Json :=
  let r := run b
  vector
    (Json.mkObj [("proof", b.proof), ("budget", b.budget), ("items", Json.arr (b.items.map fun i => Json.mkObj
      [("id", i.id), ("damage", i.damage.name), ("installed", i.installed), ("store", i.store.name)]).toArray)])
    (Json.mkObj [("error", match r.answer with | .error e => e.code | .ok _ => ""),
      ("replies", toJson (match r.answer with | .error _ => [] | .ok l => l.map Reply.name)),
      ("charged", toJson (r.charged.getD 0)), ("called", toJson r.called)])

def batchCases : Array Json :=
  let stores : List Stored := [.final, .waits, .foreign, .fault, .denied]
  let damages : List Damage := [.broken, .digest, .company, .member, .device]
  let one : Item := { id := 1 }
  let all : List Batch := [({} : Batch), { budget := false }, { proof := false }, { items := [one] },
      { items := [one], budget := false }, { items := [one], proof := false }, { items := [one, one] },
      { items := [one, one], proof := false },
      { items := [one, { id := 2 }, one] }, { items := (List.range 50).map fun n => { id := n + 1 } }]
    ++ damages.flatMap (fun damage => [
      { items := [{ id := 1, damage }] }, { items := [one, { id := 2 }, { id := 3, damage }] },
      { items := [{ id := 1, damage }, one, { id := 2, store := .denied }] },
      { items := [one, { id := 2, damage }], budget := false } ])
    ++ damages.map (fun damage => { items := [{ id := 1, damage }, { id := 2, damage := .digest }] })
    ++ stores.flatMap (fun a => stores.map fun b => { items := [{ id := 1, store := a }, { id := 2, store := b }] })
    ++ stores.flatMap (fun a => [
      { items := [one, { id := 2, installed := false, store := a }, { id := 3, store := .waits }] },
      { items := [one, { id := 2, store := .fault }, { id := 3, store := a }, { id := 4 }] } ])
  (all.map batchCase).toArray

def Selector.json (s : Selector) : Json := Json.mkObj [("operation", s.operation), ("digest", s.digest)]

def Slot.withReason (words : Text) (s : Slot) : Slot :=
  { s with decision := s.decision.map fun d => { d with reason := words } }

def Slot.json (s : Slot) : Json :=
  Json.mkObj [("selector", s.selector.json), ("decision", match s.decision with
    | none => Json.null
    | some d => Json.mkObj [("about", d.about.json), ("item", d.item), ("outcome", d.outcome),
      ("revision", toJson d.revision), ("reviewRevision", toJson d.reviewRevision)])]

def exchangeCase (e : Exchange) (reason : Runs := []) : Json :=
  let e := { e with slots := e.slots.map (Slot.withReason (text reason)) }
  vector
    (Json.mkObj [("asked", Json.arr (e.asked.map Selector.json).toArray), ("reviews", toJson e.reviews),
      ("sameSource", e.sameSource), ("sameHeader", e.sameHeader), ("reason", runsJson reason),
      ("slots", Json.arr (e.slots.map Slot.json).toArray)])
    (match e.read with | .error r => Json.str r.code | .ok l => Json.str s!"OK {l.length}")

def exchangeCases : Array Json :=
  let a : Selector := { operation := 1 }
  let b : Selector := { operation := 2, digest := 2 }
  let good (d : Decision) : Exchange := { asked := [a], reviews := [7], slots := [⟨a, some d⟩] }
  let yes : Decision := { about := a, item := 7 }
  let no : Decision := { yes with outcome := "REFUSED", revision := none }
  let other : Decision := { about := b, item := 8 }
  let two : Exchange := { asked := [a, b], reviews := [7, 8], slots := [⟨a, none⟩, ⟨b, some other⟩] }
  let many (n : Nat) : Exchange :=
    let s := (List.range n).map fun k => ({ operation := k + 1 } : Selector)
    { asked := s, reviews := s.map (·.operation), slots := s.map (⟨·, none⟩) }
  let words : List Runs := [[], [(.space, 1)], [(.letter, 1)], [(.letter, 279)], [(.letter, 280)], [(.letter, 281)],
    [(.wide, 280)], [(.wide, 281)], [(.letter, 1), (.control, 1)], [(.space, 279), (.letter, 1)]]
  (([ ({ asked := [], reviews := [], slots := [] } : Exchange), two, { two with sameSource := false },
      { two with sameHeader := false }, { two with slots := two.slots.reverse }, { two with slots := [⟨a, none⟩] },
      { two with slots := two.slots ++ [⟨{ operation := 3 }, none⟩] }, { two with slots := [] },
      { two with slots := [⟨a, none⟩, ⟨a, none⟩] }, { two with slots := [⟨a, none⟩, ⟨{ b with digest := 1 }, none⟩] },
      { two with reviews := [7, 7] }, { two with reviews := [8, 7] }, { two with reviews := [7] },
      { two with reviews := [7], slots := [⟨a, none⟩] },
      { two with asked := [a, a] }, { two with asked := [a, { a with digest := 2 }] },
      { two with slots := [⟨a, some { about := b, item := 7 }⟩, ⟨b, none⟩] },
      { two with slots := [⟨a, some { about := { a with digest := 2 }, item := 7 }⟩, ⟨b, none⟩] },
      { two with slots := [⟨a, some { about := a, item := 8 }⟩, ⟨b, none⟩] },
      { two with slots := [⟨a, some { about := a, item := 7 }⟩, ⟨b, none⟩] }, many 49, many 50, many 51 ]).map
        (exchangeCase ·)
    ++ words.flatMap (fun w => [exchangeCase (good yes) w, exchangeCase (good no) w])
    ++ ([none, some 0, some 1, some 5] : List (Option Int)).flatMap (fun revision =>
      ["ACCEPTED", "REFUSED", "", "PENDING"].map fun outcome =>
        exchangeCase (good { yes with outcome, revision }) [(.letter, 4)])
    ++ ([0, 1, 2, 3] : List Int).map (fun reviewRevision => exchangeCase (good { yes with reviewRevision }))).toArray

def vectors : List Vectors :=
  [ ⟨"emp1/intake-batch", ["B-BR-EMP-108", "B-BR-EMP-109", "B-BR-EMP-112", "B-BR-EMP-113"],
      batchCases⟩,
    ⟨"emp1/review-results", ["B-BR-EMP-165", "B-BR-EMP-166"], exchangeCases⟩ ]

end Abastevo.Emp1Intake
