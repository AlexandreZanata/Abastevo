import Abastevo.Kernel.Contract

/-! What the phone decides about notices (`docs/product/notifications.md`), in Kotlin `:domain`. -/

namespace Abastevo.CommunityDevice

open Lean

/-! ### Lists: the best ones first, each one once -/

section Lists
variable {α κ : Type}

/-- Keeps the first item of each key. -/
def firsts [DecidableEq κ] (key : α → κ) : List κ → List α → List α
  | _, [] => []
  | seen, a :: rest => if key a ∈ seen then firsts key seen rest else a :: firsts key (key a :: seen) rest

theorem firsts_from [DecidableEq κ] (key : α → κ) (l : List α) (seen : List κ) :
    (firsts key seen l).Pairwise (key · ≠ key ·) ∧ ∀ a ∈ firsts key seen l, a ∈ l ∧ key a ∉ seen := by
  induction l generalizing seen with
  | nil => simp [firsts]
  | cons b rest ih =>
    by_cases known : key b ∈ seen
    · simp only [firsts, known, ite_true]
      exact ⟨(ih seen).1, fun a h => ⟨List.mem_cons_of_mem _ ((ih seen).2 a h).1, ((ih seen).2 a h).2⟩⟩
    · simp only [firsts, known, ite_false]
      have ⟨once, from_⟩ := ih (key b :: seen)
      refine ⟨List.pairwise_cons.mpr ⟨fun a h e => (from_ a h).2 (by simp [e]), once⟩, fun a h => ?_⟩
      rcases List.mem_cons.mp h with rfl | h
      · exact ⟨List.mem_cons_self .., known⟩
      · exact ⟨List.mem_cons_of_mem _ (from_ a h).1, fun s => (from_ a h).2 (List.mem_cons_of_mem _ s)⟩

theorem firsts_cover [DecidableEq κ] (key : α → κ) (l : List α) (seen : List κ) (a : α) (h : a ∈ l)
    (new : key a ∉ seen) : ∃ b ∈ firsts key seen l, key b = key a := by
  induction l generalizing seen with
  | nil => simp at h
  | cons b rest ih =>
    by_cases known : key b ∈ seen
    · simp only [firsts, known, ite_true]
      rcases List.mem_cons.mp h with rfl | h
      · exact absurd known new
      · exact ih seen h new
    · simp only [firsts, known, ite_false]
      by_cases same : key b = key a
      · exact ⟨b, List.mem_cons_self .., same⟩
      · rcases List.mem_cons.mp h with rfl | h
        · exact absurd rfl same
        · have ⟨c, m, e⟩ := ih (key b :: seen) h (by simp [new, Ne.symm same])
          exact ⟨c, List.mem_cons_of_mem _ m, e⟩

/-- What a bounded sorted list leaves out is never better than what it keeps, and it keeps as many as it may. -/
theorem take_keeps_the_best (R : α → α → Prop) (l : List α) (n : Nat) (sorted : l.Pairwise R) (a : α) (h : a ∈ l)
    (out : a ∉ l.take n) : (l.take n).length = n ∧ ∀ b ∈ l.take n, R b a := by
  rw [← List.take_append_drop n l] at sorted h
  have ⟨_, _, cross⟩ := List.pairwise_append.mp sorted
  have dropped : a ∈ l.drop n := (List.mem_append.mp h).resolve_left out
  refine ⟨?_, fun b m => cross b m a dropped⟩
  have := List.length_pos_of_mem dropped
  simp only [List.length_drop, List.length_take] at this ⊢; omega

end Lists

/-! ### The Notifications screen (B-BR-NOTIF-01, 04 and 05). Identifiers and moments are numbers. -/

structure Item where
  id : Nat
  account : Bool
  at_ : Nat
  read : Bool := false
  /-- When the weather alert of the item ends. -/
  ends : Option Nat := none
  deriving DecidableEq, Repr

def newest (a b : Item) : Bool := decide (b.at_ ≤ a.at_)
def newestThenId (a b : Item) : Bool := decide (b.at_ < a.at_ ∨ a.at_ = b.at_ ∧ a.id ≤ b.id)

