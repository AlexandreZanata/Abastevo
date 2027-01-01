import Abastevo.Kernel.Contract

/-! Forum: where a post comes from (`docs/product/forum/contract.md`). -/

namespace Abastevo.CommunityPublishing

open Lean

/-! ### The time of an item of a feed (B-BR-FOR-02) -/

/-- Clocks of publishers may be a little ahead of ours. -/
def skew : Int := 300

/-- `feed.Parse` for one item: its publication time, or nothing when the item cannot be trusted. -/
def itemTime (read : Int) (published : Option Int) : Option Int :=
  match published with
  | some t => if t ≤ read + skew then some t else none
  | none => none

/-- An item keeps the time of its publisher; an item without one, or from the future, does not enter. -/
@[rule "B-BR-FOR-02"]
theorem the_publication_time_comes_from_the_publisher (read kept : Int) (published : Option Int)
    (h : itemTime read published = some kept) : published = some kept ∧ kept ≤ read + 300 := by
  unfold itemTime at h
  split at h
  · split at h
    · next inside => cases h; exact ⟨rfl, inside⟩
    · simp at h
  · simp at h

/-- The hour of the collection never becomes the hour of the publication. -/
@[rule "B-BR-FOR-02"]
theorem when_we_read_it_never_dates_an_item (first second a b : Int) (published : Option Int)
    (one : itemTime first published = some a) (two : itemTime second published = some b) : a = b := by
  have x := (the_publication_time_comes_from_the_publisher _ _ _ one).1
  have y := (the_publication_time_comes_from_the_publisher _ _ _ two).1
  exact Option.some.inj (x.symm.trans y)

/-! ### One kind, one origin (B-BR-FOR-02) -/

structure Post where
  kind : String
  /-- A source was named. -/
  sourced : Bool
  /-- The rights of the source, when it was read: approved or not. -/
  approved : Option Bool
  dated : Bool
  author : Bool
  /-- A bulletin: its key, its group and the data that it used. -/
  origin : Bool
  removed : Bool
  deriving DecidableEq, Repr

/-- `Post.Validate`, the part about kind and origin: the first thing that is missing, if any. -/
def missing (p : Post) : Option String :=
  let source := p.sourced || p.approved.isSome
  match p.kind with
  | "EDITORIAL" => if source then none else some "source"
  | "NEWS" =>
    if !source then some "source" else if !p.dated then some "source date"
    else if p.approved = some false then some "rights" else none
  | "BULLETIN" => if !source then some "source" else if !p.removed && !p.origin then some "provenance" else none
  | "TOPIC" => if p.sourced then some "no source" else if !p.author && !p.removed then some "author" else none
  | _ => some "kind"

/-- A news post always has a source and the time at which that source published it. -/
@[rule "B-BR-FOR-02"]
theorem news_has_a_source_and_its_time (p : Post) (news : p.kind = "NEWS") (ok : missing p = none) :
    (p.sourced || p.approved.isSome) = true ∧ p.dated = true ∧ p.approved ≠ some false := by
  obtain ⟨kind, sourced, approved, dated, author, origin, removed⟩ := p
  cases news
  revert ok
  cases sourced <;> cases dated <;> rcases approved with _ | ⟨_ | _⟩ <;> simp [missing]

