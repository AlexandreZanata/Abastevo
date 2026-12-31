import Abastevo.Kernel.Contract

/-! Abastevo Coins: when pending coins are paid, and suspensions (`docs/product/community/coins.md`). -/

namespace Abastevo.CoinsRelease

open Lean

/-! ### The release of a pending visit (B-BR-COIN-11, -12). Times are seconds. -/

inductive Review | none | waiting | approved | rejected | fraud | expired
  deriving DecidableEq, Repr

namespace Review
def all : List Review := [.none, .waiting, .approved, .rejected, .fraud, .expired]
def code : Review → String
  | none => "NONE" | waiting => "WAITING" | approved => "APPROVED" | rejected => "REJECTED" | fraud => "FRAUD"
  | expired => "EXPIRED"
end Review

inductive Flag | noStationPin | externalCamera | similarPhoto | unusualPrice | newMember | sample
  deriving DecidableEq, Repr

namespace Flag
def all : List Flag := [.noStationPin, .externalCamera, .similarPhoto, .unusualPrice, .newMember, .sample]
def code : Flag → String
  | noStationPin => "no-station-pin" | externalCamera => "external-camera" | similarPhoto => "similar-photo"
  | unusualPrice => "unusual-price" | newMember => "new-member" | sample => "sample"
/-- A doubt about the photo, the place or the price, and not only the choice of who is looked at. -/
def needsPerson : Flag → Bool
  | newMember | sample => false
  | _ => true
end Flag

structure Pending where
  review : Review
  flags : List Flag
  received : Int
  deadline : Int
  releaseAt : Int
  pricesLeft : Nat
  disputed : Bool
  confirmed : Bool
  suspended : Bool
  blocked : Bool
  deriving Repr

inductive Reason | none | priceRemoved | blocked | reviewExpired
  deriving DecidableEq, Repr

def Reason.code : Reason → String
  | none => "" | priceRemoved => "price-removed" | blocked => "blocked" | reviewExpired => "review-expired"

structure Step where
  credit : Bool
  close : Bool
  reason : Reason
  reviewEnded : Bool
  deriving DecidableEq, Repr

def hour : Int := 3600

/-- The photo expired and nobody decided. -/
def ended (f : Pending) (now : Int) : Bool := decide (f.review = .waiting) && decide (f.deadline ≤ now)
/-- The driver left less than 12 hours of the photo to the team. -/
def late (f : Pending) : Bool := decide (f.deadline - f.received < 12 * hour)
def doubtful (f : Pending) : Bool := f.flags.any Flag.needsPerson
def due (f : Pending) (now : Int) : Bool := f.confirmed || decide (f.releaseAt ≤ now)

/-- `domain.Release`. -/
def release (f : Pending) (now : Int) : Step :=
  if f.pricesLeft = 0 then ⟨false, true, .priceRemoved, ended f now⟩
  else if f.blocked = true then ⟨false, true, .blocked, ended f now⟩
  else if ended f now = true ∧ (late f = true ∨ doubtful f = true) then ⟨false, true, .reviewExpired, true⟩
  else
    ⟨due f now && !(decide (f.review = .waiting) && !ended f now) && !f.disputed && !f.suspended,
      false, .none, ended f now⟩

/-- Coins are paid only for a price that is still valid, to a driver that nobody blocked, disputed or suspended,
after two days or an independent confirmation. -/
@[rule "B-BR-COIN-12"]
theorem pay_needs_time_or_a_confirmation (f : Pending) (now : Int) (h : (release f now).credit = true) :
    0 < f.pricesLeft ∧ f.blocked = false ∧ f.disputed = false ∧ f.suspended = false ∧
    (f.confirmed = true ∨ f.releaseAt ≤ now) := by
  unfold release at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · rename_i a b _
        simp [due] at h b
        exact ⟨by omega, b, h.1.2, h.2, h.1.1.1⟩

/-- An early confirmation never jumps over a review that still waits. -/
@[rule "B-BR-COIN-12"]
theorem a_waiting_review_holds_the_coins (f : Pending) (now : Int) (w : f.review = .waiting) (t : now < f.deadline) :
    (release f now).credit = false := by
  have : ended f now = false := by simp [ended]; intro; omega
  unfold release; repeat' split
  all_goals simp_all

