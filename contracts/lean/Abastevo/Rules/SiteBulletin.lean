import Abastevo.Rules.SiteMean

/-! The gasoline bulletin for the press and its dated pages (`docs/enterprise/portal-routes.md`). -/

namespace Abastevo.SiteBulletin

open Lean (Json toJson)
open Abastevo.SiteMean (mean mean_some)

/-- One city of the survey: its state, its place in the order of names, its IBGE code and its sample. -/
structure City where
  state : Nat
  name : Nat
  code : Nat
  stations : Nat
  sum : Nat
  deriving DecidableEq, Repr

/-- A city that has a mean. -/
structure Row where
  city : City
  mean : Nat
  deriving DecidableEq, Repr

/-- `rankBulletinCities`: by mean, then name, then code. -/
def before (a b : Row) : Bool :=
  decide (a.mean < b.mean ∨ a.mean = b.mean ∧
    (a.city.name < b.city.name ∨ a.city.name = b.city.name ∧ a.city.code ≤ b.city.code))

def rows (cs : List City) : List Row := cs.filterMap fun c => (mean c.sum c.stations).map (⟨c, ·⟩)
def ranked (cs : List City) : List Row := (rows cs).mergeSort before

def higher (a b : Row) : Bool := decide (b.mean ≤ a.mean)

/-- `highestFirst`: a stable sort, so equal means keep the order of names. -/
def highestFirst (l : List Row) : List Row := l.mergeSort higher

structure State where
  id : Nat
  stations : Nat
  sum : Nat
  deriving DecidableEq, Repr

structure StateRow where
  id : Nat
  stations : Nat
  mean : Option Nat
  ranked : Nat
  /-- The cities with the lowest and with the highest mean. -/
  ends : Option (Row × Row)
  deriving DecidableEq, Repr

structure Bulletin where
  mean : Nat
  lowest : List Row
  highest : List Row
  states : List StateRow
  deriving Repr

def ends (l : List Row) : Option (Row × Row) :=
  if l.length < 2 then none
  else match l.head?, (highestFirst l).head? with
    | some a, some b => some (a, b)
    | _, _ => none

/-- `bulletinOf` with `bulletinContent`. -/
def bulletin (stations sum : Nat) (cs : List City) (ss : List State) : Option Bulletin :=
  (mean sum stations).bind fun m =>
    let r := ranked cs
    if r.length < 2 then none
    else some ⟨m, r.take 5, (highestFirst (r.drop 5)).take 5,
      ss.map fun s =>
        let own := ranked (cs.filter (·.state = s.id))
        ⟨s.id, s.stations, mean s.sum s.stations, own.length, ends own⟩⟩

theorem mem_ranked (cs : List City) (r : Row) :
    r ∈ ranked cs ↔ r.city ∈ cs ∧ mean r.city.sum r.city.stations = some r.mean := by
  simp only [ranked, rows, List.mem_mergeSort, List.mem_filterMap, Option.map_eq_some_iff]
  constructor
  · rintro ⟨c, m, x, e, rfl⟩; exact ⟨m, e⟩
  · rintro ⟨m, e⟩; exact ⟨r.city, m, r.mean, e, rfl⟩

theorem ranked_rises (cs : List City) : (ranked cs).Pairwise fun a b => a.mean ≤ b.mean :=
  (List.pairwise_mergeSort (by simp only [before, decide_eq_true_eq]; omega)
    (by simp only [before, Bool.or_eq_true, decide_eq_true_eq]; omega) _).imp
    (by simp only [before, decide_eq_true_eq]; omega)

theorem highest_falls (l : List Row) : (highestFirst l).Pairwise fun a b => b.mean ≤ a.mean :=
  (List.pairwise_mergeSort (by simp only [higher, decide_eq_true_eq]; omega)
    (by simp only [higher, Bool.or_eq_true, decide_eq_true_eq]; omega) _).imp
    (by simp only [higher, decide_eq_true_eq]; exact id)

theorem ranked_once (cs : List City) (h : (cs.map City.code).Nodup) :
    (ranked cs).Pairwise fun a b => a.city.code ≠ b.city.code := by
  refine ((List.mergeSort_perm _ _).pairwise_iff fun h => Ne.symm h).2 ?_
  have p : cs.Pairwise fun a b => a.code ≠ b.code := List.pairwise_map.1 h
  rw [rows, List.pairwise_filterMap]
  exact p.imp fun n x ex y ey => by
    obtain ⟨_, _, rfl⟩ := Option.map_eq_some_iff.1 ex
    obtain ⟨_, _, rfl⟩ := Option.map_eq_some_iff.1 ey
    exact n

