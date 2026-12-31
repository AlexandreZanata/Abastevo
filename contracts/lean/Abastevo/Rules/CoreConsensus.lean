import Abastevo.Kernel.Contract

/-! The published community price (`docs/backend/domain-model.md`): who counts (B-BR-006), the same price for the
same facts (part of B-BR-007) and nothing expired (B-BR-008). Times are minutes. -/

namespace Abastevo.CoreConsensus

open Lean

inductive Tier | new | established | blocked
  deriving DecidableEq, Repr

def Tier.code : Tier → String
  | new => "NEW" | established => "ESTABLISHED" | blocked => "BLOCKED"

/-- One input fact: a price that somebody saw, or the confirmation of one. -/
structure Vote where
  voter : Nat
  event : Nat
  author : Nat
  amount : Nat
  received : Nat
  anchor : Nat
  tier : Tier := .new
  confirmation : Bool := false
  /-- The validated photo, 0 for none. -/
  photo : Nat := 0
  deriving DecidableEq

def hour : Nat := 60
def window : Nat := 48 * hour

def stale (now : Nat) (v : Vote) : Bool := decide (window < now - v.received) || decide (window < now - v.anchor)
def ownConfirmation (v : Vote) : Bool := v.confirmation && decide (v.voter = v.author)

/-- `eligibleVotes`. -/
def eligible (now : Nat) (v : Vote) : Bool := decide (v.tier ≠ .blocked) && !stale now v && !ownConfirmation v

/-- `a` came after `b`: by the time, then by the identifier. -/
def newer (a b : Vote) : Bool :=
  decide (b.received < a.received) || (decide (a.received = b.received) && decide (b.event < a.event))

/-- `reducePerContributor`. -/
def latest (vs : List Vote) : List Vote := vs.filter fun v => vs.all fun u => !(decide (u.voter = v.voter) && newer u v)

def counted (now : Nat) (vs : List Vote) : List Vote := latest (vs.filter (eligible now))

def weight (now : Nat) (v : Vote) : Nat :=
  let age := now - v.received
  (if age ≤ 6 * hour then 4 else if age ≤ 24 * hour then 2 else 1) * (if v.tier = .established then 2 else 1)

structure Group where
  amount : Nat
  weight : Nat
  supporters : Nat
  confirmations : Nat
  anchors : Nat
  newest : Nat
  established : Nat
  photos : Nat
  freshPhotos : Nat
  deriving DecidableEq

def distinct (l : List Nat) : Nat := l.eraseDups.length

/-- `groupByAmount`, for one amount. -/
def group (now : Nat) (votes : List Vote) (amount : Nat) : Group :=
  let mine := votes.filter fun v => decide (v.amount = amount)
  let pictures := mine.filter fun v => !v.confirmation && decide (v.photo ≠ 0)
  { amount, weight := (mine.map (weight now)).sum, supporters := mine.length,
    confirmations := mine.countP (·.confirmation), anchors := mine.countP (!·.confirmation),
    newest := (mine.map (·.anchor)).foldl max 0, established := mine.countP fun v => decide (v.tier = .established),
    photos := distinct (pictures.map (·.photo)),
    freshPhotos := distinct ((pictures.filter fun v => decide (now - v.anchor ≤ 6 * hour)).map (·.photo)) }

/-- The order of the groups: weight, people, newest price, lower amount. -/
def before (g h : Group) : Bool :=
  if g.weight ≠ h.weight then decide (h.weight < g.weight)
  else if g.supporters ≠ h.supporters then decide (h.supporters < g.supporters)
  else if g.newest ≠ h.newest then decide (h.newest < g.newest)
  else decide (g.amount ≤ h.amount)

def ranked (now : Nat) (votes : List Vote) : List Group :=
  (((votes.map (·.amount)).eraseDups.map (group now votes)).filter fun g => decide (0 < g.anchors)).mergeSort before

