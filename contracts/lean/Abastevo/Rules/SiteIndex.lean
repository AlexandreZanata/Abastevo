import Abastevo.Kernel.Contract

/-! Which pages of the consultation site a search engine may keep (`docs/enterprise/portal-routes.md`): the one
decision of a page, the gate of a station and the files that list the open pages. -/

namespace Abastevo.SiteIndex

open Lean (Json toJson)

/-! ### The decision of a page -/

inductive Family
  | hub | fiscalHub | fiscalPage | fiscalRecord | fuel | state | city | fuelState | fuelCity | parity | bulletin
  | history | bulletinArchive | station | forumHub | forumCategory | forumPost | notFound
  deriving DecidableEq, Repr

namespace Family
def all : List Family :=
  [.hub, .fiscalHub, .fiscalPage, .fiscalRecord, .fuel, .state, .city, .fuelState, .fuelCity, .parity, .bulletin,
    .history, .bulletinArchive, .station, .forumHub, .forumCategory, .forumPost, .notFound]
def code : Family → String
  | hub => "hub" | fiscalHub => "fiscal-hub" | fiscalPage => "fiscal-page" | fiscalRecord => "fiscal-record"
  | fuel => "fuel" | state => "state" | city => "city" | fuelState => "fuel-state" | fuelCity => "fuel-city"
  | parity => "parity" | bulletin => "bulletin" | history => "history" | bulletinArchive => "bulletin-archive"
  | station => "station" | forumHub => "forum-hub" | forumCategory => "forum-category" | forumPost => "forum-post"
  | notFound => "not-found"
end Family

/-- The language of a page: none given, or one that is off, not reviewed, or on and reviewed. -/
inductive Language | unnamed | off | draft | reviewed
  deriving DecidableEq, Repr

structure Facts where
  family : Family
  language : Language := .unnamed
  data : Bool := false
  recent : Bool := false
  address : Bool := false
  delisted : Bool := false
  published : Bool := false
  weeks : Nat := 0
  deriving DecidableEq, Repr

/-- `pageIndexable`. -/
def indexable (f : Facts) : Bool :=
  if f.language = .off ∨ f.language = .draft then false
  else match f.family with
    | .hub => true
    | .fiscalHub | .fuel | .state | .city | .fuelState | .fuelCity | .parity | .bulletin => f.data
    | .history => f.data && decide (26 ≤ f.weeks)
    | .station => f.recent && f.address && !f.delisted
    | .forumHub | .forumCategory => f.data
    | .forumPost => f.published
    | _ => false

inductive Robots | hidden | gated | open_
  deriving DecidableEq, Repr
def Robots.code : Robots → String
  | hidden => "noindex,nofollow" | gated => "noindex,follow"
  | open_ => "index,follow,max-image-preview:large,max-snippet:-1"

/-- `robotsValue`. -/
def robots (switch page : Bool) : Robots := if !switch then .hidden else if page then .open_ else .gated

/-- `sitemapFamily`: the group of files that may list a page; none is an error of the build. -/
def shelf : Family → Option String
  | .hub | .fiscalHub => some "hubs"
  | .fuel | .state | .city | .fuelState | .fuelCity | .parity | .bulletin | .history => some "precos"
  | .station => some "postos"
  | .forumHub | .forumCategory | .forumPost => some "forum"
  | _ => none

/-- An open page passed every gate of its family. In particular a suspended station, a dated bulletin, a page of
fines after the first and a text nobody reviewed are never open. -/
@[rule "B-BR-SEO-01" "B-BR-SEO-08" "B-BR-SEO-69" "B-BR-SEO-70"]
theorem an_open_page_passed_every_gate (switch : Bool) (f : Facts) (h : robots switch (indexable f) = .open_) :
    switch = true ∧ f.language ≠ .off ∧ f.language ≠ .draft ∧
      f.family ∉ [.fiscalPage, .fiscalRecord, .bulletinArchive, .notFound] ∧
      (f.family = .station → f.recent = true ∧ f.address = true ∧ f.delisted = false) ∧
      (f.family = .history → f.data = true ∧ 26 ≤ f.weeks) ∧
      (f.family = .forumPost → f.published = true) ∧
      (f.family ∉ [.hub, .station, .forumPost] → f.data = true) := by
  obtain ⟨family, language, data, recent, address, delisted, published, weeks⟩ := f
  cases switch
  · simp [robots] at h
  · have t : indexable ⟨family, language, data, recent, address, delisted, published, weeks⟩ = true := by
      cases e : indexable ⟨family, language, data, recent, address, delisted, published, weeks⟩
      · simp [robots, e] at h
      · rfl
    cases family <;> cases language <;> simp_all [indexable]

