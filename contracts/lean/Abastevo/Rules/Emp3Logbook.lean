import Abastevo.Rules.Emp3Trip

/-! The logbook of a trip and its timeline (`docs/enterprise/contract.md`, B-BR-EMP-320, 323 and 324). -/

namespace Abastevo.Emp3Logbook

open Lean Emp3Trip

/-! ### The types and the text (B-BR-EMP-320) -/

inductive EventType
  | note | stop | arrival | departure
  | fueling | toll | parking | incident | damage | handover | pause | resume | cancel
  /-- Any token that is not in the vocabulary. -/
  | unknown (token : String)
  deriving DecidableEq

def EventType.code : EventType → String
  | note => "NOTE" | stop => "STOP" | arrival => "ARRIVAL" | departure => "DEPARTURE" | fueling => "FUELING"
  | toll => "TOLL" | parking => "PARKING" | incident => "INCIDENT" | damage => "DAMAGE" | handover => "HANDOVER"
  | pause => "PAUSE" | resume => "RESUME" | cancel => "CANCEL" | unknown token => token

def EventType.known : EventType → Bool | .unknown _ => false | _ => true
def EventType.supported : EventType → Bool | .note | .stop | .arrival | .departure => true | _ => false

/-- `meter.NewMissing`: 1 to 280 characters, at least one that is not a space and none of control. -/
def validText (text : String) : Bool :=
  let blank (c : Char) : Bool := [0x20, 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000].contains c.toNat ||
    (decide (0x2000 ≤ c.toNat) && decide (c.toNat ≤ 0x200A))
  let control (c : Char) : Bool := decide (c.toNat < 0x20) || (decide (0x7F ≤ c.toNat) && decide (c.toNat < 0xA0))
  decide (text.length ≤ 280) && text.toList.any (fun c => !blank c) && text.toList.all fun c => !control c

/-- `trip.ValidLogbookText`. -/
def fits (type : EventType) : Option String → Bool
  | none => type ≠ .note
  | some text => validText text

inductive Refusal | scope | invalid | unsupported | forbidden | beforeStart | afterEnd
  deriving DecidableEq

def Refusal.code : Refusal → String
  | scope => "SCOPE" | invalid => "INVALID" | unsupported => "UNSUPPORTED_EVENT" | forbidden => "FORBIDDEN"
  | beforeStart => "EVENT_BEFORE_START" | afterEnd => "EVENT_AFTER_FINISH"

structure Event where
  organization : Nat := 1
  reference : Member := ⟨1, 9⟩
  author : Member
  type : EventType
  text : Option String := none
  time : Time

def Trip.closed (t : Trip) : Bool := t.facts.any fun f => f.kind = .close

/-- `Trip.Log`: the first check that fails, or none for a fact of the trip. -/
def log (t : Trip) (e : Event) : Option Refusal :=
  if e.organization ≠ t.organization then some .scope
  else if e.reference.id = 0 then some .invalid
  else if e.reference.organization ≠ t.organization then some .scope
  else if e.author.id = 0 then some .invalid
  else if e.author.organization ≠ t.organization then some .scope
  else if e.type.known = false then some .invalid
  else if e.type.supported = false then some .unsupported
  else if fits e.type e.text = false then some .invalid
  else match e.time with
    | .absent | .bad => some .invalid
    | .at_ minute =>
      if e.author.id ≠ t.responsibleAt minute then some .forbidden
      else if minute < t.startedAt then some .beforeStart
      else if t.endedAt.any (fun last => decide (last < minute)) = true ∨ Trip.closed t = true then some .afterEnd
      else none

theorem gate {p : Prop} [Decidable p] {x : Refusal} {rest : Option Refusal} :
    (if p then some x else rest) = none ↔ ¬p ∧ rest = none := by split <;> simp_all

/-- Only the four types of this logbook are written, with a right text, and a note always has one. -/
@[rule "B-BR-EMP-320"]
theorem only_the_four_types_with_a_right_text (t : Trip) (e : Event) (h : log t e = none) :
    e.type.supported = true ∧ (∀ text, e.text = some text → validText text = true) ∧
      (e.type = .note → e.text ≠ none) := by
  simp only [log, gate] at h
  obtain ⟨_, _, _, _, _, _, type, text, _⟩ := h
  refine ⟨by simpa using type, fun x is => by simpa [is, fits] using text, fun note none_ => ?_⟩
  simp [note, none_, fits] at text