structure Answer where
  verdict : String
  amount : Nat := 0
  confidence : String := ""
  freshness : String := "UNKNOWN"
  expires : Nat := 0
  supporters : Nat := 0
  confirmations : Nat := 0
  groups : Nat := 0
  /-- In the order of the alphabet. The code keeps the order of the input for the exclusions. -/
  reasons : List String := []
  deriving DecidableEq

def confidence (leader : Group) (runner : Option Group) : String :=
  if leader.supporters < 2 ∨ leader.photos < 1 then "LOW"
  else if leader.supporters < 3 ∨ leader.established < 2 ∨ leader.freshPhotos < 2 then "MEDIUM"
  else match runner with
    | some r => if r.weight * 100 < leader.weight * 25 then "HIGH" else "MEDIUM"
    | none => "HIGH"

def conflict (leader : Group) : Option Group → Bool
  | some r => decide (2 ≤ r.supporters) && decide (2 ≤ leader.supporters) &&
      decide (leader.weight * 60 ≤ r.weight * 100)
  | none => false

/-- `domain.Compute`, version `consensus-community-v2`. -/
def compute (now : Nat) (review : Bool) (vs : List Vote) : Answer :=
  let known : List String := ["blocked-voter-excluded", "confirmations-without-anchor", "open-moderation-case",
    "photo-gate", "runner-up-conflict", "self-confirmation-excluded", "stale-vote-excluded"]
  let excluded (more : List String) := known.filter fun r =>
      more.contains r || (match r with
        | "blocked-voter-excluded" => vs.any fun v => decide (v.tier = .blocked)
        | "stale-vote-excluded" => vs.any fun v => decide (v.tier ≠ .blocked) && stale now v
        | "self-confirmation-excluded" =>
          vs.any fun v => decide (v.tier ≠ .blocked) && !stale now v && ownConfirmation v
        | _ => false)
  let votes := counted now vs
  let seen := votes.filter fun v => !v.confirmation
  if votes.isEmpty then { verdict := "UNKNOWN", reasons := excluded [] }
  else if seen.isEmpty then { verdict := "UNKNOWN", reasons := excluded ["confirmations-without-anchor"] }
  else
    let groups := ranked now votes
    let newest := (seen.map (·.anchor)).foldl max 0
    let freshness := if now - newest ≤ 6 * hour then "FRESH" else if now - newest ≤ window then "AGING" else "STALE"
    match groups with
    | [] => { verdict := "UNKNOWN" }
    | leader :: rest =>
      if review then
        { verdict := "DISPUTED", freshness, expires := newest + window, groups := groups.length,
          reasons := excluded ["open-moderation-case"] }
      else if conflict leader rest.head? then
        { verdict := "DISPUTED", freshness, expires := newest + window, groups := groups.length,
          reasons := excluded ["runner-up-conflict"] }
      else
        let trust := confidence leader rest.head?
        { verdict := "PRICE", amount := leader.amount, confidence := trust, freshness, expires := newest + window,
          supporters := leader.supporters, confirmations := leader.confirmations, groups := groups.length,
          reasons := excluded (if trust = "LOW" then ["photo-gate"] else []) }

/-! ### The same facts in another order (B-BR-007) -/

theorem nodup_eraseDups (n : Nat) : ∀ l : List Nat, l.length ≤ n → l.eraseDups.Nodup := by
  induction n with
  | zero => intro l h; have : l = [] := List.eq_nil_of_length_eq_zero (by omega); subst this; simp
  | succ n ih =>
    intro l h
    cases l with
    | nil => simp
    | cons a t =>
      rw [List.eraseDups_cons, List.nodup_cons]
      have shorter : (t.filter fun b => !b == a).length ≤ t.length := List.length_filter_le _ _
      simp only [List.length_cons] at h
      exact ⟨by rw [List.mem_eraseDups]; simp, ih _ (by omega)⟩