/-- What stands first in a sorted list is on the right side of all that stands later. -/
theorem split_pairwise {R : Row → Row → Prop} (l : List Row) (n : Nat) (h : l.Pairwise R) :
    ∀ a ∈ l.take n, ∀ b ∈ l.drop n, R a b := by
  rw [← List.take_append_drop n l] at h
  exact (List.pairwise_append.1 h).2.2

/-- The bulletin exists exactly when Brazil has a mean and at least two cities have one, which takes five stations
in each of them. -/
@[rule "B-BR-SEO-13"]
theorem the_bulletin_needs_brazil_and_two_cities (stations sum : Nat) (cs : List City) (ss : List State) :
    (bulletin stations sum cs ss).isSome ↔
      (mean sum stations).isSome ∧ 2 ≤ (cs.filter fun c => decide (5 ≤ c.stations ∧ 0 < c.sum)).length := by
  have e : (ranked cs).length = (cs.filter fun c => decide (5 ≤ c.stations ∧ 0 < c.sum)).length := by
    rw [ranked, List.length_mergeSort, rows]
    induction cs with
    | nil => rfl
    | cons c t ih =>
      by_cases k : 5 ≤ c.stations ∧ 0 < c.sum
      · have : mean c.sum c.stations = some ((2 * c.sum + c.stations) / (2 * c.stations)) := by
          unfold mean; split
          · omega
          · rfl
        simp [this, k, ih]
      · have : mean c.sum c.stations = none := by
          unfold mean; split
          · rfl
          · omega
        simp [this, k, ih]
  unfold bulletin
  cases m : mean sum stations with
  | none => simp
  | some x =>
    simp only [Option.bind_some, Option.isSome_some, true_and, ← e]
    split <;> simp <;> omega

