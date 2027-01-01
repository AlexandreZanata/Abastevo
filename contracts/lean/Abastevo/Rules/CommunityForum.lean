import Abastevo.Rules.Forum
import Abastevo.Rules.CommunitySafety

/-! Forum: reading, text, regions, reactions, reply order, bulletins and the agenda
(`docs/product/forum/contract.md`). -/

namespace Abastevo.CommunityForum

open Lean
open Abastevo.Forum (State canTransition Entry Agenda)
open Abastevo.CommunitySafety (trim text many code)

/-! ### Reading (B-BR-FOR-04, B-BR-FOR-08) -/

/-- A post: its publication state and whether an operator hid it. -/
structure Post where
  state : State
  visible : Bool
  deriving DecidableEq

/-- `domain.IsPubliclyVisible`, the condition of every public projection. -/
def isPublic (p : Post) : Bool := p.state == .published && p.visible

inductive Move
  | to (state : State)
  | hide
  | restore
  deriving DecidableEq

/-- A refused move changes nothing. -/
def move (p : Post) : Move → Post
  | .to s => if canTransition p.state s then { p with state := s } else p
  | .hide => { p with visible := false }
  | .restore => { p with visible := true }

def moves (p : Post) (list : List Move) : Post := list.foldl move p

/-- Without a publication nobody reads a draft, whatever else happens to it. -/
@[rule "B-BR-FOR-04"]
theorem never_public_without_a_publication (list : List Move) (p : Post) (draft : p.state ≠ .published)
    (none_ : Move.to .published ∉ list) : isPublic (moves p list) = false := by
  induction list generalizing p with
  | nil => simp [moves, isPublic, draft]
  | cons m rest ih =>
    have later : Move.to .published ∉ rest := fun h => none_ (List.mem_cons_of_mem _ h)
    refine ih (move p m) ?_ later
    cases m with
    | to s =>
      have other : s ≠ .published := fun h => none_ (h ▸ List.mem_cons_self ..)
      simp only [move]; split
      · exact other
      · exact draft
    | hide => exact draft
    | restore => exact draft

/-- What was removed stays away from every reader: a restore does not undo a removal. -/
@[rule "B-BR-FOR-04" "B-BR-FOR-08"]
theorem removed_post_is_never_public_again (list : List Move) (p : Post) (gone : p.state = .removed) :
    isPublic (moves p list) = false := by
  induction list generalizing p with
  | nil => simp [moves, isPublic, gone]
  | cons m rest ih =>
    refine ih (move p m) ?_
    cases m with
    | to s => simp [move, gone, Forum.removed_is_final]
    | hide => exact gone
    | restore => exact gone

/-! ### Text (B-BR-FOR-06)

No theorem carries the rule: how the phone draws a text is outside this model, see its row. -/

/-- `domain.ValidateTopicTitle`, `ValidateTopicBody` and `ValidateCommentBody`. -/
def plain (limit : Nat) (raw : List Char) : Option (List Char) :=
  if code 0 ∈ raw then none
  else if 1 ≤ (trim raw).length ∧ (trim raw).length ≤ limit then some (trim raw) else none

def limitOf : String → Nat | "title" => 120 | "body" => 4000 | _ => 280

/-- An accepted text is the text of the person without the outer spaces: nothing is cut or rewritten. -/
theorem accepted_text_is_whole_and_bounded (limit : Nat) (raw kept : List Char) (h : plain limit raw = some kept) :
    kept = trim raw ∧ kept ≠ [] ∧ kept.length ≤ limit ∧ code 0 ∉ raw := by
  unfold plain at h
  split at h
  · simp at h
  · next clean =>
    split at h
    · next size => cases h; exact ⟨rfl, fun e => by simp [e] at size, size.2, clean⟩
    · simp at h

/-- A text of spaces and line breaks is a missing text. -/
theorem blank_text_is_refused (limit : Nat) (raw : List Char) (h : trim raw = []) : plain limit raw = none := by
  simp [plain, h]

/-- The words of an editorial, a news item or a bulletin as they are kept. -/
structure Words where
  title : List Char
  introduction : List Char
  body : List Char
  deriving DecidableEq

/-- `AdminService.EditPost`: the outer spaces go, then `Post.Validate` reads the three texts. -/
def written (title introduction body : List Char) : Option Words :=
  if code 0 ∈ trim title ++ trim introduction ++ trim body then none
  else if trim title = [] ∨ 120 < (trim title).length then none
  else if 400 < (trim introduction).length ∨ 4000 < (trim body).length then none
  else some ⟨trim title, trim introduction, trim body⟩