theorem eraseDups_perm {l m : List Nat} (h : l.Perm m) : l.eraseDups.Perm m.eraseDups := by
  rw [List.perm_ext_iff_of_nodup (nodup_eraseDups _ l (Nat.le_refl _)) (nodup_eraseDups _ m (Nat.le_refl _))]
  intro a; rw [List.mem_eraseDups, List.mem_eraseDups]; exact h.mem_iff

theorem foldl_max_perm {l m : List Nat} (h : l.Perm m) : l.foldl max 0 = m.foldl max 0 :=
  h.foldl_eq' (fun x _ y _ z => by omega) 0

theorem group_perm (now amount : Nat) {l m : List Vote} (h : l.Perm m) : group now l amount = group now m amount := by
  have mine := h.filter fun v => decide (v.amount = amount)
  have pictures := mine.filter fun v => !v.confirmation && decide (v.photo ≠ 0)
  have recent := pictures.filter fun v => decide (now - v.anchor ≤ 6 * hour)
  simp only [group, distinct]
  rw [(mine.map (weight now)).sum_nat, mine.length_eq, mine.countP_eq (·.confirmation),
    mine.countP_eq (!·.confirmation), foldl_max_perm (mine.map (·.anchor)),
    mine.countP_eq fun v => decide (v.tier = .established),
    (eraseDups_perm (pictures.map (·.photo))).length_eq, (eraseDups_perm (recent.map (·.photo))).length_eq]

theorem before_total (g h : Group) : (before g h || before h g) = true := by
  unfold before; grind

theorem before_trans (g h k : Group) (a : before g h = true) (b : before h k = true) : before g k = true := by
  unfold before at *; grind

theorem before_same_amount (g h : Group) (a : before g h = true) (b : before h g = true) : g.amount = h.amount := by
  unfold before at *; grind

theorem ranked_perm (now : Nat) {l m : List Vote} (h : l.Perm m) : ranked now l = ranked now m := by
  have same : group now m = group now l := funext fun a => (group_perm now a h).symm
  have members : (((l.map (·.amount)).eraseDups.map (group now l)).filter fun g => decide (0 < g.anchors)).Perm
      (((m.map (·.amount)).eraseDups.map (group now m)).filter fun g => decide (0 < g.anchors)) := by
    rw [same]; exact ((eraseDups_perm (h.map (·.amount))).map _).filter _
  have own : ∀ votes : List Vote, ∀ g ∈ ranked now votes, g = group now votes g.amount := by
    intro votes g inside
    simp only [ranked, List.mem_mergeSort, List.mem_filter, List.mem_map] at inside
    obtain ⟨⟨a, _, rfl⟩, _⟩ := inside; rfl
  refine List.Perm.eq_of_pairwise (le := fun a b => before a b = true) ?_
    (List.pairwise_mergeSort before_trans before_total _) (List.pairwise_mergeSort before_trans before_total _)
    ((List.mergeSort_perm _ _).trans (members.trans (List.mergeSort_perm _ _).symm))
  intro a b ha hb ab ba
  rw [own l a ha, own m b hb, before_same_amount a b ab ba, same]

theorem latest_perm {l m : List Vote} (h : l.Perm m) : (latest l).Perm (latest m) := by
  unfold latest
  have same : (fun v : Vote => l.all fun u => !(decide (u.voter = v.voter) && newer u v)) =
      fun v => m.all fun u => !(decide (u.voter = v.voter) && newer u v) := funext fun v => h.all_eq
  rw [same]; exact h.filter _

/-- The order in which the facts are read never changes the price, its confidence or the set of its reasons. It carries
no rule: the code lists the reasons of the refused votes in the order in which it read them, against B-BR-007. -/
theorem another_order_gives_the_same_answer (now : Nat) (review : Bool) {vs ws : List Vote} (h : vs.Perm ws) :
    compute now review vs = compute now review ws := by
  have votes : (counted now vs).Perm (counted now ws) := latest_perm (h.filter _)
  have seen := votes.filter fun v => !v.confirmation
  unfold compute
  simp only [votes.isEmpty_eq, seen.isEmpty_eq, ranked_perm now votes, foldl_max_perm (seen.map (·.anchor)), h.any_eq]