/-- Without a decision, a doubtful photo, place or price is never paid, however long it waits. -/
@[rule "B-BR-COIN-11"]
theorem a_doubt_is_never_paid_without_a_person (f : Pending) (now : Int) (w : f.review = .waiting)
    (d : doubtful f = true) : (release f now).credit = false := by
  by_cases t : now < f.deadline
  · exact a_waiting_review_holds_the_coins f now w t
  · have e : ended f now = true := by simp [ended, w]; omega
    unfold release; repeat' split
    all_goals simp_all

/-- Neither is the visit of a driver who sent the prices when the photo was about to expire. -/
@[rule "B-BR-COIN-11"]
theorem sending_late_never_escapes_the_review (f : Pending) (now : Int) (w : f.review = .waiting)
    (l : late f = true) : (release f now).credit = false := by
  by_cases t : now < f.deadline
  · exact a_waiting_review_holds_the_coins f now w t
  · have e : ended f now = true := by simp [ended, w]; omega
    unfold release; repeat' split
    all_goals simp_all

/-- A new member or a drawn visit loses nothing by the delay of the team: from the end of the photo on it is
treated as a visit that needed no review. -/
@[rule "B-BR-COIN-11"]
theorem the_delay_of_the_team_costs_the_driver_nothing (f : Pending) (now : Int) (w : f.review = .waiting)
    (e : f.deadline ≤ now) (d : doubtful f = false) (l : late f = false) :
    (release f now).credit = (release { f with review := .none } now).credit ∧
    (release f now).close = (release { f with review := .none } now).close ∧
    (release f now).reason = (release { f with review := .none } now).reason := by
  have e1 : ended f now = true := by simp [ended, w, e]
  have e2 : ended { f with review := .none } now = false := by simp [ended]
  unfold release
  simp only [e1, e2, d, l]
  split
  · simp
  · split <;> simp [due]

/-- A visit that nothing holds is paid in the first pass after two days. -/
@[rule "B-BR-COIN-12"]
theorem nothing_else_holds_the_coins (f : Pending) (now : Int) (p : 0 < f.pricesLeft) (b : f.blocked = false)
    (r : f.review ≠ .waiting) (d : f.disputed = false) (s : f.suspended = false) (t : f.releaseAt ≤ now) :
    (release f now).credit = true := by
  have e : ended f now = false := by simp [ended, r]
  have : f.pricesLeft ≠ 0 := by omega
  simp [release, this, b, e, r, d, s, due, t]

/-- A visit closes without coins for three reasons only: its price is gone, the driver is blocked, or the photo expired
without a decision that the visit needed. -/
@[rule "B-BR-COIN-12" "B-BR-COIN-11"]
theorem a_visit_closes_for_three_reasons (f : Pending) (now : Int) :
    (release f now).close = true ↔ f.pricesLeft = 0 ∨ f.blocked = true ∨
      (f.review = .waiting ∧ f.deadline ≤ now ∧ (late f = true ∨ doubtful f = true)) := by
  unfold release ended; repeat' split
  all_goals simp_all

/-- One pass never pays and closes the same visit. -/
@[rule "B-BR-COIN-12"]
theorem paid_or_closed_never_both (f : Pending) (now : Int) :
    ((release f now).credit && (release f now).close) = false := by
  unfold release; repeat' split
  all_goals simp

/-! ### The life of a visit (B-BR-COIN-13) -/

inductive Life | pending | credited | closed
  deriving DecidableEq, Repr

structure Visit where
  life : Life
  /-- What the settlement gave. -/
  coins : Nat
  /-- What reached the balance, over the whole life. -/
  paid : Nat

/-- What can happen to a visit: a pass of the worker, or a refusal (a mistake or fraud) of the team. -/
inductive Event
  | pass (facts : Pending) (now : Int)
  | refuse