/-- The voice of a person and the voice of a source never mix: a post of either kind says whose it is. -/
@[rule "B-BR-FOR-02"]
theorem a_post_says_whose_it_is (p : Post) (ok : missing p = none) (live : p.removed = false) :
    (p.kind = "TOPIC" ∧ p.author = true ∧ p.sourced = false) ∨
      (p.kind ∈ ["EDITORIAL", "NEWS", "BULLETIN"] ∧ (p.sourced || p.approved.isSome) = true) := by
  obtain ⟨kind, sourced, approved, dated, author, origin, removed⟩ := p
  cases live
  unfold missing at ok
  simp only at ok ⊢
  split at ok <;> (repeat' split at ok) <;> cases sourced <;> rcases approved with _ | _ <;> simp_all

/-! ### The right to each part (B-BR-FOR-03)

No theorem carries the rule: its clauses about paraphrasing and about whose words an introduction is are
outside this model, see its row. -/

/-- What was decided about a source. -/
structure Rights where
  /-- `APPROVED`; a pending or a refused source is the same here. -/
  approved : Bool
  /-- Publication switched on for this source, apart from its collection. -/
  enabled : Bool
  /-- The review of the decision is over. -/
  expired : Bool
  title : Bool
  introduction : Bool
  deriving DecidableEq, Repr

/-- `checkSourceRights`, asked to schedule, to publish and at the date of a schedule. -/
def mayGoOut (kind : String) (r : Rights) (introduced : Bool) : Bool :=
  r.approved && r.enabled && !r.expired && (kind != "NEWS" || r.title && (!introduced || r.introduction))

/-- `checkPublishedEdit`: a public item is changed; only what the edit brings in is asked. -/
def mayChange (kind : String) (r : Rights) (newTitle newIntroduction : Bool) : Bool :=
  kind != "NEWS" || (!newTitle || r.title) && (!newIntroduction || r.introduction)

/-- Nothing goes out without a decision in force, and the words of a publisher need the right of each part. -/
theorem without_its_right_a_part_stays_in (kind : String) (r : Rights) (introduced : Bool)
    (out : mayGoOut kind r introduced = true) :
    r.approved = true ∧ r.enabled = true ∧ r.expired = false ∧
      (kind = "NEWS" → r.title = true ∧ (introduced = true → r.introduction = true)) := by
  simp only [mayGoOut, Bool.and_eq_true, Bool.not_eq_true', Bool.or_eq_true, bne_iff_ne] at out
  refine ⟨out.1.1.1, out.1.1.2, out.1.2, fun news => ?_⟩
  rcases out.2 with other | parts
  · exact absurd news other
  · exact ⟨parts.1, fun has => by simpa [has] using parts.2⟩

/-- Leaving the introduction out is always enough when only its right is missing. -/
theorem without_the_introduction_it_may_go_out (r : Rights)
    (ok : mayGoOut "NEWS" { r with introduction := true } true) :
    mayGoOut "NEWS" r false = true := by
  obtain ⟨approved, enabled, expired, title, introduction⟩ := r
  revert ok; cases approved <;> cases enabled <;> cases expired <;> cases title <;> simp [mayGoOut]

/-- An edit brings no part to the readers that could not have been published. -/
theorem an_edit_opens_no_other_way (r : Rights) (newTitle newIntroduction : Bool)
    (live : r.approved && r.enabled && !r.expired)
    (ok : mayChange "NEWS" r newTitle newIntroduction = true) (title : newTitle = true) :
    mayGoOut "NEWS" r newIntroduction = true := by
  obtain ⟨approved, enabled, expired, t, i⟩ := r
  subst title
  revert live ok
  cases approved <;> cases enabled <;> cases expired <;> cases t <;> cases i <;> cases newIntroduction <;>
    simp [mayGoOut, mayChange]

/-! ### Cases -/

def rightsCases : Array Json :=
  let both := [true, false]
  (["NEWS", "EDITORIAL"].flatMap fun (kind : String) => both.flatMap fun approved => both.flatMap fun enabled =>
    both.flatMap fun expired => both.flatMap fun title =>
    both.flatMap fun introduction => both.map fun (introduced : Bool) =>
      let r : Rights := ⟨approved, enabled, expired, title, introduction⟩
      vector (Json.mkObj [("kind", kind), ("approved", approved), ("enabled", enabled), ("expired", expired),
        ("title", title), ("introduction", introduction), ("introduced", introduced)])
        (mayGoOut kind r introduced)).toArray

def changeCases : Array Json :=
  let both := [true, false]
  (["NEWS", "EDITORIAL"].flatMap fun (kind : String) => both.flatMap fun (title : Bool) =>
    both.flatMap fun (introduction : Bool) => both.flatMap fun (newTitle : Bool) =>
    ["same", "new", "removed"].map fun (edit : String) =>
      vector (Json.mkObj [("kind", kind), ("title", title), ("introduction", introduction), ("new_title", newTitle),
        ("edit", edit)]) (mayChange kind ⟨true, true, false, title, introduction⟩ newTitle (edit == "new"))).toArray

def timeCases : Array Json :=
  let read : Int := 1767225600
  ((none :: ([-31536000, -3600, -1, 0, 1, 299, 300, 301, 3600] : List Int).map some).flatMap fun gap =>
    ["rss", "atom"].map fun (form : String) =>
      let published := gap.map (read + ·)
      let show_ (t : Option Int) : Json := match t with | some n => toJson n | none => Json.null
      vector (Json.mkObj [("read", read), ("published", show_ published), ("form", form)])
        (show_ (itemTime read published))).toArray

def originCases : Array Json :=
  let both := [true, false]
  (["EDITORIAL", "NEWS", "BULLETIN", "TOPIC", "", "POLL"].flatMap fun kind => both.flatMap fun sourced =>
    [none, some true, some false].flatMap fun approved => both.flatMap fun dated => both.flatMap fun author =>
    both.map fun removed =>
      -- The provenance of a bulletin follows the date bit, so that every branch is met with few cases.
      let p : Post := ⟨kind, sourced, approved, dated, author, dated, removed⟩
      vector (Json.mkObj [("kind", kind), ("sourced", sourced),
          ("rights", match approved with | none => "" | some true => "APPROVED" | some false => "OTHER"),
          ("dated", dated), ("author", author), ("origin", p.origin), ("removed", removed)])
        (toJson ((missing p).getD ""))).toArray

def vectors : List Vectors :=
  [ ⟨"community/forum-item-time", ["B-BR-FOR-02"], timeCases⟩,
    ⟨"community/forum-origin", ["B-BR-FOR-02"], originCases⟩,
    ⟨"community/forum-rights", ["B-BR-FOR-03"], rightsCases⟩,
    ⟨"community/forum-edit-rights", ["B-BR-FOR-03"], changeCases⟩ ]

end Abastevo.CommunityPublishing
