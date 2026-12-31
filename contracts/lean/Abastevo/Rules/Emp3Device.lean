import Abastevo.Kernel.Contract

/-! What the phone decides alone: which trips it starts and records (`docs/enterprise/contract.md`, B-BR-EMP-377) and
whether its list of vehicles is confirmed (B-BR-EMP-350). Times are seconds of the phone, or milliseconds of its two
clocks. -/

namespace Abastevo.Emp3Device

open Lean

/-! ### The trips of this phone (B-BR-EMP-377) -/

structure Local where
  trip : Nat
  asset : Nat
  /-- The operation of the start and its instant. -/
  start : Nat
  startedAt : Nat
  events : List (Nat × Nat) := []
  finish : Option (Nat × Nat) := none
  submit : Option Nat := none
  refused : Bool := false
  deriving DecidableEq

def Local.isOpen (t : Local) : Bool := !t.refused && t.finish.isNone

def Local.operations (t : Local) : List Nat :=
  t.start :: t.events.map (·.1) ++ (t.finish.map (·.1)).toList ++ t.submit.toList

abbrev Book := List Local

inductive Order
  | start (trip asset operation at_ : Nat)
  | event (trip operation at_ : Nat)
  | finish (trip operation at_ : Nat)
  | submit (trip operation : Nat)
  /-- The server refused the start for good. -/
  | refuse (trip operation : Nat)

inductive Failure | duplicate | unfinished | unknown | notOpen | beforeStart | alreadySubmitted | notFinished
  deriving DecidableEq

def Failure.code : Failure → String
  | duplicate => "DUPLICATE" | unfinished => "ASSET_HAS_UNFINISHED_TRIP" | unknown => "UNKNOWN_TRIP"
  | notOpen => "TRIP_NOT_OPEN" | beforeStart => "BEFORE_START" | alreadySubmitted => "ALREADY_SUBMITTED"
  | notFinished => "NOT_FINISHED"

def find (b : Book) (trip : Nat) : Option Local := b.find? fun t => t.trip = trip

def knows (b : Book) (operation : Nat) : Bool := b.any fun t => t.operations.contains operation

def change (b : Book) (trip : Nat) (f : Local → Local) : Book := b.map fun t => if t.trip = trip then f t else t

/-- `TripBook.open`: what an event and a finish ask for. -/
def running (b : Book) (trip operation at_ : Nat) (f : Local → Local) : Except Failure Book := match find b trip with
  | none => .error .unknown
  | some t =>
    if knows b operation = true then .error .duplicate
    else if t.isOpen = false then .error .notOpen
    else if at_ < t.startedAt then .error .beforeStart
    else .ok (change b trip f)

/-- `TripBook.withStart`, `withEvent`, `withFinish`, `withSubmission` and `withStartRefused`. -/
def apply (b : Book) : Order → Except Failure Book
  | .start trip asset operation at_ =>
    if (find b trip).isSome = true ∨ knows b operation = true then .error .duplicate
    else if b.any (fun t => t.asset = asset && t.isOpen) = true then .error .unfinished
    else .ok (b ++ [{ trip, asset, start := operation, startedAt := at_ }])
  | .event trip operation at_ =>
    running b trip operation at_ fun t => { t with events := t.events ++ [(operation, at_)] }
  | .finish trip operation at_ => running b trip operation at_ fun t => { t with finish := some (operation, at_) }
  | .submit trip operation => match find b trip with
    | none => .error .unknown
    | some t =>
      if knows b operation = true then .error .duplicate
      else if t.submit ≠ none then .error .alreadySubmitted
      else if t.finish = none then .error .notFinished
      else if t.refused = true then .error .notOpen
      else .ok (change b trip fun t => { t with submit := some operation })
  | .refuse trip operation => match find b trip with
    | none => .error .unknown
    | some t =>
      if t.start ≠ operation then .error .unknown else .ok (change b trip fun t => { t with refused := true })

def step (b : Book) (o : Order) : Book := match apply b o with | .ok n => n | .error _ => b

def run (orders : List Order) : Book := orders.foldl step []

def openOf (b : Book) (asset : Nat) : Book := b.filter fun t => t.asset = asset && t.isOpen

