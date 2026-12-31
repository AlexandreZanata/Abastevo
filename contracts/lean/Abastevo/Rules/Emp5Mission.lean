import Abastevo.Kernel.Contract

/-! The missions of a driver on the phone, without a signal (`docs/enterprise/contract.md`, B-BR-EMP-527 to 533): the
copy of the list, the answers, the trip of a mission with its pauses, and where "Navegar" may lead. -/

namespace Abastevo.Emp5Mission

open Lean (Json toJson)

/-! ### The copy of the list (B-BR-EMP-527 and 528) -/

inductive State | draft | planned | assigned | accepted | declined | inProgress | completed | cancelled
  deriving DecidableEq

/-- The destination in the plan of the company: a text (its number), one of its units, or no plan at all. -/
inductive Plan | none_ | text (n : Nat) | unit
  deriving DecidableEq

structure Item where
  mission : Nat
  revision : Nat := 3
  state : State := .assigned
  assignee : Nat := 1
  plan : Plan := .none_
  deriving DecidableEq

/-- An answer that the driver gave on this phone. -/
structure Line where
  mission : Nat
  operation : Nat
  revision : Nat := 3
  accept : Bool := true
  deriving DecidableEq

structure Inbox where
  employee : Option Nat := none
  items : List Item := []
  lines : List Line := []
  deriving DecidableEq

inductive Failure | foreign | full | duplicate | unknown | notAnswerable | alreadyAnswered
  deriving DecidableEq

/-- `MissionInbox.withPage`: a page of the server takes the place of the whole copy. -/
def Inbox.page (b : Inbox) (employee : Nat) (items : List Item) : Except Failure Inbox :=
  if b.employee.any (· != employee) ∨ items.any (·.assignee != employee) then .error .foreign
  else if 100 < items.length then .error .full
  else if ¬(items.map (·.mission)).Nodup then .error .duplicate
  else .ok { b with employee := some employee, items }

/-- `MissionInbox.withResponse`. -/
def Inbox.answer (b : Inbox) (l : Line) : Except Failure Inbox :=
  match b.items.find? (·.mission = l.mission) with
  | none => .error .unknown
  | some i =>
    if b.lines.any (·.operation = l.operation) then .error .duplicate
    else if i.state ≠ .assigned ∨ i.revision ≠ l.revision then .error .notAnswerable
    else if b.lines.any (fun x => x.mission = l.mission ∧ x.revision = l.revision) then .error .alreadyAnswered
    else if 1000 ≤ b.lines.length then .error .full
    else .ok { b with lines := b.lines ++ [l] }

inductive Order | page (employee : Nat) (items : List Item) | answer (l : Line)

def Inbox.apply (b : Inbox) : Order → Except Failure Inbox
  | .page e items => b.page e items
  | .answer l => b.answer l

def Inbox.step (b : Inbox) (o : Order) : Inbox := match b.apply o with | .ok n => n | .error _ => b
def life (orders : List Order) : Inbox := orders.foldl Inbox.step {}

structure Sound (b : Inbox) : Prop where
  own : ∀ i ∈ b.items, b.employee = some i.assignee
  few : b.items.length ≤ 100
  missions : (b.items.map (·.mission)).Nodup
  once : (b.lines.map fun l => (l.mission, l.revision)).Nodup
  kept : b.lines.length ≤ 1000

theorem sound_step (b : Inbox) (o : Order) (s : Sound b) : Sound (b.step o) := by
  unfold Inbox.step
  cases o with
  | page e items =>
    simp only [Inbox.apply, Inbox.page]
    by_cases f : b.employee.any (· != e) = true ∨ items.any (·.assignee != e) = true
    · simp only [f, ite_true]; exact s
    · by_cases n : 100 < items.length
      · simp only [f, n, ite_true, ite_false]; exact s
      · by_cases d : (items.map (·.mission)).Nodup
        · simp only [f, n, d, not_true_eq_false, ite_false]
          refine ⟨fun i m => ?_, by simp only; omega, d, s.once, s.kept⟩
          simp only [not_or, List.any_eq_true, bne_iff_ne, ne_eq, not_exists, not_and, Decidable.not_not] at f
          simp [f.2 i m]
        · simp only [f, n, d, not_false_eq_true, ite_true, ite_false]; exact s
  | answer l =>
    simp only [Inbox.apply, Inbox.answer]
    cases i : b.items.find? (·.mission = l.mission) with
    | none => exact s
    | some item =>
      simp only
      by_cases x : b.lines.any (·.operation = l.operation) = true
      · simp only [x, ite_true]; exact s
      · by_cases y : item.state ≠ .assigned ∨ item.revision ≠ l.revision
        · simp only [x, y, Bool.false_eq_true, ite_true, ite_false]; exact s
        · by_cases z : b.lines.any (fun x => x.mission = l.mission ∧ x.revision = l.revision) = true
          · simp only [x, y, z, Bool.false_eq_true, ite_true, ite_false]; exact s
          · by_cases w : 1000 ≤ b.lines.length
            · simp only [x, y, z, w, Bool.false_eq_true, ite_true, ite_false]; exact s
            · simp only [x, y, z, w, Bool.false_eq_true, ite_false]
              refine ⟨s.own, s.few, s.missions, ?_, by simp only [List.length_append, List.length_singleton]; omega⟩
              simp only [List.map_append, List.map_cons, List.map_nil]
              refine List.nodup_append.mpr ⟨s.once, by simp, fun a m c is => ?_⟩
              simp only [List.mem_singleton] at is; subst is
              obtain ⟨q, inside, rfl⟩ := List.mem_map.mp m
              intro same
              simp only [Prod.mk.injEq] at same
              exact z (List.any_eq_true.mpr ⟨q, inside, by simpa using same⟩)