/-! ### One vote for each person, never for oneself (B-BR-006) -/

theorem pairwise_filter_all {α : Type} {R : α → α → Prop} (p : α → Bool) {l : List α} (h : l.Pairwise R) :
    (l.filter p).Pairwise R := h.filter p

/-- However many times a person sends, one vote is counted: the voters of what counts are all different. -/
@[rule "B-BR-006"]
theorem a_person_counts_once (now : Nat) (vs : List Vote) (events : (vs.map (·.event)).Nodup) :
    ((counted now vs).map (·.voter)).Nodup := by
  have different : (vs.filter (eligible now)).Pairwise fun a b => a.event ≠ b.event := by
    apply List.Pairwise.filter
    simpa [List.Nodup, List.pairwise_map] using events
  unfold counted
  generalize vs.filter (eligible now) = l at different
  have last : ∀ v ∈ latest l, ∀ u ∈ l, ¬ (u.voter = v.voter ∧ newer u v = true) := by
    intro v hv u hu both
    simp only [latest, List.mem_filter, List.all_eq_true] at hv
    have := hv.2 u hu
    simp [both.1, both.2] at this
  have kept : (latest l).Pairwise fun a b => a.event ≠ b.event := by
    unfold latest; exact different.filter _
  rw [List.Nodup, List.pairwise_map]
  refine List.Pairwise.imp_of_mem ?_ kept
  intro a b ha hb event voter
  have a_in : a ∈ l := (List.mem_filter.mp ha).1
  have b_in : b ∈ l := (List.mem_filter.mp hb).1
  have one := last a ha b b_in
  have two := last b hb a a_in
  simp only [newer, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq] at one two
  omega

/-- Among the votes of one person there is one that no other of them came after. -/
theorem one_is_the_last (l : List Vote) : ∀ u ∈ l, ∃ v ∈ l, v.voter = u.voter ∧ ∀ w ∈ l, w.voter = u.voter →
    newer w v = false := by
  induction l with
  | nil => simp
  | cons a rest ih =>
    intro u inside
    by_cases more : ∃ x ∈ rest, x.voter = u.voter
    · obtain ⟨x, there, same⟩ := more
      obtain ⟨v, hv, voter, last⟩ := ih x there
      rw [same] at voter last
      by_cases better : a.voter = u.voter ∧ newer a v = true
      · refine ⟨a, by simp, better.1, ?_⟩
        intro w hw own
        rcases List.mem_cons.1 hw with rfl | hw
        · simp [newer]
        · have old := last w hw own
          have := better.2
          simp only [newer, Bool.or_eq_true, Bool.or_eq_false_iff, Bool.and_eq_true, Bool.and_eq_false_iff,
            decide_eq_true_eq, decide_eq_false_iff_not] at old this ⊢
          omega
      · refine ⟨v, by simp [hv], voter, ?_⟩
        intro w hw own
        rcases List.mem_cons.1 hw with rfl | hw
        · simpa [own] using better
        · exact last w hw own
    · have only : u = a := by
        rcases List.mem_cons.1 inside with same | there
        · exact same
        · exact absurd ⟨u, there, rfl⟩ more
      subst only
      refine ⟨u, by simp, rfl, ?_⟩
      intro w hw own
      rcases List.mem_cons.1 hw with rfl | hw
      · simp [newer]
      · exact absurd ⟨w, hw, own⟩ more