theorem newest_sorted (l : List Item) : (l.mergeSort newest).Pairwise (fun a b => b.at_ ≤ a.at_) :=
  (List.pairwise_mergeSort (by simp only [newest, decide_eq_true_eq]; omega)
    (by simp only [newest, Bool.or_eq_true, decide_eq_true_eq]; omega) l).imp (by simp [newest])

/-- `NotificationFeedRule.merge`. -/
def merge (account phone : List Item) : List Item :=
  (firsts (fun i => (i.account, i.id)) [] (account ++ phone)).mergeSort newestThenId

/-- The screen is one list with the newest first, whatever the order in which each inbox came. -/
@[rule "B-BR-NOTIF-01"]
theorem screen_is_newest_first (account phone : List Item) :
    (merge account phone).Pairwise (fun a b => b.at_ ≤ a.at_) :=
  (List.pairwise_mergeSort (by simp only [newestThenId, decide_eq_true_eq]; omega)
    (by simp only [newestThenId, Bool.or_eq_true, decide_eq_true_eq]; omega) _).imp
    (by simp only [newestThenId, decide_eq_true_eq]; omega)

/-- No notice shows twice, none is invented, and none of either inbox is lost. -/
@[rule "B-BR-NOTIF-01"]
theorem screen_shows_each_notice_once (account phone : List Item) :
    (merge account phone).Pairwise (fun a b => (a.account, a.id) ≠ (b.account, b.id)) ∧
    (∀ i ∈ merge account phone, i ∈ account ++ phone) ∧
    ∀ i ∈ account ++ phone, ∃ s ∈ merge account phone, (s.account, s.id) = (i.account, i.id) := by
  have ⟨once, from_⟩ := firsts_from (fun i : Item => (i.account, i.id)) (account ++ phone) []
  refine ⟨((List.mergeSort_perm _ _).pairwise_iff (fun h => Ne.symm h)).mpr once, fun i h => ?_, fun i h => ?_⟩
  · exact (from_ i (List.mem_mergeSort.mp h)).1
  · have ⟨s, m, e⟩ := firsts_cover (fun i : Item => (i.account, i.id)) (account ++ phone) [] i h (by simp)
    exact ⟨s, List.mem_mergeSort.mpr m, e⟩

def isNew (shown : List Nat) (i : Item) : Bool := i.account && !i.read && !shown.contains i.id

/-- `NotificationFeedRule.toPost`: what rings now and how many more the summary counts. -/
def toPost (items : List Item) (shown : List Nat) : List Item × Nat :=
  let new := (items.filter (isNew shown)).mergeSort newest
  (new.take 3, new.length - 3)

/-- A run rings at most three times, and the summary counts exactly the others: no unread notice is hidden. -/
@[rule "B-BR-NOTIF-04"]
theorem run_rings_three_times_and_counts_the_rest (items : List Item) (shown : List Nat) :
    (toPost items shown).1.length ≤ 3 ∧
    (toPost items shown).1.length + (toPost items shown).2 = (items.filter (isNew shown)).length := by
  simp only [toPost, List.length_take, List.length_mergeSort]; omega

/-- Only an unread notice of the account rings, and none that the phone remembers: a later run with the
notices of this one remembered never rings for them again. -/
@[rule "B-BR-NOTIF-04"]
theorem same_notice_never_rings_twice (items later : List Item) (shown : List Nat) (i : Item)
    (h : i ∈ (toPost items shown).1) :
    i.account = true ∧ i.read = false ∧ i.id ∉ shown ∧
    ∀ again ∈ (toPost later (shown ++ (toPost items shown).1.map (·.id))).1, again.id ≠ i.id := by
  have rung : ∀ (items : List Item) (shown : List Nat), ∀ i ∈ (toPost items shown).1,
      i.account = true ∧ i.read = false ∧ i.id ∉ shown := by
    intro items shown i h
    have := (List.mem_filter.mp (List.mem_mergeSort.mp (List.mem_of_mem_take h))).2
    simpa [isNew, and_assoc] using this
  have ⟨a, b, c⟩ := rung items shown i h
  refine ⟨a, b, c, fun again m e => ?_⟩
  exact (rung later _ again m).2.2 (List.mem_append_right _ (List.mem_map.mpr ⟨i, h, e.symm⟩))