/-- After any pages and answers, in any order: the copy holds only missions of one member, at most a hundred and none
twice, and no mission was answered twice at one revision. A page with one foreign mission changes nothing. -/
@[rule "B-BR-EMP-527" "B-BR-EMP-528"]
theorem the_copy_is_always_of_one_member (orders : List Order) :
    Sound (life orders) ∧ ∀ e items, (∃ i ∈ items,
        i.assignee ≠ e) → (life orders).step (.page e items) = life orders := by
  constructor
  · have all : ∀ (orders : List Order) (b : Inbox), Sound b → Sound (orders.foldl Inbox.step b) := by
      intro orders
      induction orders with
      | nil => intro b s; exact s
      | cons o rest ih => intro b s; exact ih _ (sound_step b o s)
    exact all orders {} ⟨by simp, by simp, by simp, by simp, by simp⟩
  · intro e items ⟨i, m, no⟩
    have : (life orders).employee.any (· != e) = true ∨ items.any (·.assignee != e) = true :=
      .inr (List.any_eq_true.mpr ⟨i, m, by simpa using no⟩)
    simp only [Inbox.step, Inbox.apply, Inbox.page, this, ite_true]

/-! ### The age of the copy (B-BR-EMP-527) -/

structure Clock where
  boot : Nat
  elapsed : Int
  wall : Int
  deriving DecidableEq

/-- `MissionInboxAge.ageMillis`. -/
def age (received now : Clock) : Option Int :=
  let a := if now.boot = received.boot then now.elapsed - received.elapsed else now.wall - received.wall
  if 0 ≤ a then some a else none

def stale (received now : Clock) : Bool := (age received now).all fun a => decide (86400000 ≤ a)

/-- A copy without the warning is less than a day old by a clock that did not go back; within one boot the wall clock,
which the person can change, never makes an old copy look new. -/
@[rule "B-BR-EMP-527"]
theorem a_copy_without_a_warning_is_of_today (received now : Clock) :
    (stale received now = false → ∃ a, age received now = some a ∧ 0 ≤ a ∧ a < 86400000) ∧
      (now.boot = received.boot → received.elapsed + 86400000 ≤ now.elapsed → stale received now = true) := by
  constructor
  · intro h
    cases a : age received now with
    | none => simp [stale, a] at h
    | some a' =>
      simp only [stale, a, Option.all_some, decide_eq_false_iff_not] at h
      have positive : ∀ x y : Int, (if 0 ≤ x then some x else none) = some y → 0 ≤ y := by
        intro x y h
        split at h
        · simp only [Option.some.injEq] at h; omega
        · simp at h
      exact ⟨a', rfl, positive _ _ a, by omega⟩
  · intro same old
    have : 0 ≤ now.elapsed - received.elapsed := by omega
    simp only [stale, age, same, ite_true, this, Option.all_some, decide_eq_true_eq]
    omega

/-! ### What the screen says and offers (B-BR-EMP-528, 529 and 531) -/

/-- The final answer of the server about the driver's answer; an accepted one names the revision that it made. -/
inductive Receipt | accepted (revision : Nat) | review | rejected
  deriving DecidableEq

inductive Said | nothing | saved | accepted | declineRecorded | refused | changed | removed
  deriving DecidableEq

inductive Action | accept | decline | startTrip | openTrip
  deriving DecidableEq

inductive Blocked | alreadyStarted | notConfirmed
  deriving DecidableEq

def said (item : Option Item) (line : Option Line) (receipt : Option Receipt) : Said :=
  match line with
  | none => .nothing
  | some l => match receipt with
    | some (.accepted _) => if l.accept then .accepted else .declineRecorded
    | some _ => .refused
    | none => match item with
      | none => .removed
      | some i => if l.revision < i.revision then .changed else .saved

def state (item : Option Item) (line : Option Line) (receipt : Option Receipt) : Option State :=
  item.map fun i => match line, receipt with
    | some l, some (.accepted r) => if i.revision ≤ r then (if l.accept then .accepted else .declined) else i.state
    | _, _ => i.state

/-- `trip`: a trip of this phone runs the mission and its start was not refused. -/
def actions (item : Option Item) (line : Option Line) (receipt : Option Receipt) (trip : Bool) : List Action :=
  let s := state item line receipt
  (if s = some .assigned ∧ line.map (·.revision) ≠ item.map (·.revision) then [.accept, .decline] else []) ++
    (if trip then [.openTrip] else if s = some .accepted then [.startTrip] else [])

def blocked (item : Option Item) (line : Option Line) (receipt : Option Receipt) (trip : Bool) : Option Blocked :=
  let s := state item line receipt
  if trip then (if s = some .accepted ∨ s = some .inProgress then some .alreadyStarted else none)
  else if s = some .assigned ∧ line.any (·.accept) ∧ line.map (·.revision) = item.map (·.revision) then
    some .notConfirmed else none