/-- The order of facts: `g` knows everything that `f` knows and has no more against it. -/
def atLeast (f g : Facts) : Prop :=
  f.family = g.family ∧ f.language = g.language ∧ (f.data → g.data) ∧ (f.recent → g.recent) ∧
    (f.address → g.address) ∧ (g.delisted → f.delisted) ∧ (f.published → g.published) ∧ f.weeks ≤ g.weeks

/-- Losing a fact never opens a page: no survey, an older price or a suspension can only close it. -/
@[rule "B-BR-SEO-01"]
theorem losing_a_fact_never_opens_a_page (f g : Facts) (l : atLeast f g) (h : indexable f = true) :
    indexable g = true := by
  obtain ⟨a, b, c, d, e, i, j, k⟩ := l
  unfold indexable at h ⊢
  rw [← a, ← b]
  split at h
  · cases h
  · rename_i n
    rw [ite_eq_right n]
    split at h <;> simp_all <;> omega

/-- A page that is open always has its group of files, so no open page can be left out of the sitemap. -/
@[rule "B-BR-SEO-01" "B-BR-SEO-04"]
theorem every_open_page_has_a_sitemap_group (f : Facts) (h : indexable f = true) : (shelf f.family).isSome := by
  unfold indexable at h
  split at h
  · cases h
  · split at h <;> simp_all [shelf]

/-! ### The gate of a station. Days and weeks are numbers. -/

/-- A published edition of one survey: a correction has the same first day. -/
structure Revision where
  id : Nat
  first : Nat
  last : Nat
  deriving DecidableEq, Repr

structure Price where
  revision : Nat
  reais : Bool
  unit : Bool
  day : Nat
  deriving DecidableEq, Repr

def later (a b : Nat) : Bool := decide (b ≤ a)

/-- The first days of the newest `n` surveys. -/
def window (n : Nat) (rs : List Revision) : List Nat := ((rs.map (·.first)).eraseDups.mergeSort later).take n

/-- `validOfficialPrice`. -/
def valid (p : Price) (r : Revision) : Bool := p.reais && p.unit && decide (r.first ≤ p.day ∧ p.day ≤ r.last)

/-- `recentSurveyRevisions` with `stationIndexFacts`: is there an official price of the last eight surveys? -/
def recent (rs : List Revision) (ps : List Price) : Bool :=
  ps.any fun p => match rs.find? (·.id = p.revision) with
    | some r => valid p r && decide (r.first ∈ window 8 rs)
    | none => false

/-- The day of the newest valid price. -/
def lastDay (rs : List Revision) (ps : List Price) : Option Nat :=
  (ps.filterMap fun p => match rs.find? (·.id = p.revision) with
    | some r => if valid p r then some p.day else none
    | none => none).max?

theorem nodup_eraseDups {α} [BEq α] [LawfulBEq α] : ∀ (n : Nat) (l : List α), l.length ≤ n → l.eraseDups.Nodup
  | _, [], _ => by simp
  | 0, _ :: _, h => absurd h (by simp)
  | n + 1, a :: l, h => by
    rw [List.eraseDups_cons, List.nodup_cons]
    refine ⟨fun m => ?_, nodup_eraseDups n _ ?_⟩
    · have := List.mem_filter.1 (List.mem_eraseDups.1 m); simp at this
    · have := List.length_filter_le (fun b => !b == a) l
      simp only [List.length_cons] at h; omega