/-- `Post.CheckText`, asked before a post is scheduled or published and when a public one is edited. -/
def ready (kind : String) (w : Words) : Bool := kind != "EDITORIAL" || !w.body.isEmpty

/-- What is kept is what the author wrote, inside every bound. A missing introduction is allowed. -/
theorem kept_words_are_whole_and_bounded (title introduction body : List Char) (w : Words)
    (h : written title introduction body = some w) :
    w = ⟨trim title, trim introduction, trim body⟩ ∧ 1 ≤ w.title.length ∧ w.title.length ≤ 120 ∧
      w.introduction.length ≤ 400 ∧ w.body.length ≤ 4000 ∧ code 0 ∉ w.title ++ w.introduction ++ w.body := by
  unfold written at h
  split at h
  · simp at h
  · next clean =>
    split at h
    · simp at h
    · next title =>
      split at h
      · simp at h
      · next long =>
        cases h
        simp only [not_or, Nat.not_lt] at title long
        exact ⟨rfl, List.length_pos_iff.mpr title.1, title.2, long.1, long.2, clean⟩

/-- Readers never meet an editorial made of a title and spaces. The other kinds carry no text of ours. -/
theorem a_public_editorial_has_a_body (title introduction body : List Char) (w : Words)
    (h : written title introduction body = some w) :
    ready "EDITORIAL" w = true ↔ trim body ≠ [] := by
  obtain ⟨same, _⟩ := kept_words_are_whole_and_bounded _ _ _ _ h
  subst same
  simp [ready]

/-! ### Categories and regions (B-BR-FOR-07) -/

def categories : List String :=
  ["FUELS", "ELECTRIC", "TRAFFIC_RULES", "VEHICLES_TECH", "ROADS_MOBILITY", "DRIVER_ECONOMY", "ABASTEVO_DATA"]

/-- The states and the first two digits of their IBGE municipality codes. -/
def states : List (String × Nat) :=
  [("RO", 11), ("AC", 12), ("AM", 13), ("RR", 14), ("PA", 15), ("AP", 16), ("TO", 17), ("MA", 21), ("PI", 22),
   ("CE", 23), ("RN", 24), ("PB", 25), ("PE", 26), ("AL", 27), ("SE", 28), ("BA", 29), ("MG", 31), ("ES", 32),
   ("RJ", 33), ("SP", 35), ("PR", 41), ("SC", 42), ("RS", 43), ("MS", 50), ("MT", 51), ("GO", 52), ("DF", 53)]

/-- `domain.ValidateTopicRegion`. An empty state and no municipality is a topic without a region. -/
def region (uf : String) (municipality : Option Nat) : Bool :=
  let sevenDigits (c : Nat) : Bool := decide (1000000 ≤ c) && decide (c ≤ 9999999)
  if uf = "" then municipality.all sevenDigits
  else match states.find? (·.1 == uf) with
    | none => false
    | some state => municipality.all fun c => sevenDigits c && c / 100000 == state.2

/-- A municipality is accepted only with its own state. -/
@[rule "B-BR-FOR-07"]
theorem municipality_belongs_to_the_state (uf : String) (c : Nat) (named : uf ≠ "") (h : region uf (some c) = true) :
    (uf, c / 100000) ∈ states ∧ 1000000 ≤ c ∧ c ≤ 9999999 := by
  unfold region at h
  simp only [named, ite_false] at h
  split at h
  · simp at h
  · next state found =>
    have member := List.mem_of_find?_eq_some found
    have same := List.find?_some found
    simp only [Option.all_some, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq] at h same
    refine ⟨?_, h.1.1, h.1.2⟩
    rw [h.2, ← same]; exact member

theorem prefixes_differ : ∀ a ∈ states, ∀ b ∈ states, a.2 = b.2 → a = b := by decide

/-- No municipality passes with two states. -/
@[rule "B-BR-FOR-07"]
theorem municipality_has_one_state (a b : String) (c : Nat) (na : a ≠ "") (nb : b ≠ "")
    (ha : region a (some c) = true) (hb : region b (some c) = true) : a = b := by
  have := prefixes_differ _ (municipality_belongs_to_the_state a c na ha).1 _
    (municipality_belongs_to_the_state b c nb hb).1 rfl
  exact (Prod.mk.inj this).1