/-- The trip of a mission is only offered when the company confirmed: its own list says accepted, or it answered this
driver's acceptance and no newer list says otherwise. An answer that is only saved never offers it. -/
@[rule "B-BR-EMP-529"]
theorem a_mission_starts_only_after_the_company_confirmed (item : Option Item) (line : Option Line)
    (receipt : Option Receipt) (trip : Bool) (h : .startTrip ∈ actions item line receipt trip) :
    trip = false ∧ ∃ i, item = some i ∧ (i.state = .accepted ∨
      ∃ l r, line = some l ∧ l.accept = true ∧ receipt = some (.accepted r) ∧ i.revision ≤ r) := by
  cases trip with
  | true => simp only [actions, ite_true] at h; split at h <;> simp at h
  | false =>
    refine ⟨rfl, ?_⟩
    have s : state item line receipt = some .accepted := by
      simp only [actions, Bool.false_eq_true, ite_false] at h
      by_cases s : state item line receipt = some .accepted
      · exact s
      · simp only [s, ite_false, List.append_nil] at h; split at h <;> simp at h
    cases item with
    | none => simp [state] at s
    | some i =>
      refine ⟨i, rfl, ?_⟩
      simp only [state, Option.map_some, Option.some.injEq] at s
      split at s
      · rename_i l r
        by_cases le : i.revision ≤ r
        · by_cases a : l.accept = true
          · exact .inr ⟨l, r, rfl, a, rfl, le⟩
          · simp [le, a] at s
        · simp only [le, ite_false] at s; exact .inl s
      · exact .inl s

/-- The two answers are offered only for a mission that waits for one, and never again for the revision that this phone
answered; so a driver cannot say yes and no to the same plan. -/
@[rule "B-BR-EMP-528"]
theorem an_answered_plan_is_not_asked_again (item : Option Item) (line : Option Line) (receipt : Option Receipt)
    (trip : Bool) (h : .accept ∈ actions item line receipt trip ∨ .decline ∈ actions item line receipt trip) :
    ∃ i, item = some i ∧ i.state = .assigned ∧ ∀ l, line = some l → l.revision ≠ i.revision := by
  have s : state item line receipt = some .assigned ∧ line.map (·.revision) ≠ item.map (·.revision) := by
    by_cases s : state item line receipt = some .assigned ∧ line.map (·.revision) ≠ item.map (·.revision)
    · exact s
    · exfalso; unfold actions at h; simp only [s, ite_false, List.nil_append] at h
      repeat' split at h
      all_goals simp at h
  obtain ⟨s, other⟩ := s
  cases item with
  | none => simp [state] at s
  | some i =>
    refine ⟨i, rfl, ?_, fun l is => by simpa [is] using other⟩
    simp only [state, Option.map_some, Option.some.injEq] at s
    split at s
    · repeat' split at s
      all_goals first | (simp at s; done) | exact s
    · exact s

/-- The screen adds nothing to what the company said: another state than the one of the list needs the company's own
answer, and says what the driver answered; a trip that runs or ended is only shown from the list. -/
@[rule "B-BR-EMP-531"]
theorem only_an_answer_of_the_company_is_shown_as_one (item : Option Item) (line : Option Line)
    (receipt : Option Receipt) :
    (∀ i, item = some i → state item line receipt ≠ some i.state → ∃ l r, line = some l ∧ receipt = some (.accepted r) ∧
      i.revision ≤ r ∧ state item line receipt = some (if l.accept then .accepted else .declined)) ∧
      (state item line receipt = some .inProgress ∨ state item line receipt = some .completed →
        state item line receipt = item.map (·.state)) ∧
      (said item line receipt = .accepted ∨ said item line receipt = .declineRecorded ↔
        line ≠ none ∧ ∃ r, receipt = some (.accepted r)) := by
  refine ⟨fun i is no => ?_, fun h => ?_, ?_⟩
  · subst is
    simp only [state, Option.map_some, ne_eq, Option.some.injEq] at no ⊢
    split at no
    · rename_i l r
      by_cases le : i.revision ≤ r
      · exact ⟨l, r, rfl, rfl, le, by simp [le]⟩
      · simp [le] at no
    · simp at no
  · cases item with
    | none => rfl
    | some i =>
      simp only [state, Option.map_some, Option.some.injEq] at h ⊢
      split at h
      · rename_i l r
        by_cases le : i.revision ≤ r
        · cases a : l.accept <;> simp [le, a] at h
        · simp [le]
      · rfl
  · cases line with
    | none => simp [said]
    | some l =>
      cases receipt with
      | none => cases item <;> simp [said]; split <;> simp
      | some r => cases r <;> cases l.accept <;> simp [said]

/-! ### Where "Navegar" leads (B-BR-EMP-532 and 533) -/

inductive Target | search (n : Nat) | notOwn | noMission | notInCopy | noPlan | unitDestination
  deriving DecidableEq

def ofItem (i : Item) : Target := match i.plan with
  | .none_ => .noPlan | .text n => .search n | .unit => .unitDestination

/-- `TripNavigation.forMission`; `gone` are the missions of which only an answer is left. -/
def forMission (items : List Item) (gone : List Nat) (mission : Nat) : Target :=
  match items.find? (·.mission = mission) with
  | some i => ofItem i
  | none => if mission ∈ gone then .notInCopy else .notOwn

/-- `TripNavigation.forTrip`; a trip of the phone with the mission that its start names. -/
def forTrip (trips : List (Nat × Option Nat)) (items : List Item) (trip : Nat) : Target :=
  match trips.find? (·.1 = trip) with
  | none => .notOwn
  | some (_, none) => .noMission
  | some (_, some mission) => match items.find? (·.mission = mission) with
    | none => .notInCopy
    | some i => ofItem i