/-- In a list that falls, the first `n` are those with fewer than `n` before them. -/
theorem mem_take_falling (x : Nat) : ∀ (l : List Nat) (n : Nat), l.Pairwise (fun a b => b < a) →
    (x ∈ l.take n ↔ x ∈ l ∧ (l.filter fun y => decide (x < y)).length < n)
  | [], n, _ => by simp
  | a :: t, 0, _ => by simp
  | a :: t, n + 1, h => by
    have ⟨top, rest⟩ := List.pairwise_cons.1 h
    simp only [List.take_succ_cons, List.mem_cons]
    by_cases e : x = a
    · subst e
      have none_ : (t.filter fun y => decide (x < y)) = [] :=
        List.filter_eq_nil_iff.2 fun y m => by have := top y m; simp; omega
      simp [none_]
    · have ih := mem_take_falling x t n rest
      constructor
      · rintro (p | p)
        · exact absurd p e
        · have q := ih.1 p
          have := top x q.1
          exact ⟨.inr q.1, by rw [List.filter_cons_of_pos (by simpa using this), List.length_cons]; omega⟩
      · rintro ⟨p | p, q⟩
        · exact absurd p e
        · have := top x p
          rw [List.filter_cons_of_pos (by simpa using this), List.length_cons] at q
          exact .inr (ih.2 ⟨p, by omega⟩)

/-- The different surveys that began after a day. -/
def surveysAfter (rs : List Revision) (day : Nat) : Nat :=
  ((rs.map (·.first)).eraseDups.filter fun y => decide (day < y)).length

/-- A survey is in the window exactly when fewer than `n` different surveys are newer. -/
theorem mem_window (n : Nat) (rs : List Revision) (day : Nat) :
    day ∈ window n rs ↔ (∃ r ∈ rs, r.first = day) ∧ surveysAfter rs day < n := by
  let l := (rs.map (·.first)).eraseDups
  have perm := List.mergeSort_perm l later
  have sorted : (l.mergeSort later).Pairwise (fun a b => b < a) := by
    have p := List.pairwise_mergeSort (le := later) (by simp only [later, decide_eq_true_eq]; omega)
      (by simp only [later, Bool.or_eq_true, decide_eq_true_eq]; omega) l
    have d := (perm.nodup_iff).2 (nodup_eraseDups _ _ (Nat.le_refl _))
    exact (p.and d).imp (by simp only [later, decide_eq_true_eq]; omega)
  rw [window, mem_take_falling day _ n sorted, (perm.filter _).length_eq, List.mem_mergeSort, List.mem_eraseDups,
    List.mem_map]
  rfl

/-- An open station has a price of ANP in reais and in its own unit, collected inside its survey, and fewer than
eight different surveys are newer than that one. -/
@[rule "B-BR-SEO-02"]
theorem an_open_station_has_a_recent_official_price (rs : List Revision) (ps : List Price) (f : Facts)
    (s : f.family = .station) (e : f.recent = recent rs ps) (h : indexable f = true) :
    f.address = true ∧ ∃ p ∈ ps, ∃ r ∈ rs, r.id = p.revision ∧ p.reais = true ∧ p.unit = true ∧
      r.first ≤ p.day ∧ p.day ≤ r.last ∧ surveysAfter rs r.first < 8 := by
  have g := an_open_page_passed_every_gate true f (by simp [robots, h])
  have ⟨a, b, _⟩ := g.2.2.2.2.1 s
  refine ⟨b, ?_⟩
  rw [e] at a
  obtain ⟨p, m, q⟩ := List.any_eq_true.1 a
  split at q
  · next r found =>
    simp only [Bool.and_eq_true, decide_eq_true_eq, valid] at q
    exact ⟨p, m, r, List.mem_of_find?_eq_some found, by simpa using List.find?_some found, q.1.1.1, q.1.1.2,
      q.1.2.1, q.1.2.2, ((mem_window 8 rs r.first).1 q.2).2⟩
  · cases q