/-- A trip that the phone may hold: nothing in it is from before its start, and it is ready to send only after its
finish. -/
def Local.fits (t : Local) : Prop :=
  (∀ e ∈ t.events, t.startedAt ≤ e.2) ∧ (∀ f, t.finish = some f → t.startedAt ≤ f.2) ∧
    (t.submit ≠ none → t.finish ≠ none)

structure Sound (b : Book) : Prop where
  names : (b.map (·.trip)).Nodup
  one : ∀ asset, (openOf b asset).length ≤ 1
  each : ∀ t ∈ b, t.fits

theorem find_some {b : Book} {trip : Nat} {t : Local} (h : find b trip = some t) : t ∈ b ∧ t.trip = trip :=
  ⟨List.mem_of_find?_eq_some h, by simpa using List.find?_some h⟩

theorem same_name {b : Book} (names : (b.map (·.trip)).Nodup) {t u : Local} (ht : t ∈ b) (hu : u ∈ b)
    (same : t.trip = u.trip) : t = u := by
  induction b with
  | nil => simp at ht
  | cons a rest ih =>
    simp only [List.map_cons, List.nodup_cons, List.mem_map, not_exists, not_and] at names
    rcases List.mem_cons.mp ht with x | x <;> rcases List.mem_cons.mp hu with y | y
    · rw [x, y]
    · subst x; exact absurd same.symm (names.1 u y)
    · subst y; exact absurd same (names.1 t x)
    · exact ih names.2 x y

theorem filter_shrinks (b : Book) (g : Local → Local) (p : Local → Bool) (h : ∀ t, p (g t) = true → p t = true) :
    ((b.map g).filter p).length ≤ (b.filter p).length := by
  induction b with
  | nil => simp
  | cons a rest ih =>
    simp only [List.map_cons, List.filter_cons]
    by_cases x : p (g a) = true
    · simp only [x, h a x, ite_true, List.length_cons]; omega
    · simp only [x]
      by_cases y : p a = true
      · simp only [y, ite_true, List.length_cons]; exact Nat.le_succ_of_le ih
      · simp only [y]; exact ih

/-- A change of one trip that keeps its name and its vehicle, does not open it again and keeps it right. -/
theorem change_keeps {b : Book} (sound : Sound b) {trip : Nat} {t : Local} (at_ : find b trip = some t)
    (f : Local → Local) (name : ∀ u, (f u).trip = u.trip) (vehicle : ∀ u, (f u).asset = u.asset)
    (closed : ∀ u, (f u).isOpen = true → u.isOpen = true) (right : (f t).fits) : Sound (change b trip f) := by
  have here := find_some at_
  refine ⟨?_, fun asset => ?_, fun u m => ?_⟩
  · have : (change b trip f).map (·.trip) = b.map (·.trip) := by
      simp only [change, List.map_map]; apply List.map_congr_left; intro u _
      simp only [Function.comp]; split
      · exact name u
      · rfl
    rw [this]; exact sound.names
  · refine Nat.le_trans (filter_shrinks b _ _ fun u => ?_) (sound.one asset)
    split
    · simp only [Bool.and_eq_true, decide_eq_true_eq, vehicle]; exact fun x => ⟨x.1, closed u x.2⟩
    · exact id
  · obtain ⟨v, inside, is⟩ := List.mem_map.mp m
    split at is
    · rename_i same
      rw [← is, same_name sound.names inside here.1 (by rw [same, here.2])]; exact right
    · rw [← is]; exact sound.each v inside

theorem running_ok {b n : Book} {trip operation at_ : Nat} {f : Local → Local}
    (h : running b trip operation at_ f = .ok n) :
    ∃ t, find b trip = some t ∧ t.isOpen = true ∧ t.startedAt ≤ at_ ∧ n = change b trip f := by
  unfold running at h
  split at h
  · simp at h
  rename_i t found
  split at h
  · simp at h
  split at h
  · simp at h
  rename_i o
  split at h
  · simp at h
  rename_i s
  simp only [Except.ok.injEq] at h
  exact ⟨t, found, by simpa using o, by omega, h.symm⟩