/-- A search opens only with the text that the company wrote in the plan of this very mission, or of the mission that
the start of this very trip names; everything else opens nothing. -/
@[rule "B-BR-EMP-532" "B-BR-EMP-533"]
theorem navigation_leads_only_to_the_plan_of_the_own_mission (trips : List (Nat × Option Nat)) (items : List Item)
    (gone : List Nat) (mission trip n : Nat) :
    (forMission items gone mission = .search n → ∃ i ∈ items, i.mission = mission ∧ i.plan = .text n) ∧
      (forTrip trips items trip = .search n → ∃ m, (trip, some m) ∈ trips ∧ ∃ i ∈ items, i.mission = m ∧
        i.plan = .text n) := by
  have item : ∀ i, ofItem i = .search n → i.plan = .text n := by
    intro i h; unfold ofItem at h; cases p : i.plan <;> simp_all
  have found : ∀ m i, items.find? (·.mission = m) = some i → i ∈ items ∧ i.mission = m := fun m i h =>
    ⟨List.mem_of_find?_eq_some h, by simpa using List.find?_some h⟩
  constructor
  · intro h
    unfold forMission at h
    cases f : items.find? (·.mission = mission) with
    | none => simp only [f] at h; split at h <;> simp at h
    | some i => simp only [f] at h; exact ⟨i, (found _ i f).1, (found _ i f).2, item i h⟩
  · intro h
    unfold forTrip at h
    cases t : trips.find? (·.1 = trip) with
    | none => simp [t] at h
    | some x =>
      obtain ⟨name, m⟩ := x
      have is : name = trip := by simpa using List.find?_some t
      subst is
      cases m with
      | none => simp [t] at h
      | some m =>
        simp only [t] at h
        cases f : items.find? (·.mission = m) with
        | none => simp [f] at h
        | some i =>
          simp only [f] at h
          exact ⟨m, List.mem_of_find?_eq_some t, i, (found _ i f).1, (found _ i f).2, item i h⟩

/-! ### The trips of the phone (B-BR-EMP-529 and 530) -/

inductive Command | pause | resume | cancel
  deriving DecidableEq

structure Local where
  trip : Nat
  asset : Nat
  mission : Option Nat := none
  /-- Newest first. -/
  commands : List Command := []
  events : Nat := 0
  finished : Bool := false
  refused : Bool := false
  deriving DecidableEq

inductive Phase | running | paused | finished | cancelled | startRefused
  deriving DecidableEq

def Local.phase (t : Local) : Phase :=
  if t.refused then .startRefused else if t.commands.head? = some .cancel then .cancelled
  else if t.finished then .finished else if t.commands.head? = some .pause then .paused else .running

def Local.isOpen (t : Local) : Bool := decide (t.phase = .running) || decide (t.phase = .paused)

/-- The revision that the next pause, resume or cancellation names. -/
def Local.nextRevision (t : Local) : Nat := 1 + t.commands.length

inductive BookFailure | duplicate | busyAsset | startedMission | unknown | notOpen | notRunning | notPaused
  deriving DecidableEq

inductive BookOrder
  | start (trip asset : Nat) (mission : Option Nat)
  | command (trip : Nat) (c : Command)
  | event (trip : Nat)
  | finish (trip : Nat)
  /-- The server refused the start. -/
  | refuse (trip : Nat)

abbrev Book := List Local

def change (b : Book) (trip : Nat) (f : Local → Local) : Book := b.map fun t => if t.trip = trip then f t else t

/-- `TripBook.withStart`, `withPause`, `withResume`, `withCancel`, `withEvent`, `withFinish` and `withStartRefused`. -/
def Book.apply (b : Book) : BookOrder → Except BookFailure Book
  | .start trip asset mission =>
    if b.any (·.trip = trip) then .error .duplicate
    else if b.any (fun t => t.asset = asset ∧ t.isOpen) then .error .busyAsset
    else if mission.isSome ∧ b.any (fun t => t.mission = mission ∧ t.refused = false) then .error .startedMission
    else .ok (b ++ [{ trip, asset, mission }])
  | .refuse trip => if b.any (·.trip = trip) then .ok (change b trip fun t => { t with refused := true })
      else .error .unknown
  | .command trip c => match b.find? (·.trip = trip) with
    | none => .error .unknown
    | some t => if t.isOpen = false then .error .notOpen
      else if c = .pause ∧ t.phase ≠ .running then .error .notRunning
      else if c = .resume ∧ t.phase ≠ .paused then .error .notPaused
      else .ok (change b trip fun t => { t with commands := c :: t.commands })
  | .event trip => match b.find? (·.trip = trip) with
    | none => .error .unknown
    | some t => if t.isOpen then .ok (change b trip fun t => { t with events := t.events + 1 }) else .error .notOpen
  | .finish trip => match b.find? (·.trip = trip) with
    | none => .error .unknown
    | some t => if t.isOpen then .ok (change b trip fun t => { t with finished := true }) else .error .notOpen

def Book.step (b : Book) (o : BookOrder) : Book := match b.apply o with | .ok n => n | .error _ => b

/-- Two trips of one phone: never both open on one vehicle, never both alive for one mission. -/
def Apart (t u : Local) : Prop :=
  t.trip ≠ u.trip ∧ (t.asset = u.asset → ¬(t.isOpen = true ∧ u.isOpen = true)) ∧
    ∀ m, t.mission = some m → u.mission = some m → t.refused = true ∨ u.refused = true

/-- What a change of one trip may do: it never opens a trip that was closed. -/
structure Closes (f : Local → Local) (t : Local) : Prop where
  trip : (f t).trip = t.trip
  asset : (f t).asset = t.asset
  mission : (f t).mission = t.mission
  open_ : (f t).isOpen = true → t.isOpen = true
  refused : t.refused = true → (f t).refused = true