/-- Nobody is left out: each person with an eligible vote counts, and with the last one. -/
@[rule "B-BR-006"]
theorem everyone_counts_with_the_last_vote (now : Nat) (vs : List Vote) (u : Vote) (inside : u ∈ vs)
    (good : eligible now u = true) : ∃ v ∈ counted now vs, v.voter = u.voter ∧ newer u v = false := by
  have here : u ∈ vs.filter (eligible now) := List.mem_filter.2 ⟨inside, good⟩
  obtain ⟨v, hv, voter, last⟩ := one_is_the_last _ u here
  refine ⟨v, ?_, voter, last u here rfl⟩
  simp only [counted, latest, List.mem_filter, List.all_eq_true] at hv ⊢
  refine ⟨hv, ?_⟩
  intro w hw
  by_cases own : w.voter = v.voter
  · have := last w (List.mem_filter.2 hw) (own.trans voter); simp [this]
  · simp [own]

/-- The people behind a published price are never more than the people who voted for that price. -/
@[rule "B-BR-006"]
theorem supporters_are_people (now : Nat) (review : Bool) (vs : List Vote) (events : (vs.map (·.event)).Nodup)
    (people : List Nat) (all : ∀ v ∈ vs, v.voter ∈ people) :
    (compute now review vs).supporters ≤ people.length := by
  have bound : ∀ a, (group now (counted now vs) a).supporters ≤ people.length := by
    intro a
    have once := a_person_counts_once now vs events
    have inside : ((counted now vs).filter fun v => decide (v.amount = a)).map (·.voter) |>.Nodup :=
      (List.filter_sublist.map _).nodup once
    have := inside.length_le_of_subset (l₂ := people) (by
      intro x hx
      simp only [List.mem_map, List.mem_filter, counted, latest] at hx
      obtain ⟨v, ⟨⟨⟨hv, _⟩, _⟩, _⟩, rfl⟩ := hx
      exact all v hv)
    simpa [group] using this
  have leader : ∀ g ∈ ranked now (counted now vs), g.supporters ≤ people.length := by
    intro g inside
    simp only [ranked, List.mem_mergeSort, List.mem_filter, List.mem_map] at inside
    obtain ⟨⟨a, _, rfl⟩, _⟩ := inside; exact bound a
  unfold compute
  simp only
  split; · simp
  split; · simp
  split
  · simp
  · rename_i g rest found
    split; · simp
    split; · simp
    exact leader g (by rw [found]; simp)

/-- The confirmation of one's own price is out before anything is counted. -/
@[rule "B-BR-006"]
theorem own_confirmation_adds_nothing (now : Nat) (vs : List Vote) (v : Vote) (own : ownConfirmation v = true) :
    counted now (v :: vs) = counted now vs := by
  have : eligible now v = false := by simp [eligible, own]
  simp [counted, this]

/-- An old or blocked vote is out too: an expired fact never supports a current price (B-BR-008). -/
@[rule "B-BR-008"]
theorem an_expired_vote_counts_for_nothing (now : Nat) (vs : List Vote) (v : Vote)
    (old : v.received + window < now ∨ v.anchor + window < now) : counted now (v :: vs) = counted now vs := by
  have : eligible now v = false := by
    have : stale now v = true := by simp only [stale, Bool.or_eq_true, decide_eq_true_eq]; omega
    simp [eligible, this]
  simp [counted, this]

theorem le_foldl_max (l : List Nat) : ∀ b, b ≤ l.foldl max b ∧ ∀ x ∈ l, x ≤ l.foldl max b := by
  induction l with
  | nil => intro b; simp
  | cons a t ih =>
    intro b
    have := ih (max b a)
    simp only [List.foldl_cons, List.mem_cons]
    refine ⟨by omega, ?_⟩
    rintro x (rfl | inside)
    · omega
    · exact this.2 x inside