theorem apply_keeps {b n : Book} {o : Order} (sound : Sound b) (h : apply b o = .ok n) : Sound n := by
  cases o with
  | start trip asset operation at_ =>
    simp only [apply] at h
    split at h
    · simp at h
    rename_i free
    split at h
    · simp at h
    rename_i alone
    simp only [Except.ok.injEq] at h; subst h
    simp only [not_or, Bool.not_eq_true, Option.isSome_eq_false_iff, Option.isNone_iff_eq_none] at free
    have fresh : ∀ t ∈ b, t.trip ≠ trip := by simpa [find] using free.1
    refine ⟨?_, fun a => ?_, fun t m => ?_⟩
    · rw [List.map_append, List.nodup_append]
      refine ⟨sound.names, by simp, fun x mx y my => ?_⟩
      obtain ⟨t, inside, is⟩ := List.mem_map.mp mx
      simp only [List.map_cons, List.map_nil, List.mem_singleton] at my
      rw [← is, my]; exact fresh t inside
    · have before := sound.one a
      by_cases mine : asset = a
      · have none_ : openOf b a = [] := by
          simp only [openOf, List.filter_eq_nil_iff]
          simpa [mine] using alone
        simp only [openOf, List.filter_append] at none_ before ⊢
        rw [none_]; simp only [List.nil_append]; exact List.length_filter_le _ [_]
      · simpa [openOf, List.filter_append, mine] using before
    · rcases List.mem_append.mp m with old | new
      · exact sound.each t old
      · simp only [List.mem_singleton] at new; subst new; simp [Local.fits]
  | event trip operation at_ =>
    obtain ⟨t, found, _, late, rfl⟩ := running_ok h
    have fits := sound.each t (find_some found).1
    refine change_keeps sound found _ (fun _ => rfl) (fun _ => rfl) (fun _ => id) ⟨fun e m => ?_, fits.2⟩
    rcases List.mem_append.mp m with x | x
    · exact fits.1 e x
    · simp only [List.mem_singleton] at x; subst x; exact late
  | finish trip operation at_ =>
    obtain ⟨t, found, _, late, rfl⟩ := running_ok h
    have fits := sound.each t (find_some found).1
    refine change_keeps sound found _ (fun _ => rfl) (fun _ => rfl) (fun u => ?_) ⟨fits.1, fun f is => ?_, by simp⟩
    · simp [Local.isOpen]
    · simp only [Option.some.injEq] at is; subst is; exact late
  | submit trip operation =>
    simp only [apply] at h
    split at h
    · simp at h
    rename_i t found
    split at h
    · simp at h
    split at h
    · simp at h
    split at h
    · simp at h
    rename_i finished
    split at h
    · simp at h
    simp only [Except.ok.injEq] at h; subst h
    have fits := sound.each t (find_some found).1
    exact change_keeps sound found _ (fun _ => rfl) (fun _ => rfl) (fun _ => id) ⟨fits.1, fits.2.1, fun _ => finished⟩
  | refuse trip operation =>
    simp only [apply] at h
    split at h
    · simp at h
    rename_i t found
    split at h
    · simp at h
    simp only [Except.ok.injEq] at h; subst h
    exact change_keeps sound found _ (fun _ => rfl) (fun _ => rfl) (fun u => by simp [Local.isOpen])
      (sound.each t (find_some found).1)

/-- Whatever a driver taps, and in whatever order: a vehicle has at most one unfinished trip on this phone, no event and
no finish is from before the start of its trip, and only a finished trip is ready to send. -/
@[rule "B-BR-EMP-377"]
theorem the_book_of_a_phone_is_always_right (orders : List Order) :
    (∀ asset, (openOf (run orders) asset).length ≤ 1) ∧ ∀ t ∈ run orders,
      (∀ e ∈ t.events, t.startedAt ≤ e.2) ∧ (∀ f, t.finish = some f → t.startedAt ≤ f.2) ∧
        (t.submit ≠ none → t.finish ≠ none) := by
  have all : ∀ (rest : List Order) (b : Book), Sound b → Sound (rest.foldl step b) := by
    intro rest
    induction rest with
    | nil => exact fun _ h => h
    | cons o rest ih =>
      intro b h
      rw [List.foldl_cons]; apply ih; unfold step; split
      · rename_i n ok; exact apply_keeps h ok
      · exact h
  have sound := all orders [] ⟨by simp, by simp [openOf], by simp⟩
  exact ⟨sound.one, sound.each⟩