theorem change_keeps (b : Book) (trip : Nat) (f : Local → Local) (c : ∀ t ∈ b, t.trip = trip → Closes f t)
    (h : b.Pairwise Apart) : (change b trip f).Pairwise Apart := by
  have all : ∀ t ∈ b, Closes (fun t => if t.trip = trip then f t else t) t := by
    intro t m
    by_cases is : t.trip = trip
    · obtain ⟨x, y, z, v, w⟩ := c t m is
      exact ⟨by simpa [is] using x, by simpa [is] using y, by simpa [is] using z, by simpa [is] using v,
          by simpa [is] using w⟩
    · exact ⟨by simp [is], by simp [is], by simp [is], by simp [is], by simp [is]⟩
  unfold change
  rw [List.pairwise_map]
  refine List.Pairwise.imp_of_mem ?_ h
  intro t u mt mu ⟨x, y, z⟩
  obtain ⟨t1, t2, t3, t4, t5⟩ := all t mt
  obtain ⟨u1, u2, u3, u4, u5⟩ := all u mu
  refine ⟨by rw [t1, u1]; exact x, fun same ⟨p, q⟩ => ?_, fun m a b => ?_⟩
  · rw [t2, u2] at same; exact y same ⟨t4 p, u4 q⟩
  · rw [t3] at a; rw [u3] at b
    rcases z m a b with r | r
    · exact .inl (t5 r)
    · exact .inr (u5 r)

theorem step_keeps (b : Book) (o : BookOrder) (h : b.Pairwise Apart) : (b.step o).Pairwise Apart := by
  have one : ∀ (trip : Nat) (t : Local), b.find? (·.trip = trip) = some t → ∀ u ∈ b, u.trip = trip → u = t := by
    intro trip t f u m is
    have mt := List.mem_of_find?_eq_some f
    have it : t.trip = trip := by simpa using List.find?_some f
    have sym : ∀ a c : Local, Apart a c → a.trip ≠ c.trip := fun a c x => x.1
    by_cases e : u = t
    · exact e
    · exfalso
      have names : (b.map (·.trip)).Nodup := by
        rw [List.Nodup, List.pairwise_map]; exact h.imp fun x => x.1
      obtain ⟨i, hi, ei⟩ := List.getElem_of_mem m
      obtain ⟨j, hj, ej⟩ := List.getElem_of_mem mt
      have : i = j := (List.Nodup.getElem_inj names (hi := by simpa using hi) (hj := by simpa using hj)).mp
        (by simp [ei, ej, is, it])
      subst this; exact e (by rw [← ei, ← ej])
  unfold Book.step
  cases o with
  | start trip asset mission =>
    simp only [Book.apply]
    by_cases x : b.any (·.trip = trip) = true
    · simp only [x, ite_true]; exact h
    · by_cases y : b.any (fun t => t.asset = asset ∧ t.isOpen) = true
      · simp only [x, y, Bool.false_eq_true, ite_true, ite_false]; exact h
      · by_cases z : mission.isSome = true ∧ b.any (fun t => t.mission = mission ∧ t.refused = false) = true
        · simp only [x, y, z, Bool.false_eq_true, and_self, ite_true, ite_false]; exact h
        · simp only [x, y, z, Bool.false_eq_true, ite_false]
          refine List.pairwise_append.mpr ⟨h, by simp, fun t m u is => ?_⟩
          simp only [List.mem_singleton] at is; subst is
          refine ⟨fun e => x (List.any_eq_true.mpr ⟨t, m, by simpa using e⟩), fun e ⟨p, _⟩ =>
            y (List.any_eq_true.mpr ⟨t, m, by simpa [e] using p⟩), fun n a c => ?_⟩
          left
          by_cases r : t.refused = true
          · exact r
          · exact absurd ⟨by simp only at c; simp [c], List.any_eq_true.mpr ⟨t, m, by simp only at c; simp [a, c, r]⟩⟩ z
  | refuse trip =>
    simp only [Book.apply]
    by_cases x : b.any (·.trip = trip) = true
    · simp only [x, ite_true]
      exact change_keeps b trip (fun t => { t with refused := true })
        (fun t _ _ => ⟨rfl, rfl, rfl, by simp [Local.isOpen, Local.phase], fun _ => rfl⟩) h
    · simp only [x, Bool.false_eq_true, ite_false]; exact h
  | event trip =>
    simp only [Book.apply]
    cases f : b.find? (·.trip = trip) with
    | none => exact h
    | some t =>
      by_cases isOpen : t.isOpen = true
      · simp only [isOpen, ite_true]
        exact change_keeps b trip (fun t => { t with events := t.events + 1 }) (fun u m is => by
          have := one trip t f u m is; subst this
          exact ⟨rfl, rfl, rfl, fun _ => isOpen, fun x => x⟩) h
      · simp only [isOpen, Bool.false_eq_true, ite_false]; exact h
  | finish trip =>
    simp only [Book.apply]
    cases f : b.find? (·.trip = trip) with
    | none => exact h
    | some t =>
      by_cases isOpen : t.isOpen = true
      · simp only [isOpen, ite_true]
        exact change_keeps b trip (fun t => { t with finished := true }) (fun u m is => by
          have := one trip t f u m is; subst this
          exact ⟨rfl, rfl, rfl, fun _ => isOpen, fun x => x⟩) h
      · simp only [isOpen, Bool.false_eq_true, ite_false]; exact h
  | command trip c =>
    simp only [Book.apply]
    cases f : b.find? (·.trip = trip) with
    | none => exact h
    | some t =>
      by_cases shut : t.isOpen = false
      · simp only [shut, ite_true]; exact h
      · by_cases p : c = .pause ∧ t.phase ≠ .running
        · simp only [shut, ite_eq_left p]; exact h
        · by_cases q : c = .resume ∧ t.phase ≠ .paused
          · simp only [shut, ite_eq_right p, ite_eq_left q]; exact h
          · simp only [shut, ite_eq_right p, ite_eq_right q]
            exact change_keeps b trip (fun t => { t with commands := c :: t.commands }) (fun u m is => by
              have := one trip t f u m is; subst this
              exact ⟨rfl, rfl, rfl, fun _ => by simpa using shut, fun x => x⟩) h