def step (v : Visit) : Event → Visit
  | .pass f now =>
    if v.life ≠ .pending then v
    else if (release f now).close = true then { v with life := .closed, coins := 0 }
    else if (release f now).credit = true then { v with life := .credited, paid := v.paid + v.coins }
    else v
  | .refuse => if v.life ≠ .pending then v else { v with life := .closed, coins := 0 }

theorem done_stays (v : Visit) (h : v.life ≠ .pending) (es : List Event) : es.foldl step v = v := by
  induction es with
  | nil => rfl
  | cons e rest ih =>
    have : step v e = v := by cases e <;> simp [step, h]
    rw [List.foldl_cons, this, ih]

/-- After a refusal nothing that comes later pays or reopens the visit. -/
@[rule "B-BR-COIN-13"]
theorem a_refused_visit_never_reopens (v : Visit) (h : v.life = .pending) (es : List Event) :
    ((Event.refuse :: es).foldl step v).life = .closed ∧ ((Event.refuse :: es).foldl step v).paid = v.paid := by
  have s : step v .refuse = { v with life := .closed, coins := 0 } := by simp [step, h]
  rw [List.foldl_cons, s, done_stays _ (by simp)]
  exact ⟨rfl, rfl⟩

/-- Passes and decisions in any number and order pay a visit once at most, and never more than it was worth. -/
@[rule "B-BR-COIN-12" "B-BR-COIN-13"]
theorem a_visit_is_paid_once (es : List Event) (v : Visit) :
    (es.foldl step v).paid = v.paid ∨ (es.foldl step v).paid = v.paid + v.coins := by
  induction es generalizing v with
  | nil => exact Or.inl rfl
  | cons e rest ih =>
    rw [List.foldl_cons]
    by_cases p : v.life = .pending
    · cases e with
      | refuse =>
        have s : step v .refuse = { v with life := .closed, coins := 0 } := by simp [step, p]
        rw [s, done_stays _ (by simp)]; exact Or.inl rfl
      | pass f now =>
        by_cases c : (release f now).close = true
        · have s : step v (.pass f now) = { v with life := .closed, coins := 0 } := by simp [step, p, c]
          rw [s, done_stays _ (by simp)]; exact Or.inl rfl
        · by_cases k : (release f now).credit = true
          · have s : step v (.pass f now) = { v with life := .credited, paid := v.paid + v.coins } := by
              simp [step, p, c, k]
            rw [s, done_stays _ (by simp)]; exact Or.inr rfl
          · have s : step v (.pass f now) = v := by simp [step, p, c, k]
            rw [s]; exact ih v
    · have s : step v e = v := by cases e <;> simp [step, p]
      rw [s]; exact ih v

/-! ### Suspensions (B-BR-COIN-07, -13) -/

/-- From an instant until another, or without an end. -/
structure Period where
  start : Int
  stop : Option Int
  deriving DecidableEq, Repr

def openAt (stop : Option Int) (t : Int) : Bool :=
  match stop with
  | none => true
  | some e => decide (t < e)

/-- `Suspension.Covers`: made at `t` is made during the suspension. -/
def covers (s : Option Period) (t : Int) : Bool :=
  match s with
  | none => false
  | some p => decide (p.start ≤ t) && openAt p.stop t

/-- `Suspension.InForce`: it stops a command now, also when its start seems to be ahead. -/
def inForce (s : Option Period) (now : Int) : Bool :=
  match s with
  | none => false
  | some p => openAt p.stop now

/-- `Suspension.Replacing`. -/
def replacing (s : Period) (previous : Option Period) (now : Int) : Period :=
  match previous with
  | none => s
  | some q => if openAt q.stop now = true ∧ q.start < s.start then ⟨q.start, s.stop⟩ else s

/-- The first end is later than the second. -/
def endsLater (a b : Option Int) : Bool :=
  match a, b with
  | _, none => false
  | none, some _ => true
  | some x, some y => decide (y < x)

/-- `Suspension.Longest`. -/
def longest (s : Period) (other : Option Period) (now : Int) : Period :=
  match other with
  | none => s
  | some q => if openAt q.stop now = false then s else if endsLater q.stop s.stop = true then q
      else replacing s other now