/-- An event and a finish need a trip that is neither finished nor refused; a trip is ready to send once. -/
@[rule "B-BR-EMP-377"]
theorem a_closed_trip_takes_nothing_more (b : Book) (t : Local) (operation at_ : Nat) (known : find b t.trip = some t) :
    (t.isOpen = false → ∀ n, apply b (.event t.trip operation at_) ≠ .ok n ∧
      apply b (.finish t.trip operation at_) ≠ .ok n) ∧
    (t.submit ≠ none → ∀ n, apply b (.submit t.trip operation) ≠ .ok n) := by
  refine ⟨fun closed n => ⟨fun h => ?_, fun h => ?_⟩, fun sent n h => ?_⟩
  · obtain ⟨u, found, o, _⟩ := running_ok h
    rw [known] at found; simp only [Option.some.injEq] at found; subst found; simp [closed] at o
  · obtain ⟨u, found, o, _⟩ := running_ok h
    rw [known] at found; simp only [Option.some.injEq] at found; subst found; simp [closed] at o
  · simp only [apply, known, ne_eq, sent, not_false_eq_true, ite_true] at h; split at h <;> simp at h

/-! ### Whether the list is confirmed (B-BR-EMP-350) -/

structure Clock where
  boot : Nat
  elapsed : Nat
  wall : Nat
  deriving DecidableEq

structure Vehicle where
  id : Nat
  active : Bool
  /-- When the assignment ends, on the wall clock. -/
  until_ : Option Nat
  deriving DecidableEq

structure Row where
  id : Nat
  available : Bool
  ended : Bool
  confirmed : Bool
  deriving DecidableEq

def day : Int := 86400000

/-- `MyAssets.confirmed`: the time since the answer, on the clock that can be believed. -/
def confirmed (received now : Clock) : Bool :=
  let age : Int := if now.boot = received.boot then (now.elapsed : Int) - received.elapsed
    else (now.wall : Int) - received.wall
  decide (0 ≤ age) && decide (age < day)

/-- `MyAssets.present`, by vehicle. -/
def present (list : List Vehicle) (received now : Clock) : List Row := list.map fun v =>
  let ended := v.until_.any fun u => decide (u ≤ now.wall)
  ⟨v.id, v.active, ended, confirmed received now && !ended⟩

/-- The list is confirmed for less than 24 hours: by the time that really passed while the phone stays on, where a
moved clock changes nothing, and by the clock of the day after a restart, where a clock that went back confirms
nothing. -/
@[rule "B-BR-EMP-350"]
theorem a_confirmation_lasts_less_than_a_day (received now : Clock) (moved : Nat) :
    (now.boot = received.boot →
      (confirmed received now = true ↔ received.elapsed ≤ now.elapsed ∧ now.elapsed < received.elapsed + 86400000) ∧
      confirmed received { now with wall := moved } = confirmed received now) ∧
    (now.boot ≠ received.boot →
      (confirmed received now = true ↔ received.wall ≤ now.wall ∧ now.wall < received.wall + 86400000)) := by
  constructor <;> intro b <;> simp only [confirmed, day, b, ite_true, ite_false, Bool.and_eq_true, decide_eq_true_eq]
  · exact ⟨by omega, trivial⟩
  · omega

/-- The clock of the phone never hides a vehicle and never makes it unavailable: at any two instants the list has the
same vehicles with the same state, and only the confirmation differs. -/
@[rule "B-BR-EMP-350"]
theorem the_clock_never_hides_a_vehicle (list : List Vehicle) (received now later : Clock) :
    (present list received now).map (fun r => (r.id, r.available)) =
        (present list received later).map (fun r => (r.id, r.available)) ∧
      ∀ r ∈ present list received now, r.confirmed = true → confirmed received now = true ∧ r.ended = false := by
  constructor
  · simp [present, Function.comp_def]
  · intro r m yes
    obtain ⟨v, _, is⟩ := List.mem_map.mp m
    subst is; simpa using yes

/-! ### Cases for the code -/