/-- A correction of a survey is the same survey: it takes no place in the window from another one. -/
@[rule "B-BR-SEO-02"]
theorem a_correction_takes_no_place (n : Nat) (rs : List Revision) (c : Revision) (day : Nat)
    (h : ∃ r ∈ rs, r.first = c.first) : day ∈ window n (c :: rs) ↔ day ∈ window n rs := by
  obtain ⟨r, m, e⟩ := h
  have same : surveysAfter (c :: rs) day = surveysAfter rs day := by
    refine (((List.perm_ext_iff_of_nodup (nodup_eraseDups _ _ (Nat.le_refl _))
      (nodup_eraseDups _ _ (Nat.le_refl _))).2 fun x => ?_).filter _).length_eq
    simp only [List.mem_eraseDups, List.map_cons, List.mem_cons, List.mem_map]
    exact ⟨fun h => h.elim (fun x => ⟨r, m, e.trans x.symm⟩) id, .inr⟩
  rw [mem_window, mem_window, same]
  refine and_congr_left fun _ => ⟨fun ⟨x, mx, ex⟩ => ?_, fun ⟨x, mx, ex⟩ => ⟨x, .tail _ mx, ex⟩⟩
  cases mx with
  | head => exact ⟨r, m, e.trans ex⟩
  | tail _ mx => exact ⟨x, mx, ex⟩

/-! ### The files that list the open pages -/

/-- One open page: its address as a number, its group, its language and the day of its data. -/
structure Entry where
  route : Nat
  group : Nat
  language : Nat
  changed : Nat
  deriving DecidableEq, Repr

structure File where
  group : Nat
  language : Nat
  number : Nat
  entries : List Entry
  changed : Nat
  deriving DecidableEq, Repr

/-- Pieces of at most `n + 1`. -/
def pieces (n : Nat) (l : List Entry) : List (List Entry) :=
  match l with
  | [] => []
  | a :: t => (a :: t.take n) :: pieces n (t.drop n)
termination_by l.length
decreasing_by simp only [List.length_drop, List.length_cons]; omega

theorem pieces_flatten (n : Nat) (l : List Entry) : (pieces n l).flatten = l := by
  fun_induction pieces n l with
  | case1 => rfl
  | case2 a t ih => simp [ih]

theorem pieces_length (n : Nat) (l : List Entry) : ∀ p ∈ pieces n l, 0 < p.length ∧ p.length ≤ n + 1 := by
  fun_induction pieces n l with
  | case1 => simp
  | case2 a t ih =>
    intro p m
    cases m with
    | head => simp only [List.length_cons, List.length_take]; omega
    | tail _ m => exact ih p m

def newest (l : List Entry) : Nat := l.foldl (fun d e => max d e.changed) 0

def byRoute (a b : Entry) : Bool := decide (a.route ≤ b.route)

/-- `buildSitemaps` with files of at most `n + 1` pages: groups in their fixed order, Portuguese (0) first. -/
def files (n : Nat) (groups languages : List Nat) (es : List Entry) : List File :=
  groups.flatMap fun g => languages.flatMap fun l =>
    let own := (es.filter fun e => decide (e.group = g ∧ e.language = l)).mergeSort byRoute
    (pieces n own).zipIdx.map fun (p, i) => ⟨g, l, i + 1, p, newest p⟩