/-- `Suspension.Lifted`. -/
def lifted (s : Option Period) (now : Int) : Option Period :=
  match s with
  | none => none
  | some p => if openAt p.stop now = false then s else if now ≤ p.start then none else some ⟨p.start, some now⟩

/-- Fraud during a suspension covers every moment from now on that either of the two covers. -/
@[rule "B-BR-COIN-13"]
theorem fraud_never_shortens_a_suspension (s : Period) (other : Option Period) (now t : Int) (new : s.start = now)
    (old : ∀ q, other = some q → q.start ≤ now) (h : now ≤ t)
    (c : covers other t = true ∨ covers (some s) t = true) : covers (some (longest s other now)) t = true := by
  cases other with
  | none =>
    rcases c with c | c
    · simp [covers] at c
    · exact c
  | some q =>
    have b := old q rfl
    obtain ⟨a, e⟩ := s; obtain ⟨x, y⟩ := q
    simp only at new b; subst new
    cases e <;> cases y <;>
      simp only [covers, longest, replacing, endsLater, openAt, Bool.and_eq_true, decide_eq_true_eq] at * <;>
      repeat' split
    all_goals simp_all
    all_goals omega

/-- The suspension that takes the place of another one in force still covers what was made since the first start. -/
@[rule "B-BR-COIN-13"]
theorem a_new_suspension_keeps_the_start (s : Period) (q : Period) (now t : Int) (new : s.start = now)
    (ends : openAt s.stop now = true) (held : inForce (some q) now = true) (h : t ≤ now)
    (c : covers (some q) t = true) :
    covers (some (replacing s (some q) now)) t = true ∧ covers (some (longest s (some q) now)) t = true := by
  obtain ⟨a, e⟩ := s; obtain ⟨x, y⟩ := q
  simp only at new; subst new
  cases e <;> cases y <;>
    simp only [covers, longest, replacing, endsLater, openAt, inForce, Bool.and_eq_true, decide_eq_true_eq] at * <;>
    constructor <;> repeat' split
  all_goals simp_all
  all_goals omega

theorem an_end_is_an_end (stop : Option Int) (a b : Int) (h : a ≤ b) (o : openAt stop b = true) :
    openAt stop a = true := by
  cases stop with
  | none => rfl
  | some e => simp only [openAt, decide_eq_true_eq] at *; omega

/-- Lifting ends the suspension at that moment and for good. -/
@[rule "B-BR-COIN-13"]
theorem lifting_ends_it_now (s : Option Period) (now t : Int) (h : now ≤ t) :
    inForce (lifted s now) t = false ∧ covers (lifted s now) t = false := by
  cases s with
  | none => simp [lifted, inForce, covers]
  | some p =>
    by_cases o : openAt p.stop now = false
    · have : openAt p.stop t = false := by
        cases k : openAt p.stop t with
        | false => rfl
        | true => rw [an_end_is_an_end p.stop now t h k] at o; contradiction
      simp [lifted, o, inForce, covers, this]
    · by_cases m : now ≤ p.start
      · simp [lifted, o, m, inForce, covers]
      · have l : lifted (some p) now = some ⟨p.start, some now⟩ := by
          simp only [lifted, ite_eq_right o, ite_eq_right m]
        have : ¬ t < now := by omega
        simp [l, inForce, covers, openAt, this]

/-- Lifting forgives nothing: what was made during the suspension stays covered. -/
@[rule "B-BR-COIN-07" "B-BR-COIN-13"]
theorem lifting_forgives_nothing (s : Option Period) (now t : Int) (h : t < now) (c : covers s t = true) :
    covers (lifted s now) t = true := by
  cases s with
  | none => simp [covers] at c
  | some p =>
    simp only [covers, Bool.and_eq_true, decide_eq_true_eq] at c
    by_cases o : openAt p.stop now = false
    · simp [lifted, o, covers, c.1, c.2]
    · have m : ¬ now ≤ p.start := by omega
      have l : lifted (some p) now = some ⟨p.start, some now⟩ := by
        simp only [lifted, ite_eq_right o, ite_eq_right m]
      simp [l, covers, openAt, c.1, h]