/-! ### Reactions (B-BR-FOR-17) -/

inductive Reaction | none_ | like | dislike
  deriving DecidableEq, Repr

namespace Reaction
def all : List Reaction := [.none_, .like, .dislike]
def code : Reaction → String | none_ => "NONE" | like => "LIKE" | dislike => "DISLIKE"
end Reaction

structure Counts where
  likes : Nat
  dislikes : Nat
  deriving DecidableEq

/-- `domain.ReactionCounts.Apply`: moves the reaction of one account. -/
def apply (c : Counts) (old new : Reaction) : Counts :=
  if old = new then c
  else
    let left : Counts := match old with
      | .like => { c with likes := c.likes - 1 }
      | .dislike => { c with dislikes := c.dislikes - 1 }
      | .none_ => c
    match new with
      | .like => { left with likes := left.likes + 1 }
      | .dislike => { left with dislikes := left.dislikes + 1 }
      | .none_ => left

/-- The reaction of each account and the public counts. -/
abbrev Votes := List Reaction × Counts

def vote (v : Votes) (account : Nat) (r : Reaction) : Votes :=
  match v.1[account]? with
  | none => v
  | some old => (v.1.set account r, apply v.2 old r)

def honest (v : Votes) : Prop := v.2.likes = v.1.count .like ∧ v.2.dislikes = v.1.count .dislike

theorem vote_stays_honest (v : Votes) (account : Nat) (r : Reaction) (h : honest v) : honest (vote v account r) := by
  obtain ⟨list, counts⟩ := v
  obtain ⟨likes, dislikes⟩ := h
  unfold vote
  split
  · exact ⟨likes, dislikes⟩
  · next old found =>
    obtain ⟨inside, value⟩ := List.getElem?_eq_some_iff.mp found
    have here : list[account] ∈ list := List.getElem_mem inside
    simp only at likes dislikes value here
    have l := List.count_set (l := list) (a := r) (b := Reaction.like) inside
    have d := List.count_set (l := list) (a := r) (b := Reaction.dislike) inside
    rw [value] at l d here
    have pl : old = .like → 1 ≤ list.count .like := fun e => List.count_pos_iff.mpr (e ▸ here)
    have pd : old = .dislike → 1 ≤ list.count .dislike := fun e => List.count_pos_iff.mpr (e ▸ here)
    simp only [honest]
    rw [l, d]
    cases old <;> cases r <;> simp_all [apply]

/-- After any votes the counts are the numbers of accounts that like and dislike: nobody counts twice. -/
@[rule "B-BR-FOR-17"]
theorem counts_are_the_accounts_that_reacted (accounts : Nat) (list : List (Nat × Reaction)) :
    honest (list.foldl (fun v one => vote v one.1 one.2) (List.replicate accounts .none_, ⟨0, 0⟩)) := by
  have : ∀ (list : List (Nat × Reaction)) (v : Votes), honest v →
      honest (list.foldl (fun v one => vote v one.1 one.2) v) := by
    intro list
    induction list with
    | nil => exact fun _ h => h
    | cons one rest ih => exact fun v h => ih _ (vote_stays_honest v one.1 one.2 h)
  exact this list _ (by simp [honest, List.count_replicate])

/-- Sending the same reaction again changes nothing. -/
@[rule "B-BR-FOR-17"]
theorem repeated_reaction_changes_nothing (c : Counts) (old new : Reaction) :
    apply (apply c old new) new new = apply c old new := by simp [apply]

/-- Clearing a reaction gives back the counts from before it. -/
@[rule "B-BR-FOR-17"]
theorem cleared_reaction_leaves_no_trace (c : Counts) (r : Reaction) :
    apply (apply c .none_ r) r .none_ = c := by cases r <;> simp [apply]

/-! ### Order of the replies (B-BR-FOR-18) -/

inductive Order | oldest | recent | liked | relevant
  deriving DecidableEq, Repr

namespace Order
def all : List Order := [.oldest, .recent, .liked, .relevant]
def code : Order → String | oldest => "oldest" | recent => "recent" | liked => "liked" | relevant => "relevant"
end Order

structure Reply where
  likes : Nat
  dislikes : Nat
  sequence : Nat
  deriving DecidableEq