/-- A price is published only while the newest observation behind it is inside the window. -/
@[rule "B-BR-008"]
theorem a_published_price_is_not_expired (now : Nat) (review : Bool) (vs : List Vote)
    (price : (compute now review vs).verdict = "PRICE") : now ≤ (compute now review vs).expires := by
  have fresh : ∀ v ∈ (counted now vs).filter fun v => !v.confirmation, now ≤ v.anchor + window := by
    intro v inside
    simp only [counted, latest, List.mem_filter, eligible, Bool.and_eq_true, stale, Bool.not_eq_true',
      Bool.or_eq_false_iff, decide_eq_false_iff_not] at inside
    omega
  unfold compute at price ⊢
  simp only at price ⊢
  split at price; · simp at price
  rename_i counts
  split at price; · simp at price
  rename_i anchored
  simp only [counts, anchored]
  cases found : (counted now vs).filter fun v => !v.confirmation with
  | nil => simp [found] at anchored
  | cons v rest =>
    have near := fresh v (by rw [found]; simp)
    have best := (le_foldl_max ((v :: rest).map (·.anchor)) 0).2 v.anchor (by simp)
    split at price
    · simp at price
    · split at price; · simp at price
      split at price; · simp at price
      rename_i calm agreed
      simp only [calm, agreed]
      simp only [Bool.false_eq_true, ite_false]
      omega

/-! ### Cases for the code -/

def now : Nat := 100000

/-- A field that is absent has its first value. -/
def Vote.json (v : Vote) : Json := Json.mkObj <|
  [ ("voter", toJson v.voter), ("event", toJson v.event), ("amount", toJson v.amount), ("received", toJson v.received),
    ("anchor", toJson v.anchor) ] ++
  (if v.tier = .new then [] else [("tier", Json.str v.tier.code)]) ++
  (if v.confirmation then [("confirms", toJson v.author)] else []) ++
  (if v.photo = 0 then [] else [("photo", toJson v.photo)])

def Answer.json (a : Answer) : Json := Json.mkObj
  [ ("verdict", a.verdict), ("amount", a.amount), ("confidence", a.confidence), ("freshness", a.freshness),
    ("expires", a.expires), ("supporters", a.supporters), ("confirmations", a.confirmations), ("groups", a.groups),
    ("reasons", toJson a.reasons) ]

def answered (review : Bool) (vs : List Vote) : Json :=
  vector (Json.mkObj [("now", now), ("review", review), ("votes", Json.arr (vs.map Vote.json).toArray)])
    (compute now review vs).json

/-- A person who saw `amount`, `age` minutes ago. The number of the person is also that of the event. -/
def saw (who amount age : Nat) (tier : Tier := .new) (photo : Nat := 0) : Vote :=
  { voter := who, event := who, author := who, amount, received := now - age, anchor := now - age, tier, photo }

/-- A person who confirms the price of `author`. -/
def agreed (who author amount age anchorAge : Nat) (tier : Tier := .new) : Vote :=
  { voter := who, event := who, author, amount, received := now - age, anchor := now - anchorAge, tier,
    confirmation := true }

def limits : List Nat := [0, 359, 360, 361, 1439, 1440, 1441, 2879, 2880, 2881]