/-- A type that belongs to another part of the product is recognised and never written here, whatever the rest of the
event says about the trip; a token out of the vocabulary is a wrong event and not a future one. -/
@[rule "B-BR-EMP-320"]
theorem a_reserved_type_is_never_written (t : Trip) (e : Event) :
    (e.type.supported = false → log t e ≠ none) ∧
    (log t e = some .unsupported → e.type.known = true ∧ e.type.supported = false) := by
  constructor
  · intro no h; simp only [log, gate] at h; simp [no] at h
  · intro h
    unfold log at h
    repeat' split at h
    all_goals simp_all

/-! ### The time of an event against its trip (B-BR-EMP-323) -/

/-- The answer of the intake to an event whose envelope is right, of a trip that was not submitted: after the
submission a right event waits for a person (B-BR-EMP-364). -/
inductive Receipt | accepted | held | malformed | retry | forbidden
  deriving DecidableEq

def Receipt.code : Receipt → String
  | accepted => "ACCEPTED" | held => "TRIP_ALREADY_CLOSED" | malformed => "MALFORMED" | retry => "RETRY"
  | forbidden => "FORBIDDEN"

/-- `eventRefusal`, and the hold of an event after the end. -/
def receive : Option Refusal → Receipt
  | none => .accepted | some .afterEnd => .held | some .unsupported => .retry | some .forbidden => .forbidden
  | some _ => .malformed

/-- `ParseEvent` reads the type before anything of the trip; then come `Trip.Log` and `eventRefusal`. An incident and a
damage have an operation of their own (B-BR-EMP-371), so this one refuses them for good. -/
def answer (t : Trip) (e : Event) : Receipt :=
  if e.type.known = false ∨ e.type = .incident ∨ e.type = .damage then .malformed
  else if e.type.supported = false then .retry
  else receive (log t e)

/-- An unknown type is refused for good. A type that a later version can take stays in the queue of the phone, whatever
the trip is; nothing else stays there. -/
@[rule "B-BR-EMP-323"]
theorem only_a_type_of_the_future_stays_in_the_queue (t : Trip) (e : Event) :
    (e.type.known = false → answer t e = .malformed) ∧
    (answer t e = .retry ↔
      e.type.known = true ∧ e.type.supported = false ∧ e.type ≠ .incident ∧ e.type ≠ .damage) := by
  have reserved := (a_reserved_type_is_never_written t e).2
  refine ⟨fun no => by simp [answer, no], ?_⟩
  unfold answer
  split
  · rename_i no; simp only [reduceCtorEq, false_iff]; rintro ⟨a, _, b, c⟩; simp_all
  · rename_i no
    simp only [not_or, Bool.not_eq_false] at no
    split
    · rename_i later; simp [no, later]
    · rename_i now
      have : log t e ≠ some .unsupported := fun h => now (reserved h).2
      unfold receive
      split <;> simp_all

/-- What is written is exactly what the trip takes: the intake adds no other way in. -/
@[rule "B-BR-EMP-320"]
theorem accepted_is_exactly_a_fact_of_the_trip (t : Trip) (e : Event) :
    answer t e = .accepted ↔ log t e = none := by
  have reserved := (a_reserved_type_is_never_written t e).1
  unfold answer
  split
  · rename_i no
    have : e.type.supported = false := by
      rcases no with no | no | no <;> cases k : e.type <;> simp_all [EventType.known, EventType.supported]
    simp [reserved this]
  · split
    · rename_i no; simp [reserved no]
    · unfold receive; split <;> simp_all

/-- The parts of an event are present and right. -/
def Event.complete (e : Event) (organization : Nat) (minute : Int) : Prop :=
  e.organization = organization ∧ e.reference.id ≠ 0 ∧ e.reference.organization = organization ∧ e.author.id ≠ 0 ∧
    e.author.organization = organization ∧ e.type.supported = true ∧ fits e.type e.text = true ∧ e.time = .at_ minute