/-- `domain.ReplySort.Score`. -/
def score (s : Order) (r : Reply) : Int := if s = .liked then r.likes else (r.likes : Int) - r.dislikes

/-- Whether `a` comes before `b` in a conversation, as the queries order it. -/
def ahead (s : Order) (a b : Reply) : Bool := match s with
  | .oldest => decide (a.sequence < b.sequence)
  | .recent => decide (b.sequence < a.sequence)
  | _ => decide (score s b < score s a) || (score s a == score s b && decide (b.sequence < a.sequence))

theorem ahead_one_way (s : Order) (a b : Reply) (h : ahead s a b = true) : ahead s b a = false := by
  cases s <;> simp [ahead] at * <;> omega

/-- The next page starts exactly after the last reply of this one: no reply is lost or shown twice. -/
@[rule "B-BR-FOR-18"]
theorem next_page_starts_after_the_last_reply (s : Order) (read rest : List Reply) (last : Reply)
    (sorted : (read ++ last :: rest).Pairwise fun a b => ahead s a b = true) :
    (read ++ last :: rest).filter (ahead s last) = rest := by
  obtain ⟨_, tail, cross⟩ := List.pairwise_append.mp sorted
  obtain ⟨later, _⟩ := List.pairwise_cons.mp tail
  have self : ahead s last last = false := by cases s <;> simp [ahead]
  rw [List.filter_append, List.filter_cons]
  simp only [self, Bool.false_eq_true, ite_false]
  rw [List.filter_eq_nil_iff.mpr, List.filter_eq_self.mpr later, List.nil_append]
  intro a member
  simp [ahead_one_way s a last (cross a member last (List.mem_cons_self ..))]

/-- On a tie of the score the newest reply comes first. -/
@[rule "B-BR-FOR-18"]
theorem newest_breaks_the_tie (a b : Reply) (tie : score .relevant a = score .relevant b) :
    ahead .relevant a b = true ↔ b.sequence < a.sequence := by simp [ahead, tie]

/-- `domain.FormatReplyCursor`. -/
def cursor (s : Order) (r : Reply) : String := match s with
  | .oldest | .recent => toString r.sequence
  | _ => toString (score s r) ++ "." ++ toString r.sequence

/-! ### Bulletins (B-BR-FOR-15). Money is in thousandths of a real. -/

/-- `domain.roundHalfAway`: to the nearest, a half away from zero. -/
def rounded (num : Int) (den : Nat) : Int := num.sign * (((2 * num.natAbs + den) / (2 * den) : Nat) : Int)

/-- The shown number is never more than half a unit away from the exact one. -/
@[rule "B-BR-FOR-15"]
theorem shown_number_is_the_nearest (num : Int) (den : Nat) (h : 0 < den) :
    2 * (den * rounded num den - num).natAbs ≤ den := by
  have low := Nat.div_mul_le_self (2 * num.natAbs + den) (2 * den)
  have high := Nat.lt_div_mul_add (a := 2 * num.natAbs + den) (b := 2 * den) (by omega)
  have shape : (2 * num.natAbs + den) / (2 * den) * (2 * den) = 2 * (den * ((2 * num.natAbs + den) / (2 * den))) := by
    rw [Nat.mul_comm]; exact Nat.mul_assoc 2 den _
  rw [shape] at low high
  unfold rounded
  generalize (2 * num.natAbs + den) / (2 * den) = q at *
  have cast : ((den * q : Nat) : Int) = den * (q : Int) := Int.natCast_mul ..
  rcases Int.lt_trichotomy num 0 with neg | zero | pos
  · rw [Int.sign_eq_neg_one_of_neg neg, Int.neg_one_mul, Int.mul_neg, ← cast]; omega
  · subst zero; simp
  · rw [Int.sign_eq_one_of_pos pos, Int.one_mul, ← cast]; omega

/-- A fall is never shown as a rise, and equal means show no variation. -/
@[rule "B-BR-FOR-15"]
theorem variation_keeps_its_direction (num : Int) (den : Nat) :
    (0 < rounded num den → 0 < num) ∧ (rounded num den < 0 → num < 0) ∧ rounded 0 den = 0 := by
  refine ⟨?_, ?_, by simp [rounded]⟩ <;> unfold rounded <;>
    generalize (2 * num.natAbs + den) / (2 * den) = q <;> intro h <;>
    rcases Int.lt_trichotomy num 0 with neg | zero | pos
  · rw [Int.sign_eq_neg_one_of_neg neg, Int.neg_one_mul] at h; omega
  · subst zero; simp at h
  · exact pos
  · exact neg
  · subst zero; simp at h
  · rw [Int.sign_eq_one_of_pos pos, Int.one_mul] at h; omega

