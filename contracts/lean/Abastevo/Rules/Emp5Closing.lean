import Abastevo.Kernel.Contract

/-! What a driver checks on the phone before a finished trip is sent (`docs/enterprise/contract.md`, B-BR-EMP-522 to
526): which records are listed, what each may say, and what "ready to send" does. Times are seconds, amounts centavos.
-/

namespace Abastevo.Emp5Closing

open Lean (Json toJson)

/-- The final answer of the company about one record. -/
inductive Receipt | accepted | review | rejected
  deriving DecidableEq

inductive Label | savedOnDevice | sending | verifying | verified | refused | fileMissing | needsAttention
  deriving DecidableEq

/-- A photo that the operation of a record owns, with the record that it shows. -/
structure Photo where
  target : Nat
  label : Label
  deriving DecidableEq

structure Cost where
  id : Nat
  asset : Nat := 1
  /-- The trip that the driver chose for it, if any. -/
  trip : Option Nat := none
  second : Int
  paid : Nat := 1250
  receipt : Option Receipt := none
  photos : List Photo := []
  deriving DecidableEq

structure Reading where
  id : Nat
  second : Int
  receipt : Option Receipt := none
  photos : List Photo := []
  deriving DecidableEq

structure Trip where
  id : Nat := 1
  asset : Nat := 1
  start : Reading
  finish : Option Reading := none
  submitted : Bool := false
  deriving DecidableEq

inductive Record | savedOnDevice | accepted | needsReview | refused
  deriving DecidableEq

inductive Evidence | missing | pending | available | unreadable
  deriving DecidableEq

inductive Kind | departure | final | fueling | expense
  deriving DecidableEq

structure Item where
  kind : Kind
  id : Nat
  second : Int
  record : Record
  evidence : Evidence
  photos : Nat
  paid : Option Nat
  deriving DecidableEq

/-- `TripClosings.record`, from the receipt that the phone keeps. -/
def recordOf : Option Receipt → Record
  | none => .savedOnDevice | some .accepted => .accepted | some .review => .needsReview | some .rejected => .refused

/-- The photos that count for a record: the ones that show it. -/
def shows (id : Nat) (photos : List Photo) : List Photo := photos.filter (·.target = id)

def usable (p : Photo) : Bool := decide (p.label ≠ .fileMissing) && decide (p.label ≠ .refused)

/-- `TripClosings.evidence`; `readable` is false when the phone cannot read its index of photos. -/
def evidence (readable : Bool) (id : Nat) (photos : List Photo) : Evidence :=
  if readable = false then .unreadable
  else
    let good := (shows id photos).filter usable
    if good = [] then .missing else if good.all (fun p => decide (p.label = .verified)) then .available else .pending

def during (t : Trip) (second : Int) : Bool :=
  decide (t.start.second ≤ second) && t.finish.all fun f => decide (second ≤ f.second)

/-- Whether a cost belongs to the conference of the trip. -/
def own (t : Trip) (c : Cost) : Bool :=
  decide (c.asset = t.asset) && (match c.trip with | none => during t c.second | some trip => decide (trip = t.id))

/-- The first of the records with one identity. -/
def once : List Nat → List Cost → List Cost
  | _, [] => []
  | seen, c :: rest => if c.id ∈ seen then once seen rest else c :: once (c.id :: seen) rest

def ofCost (readable : Bool) (kind : Kind) (c : Cost) : Item := ⟨kind, c.id, c.second,
  recordOf c.receipt, evidence readable c.id c.photos, if readable then (shows c.id c.photos).length else 0,
      some c.paid⟩

def ofReading (readable : Bool) (kind : Kind) (r : Reading) : Item := ⟨kind, r.id, r.second, recordOf r.receipt,
  evidence readable r.id r.photos, if readable then (shows r.id r.photos).length else 0, none⟩

def rank : Kind → Nat | .departure => 0 | .fueling | .expense => 1 | .final => 2