/-- No city is in both lists, each list has five at most, and each city in them has five stations. Outside the
lists nobody is cheaper than the lowest five, nor dearer than the highest. -/
@[rule "B-BR-SEO-13"]
theorem the_lists_are_the_two_ends_and_share_no_city (stations sum : Nat) (cs : List City) (ss : List State)
    (b : Bulletin) (once : (cs.map City.code).Nodup) (h : bulletin stations sum cs ss = some b) :
    b.lowest.length ≤ 5 ∧ b.highest.length ≤ 5 ∧
      (∀ x ∈ b.lowest, ∀ y ∈ b.highest, x.city.code ≠ y.city.code) ∧
      (∀ x ∈ b.lowest ++ b.highest, x.city ∈ cs ∧ 5 ≤ x.city.stations) ∧
      (∀ c ∈ ranked cs, c ∉ b.lowest → ∀ x ∈ b.lowest, x.mean ≤ c.mean) ∧
      (∀ c ∈ ranked cs, c ∉ b.lowest → c ∉ b.highest → ∀ y ∈ b.highest, c.mean ≤ y.mean) := by
  obtain ⟨m, _, e⟩ := Option.bind_eq_some_iff.1 h
  simp only at e
  split at e
  · cases e
  · obtain rfl := Option.some.inj e
    have into (x : Row) (h : x ∈ (highestFirst ((ranked cs).drop 5)).take 5) : x ∈ (ranked cs).drop 5 :=
      List.mem_mergeSort.1 (List.mem_of_mem_take h)
    have back (c : Row) (mc : c ∈ ranked cs) (n : c ∉ (ranked cs).take 5) : c ∈ (ranked cs).drop 5 := by
      rw [← List.take_append_drop 5 (ranked cs)] at mc
      exact (List.mem_append.1 mc).resolve_left n
    refine ⟨List.length_take_le _ _, List.length_take_le _ _, fun x mx y my => ?_, fun x mx => ?_, ?_, ?_⟩
    · exact split_pairwise _ 5 (ranked_once cs once) x mx y (into y my)
    · have : x ∈ ranked cs := (List.mem_append.1 mx).elim List.mem_of_mem_take fun q => List.mem_of_mem_drop (into x q)
      have ⟨p, q⟩ := (mem_ranked cs x).1 this
      exact ⟨p, (mean_some q).1⟩
    · exact fun c mc n x mx => split_pairwise _ 5 (ranked_rises cs) x mx c (back c mc n)
    · intro c mc n k y my
      have mc' : c ∈ highestFirst ((ranked cs).drop 5) := List.mem_mergeSort.2 (back c mc n)
      have : c ∈ (highestFirst ((ranked cs).drop 5)).drop 5 := by
        rw [← List.take_append_drop 5 (highestFirst _)] at mc'
        exact (List.mem_append.1 mc').resolve_left k
      exact split_pairwise _ 5 (highest_falls _) y my c this

/-- A state names two cities only when two of its own have a mean, and they are really its lowest and its highest. -/
@[rule "B-BR-SEO-13"]
theorem a_state_names_its_own_two_ends (stations sum : Nat) (cs : List City) (ss : List State) (b : Bulletin)
    (h : bulletin stations sum cs ss = some b) (s : StateRow) (m : s ∈ b.states) (low high : Row)
    (e : s.ends = some (low, high)) : 2 ≤ s.ranked ∧ low.city ∈ cs ∧ high.city ∈ cs ∧ low.city.state = s.id ∧
      high.city.state = s.id ∧ ∀ c ∈ ranked (cs.filter (·.state = s.id)), low.mean ≤ c.mean ∧ c.mean ≤ high.mean := by
  obtain ⟨_, _, f⟩ := Option.bind_eq_some_iff.1 h
  simp only at f
  split at f
  · cases f
  · obtain rfl := Option.some.inj f
    obtain ⟨q, _, rfl⟩ := List.mem_map.1 m
    simp only at e ⊢
    generalize g : ranked (cs.filter (·.state = q.id)) = own at e ⊢
    unfold ends at e
    split at e
    · cases e
    · split at e
      · next a z ha hz =>
        simp only [Option.some.injEq, Prod.mk.injEq] at e
        obtain ⟨rfl, rfl⟩ := e
        have ma := List.mem_of_head? ha
        have mz := List.mem_mergeSort.1 (List.mem_of_head? hz)
        have ia := List.mem_filter.1 ((mem_ranked _ _).1 (g ▸ ma)).1
        have iz := List.mem_filter.1 ((mem_ranked _ _).1 (g ▸ mz)).1
        simp only [decide_eq_true_eq] at ia iz
        refine ⟨by omega, ia.1, iz.1, ia.2, iz.2, fun c mc => ⟨?_, ?_⟩⟩
        · have p := g ▸ ranked_rises (cs.filter (·.state = q.id))
          cases own with
          | nil => cases mc
          | cons x t =>
            obtain rfl : x = a := by simpa using ha
            cases mc with
            | head => exact Nat.le_refl _
            | tail _ mc => exact (List.pairwise_cons.1 p).1 c mc
        · have p := highest_falls own
          have mc' : c ∈ highestFirst own := List.mem_mergeSort.2 mc
          generalize highestFirst own = l at p hz mc'
          cases l with
          | nil => cases mc'
          | cons x t =>
            obtain rfl : x = z := by simpa using hz
            cases mc' with
            | head => exact Nat.le_refl _
            | tail _ mc => exact (List.pairwise_cons.1 p).1 c mc
      · cases e

/-! ### The dated pages. A week is the day on which its survey ended. -/

structure Week where
  day : Nat
  /-- Stations in Brazil, and how many cities have a mean. -/
  stations : Nat
  cities : Nat
  deriving DecidableEq, Repr

def good (w : Week) : Bool := decide (5 ≤ w.stations ∧ 2 ≤ w.cities)

/-- `planBulletinArchive`. -/
def archive (current : Bool) (ws : List Week) : List Nat :=
  if current then ((ws.filter good).map Week.day).eraseDups else []

/-- `archiveModule`: the other dates that a page links; none is the bulletin of today. -/
def links (dates : List Nat) (own : Option Nat) : List Nat := dates.filter fun d => decide (some d ≠ own)

/-- Without the bulletin there is no dated page. With it, a week has one exactly when it meets the same rule. -/
@[rule "B-BR-SEO-69"]
theorem a_dated_page_is_a_week_that_meets_the_rule (current : Bool) (ws : List Week) (d : Nat) :
    d ∈ archive current ws ↔ current = true ∧ ∃ w ∈ ws, w.day = d ∧ 5 ≤ w.stations ∧ 2 ≤ w.cities := by
  unfold archive
  split <;> simp_all [good, and_comm, and_left_comm]

/-- From each dated page a reader reaches every other date, and no page links itself. -/
@[rule "B-BR-SEO-69"]
theorem each_date_links_all_the_others (current : Bool) (ws : List Week) (d own : Nat)
    (h : d ∈ archive current ws) : (d ∈ links (archive current ws) (some own) ↔ d ≠ own) ∧
      d ∈ links (archive current ws) none := by
  simp [links, h]

/-! ### Cases for the code -/

def cityJson (c : City) : Json := Json.mkObj [("state", c.state), ("name", c.name), ("code", c.code),
  ("stations", c.stations), ("sum", c.sum)]

def bulletinCases : Array Json :=
  let one (stations sum : Nat) (cs : List City) : Json :=
    let ss := ((cs.map City.state).eraseDups.mergeSort fun a b => decide (a ≤ b)).map fun s =>
      let own := cs.filter (·.state = s)
      (⟨s, (own.map City.stations).sum, (own.map City.sum).sum⟩ : State)
    let codes (l : List Row) : Json := toJson (l.map (·.city.code))
    vector (Json.mkObj [("stations", stations), ("sum", sum), ("cities", Json.arr (cs.map cityJson).toArray)])
      (match bulletin stations sum cs ss with
        | none => Json.null
        | some b => Json.mkObj [("mean", b.mean), ("lowest", codes b.lowest), ("highest", codes b.highest),
          ("states", Json.arr (b.states.map fun s => Json.mkObj [("state", s.id), ("stations", s.stations),
            ("mean", toJson s.mean), ("ranked", s.ranked), ("low", toJson (s.ends.map (·.1.city.code))),
            ("high", toJson (s.ends.map (·.2.city.code)))]).toArray)])
  -- Means repeat, so that names and codes have to decide.
  let made (n : Nat) : List City := (List.range n).map fun i =>
    ⟨i % 3, (i * 7) % 5, 100 + (i * 11) % 13, 5 + i % 2, (5 + i % 2) * (6000 + 100 * ((i * 5) % 4))⟩
  let sizes := [0, 1, 2, 3, 5, 6, 7, 9, 10, 11, 12, 13].map fun n => one 100 610000 (made n)
  let small := made 7 |>.map fun c => if c.code % 2 = 0 then { c with stations := 4 } else c
  let tied := (made 13).map fun c => { c with stations := 5, sum := 30000, name := 1 }
  sizes.toArray ++ #[one 4 24000 (made 12), one 5 30000 (made 6), one 0 0 (made 6), one 100 610000 small,
    one 100 610000 (small.take 2), one 100 610000 tied, one 100 610000 ((made 8).map fun c => { c with state := 0 }),
    one 100 610000 [⟨0, 2, 1, 5, 30002⟩, ⟨0, 1, 2, 5, 30003⟩, ⟨1, 1, 3, 5, 29998⟩]]