theorem log_complete (t : Trip) (e : Event) (minute : Int) (c : e.complete t.organization minute) :
    log t e = if e.author.id ≠ t.responsibleAt minute then some .forbidden
      else if minute < t.startedAt then some .beforeStart
      else if t.endedAt.any (fun last => decide (last < minute)) = true ∨ Trip.closed t = true then some .afterEnd
      else none := by
  obtain ⟨a, b, c, d, e', f, g, h⟩ := c
  have known : e.type.known = true := by cases k : e.type <;> simp [k, EventType.supported] at f <;> rfl
  simp [log, a, b, c, d, e', f, g, h, known]

theorem answer_complete (t : Trip) (e : Event) (minute : Int) (c : e.complete t.organization minute) :
    answer t e = receive (log t e) := by
  have supported := c.2.2.2.2.2.1
  unfold answer
  cases k : e.type <;> simp [k, EventType.supported] at supported <;> simp [EventType.known, EventType.supported]

/-- Of a trip that is open or that ended at a known instant: an event is refused for good only before the start; from
the start to the end, both included, it is a fact of the trip, however late it arrives; after the end it waits for a
person. -/
@[rule "B-BR-EMP-323"]
theorem the_instant_decides_what_becomes_of_an_event (t : Trip) (e : Event) (minute : Int)
    (complete : e.complete t.organization minute) (mine : e.author.id = t.responsibleAt minute)
    (notClosed : Trip.closed t = false) :
    (answer t e = .malformed ↔ minute < t.startedAt) ∧
    (answer t e = .accepted ↔ t.startedAt ≤ minute ∧ ∀ last, t.endedAt = some last → minute ≤ last) ∧
    (answer t e = .held ↔ t.startedAt ≤ minute ∧ ∃ last, t.endedAt = some last ∧ last < minute) := by
  rw [answer_complete t e minute complete, log_complete t e minute complete]
  simp only [mine, ne_eq, not_true_eq_false, ite_false, notClosed, Bool.false_eq_true, or_false]
  by_cases early : minute < t.startedAt
  · simp [early, receive]; omega
  · cases last : t.endedAt with
    | none => simp [early, receive]; omega
    | some n => by_cases late : n < minute <;> simp [early, late, receive] <;> omega

/-- A trip that a supervisor closed has no instant of its end: every later event of it waits for a person. -/
@[rule "B-BR-EMP-323"]
theorem after_a_closure_every_event_waits (t : Trip) (e : Event) (minute : Int)
    (complete : e.complete t.organization minute) (mine : e.author.id = t.responsibleAt minute)
    (started : t.startedAt ≤ minute) (closed : Trip.closed t = true) : receive (log t e) = .held := by
  rw [log_complete t e minute complete]
  have : ¬minute < t.startedAt := by omega
  simp [mine, closed, this, receive]

/-- After a handover the giver still sends what it wrote before that instant, and only that; from the instant on the
trip takes only the events of the receiver. -/
@[rule "B-BR-EMP-395"]
theorem an_event_belongs_to_who_had_the_trip_then (t u : Trip) (o : Order) (at_ minute : Int) (e : Event)
    (kind : o.kind = .handover) (time : o.time = .at_ at_) (h : apply t o = .ok u)
    (complete : e.complete u.organization minute) :
    (at_ ≤ minute → log u e = none → e.author.id = o.receiver.id) ∧
    (minute < at_ → log u e = none → e.author.id = t.responsibleAt minute) := by
  have moved_ := a_handover_moves_only_the_future t u o at_ kind time h
  have who : log u e = none → e.author.id = u.responsibleAt minute := by
    intro free; rw [log_complete u e minute complete, gate] at free; exact Decidable.not_not.mp free.1
  exact ⟨fun le free => by rw [who free, moved_.2.1 minute le],
    fun lt free => by rw [who free, moved_.2.2.1 minute lt]⟩

/-! ### The timeline (B-BR-EMP-324) -/

structure Item where
  minute : Int
  /-- 0 for the start, 1 for an event, 2 for the finish. -/
  rank : Nat
  id : Nat
  deriving DecidableEq

/-- `trip.CompareTimeline`: the instant, then the start, the events by their identity and the finish. -/
def Item.le (a b : Item) : Bool :=
  if a.minute ≠ b.minute then a.minute < b.minute
  else if a.rank ≠ b.rank then a.rank < b.rank
  else a.id ≤ b.id

def timeline (items : List Item) : List Item := items.mergeSort Item.le

theorem Item.le_iff (a b : Item) : a.le b = true ↔ a.minute < b.minute ∨ (a.minute = b.minute ∧
    (a.rank < b.rank ∨ (a.rank = b.rank ∧ a.id ≤ b.id))) := by
  unfold Item.le
  by_cases h : a.minute = b.minute <;> by_cases r : a.rank = b.rank <;> simp [h, r]

theorem Item.trans (a b c : Item) (h : a.le b = true) (g : b.le c = true) : a.le c = true := by
  rw [Item.le_iff] at *; omega

theorem Item.total (a b : Item) : (a.le b || b.le a) = true := by
  rw [Bool.or_eq_true, Item.le_iff, Item.le_iff]; omega

theorem Item.antisymm (a b : Item) (h : a.le b = true) (g : b.le a = true) : a = b := by
  rw [Item.le_iff] at *
  cases a with | mk m r i => cases b with | mk n s j => simp only at h g; simp only [Item.mk.injEq]; omega

/-- The order in which the facts arrived never shows: the same facts give the same timeline, with nothing lost and
nothing twice. -/
@[rule "B-BR-EMP-324"]
theorem the_order_of_arrival_never_shows (first second : List Item) (same : first.Perm second) :
    timeline first = timeline second ∧ (timeline first).Perm first := by
  refine ⟨?_, List.mergeSort_perm _ _⟩
  refine List.Perm.eq_of_pairwise (le := fun a b => a.le b = true) (fun a b _ _ h g => Item.antisymm a b h g)
    (List.pairwise_mergeSort Item.trans Item.total first) (List.pairwise_mergeSort Item.trans Item.total second) ?_
  exact (List.mergeSort_perm _ _).trans (same.trans (List.mergeSort_perm _ _).symm)

/-- When nothing is before the start or after the finish, the timeline opens with the start and closes with the
finish, also when an event has the same instant as one of them. -/
@[rule "B-BR-EMP-324"]
theorem the_timeline_opens_with_the_start_and_closes_with_the_finish (start finish : Item) (events : List Item)
    (s : start.rank = 0) (f : finish.rank = 2) (order : start.minute ≤ finish.minute)
    (kinds : ∀ e ∈ events, e.rank = 1) (inside : ∀ e ∈ events, start.minute ≤ e.minute ∧ e.minute ≤ finish.minute) :
    timeline (events ++ [finish, start]) = start :: timeline events ++ [finish] := by
  refine List.Perm.eq_of_pairwise (le := fun a b => a.le b = true) (fun a b _ _ h g => Item.antisymm a b h g)
    (List.pairwise_mergeSort Item.trans Item.total _) ?_ ?_
  · have sorted := List.pairwise_mergeSort Item.trans Item.total events
    have mem : ∀ x, x ∈ timeline events ↔ x ∈ events := fun x => List.mem_mergeSort
    rw [List.cons_append, List.pairwise_cons, List.pairwise_append]
    refine ⟨fun x m => ?_, sorted, by simp, fun x m y n => ?_⟩
    · rw [List.mem_append, mem, List.mem_singleton] at m
      rcases m with m | m
      · have := inside x m; have := kinds x m; rw [Item.le_iff]; omega
      · subst m; rw [Item.le_iff]; omega
    · rw [mem] at m; rw [List.mem_singleton] at n; subst n
      have := inside x m; have := kinds x m; rw [Item.le_iff]; omega
  · refine (List.mergeSort_perm _ _).trans ?_
    have a : (events ++ [finish, start]).Perm (start :: (events ++ [finish])) := by
      have : events ++ [finish, start] = (events ++ [finish]) ++ [start] := by simp
      rw [this]; exact List.perm_append_comm.trans (by simp)
    exact a.trans (List.Perm.cons _ (List.Perm.append_right _ (List.mergeSort_perm _ _).symm))

/-! ### Cases for the code -/

def EventType.all : List EventType := [.note, .stop, .arrival, .departure, .fueling, .toll, .parking, .incident,
  .damage, .handover, .pause, .resume, .cancel, .unknown "", .unknown " NOTE", .unknown "note", .unknown "START",
  .unknown "END", .unknown "FINISH"]

def Event.json (e : Event) : Json := Json.mkObj [("organization", e.organization), ("reference", e.reference.json),
  ("author", e.author.json), ("type", e.type.code), ("text", match e.text with | none => Json.null | some x => x),
  ("time", e.time.json)]

def logCase (before : List Order) (e : Event) : Json :=
  let answer := log (run begun before) e
  vector (Json.mkObj [("startedAt", toJson begun.startedAt), ("before", Json.arr (before.map (·.json)).toArray),
      ("event", e.json)])
    (Json.mkObj [("refusal", (answer.map Refusal.code).getD "")])

/-- One event of a member of the organization, with a right envelope: only these reach the trip. -/
def receiptCase (before : List Order) (author : Nat) (type : EventType) (text : Option String) (minute : Int) : Json :=
  let e : Event := { author := ⟨1, author⟩, type, text, time := .at_ minute }
  vector (Json.mkObj [("startedAt", toJson begun.startedAt), ("before", Json.arr (before.map (·.json)).toArray),
      ("author", author), ("type", type.code), ("text", match text with | none => Json.null | some x => x),
      ("minute", toJson minute)])
    (answer (run begun before) e).code

def times (s : String) (n : Nat) : String := String.join (List.replicate n s)

/-- What can become of a trip before an event of it arrives. -/
def ends : List (List Order) := [[], [good .cancel 1 1 120], [good .finish 1 1 120],
  [good .pause 1 1 105, good .finish 1 2 120], [good .close 4 1 0], [give 2 1 110],
  [give 2 1 110, good .finish 2 2 120], [give 2 1 110, good .close 4 2 0],
  [give 2 1 110, give 1 2 115, good .cancel 1 3 120], [give 2 1 110, give 4 2 110]]

/-- The type is read first, also of an event of somebody else and of one out of the trip; then the instants. -/
def receiptCases : Array Json := Id.run do
  let mut out := #[]
  for type in EventType.all do
    for text in [none, some "Text", some " "] do out := out.push (receiptCase [] 1 type text 130)
    out := out.push (receiptCase [] 5 type (some "Text") 130)
    out := out.push (receiptCase [good .finish 1 1 120] 1 type (some "Text") 121)
    out := out.push (receiptCase [] 1 type (some "Text") 99)
  for text in ["a", times "é" 280, times "é" 281, "a\nb", "a\u009fb", "\u2003\u3000"] do
    for type in [EventType.note, .stop] do out := out.push (receiptCase [] 1 type (some text) 130)
  for before in ends do
    for minute in [99, 100, 109, 110, 119, 120, 121] do
      for author in [1, 2] do out := out.push (receiptCase before author .stop none minute)
  return out

def logCases : Array Json := Id.run do
  let mut out := #[]
  let event : Event := { author := ⟨1, 1⟩, type := .stop, time := .at_ 130 }
  for type in EventType.all do
    for text in [none, some "Text"] do out := out.push (logCase [] { event with type, text })
  let texts := ["", " ", "  ", "a", " a ", times "a" 280, times "a" 281, times "é" 280, times "é" 281, times "😀" 280,
    times "😀" 281, "a\nb", "a\tb", "a\u001fb", "a\u007fb", "a\u009fb", "\u00a0", "a\u00a0b", "\u2003\u3000", "\u200b"]
  for text in texts do
    for type in [EventType.note, .stop] do out := out.push (logCase [] { event with type, text := some text })
  -- Which check comes first.
  for e in [{ event with organization := 2 }, { event with reference := ⟨1, 0⟩ }, { event with reference := ⟨2, 9⟩ },
      { event with author := ⟨1, 0⟩ }, { event with author := ⟨2, 1⟩ }, { event with author := ⟨1, 5⟩ },
      { event with author := ⟨1, 5⟩, type := .pause }, { event with author := ⟨1, 5⟩, type := .unknown "X" },
      { event with author := ⟨1, 5⟩, text := some "" }, { event with author := ⟨1, 5⟩, time := .at_ 1 },
      { event with time := .absent }, { event with time := .bad }, { event with type := .toll, time := .bad },
      { event with type := .note, time := .bad }] do
    out := out.push (logCase [] e)
  -- The instants around the start, a handover and the end, for the giver, the receiver and somebody else.
  for before in ends do
    for minute in [99, 100, 109, 110, 115, 119, 120, 121] do
      for author in [1, 2, 4] do
        out := out.push (logCase before { event with author := ⟨1, author⟩, time := .at_ minute })
  return out

def Item.json (i : Item) : Json := Json.mkObj [("minute", toJson i.minute), ("rank", i.rank), ("id", i.id)]

def timelineCases : Array Json :=
  let start : Item := ⟨100, 0, 7⟩
  let finish : Item := ⟨120, 2, 3⟩
  let e (minute : Int) (id : Nat) : Item := ⟨minute, 1, id⟩
  let lists : List (List Item) :=
    [ [], [start], [finish, start], [finish, e 110 1, start], [e 110 2, start, e 110 1, finish],
      [e 120 9, finish, start, e 100 1], [e 100 9, e 100 8, start], [finish, e 120 1, e 120 2, e 119 5, start],
      [e 130 1, finish, start], [e 99 1, start, finish], [⟨100, 2, 1⟩, ⟨100, 1, 5⟩, ⟨100, 1, 4⟩, ⟨100, 0, 9⟩],
      [e 115 3, e 111 2, e 113 1, e 112 4, e 114 5, finish, start] ]
  ((lists ++ lists.map List.reverse).map fun items =>
    vector (Json.arr (items.map (·.json)).toArray) (Json.arr ((timeline items).map (·.json)).toArray)).toArray

def vectors : List Vectors :=
  [⟨"emp3/trip-logbook", ["B-BR-EMP-320", "B-BR-EMP-323", "B-BR-EMP-395"], logCases⟩,
   ⟨"emp3/event-receipt", ["B-BR-EMP-320", "B-BR-EMP-323"], receiptCases⟩,
   ⟨"emp3/trip-timeline", ["B-BR-EMP-324"], timelineCases⟩]

end Abastevo.Emp3Logbook