/-! ### Cases for the code -/

def Pending.json (f : Pending) (now : Int) : Json := Json.mkObj
  [("review", f.review.code), ("flags", toJson (f.flags.map Flag.code)), ("received", toJson f.received),
    ("deadline", toJson f.deadline), ("release_at", toJson f.releaseAt), ("prices", toJson f.pricesLeft),
    ("disputed", f.disputed), ("confirmed", f.confirmed), ("suspended", f.suspended), ("blocked", f.blocked),
    ("now", toJson now)]

def releaseCase (f : Pending) (now : Int) : Json :=
  let s := release f now
  vector (f.json now) (Json.mkObj [("credit", s.credit), ("close", s.close), ("reason", s.reason.code),
    ("review_ended", s.reviewEnded)])

def releaseCases : Array Json :=
  let base : Pending := ⟨.none, [], 0, 22 * hour, 48 * hour, 1, false, false, false, false⟩
  let bools := [false, true]
  let moments : List Int := [hour, 22 * hour - 1, 22 * hour, 48 * hour - 1, 48 * hour, 500 * hour]
  let reviews := Review.all.flatMap fun r => moments.flatMap fun t => bools.map fun c =>
    releaseCase { base with review := r, confirmed := c } t
  let flags := Flag.all.flatMap fun g => [22 * hour - 1, 22 * hour, 48 * hour].flatMap fun t => bools.map fun c =>
    releaseCase { base with review := .waiting, flags := [.newMember, g], confirmed := c } t
  let sent := [10 * hour - 1, 10 * hour, 10 * hour + 1].flatMap fun (s : Int) => [Review.none, .waiting, .approved].map
    fun r => releaseCase { base with review := r, received := s, flags := [.newMember], confirmed := true } (22 * hour)
  let holds := bools.flatMap fun a => bools.flatMap fun b => bools.flatMap fun c => bools.flatMap fun d =>
    [Review.none, .waiting].flatMap fun r => [(0 : Nat), 2].map fun n => releaseCase { base with
      review := r, pricesLeft := n, disputed := a, suspended := b, blocked := c, confirmed := d } (30 * hour)
  (reviews ++ flags ++ sent ++ holds).toArray

def Period.json (p : Period) : Json := toJson [some p.start, p.stop]
def held (s : Option Period) : Json := match s with | none => Json.null | some p => p.json

def periods : List (Option Period) :=
  [none, some ⟨50, none⟩, some ⟨50, some 99⟩, some ⟨50, some 100⟩, some ⟨50, some 101⟩, some ⟨50, some 120⟩,
    some ⟨50, some 130⟩, some ⟨100, none⟩, some ⟨100, some 120⟩, some ⟨105, none⟩, some ⟨105, some 130⟩]

def periodCases : Array Json :=
  (periods.flatMap fun s => [49, 50, 99, 100, 101, 119, 120, 121, 1000].map fun (t : Int) =>
    vector (Json.mkObj [("held", held s), ("at", toJson t)])
      (Json.mkObj [("covers", covers s t), ("in_force", inForce s t)])).toArray

def changeCases : Array Json :=
  (periods.flatMap fun s => [(⟨100, none⟩ : Period), ⟨100, some 101⟩, ⟨100, some 120⟩, ⟨100, some 125⟩].map fun n =>
    vector (Json.mkObj [("held", held s), ("new", n.json), ("now", toJson (100 : Int))])
      (Json.mkObj [("replacing", (replacing n s 100).json), ("longest", (longest n s 100).json),
        ("lifted", held (lifted s 100))])).toArray

def vectors : List Vectors :=
  [ ⟨"coins/visit-release", ["B-BR-COIN-11", "B-BR-COIN-12", "B-BR-COIN-13"], releaseCases⟩,
    ⟨"coins/suspension-period", ["B-BR-COIN-07", "B-BR-COIN-13"], periodCases⟩,
    ⟨"coins/suspension-change", ["B-BR-COIN-13"], changeCases⟩ ]

end Abastevo.CoinsRelease