/-- `LOCAL_MAX_AGE_MILLIS` in days. -/
def keptDays := 30

def isOver (now : Nat) (i : Item) : Bool := i.ends.any fun ends => decide (ends ≤ now)

/-- `NotificationFeedRule.boundLocal`, with time in days. -/
def bound (items : List Item) (now : Nat) : List Item :=
  ((items.filter fun i => decide (i.at_ ≤ now ∧ now ≤ i.at_ + keptDays) && !isOver now i).mergeSort newest).take 100

/-- The inbox of the phone never grows past a hundred notices or thirty days, nor keeps an ended weather alert. -/
@[rule "B-BR-NOTIF-05"]
theorem phone_inbox_is_bounded (items : List Item) (now : Nat) : (bound items now).length ≤ 100 ∧
    ∀ i ∈ bound items now, now ≤ i.at_ + 30 ∧ ∀ ends, i.ends = some ends → now < ends := by
  refine ⟨by simp only [bound, List.length_take]; omega, fun i h => ?_⟩
  have := (List.mem_filter.mp (List.mem_mergeSort.mp (List.mem_of_mem_take h))).2
  simp only [Bool.and_eq_true, Bool.not_eq_true'] at this
  refine ⟨(of_decide_eq_true this.1).2, fun ends e => ?_⟩
  simpa [isOver, e] using this.2

/-- A recent notice only leaves the inbox when a hundred others are at least as new. -/
@[rule "B-BR-NOTIF-05"]
theorem only_the_oldest_leave (items : List Item) (now : Nat) (i : Item) (h : i ∈ items) (weather : i.ends = none)
    (recent : i.at_ ≤ now ∧ now ≤ i.at_ + 30) (gone : i ∉ bound items now) :
    (bound items now).length = 100 ∧ ∀ k ∈ bound items now, i.at_ ≤ k.at_ := by
  refine take_keeps_the_best _ _ _ (newest_sorted _) i ?_ gone
  exact List.mem_mergeSort.mpr (List.mem_filter.mpr ⟨h, by simp [isOver, weather, keptDays, recent]⟩)

/-! ### Fuels that got cheaper in the city (B-BR-NOTIF-05). Fuels are numbers, prices are thousandths. -/

structure Drop where
  fuel : Nat
  now : Nat
  fall : Nat
  deriving DecidableEq

def largest (a b : Drop) : Bool := decide (b.fall < a.fall ∨ a.fall = b.fall ∧ a.fuel ≤ b.fuel)

/-- `NotificationFeedRule.cityAverageDrops`. -/
def drops (before now : List (Nat × Nat)) : List Drop :=
  (now.filterMap fun p => (before.lookup p.1).bind fun old =>
    if 1 ≤ p.2 ∧ p.2 < old then some ⟨p.1, p.2, old - p.2⟩ else none).mergeSort largest

/-- The alert names a fuel exactly when both weeks have its average and the new one is lower. -/
@[rule "B-BR-NOTIF-05"]
theorem alert_names_every_fuel_that_fell_and_no_other (before now : List (Nat × Nat)) (d : Drop) :
    d ∈ drops before now ↔
      (d.fuel, d.now) ∈ now ∧ 1 ≤ d.now ∧ 1 ≤ d.fall ∧ before.lookup d.fuel = some (d.now + d.fall) := by
  simp only [drops, List.mem_mergeSort, List.mem_filterMap, Prod.exists, Option.bind_eq_some_iff]
  constructor
  · rintro ⟨fuel, price, member, old, found, h⟩
    split at h
    · next fell =>
      simp only [Option.some.injEq] at h; subst h
      exact ⟨member, fell.1, by simp only; omega, by simp only [found]; congr 1; omega⟩
    · simp at h
  · rintro ⟨member, positive, fell, found⟩
    refine ⟨d.fuel, d.now, member, _, found, ?_⟩
    have : d.now < d.now + d.fall := by omega
    simp [positive, this]

/-- The largest drop comes first. -/
@[rule "B-BR-NOTIF-05"]
theorem largest_drop_comes_first (before now : List (Nat × Nat)) :
    (drops before now).Pairwise (fun a b => b.fall ≤ a.fall) :=
  (List.pairwise_mergeSort (by simp only [largest, decide_eq_true_eq]; omega)
    (by simp only [largest, Bool.or_eq_true, decide_eq_true_eq]; omega) _).imp
    (by simp only [largest, decide_eq_true_eq]; omega)

/-! ### When the app may ask for something (B-BR-NOTIF-06, B-BR-REVIEW-01). Dates are days. -/

structure Memory where
  days : Nat := 0
  last : Option Nat := none
  closed : Bool := false
  asked : Option Nat := none
  deriving DecidableEq

/-- `recordStationVisit`. -/
def visit (m : Memory) (today : Nat) : Memory :=
  if m.last.any (today ≤ ·) then m else { m with days := m.days + 1, last := some today }

/-- `offersAlert`. -/
def offers (m : Memory) : Bool := decide (1 ≤ m.days ∧ m.days ≤ 3) && !m.closed

/-- `mayRequestReview`. -/
def mayAsk (m : Memory) (today : Nat) : Bool := decide (2 ≤ m.days) && m.asked.all (fun d => decide (d + 120 ≤ today))

inductive Use | visit (today : Nat) | close
def Memory.use (m : Memory) : Use → Memory | .visit today => visit m today | .close => { m with closed := true }

theorem visit_grows (m : Memory) (today : Nat) :
    m.days ≤ (visit m today).days ∧ (visit m today).closed = m.closed ∧ (visit m today).asked = m.asked := by
  unfold visit; split <;> simp

/-- Nothing is offered before the first list with prices. After the offer was closed, or went unanswered on
three days of visits, no later use of the app brings it back. -/
@[rule "B-BR-NOTIF-06"]
theorem ended_offer_never_returns (later : List Use) (m : Memory) (ended : m.closed = true ∨ 3 < m.days) :
    offers {} = false ∧ offers (later.foldl Memory.use m) = false := by
  refine ⟨rfl, ?_⟩
  induction later generalizing m with
  | nil =>
    rcases ended with h | h
    · simp [offers, h]
    · have : ¬(1 ≤ m.days ∧ m.days ≤ 3) := by omega
      simp only [List.foldl_nil, offers, this, decide_false, Bool.false_and]
  | cons u rest ih =>
    refine ih _ ?_
    cases u with
    | close => exact Or.inl rfl
    | visit today =>
      have ⟨a, b, _⟩ := visit_grows m today
      rcases ended with h | h
      · exact Or.inl (b.trans h)
      · exact Or.inr (Nat.lt_of_lt_of_le h a)

/-- Several visits on one day are one day: the rating waits for the driver to come back on another. -/
@[rule "B-BR-REVIEW-01"]
theorem one_day_of_visits_never_asks_for_a_rating (today now visits : Nat) :
    mayAsk ((List.replicate visits today).foldl visit {}) now = false := by
  have stays : ∀ n, (List.replicate n today).foldl visit { days := 1, last := some today } =
      { days := 1, last := some today } := by
    intro n; induction n with
    | zero => rfl
    | succ n ih => simp [List.replicate_succ, visit, ih]
  cases visits with
  | zero => rfl
  | succ n => simp [List.replicate_succ, visit, stays, mayAsk]

/-- One return to Explorar: the day of the last request is remembered. -/
def ask (s : Memory × List Nat) (today : Nat) : Memory × List Nat :=
  if mayAsk s.1 today then ({ s.1 with asked := some today }, today :: s.2) else s

/-- Google is asked at most once every 120 days, also when the clock of the phone goes back. -/
@[rule "B-BR-REVIEW-01"]
theorem ratings_are_120_days_apart (days : List Nat) (m : Memory) :
    (days.foldl ask (m, [])).2.Pairwise (fun later earlier => earlier + 120 ≤ later) := by
  have key : ∀ (days : List Nat) (s : Memory × List Nat),
      (s.2.Pairwise (fun later earlier => earlier + 120 ≤ later) ∧
        ∀ d ∈ s.2, ∃ last, s.1.asked = some last ∧ d ≤ last) →
      (days.foldl ask s).2.Pairwise (fun later earlier => earlier + 120 ≤ later) := by
    intro days
    induction days with
    | nil => exact fun _ h => h.1
    | cons today rest ih =>
      intro s h
      refine ih _ ?_
      unfold ask; split
      · next may =>
        have wait : ∀ d ∈ s.2, d + 120 ≤ today := by
          intro d m
          have ⟨last, e, le⟩ := h.2 d m
          simp [mayAsk, e] at may; omega
        refine ⟨List.pairwise_cons.mpr ⟨wait, h.1⟩, fun d m => ⟨today, rfl, ?_⟩⟩
        rcases List.mem_cons.mp m with rfl | m
        · exact Nat.le_refl _
        · have := wait d m; omega
      · exact h
  exact key days (m, []) ⟨List.Pairwise.nil, by simp⟩

/-! ### A newer version (B-BR-UPDATE-01) -/

/-- `UpdateNoticeRule.isDue`. A clock moved back must not silence the notice. -/
def isDue (last : Option Nat) (today : Nat) : Bool := last.all fun d => decide (today < d ∨ d + 7 ≤ today)

def tell (s : Option Nat × List Nat) (today : Nat) : Option Nat × List Nat :=
  if isDue s.1 today then (some today, today :: s.2) else s

/-- However many versions leave and whatever the driver answers, seven days pass between two notices. -/
@[rule "B-BR-UPDATE-01"]
theorem update_notices_are_a_week_apart (days : List Nat) (clock : days.Pairwise (· ≤ ·)) :
    (days.foldl tell (none, [])).2.Pairwise (fun later earlier => earlier + 7 ≤ later) := by
  have key : ∀ (days : List Nat) (s : Option Nat × List Nat), days.Pairwise (· ≤ ·) →
      (s.2.Pairwise (fun later earlier => earlier + 7 ≤ later) ∧
        (∀ d ∈ s.2, ∃ last, s.1 = some last ∧ d ≤ last) ∧ ∀ last, s.1 = some last → ∀ d ∈ days, last ≤ d) →
      (days.foldl tell s).2.Pairwise (fun later earlier => earlier + 7 ≤ later) := by
    intro days
    induction days with
    | nil => exact fun _ _ h => h.1
    | cons today rest ih =>
      intro s order ⟨apart, known, past⟩
      have ⟨next, order⟩ := List.pairwise_cons.mp order
      refine ih _ order ?_
      unfold tell; split
      · next due =>
        have wait : ∀ d ∈ s.2, d + 7 ≤ today := by
          intro d m
          have ⟨last, e, le⟩ := known d m
          have := past last e today (List.mem_cons_self ..)
          simp [isDue, e] at due; omega
        refine ⟨List.pairwise_cons.mpr ⟨wait, apart⟩, fun d m => ⟨today, rfl, ?_⟩, fun last e d m => ?_⟩
        · rcases List.mem_cons.mp m with rfl | m
          · exact Nat.le_refl _
          · have := wait d m; omega
        · cases e; exact next d m
      · exact ⟨apart, known, fun last e d m => past last e d (List.mem_cons_of_mem _ m)⟩
  exact key days (none, []) clock ⟨List.Pairwise.nil, by simp, by simp⟩

def newestCode (a b : Nat) : Bool := decide (b ≤ a)

/-- `UpdateNoticeRule.notice`: the last number of the new version name and the versions of the highlights. -/
def update (installed patch available : Nat) (published : List Nat) : Option (Nat × List Nat) :=
  if available ≤ installed then none
  else some (patch + available - installed,
    ((published.filter fun c => decide (installed + 1 ≤ c ∧ c ≤ available)).mergeSort newestCode).take 3)

/-- The notice needs a newer version, and names at most three highlights that the driver does not have
and that the new version really has, the newest first. -/
@[rule "B-BR-UPDATE-01"]
theorem highlights_are_new_and_few (installed patch available : Nat) (published : List Nat) (name : Nat)
    (shown : List Nat) (h : update installed patch available published = some (name, shown)) :
    installed < available ∧ patch < name ∧ shown.length ≤ 3 ∧ shown.Pairwise (fun a b => b ≤ a) ∧
    (∀ c ∈ shown, c ∈ published ∧ installed < c ∧ c ≤ available) ∧
    ∀ c ∈ published, installed < c → c ≤ available → c ∉ shown → ∀ s ∈ shown, c ≤ s := by
  unfold update at h; split at h
  · simp at h
  · next newer =>
    simp only [Option.some.injEq, Prod.mk.injEq] at h
    obtain ⟨rfl, rfl⟩ := h
    have sorted : ∀ l : List Nat, (l.mergeSort newestCode).Pairwise (fun a b => b ≤ a) := fun l =>
      (List.pairwise_mergeSort (by simp only [newestCode, decide_eq_true_eq]; omega)
        (by simp only [newestCode, Bool.or_eq_true, decide_eq_true_eq]; omega) l).imp (by simp [newestCode])
    refine ⟨by omega, by omega, by simp only [List.length_take]; omega, (sorted _).sublist (List.take_sublist ..),
      ?_, ?_⟩
    · intro c m
      have ⟨p, r⟩ := List.mem_filter.mp (List.mem_mergeSort.mp (List.mem_of_mem_take m))
      simp only [decide_eq_true_eq] at r
      exact ⟨p, by omega, r.2⟩
    · intro c p low high out
      refine (take_keeps_the_best _ _ _ (sorted _) c ?_ out).2
      exact List.mem_mergeSort.mpr (List.mem_filter.mpr ⟨p, by simp; omega⟩)

/-! ### Cases for the code -/

def Item.json (i : Item) : Json := Json.mkObj
  [("id", i.id), ("account", i.account), ("at", i.at_), ("read", i.read), ("ends", toJson i.ends)]
def refs (items : List Item) : Json := toJson (items.map fun i => (if i.account then 100 else 0) + i.id)

def feeds : List (List Item × List Item) :=
  [([], []), ([⟨1, true, 30, false, none⟩, ⟨2, true, 10, false, none⟩], [⟨3, false, 20, false, none⟩]),
   ([⟨1, true, 5, true, none⟩, ⟨1, true, 9, false, none⟩], [⟨1, false, 5, false, none⟩]),
   ([⟨2, true, 5, false, none⟩, ⟨1, true, 5, false, none⟩], [⟨2, false, 5, false, none⟩, ⟨0, false, 5, false, none⟩]),
   ([], [⟨3, false, 1, false, none⟩, ⟨2, false, 2, false, none⟩, ⟨3, false, 3, false, none⟩]),
   ([⟨4, true, 7, false, none⟩, ⟨5, true, 8, true, none⟩, ⟨6, true, 9, false, none⟩, ⟨7, true, 6, false, none⟩,
     ⟨8, true, 5, false, none⟩, ⟨9, true, 9, false, none⟩], [⟨4, false, 10, false, none⟩])]

def mergeCases : Array Json := (feeds.map fun (a, p) =>
  vector (Json.mkObj [("account", Json.arr (a.map Item.json).toArray), ("phone", Json.arr (p.map Item.json).toArray)])
    (refs (merge a p))).toArray

def postCases : Array Json := (feeds.flatMap fun (a, p) => [[], [1], [4, 6], [4, 6, 9]].map fun (shown : List Nat) =>
  vector (Json.mkObj [("items", Json.arr ((a ++ p).map Item.json).toArray), ("shown", toJson shown)])
    (Json.mkObj [("post", refs (toPost (a ++ p) shown).1), ("more", (toPost (a ++ p) shown).2)])).toArray

def boundCases : Array Json :=
  let ages := [⟨1, false, 70, false, none⟩, ⟨2, false, 69, false, none⟩, ⟨3, false, 100, true, none⟩,
    ⟨4, false, 101, false, none⟩,
    ⟨5, false, 90, false, some 100⟩, ⟨6, false, 91, false, some 101⟩, ⟨7, false, 91, false, none⟩]
  let many (n : Nat) := (List.range n).map fun i => (⟨i + 1, false, 100 - i % 29, false, none⟩ : Item)
  ([ages, [], many 99, many 100, many 101, many 103 ++ ages].map fun (items : List Item) =>
    vector (Json.mkObj [("items", Json.arr (items.map Item.json).toArray), ("now", 100)])
      (refs (bound items 100))).toArray

def dropCases : Array Json :=
  let weeks : List (List (Nat × Nat)) := [[], [(0, 5000)], [(0, 4999)], [(0, 5000), (1, 6000), (2, 7000)],
    [(2, 6900), (1, 5900), (0, 5001)], [(1, 5800), (0, 0), (7, 9000)], [(7, 8000), (4, 1), (1, 6000)], [(4, 2), (0, 1)]]
  let pairs (week : List (Nat × Nat)) := Json.arr (week.map fun p => toJson [p.1, p.2]).toArray
  (weeks.flatMap fun before => weeks.map fun now =>
    vector (Json.mkObj [("before", pairs before), ("now", pairs now)])
      (Json.arr ((drops before now).map fun d => toJson [d.fuel, d.now, d.fall]).toArray)).toArray

def memories : List Memory :=
  [0, 1, 2, 3, 4].flatMap fun days => [none, some 499, some 500].flatMap fun last => [true, false].map fun closed =>
    { days, last, closed }

def visitCases : Array Json := (memories.flatMap fun m => [498, 499, 500, 501].map fun (today : Nat) =>
  let after := visit m today
  vector (Json.mkObj [("days", m.days), ("last", toJson m.last), ("closed", m.closed), ("today", today)])
    (Json.mkObj [("days", after.days), ("last", toJson after.last), ("offers", offers after)])).toArray

def ratingCases : Array Json := ([0, 1, 2, 3, 9].flatMap fun (days : Nat) =>
  [none, some 380, some 381, some 500, some 501].map fun (asked : Option Nat) =>
    vector (Json.mkObj [("days", days), ("asked", toJson asked), ("today", 500)]) (mayAsk { days, asked } 500)).toArray

def dueCases : Array Json := ([none, some 100, some 493, some 494, some 499, some 500, some 501, some 900].map
  fun (last : Option Nat) => vector (Json.mkObj [("last", toJson last), ("today", 500)]) (isDue last 500)).toArray

def updateCases : Array Json := ([88, 89, 90, 92, 99].flatMap fun (available : Nat) =>
  [[], [89], [90, 89, 91], [91, 93, 92, 90], [90, 99, 100, 95, 94, 90]].map fun (published : List Nat) =>
    vector (Json.mkObj [("installed", 89), ("patch", 85), ("available", available), ("published", toJson published)])
      (match update 89 85 available published with
        | none => Json.null
        | some (name, shown) => Json.mkObj [("patch", name), ("highlights", toJson shown)])).toArray

def vectors : List Vectors :=
  [ ⟨"community/device-feed", ["B-BR-NOTIF-01"], mergeCases⟩,
    ⟨"community/device-post", ["B-BR-NOTIF-04"], postCases⟩,
    ⟨"community/device-inbox", ["B-BR-NOTIF-05"], boundCases⟩,
    ⟨"community/device-drops", ["B-BR-NOTIF-05"], dropCases⟩,
    ⟨"community/device-visits", ["B-BR-NOTIF-06"], visitCases⟩,
    ⟨"community/device-rating", ["B-BR-REVIEW-01"], ratingCases⟩,
    ⟨"community/device-update-day", ["B-BR-UPDATE-01"], dueCases⟩,
    ⟨"community/device-update", ["B-BR-UPDATE-01"], updateCases⟩ ]

end Abastevo.CommunityDevice