/-- Whatever the driver does and the server refuses, one vehicle has at most one trip that runs or is paused, and one
mission at most one trip whose start still counts. A cancelled trip frees its vehicle. -/
@[rule "B-BR-EMP-529" "B-BR-EMP-530"]
theorem a_vehicle_has_one_open_trip_and_a_mission_one_start (orders : List BookOrder) :
    (orders.foldl Book.step []).Pairwise Apart := by
  have all : ∀ (orders : List BookOrder) (b : Book), b.Pairwise Apart → (orders.foldl Book.step b).Pairwise Apart := by
    intro orders
    induction orders with
    | nil => intro b h; exact h
    | cons o rest ih => intro b h; exact ih _ (step_keeps b o h)
  exact all orders [] .nil

/-- After a cancellation the trip takes nothing more: no event, no finish, no pause, no resume, no second one. Every
command that is taken raises by one the revision that the next one names. -/
@[rule "B-BR-EMP-530"]
theorem a_cancelled_trip_takes_nothing_more (b : Book) (t : Local) (known : b.find? (·.trip = t.trip) = some t) :
    (t.phase = .cancelled → ∀ o, (∃ c, o = .command t.trip c) ∨ o = .event t.trip ∨ o = .finish t.trip →
      b.step o = b) ∧
      ∀ c n, b.apply (.command t.trip c) = .ok n → ∃ u ∈ n, u.trip = t.trip ∧ u.nextRevision = t.nextRevision + 1 ∧
        (c = .cancel → u.phase = .cancelled) ∧ (c = .pause → t.phase = .running ∧ u.phase = .paused) ∧
        (c = .resume → t.phase = .paused ∧ u.phase = .running) := by
  constructor
  · intro over o which
    have shut : t.isOpen = false := by simp [Local.isOpen, over]
    rcases which with ⟨c, rfl⟩ | rfl | rfl <;> simp [Book.step, Book.apply, known, shut]
  · intro c n ok
    have mem := List.mem_of_find?_eq_some known
    simp only [Book.apply, known] at ok
    by_cases shut : t.isOpen = false
    · simp [shut] at ok
    · by_cases p : c = .pause ∧ t.phase ≠ .running
      · simp [shut, p] at ok
      · by_cases q : c = .resume ∧ t.phase ≠ .paused
        · simp [shut, q] at ok
        · simp only [shut, p, q, Bool.true_eq_false, ite_false, Except.ok.injEq] at ok
          subst ok
          refine ⟨{ t with commands := c :: t.commands }, List.mem_map.mpr ⟨t, mem, by simp⟩, rfl, by
            simp [Local.nextRevision]; omega, ?_⟩
          have alive : t.refused = false ∧ (t.commands.head? = some .cancel → False) ∧ t.finished = false := by
            simp only [Local.isOpen, Bool.or_eq_false_iff, decide_eq_false_iff_not] at shut
            cases r : t.refused <;> cases f : t.finished <;> by_cases x : t.commands.head? = some .cancel <;>
              simp_all [Local.phase]
          refine ⟨fun e => by simp [Local.phase, alive.1, e],
              fun e => ⟨?_, by simp [Local.phase, alive.1, alive.2.2, e]⟩,
            fun e => ⟨?_, by simp [Local.phase, alive.1, alive.2.2, e]⟩⟩
          · simpa [e] using p
          · simpa [e] using q

/-! ### Cases for the code -/

def State.all : List State := [.draft, .planned, .assigned, .accepted, .declined, .inProgress, .completed, .cancelled]

def State.code : State → String
  | draft => "DRAFT" | planned => "PLANNED" | assigned => "ASSIGNED" | accepted => "ACCEPTED" | declined => "DECLINED"
  | inProgress => "IN_PROGRESS" | completed => "COMPLETED" | cancelled => "CANCELLED"

def Plan.json : Plan → Json | none_ => .null | text n => toJson n | unit => "UNIT"

def Item.json (i : Item) : Json := Json.mkObj [("mission", i.mission), ("revision", i.revision),
    ("state", i.state.code),
  ("assignee", i.assignee), ("plan", i.plan.json)]

def Line.json (l : Line) : Json := Json.mkObj [("mission", l.mission), ("operation", l.operation),
  ("revision", l.revision), ("accept", l.accept)]

def Failure.code : Failure → String
  | foreign => "FOREIGN" | full => "FULL" | duplicate => "DUPLICATE" | unknown => "UNKNOWN_MISSION"
  | notAnswerable => "NOT_ANSWERABLE" | alreadyAnswered => "ALREADY_ANSWERED"

def Order.json : Order → Json
  | .page e items => Json.mkObj [("kind", "PAGE"), ("employee", e), ("items", Json.arr (items.map Item.json).toArray)]
  | .answer l => Json.mkObj [("kind", "ANSWER"), ("line", l.json)]

def failures (b : Inbox) : List Order → List String
  | [] => []
  | o :: rest => (match b.apply o with | .ok _ => "" | .error f => f.code) :: failures (b.step o) rest