def archiveCases : Array Json :=
  let one (current : Bool) (ws : List Week) : Json :=
    let dates := archive current ws
    vector (Json.mkObj [("current", current), ("weeks", Json.arr (ws.map fun w => Json.mkObj [("day", w.day),
        ("stations", w.stations), ("cities", w.cities)]).toArray)])
      (Json.mkObj [("dates", toJson dates), ("latest", toJson (links dates none)),
        ("links", toJson (dates.map fun d => links dates (some d)))])
  let a : Week := ⟨40, 100, 9⟩
  #[one true [], one true [a], one false [a], one true [a, ⟨33, 5, 2⟩, ⟨26, 50, 3⟩],
    one true [a, ⟨33, 4, 2⟩, ⟨26, 50, 3⟩], one true [a, ⟨33, 5, 1⟩, ⟨26, 50, 0⟩, ⟨19, 5, 2⟩],
    one false [a, ⟨33, 5, 2⟩], one true [a, a, ⟨33, 5, 2⟩], one true [⟨40, 100, 1⟩, ⟨40, 100, 2⟩, ⟨33, 5, 2⟩]]

def vectors : List Vectors :=
  [ ⟨"site/bulletin", ["B-BR-SEO-13"], bulletinCases⟩,
    ⟨"site/bulletin-archive", ["B-BR-SEO-69"], archiveCases⟩ ]

end Abastevo.SiteBulletin