def before (a b : Item) : Bool :=
  decide (rank a.kind < rank b.kind) || (decide (rank a.kind = rank b.kind) &&
    (decide (a.second < b.second) || (decide (a.second = b.second) && decide (a.id ≤ b.id))))

inductive Submission | notFinished | ready | alreadyMarked
  deriving DecidableEq

structure Closing where
  items : List Item
  submission : Submission
  revision : Option Nat
  incomplete : Bool
  deriving DecidableEq

/-- `TripClosings.of`; `none` is a list that the phone cannot read. -/
def of (t : Trip) (readable : Bool) (fuelings expenses : Option (List Cost)) : Closing :=
  let items := ofReading readable .departure t.start :: (t.finish.map (ofReading readable .final)).toList ++
    (once [] ((fuelings.getD []).filter (own t))).map (ofCost readable .fueling) ++
    (once [] ((expenses.getD []).filter (own t))).map (ofCost readable .expense)
  let submission := if t.submitted then .alreadyMarked else if t.finish = none then .notFinished else .ready
  ⟨items.mergeSort before, submission, if submission = .ready then some 1 else none, fuelings.isNone || expenses.isNone⟩

theorem once_facts (seen : List Nat) (l : List Cost) :
    (∀ c ∈ once seen l, c ∈ l ∧ c.id ∉ seen) ∧ ((once seen l).map (·.id)).Nodup ∧
      (∀ c ∈ l, c.id ∉ seen → ∃ d ∈ once seen l, d.id = c.id) := by
  induction l generalizing seen with
  | nil => simp [once]
  | cons a rest ih =>
    unfold once
    by_cases h : a.id ∈ seen
    · simp only [h, ite_true]
      obtain ⟨x, y, z⟩ := ih seen
      refine ⟨fun c m => ⟨by simp [(x c m).1], (x c m).2⟩, y, fun c m no => ?_⟩
      rcases List.mem_cons.mp m with rfl | m
      · exact absurd h no
      · exact z c m no
    · simp only [h, ite_false]
      obtain ⟨x, y, z⟩ := ih (a.id :: seen)
      refine ⟨fun c m => ?_, ?_, fun c m no => ?_⟩
      · rcases List.mem_cons.mp m with rfl | m
        · exact ⟨by simp, h⟩
        · exact ⟨by simp [(x c m).1], fun i => (x c m).2 (by simp [i])⟩
      · simp only [List.map_cons, List.nodup_cons, List.mem_map, not_exists, not_and]
        exact ⟨fun c m e => (x c m).2 (by simp [e]), y⟩
      · by_cases e : c.id = a.id
        · exact ⟨a, by simp, e.symm⟩
        · rcases List.mem_cons.mp m with rfl | m
          · exact absurd rfl e
          · obtain ⟨d, i, s⟩ := z c m (by simp [e, no]); exact ⟨d, by simp [i], s⟩