def copyCases : Array Json :=
  let page (items : List Item) : Order := .page 1 items
  let many (n : Nat) : List Item := (List.range n).map fun i => { mission := 100 + i }
  let yes (op : Nat) : Order := .answer ⟨1, op, 3, true⟩
  let lives : List (List Order) := [[], [yes 1], [page []], [page [⟨1, 3, .assigned, 1, .none_⟩]],
    [page [⟨1, 3, .assigned, 1, .none_⟩, ⟨2, 3, .assigned, 2, .none_⟩]], [.page 2 [⟨1, 3, .assigned, 1, .none_⟩]],
    [page [⟨1, 3, .assigned, 1, .none_⟩], .page 2 [⟨2, 3, .assigned, 2, .none_⟩]], [page [⟨1, 3, .assigned, 1, .none_⟩],
        .page 2 []],
    [page [⟨1, 3, .assigned, 1, .none_⟩, ⟨1, 4, .assigned, 1, .none_⟩]], [page (many 100)], [page (many 101)],
    [page [⟨1, 3, .assigned, 1, .none_⟩], page [⟨2, 1, .accepted, 1, .none_⟩]],
    [page [⟨1, 3, .assigned, 1, .none_⟩], yes 1], [page [⟨1, 3, .assigned, 1, .none_⟩], yes 1, yes 1],
    [page [⟨1, 3, .assigned, 1, .none_⟩], yes 1, .answer ⟨1, 2, 3, false⟩],
    [page [⟨1, 3, .assigned, 1, .none_⟩], yes 1, page [], yes 2, page [⟨1, 3, .assigned, 1, .none_⟩], yes 2],
    [page [⟨1, 3, .assigned, 1, .none_⟩], yes 1, page [⟨1, 5, .assigned, 1, .none_⟩], yes 2, .answer ⟨1, 2, 5, false⟩,
        .answer ⟨1, 3, 5, true⟩],
    [page [⟨1, 4, .assigned, 1, .none_⟩], yes 1], [page [⟨1, 2, .assigned, 1, .none_⟩], yes 1],
    [page [⟨1, 3, .assigned, 1, .none_⟩, ⟨2, 3, .assigned, 1, .none_⟩], yes 1, .answer ⟨2, 1, 3, true⟩,
        .answer ⟨2, 2, 3, true⟩]] ++
    (State.all.map fun s => [page [⟨1, 3, s, 1, .none_⟩], yes 1])
  (lives.map fun orders => vector (Json.mkObj [("orders", Json.arr (orders.map Order.json).toArray)])
    (Json.mkObj [("answers", toJson (failures {} orders)), ("employee", match (life orders).employee with
        | none => .null | some e => toJson e), ("items", toJson ((life orders).items.map fun i => [i.mission,
            i.revision])),
      ("lines", toJson ((life orders).lines.map fun l => [l.mission, l.operation, l.revision]))])).toArray

def ageCases : Array Json := Id.run do
  let mut out := #[]
  for boot in ([1, 2] : List Nat) do
    for elapsed in ([999, 1000, 86400999, 86401000] : List Int) do
      for wall in ([4999, 5000, 86404999, 86405000] : List Int) do
        let now : Clock := ⟨boot, elapsed, wall⟩
        let a := age ⟨1, 1000, 5000⟩ now
        out := out.push (vector (Json.mkObj [("boot", boot), ("elapsed", toJson elapsed), ("wall", toJson wall)])
          (Json.mkObj [("age", match a with | none => .null | some a => toJson a),
              ("stale", stale ⟨1, 1000, 5000⟩ now)]))
  return out

def Said.code : Said → String
  | nothing => "NONE" | saved => "SAVED" | accepted => "ACCEPTED" | declineRecorded => "DECLINE_RECORDED"
  | refused => "REFUSED" | changed => "NOT_CONFIRMED_CHANGED" | removed => "NOT_CONFIRMED_REMOVED"

def Action.code : Action → String
  | accept => "ACCEPT" | decline => "DECLINE" | startTrip => "START_TRIP" | openTrip => "OPEN_TRIP"

def Blocked.code : Blocked → String | alreadyStarted => "ALREADY_STARTED" | notConfirmed => "NOT_CONFIRMED"

def Target.json : Target → Json
  | search n => toJson n | notOwn => "NOT_OWN" | noMission => "NO_MISSION" | notInCopy => "MISSION_NOT_IN_COPY"
  | noPlan => "NO_PLAN" | unitDestination => "UNIT_DESTINATION"

def Receipt.json : Receipt → Json
  | accepted r => toJson r | review => "ACCEPTED_FOR_REVIEW" | rejected => "REJECTED"

/-- One mission of the screen: its copy, the last answer with its receipt, and whether a trip runs it. -/
def viewCases : Array Json := Id.run do
  let mut out := #[]
  let mut all : List (Option Item × Option Line × Option Receipt × Bool) := []
  let line (revision : Nat) (accept : Bool) : Line := ⟨1, 1, revision, accept⟩
  for s in State.all do
    for trip in [false, true] do
      all := all ++ [(some ⟨1, 3, s, 1, .none_⟩, none, none, trip)]
      for accept in [true, false] do
        all := all ++ [(some ⟨1, 3, s, 1, .none_⟩, some (line 3 accept), none, trip),
          (some ⟨1, 3, s, 1, .none_⟩, some (line 3 accept), some (.accepted 4), trip)]
  for revision in ([2, 3, 4] : List Nat) do
    for accept in [true, false] do
      for receipt in [none, some (Receipt.accepted 3), some (.accepted 4), some (.accepted 5), some .review,
          some .rejected] do
        all := all ++ [(some ⟨1, 4, .assigned, 1, .none_⟩, some (line revision accept), receipt, false),
          (none, some (line revision accept), receipt, false)]
  for (item, line, receipt, trip) in all do
    let what := said item line receipt
    let hidden := item.isNone && (what = .accepted || what = .declineRecorded)
    let input := Json.mkObj [("item", match item with | none => .null | some i => i.json),
      ("line", match line with | none => .null | some l => l.json),
      ("receipt", match receipt with | none => .null | some r => r.json), ("trip", trip)]
    out := out.push (vector input (if hidden then .null else Json.mkObj [("said", what.code),
      ("state", match state item line receipt with | none => .null | some s => s.code),
      ("actions", toJson ((actions item line receipt trip).map Action.code)),
      ("blocked", match blocked item line receipt trip with | none => .null | some b => b.code)]))
  return out