/-- One week: the sum of the prices and how many stations it has, one price for each. -/
structure Week where
  sum : Nat
  stations : Nat

def variation (now before : Week) : Int := (now.sum * before.stations : Nat) - (before.sum * now.stations : Nat)

structure Numbers where
  mean : Int
  previous : Int
  difference : Int
  /-- Tenths of a percent. -/
  percent : Int
  deriving DecidableEq

/-- The numbers of `domain.BuildBulletinDraft`; `none` when a week has no price or fewer than 30 stations. -/
def numbers (now before : Week) : Option Numbers :=
  if now.sum = 0 ∨ before.sum = 0 ∨ now.stations < 30 ∨ before.stations < 30 then none
  else some ⟨rounded now.sum now.stations, rounded before.sum before.stations,
    rounded (variation now before) (now.stations * before.stations),
    rounded (variation now before * 1000) (before.sum * now.stations)⟩

/-- A bulletin never divides by zero and never speaks for fewer than thirty stations. -/
@[rule "B-BR-FOR-15"]
theorem bulletin_has_a_real_sample (now before : Week) (n : Numbers) (h : numbers now before = some n) :
    30 ≤ now.stations ∧ 30 ≤ before.stations ∧ 0 < now.stations * before.stations ∧
      0 < before.sum * now.stations := by
  unfold numbers at h
  split at h
  · simp at h
  · next ok =>
    have a : 30 ≤ now.stations := by omega
    have b : 30 ≤ before.stations := by omega
    exact ⟨a, b, Nat.mul_pos (by omega) (by omega), Nat.mul_pos (by omega) (by omega)⟩

/-- The difference and the percentage point to the same side. -/
@[rule "B-BR-FOR-15"]
theorem difference_and_percentage_agree (now before : Week) (n : Numbers) (h : numbers now before = some n) :
    ¬ (0 < n.difference ∧ n.percent < 0) ∧ ¬ (n.difference < 0 ∧ 0 < n.percent) := by
  unfold numbers at h
  split at h
  · simp at h
  · cases h
    have a := variation_keeps_its_direction (variation now before) (now.stations * before.stations)
    have b := variation_keeps_its_direction (variation now before * 1000) (before.sum * now.stations)
    exact ⟨fun h => by have := a.1 h.1; have := b.2.1 h.2; omega,
      fun h => by have := a.2.1 h.1; have := b.1 h.2; omega⟩

/-! ### Who may wait for a date (B-BR-FOR-20) -/

def kinds : List String := ["EDITORIAL", "NEWS", "TOPIC", "BULLETIN"]

/-- `domain.Post.CanSchedule`. -/
def canWait (kind : String) (p : Post) : Bool := kind != "TOPIC" && p.visible && canTransition p.state .published

/-- Only an unpublished and visible editorial text gets a date, never the topic of a person. -/
@[rule "B-BR-FOR-20"]
theorem only_an_unpublished_editorial_text_waits (kind : String) (p : Post) (h : canWait kind p = true) :
    kind ≠ "TOPIC" ∧ p.visible = true ∧ isPublic p = false := by
  obtain ⟨state, visible⟩ := p
  simp only [canWait, Bool.and_eq_true, bne_iff_ne] at h
  refine ⟨h.1.1, h.1.2, ?_⟩
  cases state <;> simp_all [canTransition, isPublic]

/-! ### Cases for the code -/

def publicCases : Array Json :=
  (State.all.flatMap fun s => [true, false].map fun (v : Bool) =>
    vector (Json.mkObj [("state", s.code), ("visible", v)]) (isPublic ⟨s, v⟩)).toArray

def plainCases : Array Json :=
  let texts (limit : Nat) : List (List Char) :=
    [ [], [' ', '\n', '\t'], ['a'], "  two\n\nlines  ".toList,
      many (limit - 1) 'x', many limit 'x', many (limit + 1) 'x',
      ' ' :: many limit 'x' ++ ['\n'], many limit '⛽', many (limit + 1) '⛽', ['a', code 0, 'b'], [code 0],
      "<b>not markup</b>".toList ]
  (["title", "body", "comment"].flatMap fun (what : String) => (texts (limitOf what)).map fun raw =>
    vector (Json.mkObj [("what", what), ("raw", text raw)]) (match plain (limitOf what) raw with
      | some kept => Json.mkObj [("accepted", true), ("text", text kept)]
      | none => Json.mkObj [("accepted", false), ("text", "")])).toArray