/-- No file passes its limit, none is empty, and each one has pages of one group and one language only. -/
@[rule "B-BR-SEO-04"]
theorem no_file_passes_its_limit (n : Nat) (groups languages : List Nat) (es : List Entry) (f : File)
    (h : f ∈ files n groups languages es) : 0 < f.entries.length ∧ f.entries.length ≤ n + 1 ∧
      ∀ e ∈ f.entries, e ∈ es ∧ e.group = f.group ∧ e.language = f.language := by
  simp only [files, List.mem_flatMap, List.mem_map] at h
  obtain ⟨g, _, l, _, ⟨p, i⟩, m, rfl⟩ := h
  have mp : p ∈ pieces n _ := (List.mem_zipIdx' m).2 ▸ List.getElem_mem _
  refine ⟨(pieces_length n _ p mp).1, (pieces_length n _ p mp).2, fun e me => ?_⟩
  have : e ∈ (pieces n _).flatten := List.mem_flatten.2 ⟨p, mp, me⟩
  rw [pieces_flatten, List.mem_mergeSort, List.mem_filter, decide_eq_true_eq] at this
  exact this

/-- Every open page is in a file of its own group and language. -/
@[rule "B-BR-SEO-04"]
theorem every_open_page_is_listed (n : Nat) (groups languages : List Nat) (es : List Entry) (e : Entry)
    (m : e ∈ es) (g : e.group ∈ groups) (l : e.language ∈ languages) :
    ∃ f ∈ files n groups languages es, f.group = e.group ∧ f.language = e.language ∧ e ∈ f.entries := by
  let own := (es.filter fun x => decide (x.group = e.group ∧ x.language = e.language)).mergeSort byRoute
  have mo : e ∈ (pieces n own).flatten := by
    rw [pieces_flatten, List.mem_mergeSort, List.mem_filter]; simp [m]
  obtain ⟨p, mp, me⟩ := List.mem_flatten.1 mo
  obtain ⟨i, hi, ei⟩ := List.getElem_of_mem mp
  refine ⟨⟨e.group, e.language, i + 1, p, newest p⟩, ?_, rfl, rfl, me⟩
  simp only [files, List.mem_flatMap, List.mem_map]
  exact ⟨e.group, g, e.language, l, (p, i), List.mk_mem_zipIdx_iff_getElem?.2 (by rw [List.getElem?_eq_getElem hi, ei]),
    rfl⟩

/-- The day of a file is never older than the data of one of its pages. -/
@[rule "B-BR-SEO-04"]
theorem a_file_is_as_new_as_its_newest_page (n : Nat) (groups languages : List Nat) (es : List Entry) (f : File)
    (h : f ∈ files n groups languages es) (e : Entry) (m : e ∈ f.entries) : e.changed ≤ f.changed := by
  simp only [files, List.mem_flatMap, List.mem_map] at h
  obtain ⟨g, _, l, _, ⟨p, i⟩, _, rfl⟩ := h
  have keep : ∀ (q : List Entry) (d : Nat), d ≤ q.foldl (fun d e => max d e.changed) d ∧
      ∀ x ∈ q, x.changed ≤ q.foldl (fun d e => max d e.changed) d := by
    intro q
    induction q with
    | nil => intro d; exact ⟨Nat.le_refl _, fun _ m => nomatch m⟩
    | cons a t ih =>
      intro d
      have ⟨x, y⟩ := ih (max d a.changed)
      simp only [List.foldl_cons]
      refine ⟨by omega, fun z mz => ?_⟩
      cases mz with
      | head => omega
      | tail _ mz => exact y z mz
  exact (keep p 0).2 e m

/-! ### Cases for the code -/

def factsJson (f : Facts) : Json :=
  let l := match f.language with | .unnamed => "" | .off => "off" | .draft => "draft" | .reviewed => "reviewed"
  Json.mkObj [("family", f.family.code), ("language", l), ("data", f.data), ("recent", f.recent),
    ("address", f.address), ("delisted", f.delisted), ("published", f.published), ("weeks", f.weeks)]

def pageCases : Array Json :=
  let full (f : Family) : Facts := ⟨f, .unnamed, true, true, true, false, true, 104⟩
  let facts := Family.all.flatMap fun f =>
    let a := full f
    [a, { a with data := false }, { a with recent := false }, { a with address := false },
      { a with delisted := true }, { a with published := false }, { a with weeks := 26 }, { a with weeks := 25 },
      { a with language := .off }, { a with language := .draft }, { a with language := .reviewed },
      ⟨f, .unnamed, false, false, false, true, false, 0⟩]
  (facts.flatMap fun f => [true, false].filterMap fun switch =>
    if switch || f == full f.family then
      some (vector (Json.mkObj [("switch", switch), ("facts", factsJson f)])
        (Json.mkObj [("robots", (robots switch (indexable f)).code), ("group", toJson (shelf f.family))]))
    else none).toArray

def revisionJson (r : Revision) : Json := Json.mkObj [("id", r.id), ("first", r.first), ("last", r.last)]
def priceJson (p : Price) : Json :=
  Json.mkObj [("revision", p.revision), ("reais", p.reais), ("unit", p.unit), ("day", p.day)]

def stationCases : Array Json :=
  let weekly (n : Nat) : List Revision := (List.range n).map fun i => ⟨i + 1, 100 + 7 * i, 106 + 7 * i⟩
  let one (rs : List Revision) (ps : List Price) : Json :=
    vector (Json.mkObj [("revisions", Json.arr (rs.map revisionJson).toArray),
        ("prices", Json.arr (ps.map priceJson).toArray)])
      (Json.mkObj [("recent", recent rs ps), ("last", toJson (lastDay rs ps))])
  let good (i : Nat) : Price := ⟨i, true, true, 100 + 7 * (i - 1)⟩
  let single := [1, 7, 8, 9, 12].flatMap fun n => (List.range (n + 2)).map fun i => one (weekly n) [good i]
  let corrected := (List.range 4).map fun i =>
    one (weekly 9 ++ [⟨20, 156, 162⟩, ⟨21, 149, 155⟩]) [good (i + 1)]
  let edges := [99, 100, 103, 106, 107].map fun day => one (weekly 2) [⟨1, true, true, day⟩]
  let wrong := [one (weekly 2) [⟨2, false, true, 108⟩], one (weekly 2) [⟨2, true, false, 108⟩], one (weekly 2) [],
    one [] [good 1], one (weekly 2) [⟨2, false, true, 108⟩, good 1], one (weekly 10) [good 1, good 2],
    one (weekly 10) [good 3, good 1], one (weekly 10) [⟨10, true, true, 165⟩, good 1, ⟨10, true, true, 164⟩],
    one (weekly 10) [⟨10, true, true, 100⟩, good 2],
    one [⟨20, 163, 169⟩] [⟨20, true, true, 169⟩]]
  (single ++ corrected ++ edges ++ wrong).toArray

def sitemapCases : Array Json :=
  let names := ["hubs", "precos", "postos", "forum"]
  let languages := ["pt-BR", "en", "es"]
  let entry (route group language changed : Nat) : Entry := ⟨route, group, language, changed⟩
  let one (limit : Nat) (es : List Entry) : Json :=
    let used := [1, 2].filter fun l => es.any (·.language = l)
    let page (e : Entry) : Json := Json.mkObj [("route", e.route), ("group", names.getD e.group ""),
      ("language", languages.getD e.language ""), ("changed", e.changed)]
    vector (Json.mkObj [("limit", limit), ("pages", Json.arr (es.map page).toArray)])
      (Json.arr ((files (limit - 1) [0, 1, 2, 3] (0 :: used) es).map fun f => Json.mkObj [
        ("file", s!"sitemaps/portal-{names.getD f.group ""}-{languages.getD f.language ""}-{f.number}.xml"),
        ("pages", toJson (f.entries.map (·.route))), ("changed", f.changed)]).toArray)
  let row (n : Nat) : List Entry := (List.range n).map fun i => entry (50 - i) 1 0 (10 + (7 * i) % 5)
  let mixed := [entry 31 3 1 12, entry 11 0 0 10, entry 12 0 1 11, entry 21 2 0 15, entry 22 2 2 14, entry 13 1 2 16,
    entry 14 1 0 11, entry 15 1 1 13, entry 16 1 0 19, entry 32 3 0 12, entry 17 1 0 18]
  ([1, 2, 3].flatMap (fun l => [1, 2, 3, 4, 6, 7].map fun n => one l (row n)) ++
    [1, 2, 3, 50].map fun l => one l mixed).toArray

def vectors : List Vectors :=
  [ ⟨"site/page-index", ["B-BR-SEO-01", "B-BR-SEO-08", "B-BR-SEO-69", "B-BR-SEO-70"], pageCases⟩,
    ⟨"site/station-gate", ["B-BR-SEO-02"], stationCases⟩,
    ⟨"site/sitemap-files", ["B-BR-SEO-04"], sitemapCases⟩ ]

end Abastevo.SiteIndex