def navigationCases : Array Json := Id.run do
  let mut out := #[]
  let trips : List (Nat × Option Nat) := [(1, some 1), (2, some 2), (3, none), (4, some 9)]
  let lists : List (List Item × List Nat) := [([], []), ([⟨1, 3, .accepted, 1, .text 7⟩], []),
    ([⟨1, 3, .accepted, 1, .text 7⟩, ⟨2, 3, .accepted, 1, .text 8⟩],
        []), ([⟨2, 3, .accepted, 1, .unit⟩, ⟨1, 3, .assigned, 1, .none_⟩], []),
    ([⟨2, 3, .declined, 1, .text 8⟩], [1])]
  for (items, gone) in lists do
    for n in ([1, 2, 3, 4, 5] : List Nat) do
      out := out.push (vector (Json.mkObj [("items", Json.arr (items.map Item.json).toArray), ("gone", toJson gone),
          ("trips", Json.arr (trips.map fun (t, m) => Json.mkObj [("trip", t), ("mission", match m with
            | none => .null | some m => toJson m)]).toArray), ("asked", n)])
        (Json.mkObj [("mission", (forMission items gone n).json), ("trip", (forTrip trips items n).json)]))
  return out

def BookFailure.code : BookFailure → String
  | duplicate => "DUPLICATE" | busyAsset => "ASSET_HAS_UNFINISHED_TRIP" | startedMission => "MISSION_ALREADY_STARTED"
  | unknown => "UNKNOWN_TRIP" | notOpen => "TRIP_NOT_OPEN" | notRunning => "NOT_RUNNING" | notPaused => "NOT_PAUSED"

def Command.code : Command → String | pause => "PAUSE" | resume => "RESUME" | cancel => "CANCEL"

def BookOrder.json : BookOrder → Json
  | .start t a m => Json.mkObj [("kind", "START"), ("trip", t), ("asset", a), ("mission", match m with
      | none => .null | some m => toJson m)]
  | .command t c => Json.mkObj [("kind", c.code), ("trip", t)]
  | .event t => Json.mkObj [("kind", "EVENT"), ("trip", t)]
  | .finish t => Json.mkObj [("kind", "FINISH"), ("trip", t)]
  | .refuse t => Json.mkObj [("kind", "REFUSE"), ("trip", t)]

def bookFailures (b : Book) : List BookOrder → List String
  | [] => []
  | o :: rest => (match b.apply o with | .ok _ => "" | .error f => f.code) :: bookFailures (b.step o) rest

def Phase.code : Phase → String
  | running => "IN_PROGRESS" | paused => "PAUSED" | finished => "FINISHED" | cancelled => "CANCELLED"
  | startRefused => "START_REFUSED"

def bookCases : Array Json := Id.run do
  let acts : List BookOrder := [.command 1 .pause, .command 1 .resume, .command 1 .cancel, .event 1, .finish 1,
      .refuse 1]
  let begin_ : BookOrder := .start 1 1 (some 5)
  let mut lives : List (List BookOrder) := [acts]
  for a in acts do
    for b in acts do
      lives := lives ++ [[begin_, a, b], [begin_, .command 1 .pause, a, b, .command 1 .resume]]
    lives := lives ++ [[begin_, a, .start 2 1 none], [begin_, a, .start 2 2 (some 5)],
        [begin_, .command 1 .pause, a, .start 2 1 none]]
  lives := lives ++ [[begin_, .start 1 2 none], [begin_, .start 2 2 none, .start 3 2 none, .finish 2, .start 3 2 none],
    [begin_, .refuse 1, .start 2 2 (some 5), .start 3 3 (some 5)], [.start 1 1 none, .start 2 2 none]]
  return (lives.map fun orders =>
    let b := orders.foldl Book.step []
    vector (Json.mkObj [("orders", Json.arr (orders.map BookOrder.json).toArray)])
      (Json.mkObj [("answers", toJson (bookFailures [] orders)),
          ("trips", Json.arr (b.map fun t => Json.mkObj [("trip", t.trip),
        ("state", t.phase.code), ("next", t.nextRevision), ("events", t.events)]).toArray)])).toArray

def vectors : List Vectors :=
  [⟨"emp5/mission-copy", ["B-BR-EMP-527", "B-BR-EMP-528"], copyCases⟩, ⟨"emp5/mission-age", ["B-BR-EMP-527"], ageCases⟩,
    ⟨"emp5/mission-view", ["B-BR-EMP-528", "B-BR-EMP-529", "B-BR-EMP-531"], viewCases⟩,
    ⟨"emp5/mission-navigation", ["B-BR-EMP-532", "B-BR-EMP-533"], navigationCases⟩,
    ⟨"emp5/mission-trips", ["B-BR-EMP-529", "B-BR-EMP-530"], bookCases⟩]

end Abastevo.Emp5Mission