def writtenCases : Array Json :=
  let one (kind : String) (title introduction body : List Char) : Json :=
    vector (Json.mkObj
      [("kind", kind), ("title", text title), ("introduction", text introduction), ("body", text body)])
      (match written title introduction body with
        | some w => Json.mkObj [("title", text w.title), ("introduction", text w.introduction), ("body", text w.body),
            ("ready", ready kind w)]
        | none => Json.null)
  let blank : List Char := [' ', '\n', '\t']
  let edge (limit : Nat) : List (List Char) :=
    [blank, many limit 'x', many (limit + 1) 'x', ' ' :: many limit '⛽' ++ ['\n'], many (limit + 1) '⛽', ['a', code 0]]
  (["EDITORIAL", "NEWS"].flatMap fun kind =>
    [one kind "Title".toList [] "one\n\ntwo".toList, one kind "Title".toList "<b>x</b>".toList [],
     one kind [] [] ['a']] ++
      (edge 120).map (one kind · ['b'] ['c']) ++ (edge 400).map (one kind ['a'] · ['c']) ++
      (edge 4000).map (one kind ['a'] ['b'] ·)).toArray

def categoryCases : Array Json :=
  ((categories ++ ["", "fuels", "NEWS", "OTHER"]).map fun (c : String) =>
    vector (Json.mkObj [("category", c)]) (categories.contains c)).toArray

def regionCases : Array Json :=
  let one (uf : String) (c : Option Nat) : Json :=
    vector (Json.mkObj [("uf", uf),
      ("municipality", match c with | some c => (c : Json) | none => Json.null)]) (region uf c)
  ((states.flatMap fun s => [none, some (s.2 * 100000 - 1), some (s.2 * 100000), some (s.2 * 100000 + 99999),
      some (s.2 * 100000 + 100000)].map (one s.1)) ++
    (["", "XX", "sp", "BR"].flatMap fun uf =>
      [none, some 0, some 999999, some 1000000, some 3550308, some 9999999, some 10000000].map (one uf)) ++
    [one "SP" (some 3304557), one "RJ" (some 3304557), one "SP" (some 35)]).toArray

def reactionCases : Array Json :=
  ([(0, 0), (1, 0), (0, 1), (7, 3)].flatMap fun (c : Nat × Nat) =>
    Reaction.all.flatMap fun a => Reaction.all.map fun b =>
    let after := apply ⟨c.1, c.2⟩ a b
    vector (Json.mkObj [("likes", c.1), ("dislikes", c.2), ("from", a.code), ("to", b.code)])
      (Json.mkObj [("likes", after.likes), ("dislikes", after.dislikes)])).toArray

def cursorCases : Array Json :=
  let replies : List Reply := [⟨0, 0, 1⟩, ⟨3, 0, 2⟩, ⟨0, 3, 9⟩, ⟨5, 5, 10⟩, ⟨12, 40, 123456789⟩]
  (Order.all.flatMap fun s => replies.map fun r =>
    vector (Json.mkObj [("sort", s.code), ("likes", r.likes), ("dislikes", r.dislikes), ("sequence", r.sequence)])
      (Json.mkObj [("cursor", cursor s r), ("score", score s r), ("ranked", s == .liked || s == .relevant)])).toArray

def pad (width : Nat) (n : Nat) : String :=
  let digits := toString n
  text (many (width - digits.length) '0') ++ digits
def brl (n : Nat) : String := toString (n / 1000) ++ "," ++ pad 3 (n % 1000)
def signed (shown : Nat → String) (n : Int) : String :=
  (if 0 < n then "+" else if n < 0 then "-" else "") ++ shown n.natAbs

def excerpt (stations : Nat) (n : Numbers) : String :=
  s!"Média amostral de {stations} postos: R$ {brl n.mean.toNat}/L, contra R$ {brl n.previous.toNat}/L na semana " ++
    s!"anterior ({signed brl n.difference}/L, {signed (fun t => s!"{t / 10},{t % 10}") n.percent}%)."