def Order.json : Order → Json
  | .start trip asset operation at_ => Json.mkObj [("kind", "START"), ("trip", trip), ("asset", asset),
      ("operation", operation), ("at", at_)]
  | .event trip operation at_ => Json.mkObj [("kind", "EVENT"), ("trip", trip), ("operation", operation), ("at", at_)]
  | .finish trip operation at_ => Json.mkObj [("kind", "FINISH"), ("trip", trip), ("operation", operation), ("at", at_)]
  | .submit trip operation => Json.mkObj [("kind", "SUBMIT"), ("trip", trip), ("operation", operation)]
  | .refuse trip operation => Json.mkObj [("kind", "REFUSE"), ("trip", trip), ("operation", operation)]

def answers (b : Book) : List Order → List String
  | [] => []
  | o :: rest => (match apply b o with | .ok _ => "" | .error e => e.code) :: answers (step b o) rest

def Local.state (t : Local) : String :=
  if t.refused then "START_REFUSED" else if t.finish.isSome then "FINISHED" else "IN_PROGRESS"

def bookCase (orders : List Order) : Json :=
  vector (Json.mkObj [("orders", Json.arr (orders.map (·.json)).toArray)])
    (Json.mkObj [("answers", toJson (answers [] orders)), ("trips", Json.arr ((run orders).map fun t =>
      Json.mkObj [("trip", t.trip), ("state", t.state), ("operations", toJson t.operations)]).toArray)])

/-- Every standing of a trip with every order that may come next. -/
def bookCases : Array Json :=
  let start : Order := .start 10 20 100 50
  let histories : List (List Order) := [[], [start], [start, .event 10 200 50], [start, .finish 10 300 70],
    [start, .finish 10 300 70, .submit 10 400], [start, .refuse 10 100], [start, .finish 10 300 70, .refuse 10 100],
    [start, .start 11 21 101 60, .finish 11 301 60]]
  let nexts : List Order := [start, .start 12 20 102 80, .start 12 22 102 80, .start 12 22 100 80,
    .start 10 22 102 80, .start 12 21 102 10, .event 10 201 50, .event 10 201 49, .event 10 200 90, .event 10 100 90,
    .event 13 201 90, .event 11 201 90, .finish 10 302 50, .finish 10 302 49, .finish 10 300 90, .finish 13 302 90,
    .submit 10 402, .submit 10 400, .submit 10 300, .submit 11 402, .submit 13 402, .refuse 10 100, .refuse 10 101,
    .refuse 13 100]
  (histories.flatMap fun h => nexts.map fun n => bookCase (h ++ [n])).toArray

def Clock.json (c : Clock) : Json := Json.mkObj [("boot", c.boot), ("elapsed", c.elapsed), ("wall", c.wall)]

def listCase (list : List Vehicle) (received now : Clock) : Json :=
  vector (Json.mkObj [("vehicles", Json.arr (list.map fun v => Json.mkObj [("id", v.id), ("active", v.active),
      ("until", match v.until_ with | none => Json.null | some u => toJson u)]).toArray), ("received", received.json),
      ("now", now.json)])
    (Json.mkObj [("confirmed", confirmed received now), ("rows", Json.arr ((present list received now).map fun r =>
      Json.mkObj [("id", r.id), ("available", r.available), ("ended", r.ended),
        ("confirmed", r.confirmed)]).toArray)])

def listCases : Array Json := Id.run do
  let mut out := #[]
  let wall := 1763208000000
  let received : Clock := ⟨1, 100000000, wall⟩
  let list : List Vehicle := [⟨30, true, none⟩, ⟨40, false, none⟩, ⟨50, true, some (wall + 60000)⟩]
  for age in [(-1 : Int), 0, 1, 60000, 86399999, 86400000, 86400001] do
    for other in [(-1 : Int), 0, 59999, 60000, 86399999, 86400000] do
      for boot in [1, 2] do
        let elapsed := (100000000 + (if boot = 1 then age else other)).toNat
        let now := ((wall : Int) + (if boot = 1 then other else age)).toNat
        out := out.push (listCase list received ⟨boot, elapsed, now⟩)
  out := out.push (listCase [] received received)
  return out

def vectors : List Vectors :=
  [⟨"emp3/trip-book", ["B-BR-EMP-377"], bookCases⟩, ⟨"emp3/assets-list", ["B-BR-EMP-350"], listCases⟩]

end Abastevo.Emp3Device