theorem mem_items (t : Trip) (readable : Bool) (fuelings expenses : Option (List Cost)) (i : Item) :
    i ∈ (of t readable fuelings expenses).items ↔ i = ofReading readable .departure t.start ∨
      (∃ f, t.finish = some f ∧ i = ofReading readable .final f) ∨
      (∃ c ∈ once [] ((fuelings.getD []).filter (own t)), i = ofCost readable .fueling c) ∨
      ∃ c ∈ once [] ((expenses.getD []).filter (own t)), i = ofCost readable .expense c := by
  simp only [of, List.mem_mergeSort, List.mem_cons, List.mem_append, List.mem_map, List.cons_append]
  constructor
  · rintro (h | (h | ⟨c, m, rfl⟩) | ⟨c, m, rfl⟩)
    · exact .inl h
    · cases f : t.finish with
      | none => simp [f] at h
      | some f' => simp only [f, Option.map_some, Option.toList,
          List.mem_singleton] at h; exact .inr (.inl ⟨f', rfl, h⟩)
    · exact .inr (.inr (.inl ⟨c, m, rfl⟩))
    · exact .inr (.inr (.inr ⟨c, m, rfl⟩))
  · rintro (h | ⟨f, e, h⟩ | ⟨c, m, h⟩ | ⟨c, m, h⟩)
    · exact .inl h
    · exact .inr (.inl (.inl (by simp [e, h])))
    · exact .inr (.inl (.inr ⟨c, m, h.symm⟩))
    · exact .inr (.inr ⟨c, m, h.symm⟩)

/-- Two trips of one vehicle, one after the other, never list the same record: neither a cost that names a trip nor one
that only happened in between. A cost of another vehicle is in none. -/
@[rule "B-BR-EMP-522"]
theorem a_cost_is_checked_with_one_trip (t u : Trip) (c : Cost) (f : Reading) (other : t.id ≠ u.id)
    (ended : t.finish = some f) (later : f.second < u.start.second) :
    ¬(own t c = true ∧ own u c = true) ∧ (c.asset ≠ t.asset → own t c = false) := by
  refine ⟨fun ⟨a, b⟩ => ?_, fun no => by simp [own, no]⟩
  simp only [own, Bool.and_eq_true, decide_eq_true_eq] at a b
  cases trip : c.trip with
  | none =>
    simp only [trip, during, ended, Option.all_some, Bool.and_eq_true, decide_eq_true_eq] at a b
    omega
  | some n => simp only [trip, decide_eq_true_eq] at a b; exact other (a.2.symm.trans b.2)

/-- Nothing of the trip is left out and nothing else is there: a cost is listed when it is of the vehicle and names the
trip or, without a name, happened between the start and the finish. -/
@[rule "B-BR-EMP-522"]
theorem every_own_cost_is_listed (t : Trip) (readable : Bool) (fuelings expenses : List Cost) (id : Nat) :
    (∃ i ∈ (of t readable (some fuelings) (some expenses)).items, i.paid ≠ none ∧ i.id = id) ↔
      ∃ c ∈ fuelings ++ expenses, own t c = true ∧ c.id = id := by
  constructor
  · rintro ⟨i, m, cost, rfl⟩
    rcases (mem_items t readable _ _ i).mp m with rfl | ⟨f, _, rfl⟩ | ⟨c, k, rfl⟩ | ⟨c, k, rfl⟩
    · simp [ofReading] at cost
    · simp [ofReading] at cost
    · have := List.mem_filter.mp ((once_facts [] _).1 c k).1
      exact ⟨c, by simp only [Option.getD_some] at this; simp [this.1], this.2, rfl⟩
    · have := List.mem_filter.mp ((once_facts [] _).1 c k).1
      exact ⟨c, by simp only [Option.getD_some] at this; simp [this.1], this.2, rfl⟩
  · rintro ⟨c, m, mine, rfl⟩
    rcases List.mem_append.mp m with m | m
    · obtain ⟨d, i, same⟩ := (once_facts [] (fuelings.filter (own t))).2.2 c (List.mem_filter.mpr ⟨m, mine⟩) (by simp)
      exact ⟨ofCost readable .fueling d, (mem_items ..).mpr (.inr (.inr (.inl ⟨d, i, rfl⟩))), by simp [ofCost], same⟩
    · obtain ⟨d, i, same⟩ := (once_facts [] (expenses.filter (own t))).2.2 c (List.mem_filter.mpr ⟨m, mine⟩) (by simp)
      exact ⟨ofCost readable .expense d, (mem_items ..).mpr (.inr (.inr (.inr ⟨d, i, rfl⟩))), by simp [ofCost], same⟩

/-- A record that was saved twice is one line with its own amount, and the amount of a line is always the one of one
record: the conference adds nothing up. -/
@[rule "B-BR-EMP-525"]
theorem a_cost_is_listed_once_with_its_own_amount (t : Trip) (readable : Bool) (fuelings expenses : List Cost) :
    (∀ i ∈ (of t readable (some fuelings) (some expenses)).items, ∀ n, i.paid = some n →
      ∃ c ∈ fuelings ++ expenses, c.id = i.id ∧ c.paid = n) ∧
      ∀ kind, kind = .fueling ∨ kind = .expense →
        (((of t readable (some fuelings) (some expenses)).items.filter (·.kind = kind)).map (·.id)).Nodup := by
  constructor
  · intro i m n paid
    rcases (mem_items t readable _ _ i).mp m with rfl | ⟨f, _, rfl⟩ | ⟨c, k, rfl⟩ | ⟨c, k, rfl⟩
    · simp [ofReading] at paid
    · simp [ofReading] at paid
    · have := List.mem_filter.mp ((once_facts [] _).1 c k).1
      exact ⟨c, by simp only [Option.getD_some] at this; simp [this.1], rfl, by simpa [ofCost] using paid⟩
    · have := List.mem_filter.mp ((once_facts [] _).1 c k).1
      exact ⟨c, by simp only [Option.getD_some] at this; simp [this.1], rfl, by simpa [ofCost] using paid⟩
  · intro kind which
    have same : ((of t readable (some fuelings) (some expenses)).items.filter (·.kind = kind)).map (·.id) |>.Perm
        ((once [] ((if kind = .fueling then fuelings else expenses).filter (own t))).map (·.id)) := by
      refine ((List.mergeSort_perm _ before).filter _ |>.map _).trans ?_
      have all : ∀ (k : Kind) (l : List Cost), (l.map (ofCost readable k)).filter (fun i => decide (i.kind = k)) =
          l.map (ofCost readable k) := fun k l => List.filter_eq_self.mpr (by simp [ofCost])
      have none_ : ∀ (k j : Kind) (l : List Cost), k ≠ j →
          (l.map (ofCost readable k)).filter (fun i => decide (i.kind = j)) = [] := fun k j l ne =>
        List.filter_eq_nil_iff.mpr (by simp [ofCost, ne])
      have ids : ∀ (k : Kind) (l : List Cost), (l.map (ofCost readable k)).map (·.id) = l.map (·.id) := fun k l => by
        simp [List.map_map, Function.comp_def, ofCost]
      rcases which with rfl | rfl
      · cases f : t.finish <;>
          simp [ofReading, all, none_ .expense .fueling _ (by decide), ids]
      · cases f : t.finish <;>
          simp [ofReading, all, none_ .fueling .expense _ (by decide), ids]
    exact same.nodup_iff.mpr (once_facts [] _).2.1

/-- A line says that its evidence is there only when the phone can read its photos, one of them shows this very record,
and every one that counts was stored by the company; photos of another record change nothing. -/
@[rule "B-BR-EMP-524"]
theorem evidence_is_there_only_when_the_company_has_it (readable : Bool) (id : Nat) (photos others : List Photo)
    (foreign : ∀ p ∈ others, p.target ≠ id) :
    (evidence readable id photos = .available → readable = true ∧ (∃ p ∈ photos, p.target = id ∧ p.label = .verified) ∧
      ∀ p ∈ photos, p.target = id → p.label = .verified ∨ p.label = .fileMissing ∨ p.label = .refused) ∧
      evidence readable id (photos ++ others) = evidence readable id photos ∧
      (evidence readable id photos = .unreadable ↔ readable = false) := by
  have no : shows id others = [] := by
    simp only [shows, List.filter_eq_nil_iff, decide_eq_true_eq]; exact foreign
  have same : shows id (photos ++ others) = shows id photos := by
    unfold shows at no ⊢; rw [List.filter_append, no, List.append_nil]
  refine ⟨fun h => ?_, by unfold evidence; simp only [same], ?_⟩
  · unfold evidence at h
    by_cases rd : readable = false
    · simp [rd] at h
    · simp only [rd] at h
      by_cases e : (shows id photos).filter usable = []
      · simp [e] at h
      · simp only [e, ite_false] at h
        by_cases v : ((shows id photos).filter usable).all (fun p => decide (p.label = .verified)) = true
        · simp only [List.all_eq_true, decide_eq_true_eq] at v
          obtain ⟨p, m⟩ := List.exists_mem_of_ne_nil _ e
          have in_ := List.mem_filter.mp (List.mem_filter.mp m).1
          refine ⟨by simpa using rd, ⟨p, in_.1, by simpa using in_.2, v p m⟩, fun q mq is => ?_⟩
          by_cases u : usable q = true
          · exact .inl (v q (List.mem_filter.mpr ⟨List.mem_filter.mpr ⟨mq, by simpa using is⟩, u⟩))
          · right
            cases l : q.label <;> simp_all [usable]
        · simp [v] at h
  · cases readable with
    | false => simp [evidence]
    | true =>
      simp only [evidence, Bool.true_eq_false, ite_false, iff_false]
      repeat' split
      all_goals simp

/-- A line says "accepted" only with the receipt of the company for this record, and the phone never writes a decision:
the only thing that it queues is the first submission of a finished trip, once. -/
@[rule "B-BR-EMP-523" "B-BR-EMP-526"]
theorem nothing_is_accepted_or_sent_by_the_phone (t : Trip) (readable : Bool) (fuelings expenses : Option (List Cost))
    (receipt : Option Receipt) :
    (recordOf receipt = .accepted ↔ receipt = some .accepted) ∧ (recordOf receipt = .savedOnDevice ↔ receipt = none) ∧
      ((of t readable fuelings expenses).revision = some 1 ↔ t.finish ≠ none ∧ t.submitted = false) ∧
      ((of t readable fuelings expenses).revision = none ∨ (of t readable fuelings expenses).revision = some 1) := by
  refine ⟨by cases receipt with | none => simp [recordOf] | some r => cases r <;> simp [recordOf],
    by cases receipt with | none => simp [recordOf] | some r => cases r <;> simp [recordOf], ?_, ?_⟩
  · unfold of
    cases t.submitted <;> cases t.finish <;> simp
  · unfold of
    cases t.submitted <;> cases t.finish <;> simp

/-! ### Cases for the code -/

def Receipt.code : Receipt → String
  | accepted => "ACCEPTED" | review => "ACCEPTED_FOR_REVIEW" | rejected => "REJECTED"
def Label.code : Label → String
  | savedOnDevice => "SAVED_ON_DEVICE" | sending => "SENDING" | verifying => "VERIFYING" | verified => "VERIFIED"
  | refused => "REFUSED" | fileMissing => "FILE_MISSING" | needsAttention => "NEEDS_ATTENTION"
def Record.code : Record → String
  | savedOnDevice => "SAVED_ON_DEVICE" | accepted => "ACCEPTED" | needsReview => "NEEDS_REVIEW" | refused => "REFUSED"
def Evidence.code : Evidence → String
  | missing => "MISSING" | pending => "PENDING" | available => "AVAILABLE" | unreadable => "UNREADABLE"
def Kind.code : Kind → String
  | departure => "DEPARTURE_READING" | final => "FINAL_READING" | fueling => "FUELING" | expense => "EXPENSE"
def Submission.code : Submission → String
  | notFinished => "NOT_FINISHED" | ready => "READY_TO_MARK" | alreadyMarked => "ALREADY_MARKED"

def receiptJson : Option Receipt → Json | none => .null | some r => r.code
def photosJson (l : List Photo) : Json := Json.arr (l.map fun p => Json.arr #[toJson p.target, p.label.code]).toArray

def Cost.json (c : Cost) : Json := Json.mkObj [("id", c.id), ("asset", c.asset), ("trip", match c.trip with
    | none => .null | some t => toJson t), ("second", toJson c.second), ("paid", c.paid),
  ("receipt", receiptJson c.receipt), ("photos", photosJson c.photos)]

def Reading.json (r : Reading) : Json := Json.mkObj [("id", r.id), ("second", toJson r.second),
  ("receipt", receiptJson r.receipt), ("photos", photosJson r.photos)]

def Item.json (i : Item) : Json := Json.mkObj [("kind", i.kind.code), ("id", i.id), ("second", toJson i.second),
  ("record", i.record.code), ("evidence", i.evidence.code), ("photos", i.photos), ("paid", match i.paid with
    | none => .null | some n => toJson n)]

def closingCase (t : Trip) (readable : Bool) (fuelings expenses : Option (List Cost)) : Json :=
  let list : Option (List Cost) → Json | none => .null | some l => Json.arr (l.map Cost.json).toArray
  let c := of t readable fuelings expenses
  vector (Json.mkObj [("start", t.start.json), ("finish", match t.finish with | none => .null | some f => f.json),
      ("submitted", t.submitted), ("readable", readable), ("fuelings", list fuelings), ("expenses", list expenses)])
    (Json.mkObj [("items", Json.arr (c.items.map Item.json).toArray), ("submission", c.submission.code),
      ("revision", match c.revision with | none => .null | some n => toJson n), ("incomplete", c.incomplete)])

def closingCases : Array Json := Id.run do
  let running : Trip := { start := ⟨901, 100, none, []⟩ }
  let done : Trip := { running with finish := some ⟨902, 200, none, []⟩ }
  let sent : Trip := { done with submitted := true }
  let mut out := #[]
  for t in [running, done, sent] do
    out := out.push (closingCase t true (some []) (some []))
    out := out.push (closingCase t true none (some []))
    out := out.push (closingCase t true (some []) none)
    out := out.push (closingCase t false (some [{ id := 11, second := 150, photos := [⟨11, .verified⟩] }]) (some []))
    for second in ([99, 100, 150, 200, 201] : List Int) do
      for trip in ([none, some 1, some 2] : List (Option Nat)) do
        for asset in ([1, 2] : List Nat) do
          let c : Cost := { id := 11, asset, trip, second }
          out := out.push (closingCase t true (some [c]) (some []))
          if asset = 1 then out := out.push (closingCase t true (some []) (some [{ c with paid := 800 }]))
  let c : Cost := { id := 11, second := 150 }
  out := out.push (closingCase done true (some [c, c, { c with paid := 9 }]) (some [c,
      { c with id := 12, second := 120 }]))
  -- An expense that is there twice, also with another amount, is one line with the first amount.
  out := out.push (closingCase done true (some []) (some [c, c, { c with paid := 9 }]))
  out := out.push (closingCase done true (some [{ c with id := 13 }, { c with id := 12 }]) (some [c,
      { c with id := 14, second := 100 }]))
  out := out.push (closingCase done true (some [{ c with second := 200 }]) (some [{ c with id := 12, second := 100 }]))
  let labels : List Label := [.savedOnDevice, .sending, .verifying, .verified, .refused, .fileMissing, .needsAttention]
  for a in labels do
    out := out.push (closingCase done true (some [{ c with photos := [⟨11, a⟩] }]) (some []))
    out := out.push (closingCase done true (some [{ c with photos := [⟨99, a⟩] }]) (some []))
    for b in labels do
      out := out.push (closingCase done true (some []) (some [{ c with photos := [⟨11, a⟩, ⟨11, b⟩, ⟨99, .sending⟩] }]))
  for receipt in [none, some Receipt.accepted, some .review, some .rejected] do
    out := out.push (closingCase done true (some [{ c with receipt }]) (some [{ c with id := 12, receipt }]))
    let start : Reading := ⟨901, 100, receipt, [⟨901, .verified⟩]⟩
    let finish : Reading := ⟨902, 200, receipt, [⟨901, .verified⟩, ⟨902, .sending⟩]⟩
    out := out.push (closingCase { start, finish := some finish } true (some []) (some []))
  return out

def vectors : List Vectors :=
  [⟨"emp5/closing", ["B-BR-EMP-522", "B-BR-EMP-523", "B-BR-EMP-524", "B-BR-EMP-525", "B-BR-EMP-526"], closingCases⟩]

end Abastevo.Emp5Closing