def chosen : List (List Vote) :=
  [ [], [saw 1 5990 10], [agreed 2 1 5990 10 10], [agreed 1 1 5990 10 10],
    [saw 1 5990 10, { agreed 1 1 5990 5 10 with event := 9 }],
    [saw 1 5990 10 .blocked], [saw 1 5990 2881, agreed 1 1 5990 5 10, saw 3 5990 10 .blocked, saw 4 5890 10],
    [saw 3 5990 10 .blocked, agreed 1 1 5990 5 10, saw 1 5990 2881, saw 4 5890 10],
    -- A person changes the price: only the last one counts, and the time ties by the event.
    [saw 1 5990 20, { saw 1 5890 10 with event := 2 }],
    [{ saw 1 5990 10 with event := 5 }, { saw 1 5890 10 with event := 4 }],
    [{ saw 1 5890 10 with event := 4 }, { saw 1 5990 10 with event := 5 }, agreed 2 1 5890 5 10],
    -- Two prices and the share of the second one: 6 of 10, then 5 of 8, then less.
    [saw 1 5990 10, saw 2 5990 1000, saw 3 5890 1000, saw 4 5890 1000],
    [saw 1 5990 10 .established, saw 2 5990 1000, saw 3 5890 10, saw 4 5890 1000],
    [saw 1 5990 10 .established, saw 2 5990 1000 .established, saw 3 5890 10, saw 4 5890 1000 ],
    [saw 1 5990 10, saw 2 5990 1500, saw 3 5890 1000, saw 4 5890 1500],
    [saw 1 5990 10 .established, saw 2 5890 10], [saw 1 5990 10, saw 2 5890 10], [saw 1 5990 10, saw 2 5890 11],
    -- The ladder of the confidence.
    [saw 1 5990 10 .new 1, agreed 2 1 5990 5 10], [saw 1 5990 10 .new 0, agreed 2 1 5990 5 10],
    [saw 1 5990 10 .established 1, saw 2 5990 10 .established 2, saw 3 5990 10],
    [saw 1 5990 10 .established 1, saw 2 5990 10 .established 1, saw 3 5990 10],
    [saw 1 5990 10 .established 1, saw 2 5990 10 .new 2, saw 3 5990 10],
    [saw 1 5990 360 .established 1, saw 2 5990 10 .established 2, saw 3 5990 10],
    [saw 1 5990 361 .established 1, saw 2 5990 10 .established 2, saw 3 5990 10],
    [saw 1 5990 10 .established 1, saw 2 5990 10 .established 2, saw 3 5990 10, saw 4 5890 10],
    [saw 1 5990 10 .established 1, saw 2 5990 10 .established 2, saw 3 5990 1500, saw 4 5890 10],
    [saw 1 5990 1000 .established 1, saw 2 5990 10 .established 2, saw 3 5990 10, saw 4 5890 10],
    -- A second price with exactly a quarter of the weight, and with a little less.
    [saw 1 5990 10 .established 1, saw 2 5990 10 .new 2, agreed 3 1 5990 1500 10 .established,
      agreed 4 1 5990 1500 10, agreed 5 1 5990 1500 10, saw 6 5890 10],
    [saw 1 5990 10 .established 1, saw 2 5990 10 .new 2, agreed 3 1 5990 1500 10 .established,
      agreed 4 1 5990 1500 10, agreed 5 1 5990 1500 10, saw 6 5890 1000, saw 7 5890 1500],
    -- A confirmation without the price that it confirms makes no group.
    [saw 1 5990 10, agreed 2 9 5790 5 10, agreed 3 9 5790 5 10],
    [{ saw 1 5990 10 with received := now + 5, anchor := now + 5 }] ]

/-- Mixed facts from a fixed sequence of numbers. -/
def mixed (seed : Nat) : List Vote :=
  let roll (i j n : Nat) : Nat := ((seed * 7919 + i * 104729 + j * 1299709 + 17) * 48271 % 2147483647) / 977 % n
  (List.range (3 + seed % 5)).map fun i =>
    let who := 1 + roll i 1 5
    let author := 1 + roll i 2 5
    let confirmation := roll i 3 3 == 0
    { voter := who, event := i + 1, author := if confirmation then author else who, amount := 5790 + 100 * roll i 4 3,
      received := now - limits.getD (roll i 5 10) 0, anchor := now - limits.getD (roll i 6 10) 0,
      tier := [Tier.new, .new, .established, .established, .blocked].getD (roll i 7 5) .new, confirmation,
      photo := if confirmation then 0 else roll i 8 4 }

def consensusCases : Array Json :=
  ((chosen.flatMap fun vs => [answered false vs, answered true vs]) ++
    (limits.flatMap fun age => [answered false [saw 1 5990 age], answered false [saw 1 5990 age, saw 2 5890 1440],
      answered false [{ saw 1 5990 0 with anchor := now - age }]]) ++
    (List.range 160).map fun seed => answered (seed % 23 == 0) (mixed seed)).toArray

def vectors : List Vectors := [⟨"core/consensus", ["B-BR-006", "B-BR-007", "B-BR-008"], consensusCases⟩]

end Abastevo.CoreConsensus