def bulletinCases : Array Json :=
  let weeks : List (Week × Week) :=
    [ (⟨180000, 30⟩, ⟨180000, 30⟩), (⟨180015, 30⟩, ⟨180000, 30⟩), (⟨180014, 30⟩, ⟨180000, 30⟩),
      (⟨180000, 30⟩, ⟨180015, 30⟩), (⟨180000, 30⟩, ⟨180014, 30⟩), (⟨179000, 30⟩, ⟨181000, 30⟩),
      (⟨245559, 41⟩, ⟨239999, 40⟩), (⟨239999, 40⟩, ⟨245559, 41⟩), (⟨180000, 29⟩, ⟨180000, 30⟩),
      (⟨180000, 30⟩, ⟨180000, 29⟩), (⟨0, 30⟩, ⟨180000, 30⟩), (⟨180000, 30⟩, ⟨0, 30⟩), (⟨180000, 0⟩, ⟨180000, 30⟩),
      (⟨1, 30⟩, ⟨180000, 30⟩), (⟨180000, 30⟩, ⟨1, 30⟩), (⟨15, 30⟩, ⟨14, 30⟩), (⟨599999, 100⟩, ⟨599950, 100⟩),
      (⟨200100, 32⟩, ⟨200000, 32⟩), (⟨199900, 32⟩, ⟨200000, 32⟩) ]
  (weeks.map fun w => vector
    (Json.mkObj [("sum", w.1.sum), ("stations", w.1.stations), ("previous_sum", w.2.sum),
      ("previous_stations", w.2.stations)])
    (((numbers w.1 w.2).map (excerpt w.1.stations)).getD "")).toArray

def waitCases : Array Json :=
  (kinds.flatMap fun (k : String) => State.all.flatMap fun s => [true, false].map fun (v : Bool) =>
    vector (Json.mkObj [("kind", k), ("state", s.code), ("visible", v)]) (canWait k ⟨s, v⟩)).toArray

def agendaCode : Agenda → String | .waiting => "SCHEDULED" | .published => "PUBLISHED" | .failed => "FAILED"

/-- The agenda of `Forum.run`, replayed against the worker: one or more minutes for one post. -/
def agendaCases : Array Json :=
  let one (state : State) (revision : Nat) (source : String) (agenda : Agenda) (nows : List Nat) : Json :=
    let start : Entry := ⟨state, revision, 3, source == "ok", 1000, agenda, 0⟩
    let after := Forum.runs nows start
    vector (Json.mkObj [("state", state.code), ("revision", revision), ("approved", 3), ("source", source),
      ("date", 1000), ("agenda", agendaCode agenda), ("minutes", toJson nows)])
      (Json.mkObj [("state", after.post.code), ("revision", after.revision), ("agenda", agendaCode after.agenda),
        ("times", after.times)])
  ((State.all.flatMap fun s => [2, 3, 4].map fun r => one s r "ok" .waiting [1000, 1060]) ++
    (["ok", "pending", "disabled", "expired"].flatMap fun source =>
      [[], [999], [1000], [1001], [999, 1000, 1001, 1060], [90000, 90060]].map fun nows =>
        one .draft 3 source .waiting nows) ++
    [one .draft 3 "ok" .published [1000, 1060], one .draft 3 "ok" .failed [1000, 1060],
      one .pendingReview 3 "ok" .waiting [1000]]).toArray

def vectors : List Vectors :=
  [ ⟨"community/forum-public", ["B-BR-FOR-04", "B-BR-FOR-08"], publicCases⟩,
    ⟨"community/forum-text", ["B-BR-FOR-06"], plainCases⟩,
    ⟨"community/forum-written", ["B-BR-FOR-06"], writtenCases⟩,
    ⟨"community/forum-category", ["B-BR-FOR-07"], categoryCases⟩,
    ⟨"community/forum-region", ["B-BR-FOR-07"], regionCases⟩,
    ⟨"community/forum-reaction", ["B-BR-FOR-17"], reactionCases⟩,
    ⟨"community/forum-reply-cursor", ["B-BR-FOR-18"], cursorCases⟩,
    ⟨"community/forum-bulletin", ["B-BR-FOR-15"], bulletinCases⟩,
    ⟨"community/forum-can-wait", ["B-BR-FOR-20"], waitCases⟩,
    ⟨"community/forum-agenda", ["B-BR-FOR-20"], agendaCases⟩ ]

end Abastevo.CommunityForum
