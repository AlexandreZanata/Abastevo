import Abastevo.Kernel.Contract

/-! The same page in Portuguese, English and Spanish (B-BR-I18N-01 of
`docs/product/landing/organic-growth-i18n-plan.md`): what the build refuses before it can be published. -/

namespace Abastevo.SiteLanguage

open Lean (Json toJson)

inductive Lang | pt | en | es
  deriving DecidableEq, Repr
def Lang.code : Lang → String | pt => "pt-BR" | en => "en" | es => "es"

/-- An address: which page it is, and in which language. -/
abbrev Address := Nat × Lang

/-- The links to the languages of a page, with the one for everybody else. -/
structure Links where
  pt : Option Address := none
  en : Option Address := none
  es : Option Address := none
  other : Option Address := none
  deriving DecidableEq, Repr

namespace Links
def to (l : Links) : Lang → Option Address | .pt => l.pt | .en => l.en | .es => l.es
def all (l : Links) : List Address := [l.pt, l.en, l.es, l.other].filterMap id
end Links

structure Page where
  id : Nat
  lang : Lang
  indexable : Bool
  /-- A post of the forum that shows the Portuguese text below translated labels. -/
  original : Bool := false
  canonical : Address
  links : Links := {}
  deriving DecidableEq, Repr

def Page.address (p : Page) : Address := (p.id, p.lang)
def at_ (ps : List Page) (a : Address) : Option Page := ps.find? fun p => decide (p.address = a)

/-- The indexable pages of a group. -/
def group (ps : List Page) (id : Nat) : Links :=
  let own (l : Lang) := ((at_ ps (id, l)).filter Page.indexable).map Page.canonical
  ⟨own .pt, own .en, own .es, own .pt⟩

/-- A translation follows the Portuguese page, except that an untranslated post is never indexable. -/
def follows (ps : List Page) (p : Page) : Bool :=
  decide (p.lang = .pt) || match at_ ps (p.id, .pt) with
    | none => false
    | some s => (decide (s.indexable = p.indexable) || (p.original && !p.indexable)) && decide (p.canonical = p.address)

def linked (ps : List Page) (p : Page) : Bool :=
  let g := group ps p.id
  if !p.indexable || decide (g.all.length ≤ 2) then decide (p.links = {})
  else decide (p.canonical = p.address) && decide (p.links = g)

/-- `checkPortalLanguagePages`: whether the build goes on. -/
def accepted (ps : List Page) : Bool := ps.all fun p => follows ps p && linked ps p

theorem at_some {ps : List Page} {a : Address} {p : Page} (h : at_ ps a = some p) : p ∈ ps ∧ p.address = a :=
  ⟨List.mem_of_find?_eq_some h, by simpa using List.find?_some h⟩

theorem own_link {ps : List Page} (ok : accepted ps = true) {id : Nat} {l : Lang} {a : Address}
    (some_ : 2 < (group ps id).all.length) (h : ((at_ ps (id, l)).filter Page.indexable).map Page.canonical = some a) :
    ∃ q ∈ ps, q.address = a ∧ a = (id, l) ∧ q.indexable = true ∧ q.links = group ps id := by
  obtain ⟨q, f, rfl⟩ := Option.map_eq_some_iff.1 h
  obtain ⟨found, i⟩ := Option.filter_eq_some_iff.1 f
  have ⟨m, e⟩ := at_some found
  have := List.all_eq_true.1 ok q m
  simp only [Bool.and_eq_true, linked] at this
  have k := this.2
  have same : q.id = id := congrArg Prod.fst e
  rw [same] at k
  split at k
  · next c =>
    simp only [Bool.or_eq_true, Bool.not_eq_true', i, decide_eq_true_eq] at c
    rcases c with c | c
    · cases c
    · omega
  · simp only [Bool.and_eq_true, decide_eq_true_eq] at k
    exact ⟨q, m, k.1.symm, k.1.trans e, i, k.2⟩

/-- In a build that is accepted, a link to another language always reaches an indexable page of the same subject that
says of itself that it is the original address, and that page has exactly the same links, so it links back. -/
@[rule "B-BR-I18N-01" "B-BR-SEO-05"]
theorem every_language_link_is_answered (ps : List Page) (ok : accepted ps = true) (p : Page) (m : p ∈ ps) (a : Address)
    (h : a ∈ p.links.all) : p.indexable = true ∧ ∃ q ∈ ps, q.address = a ∧ q.id = p.id ∧ q.indexable = true ∧
      q.links = p.links := by
  have k := List.all_eq_true.1 ok p m
  simp only [Bool.and_eq_true, linked] at k
  have k := k.2
  split at k
  · rw [of_decide_eq_true k] at h; simp [Links.all] at h
  · next c =>
    simp only [Bool.or_eq_true, not_or, Bool.not_eq_true', Bool.not_eq_false, decide_eq_true_eq, Nat.not_le] at c
    simp only [Bool.and_eq_true, decide_eq_true_eq] at k
    refine ⟨c.1, ?_⟩
    rw [k.2] at h
    simp only [Links.all, List.mem_filterMap, List.mem_cons, List.not_mem_nil, or_false, id_eq, exists_eq_right,
        group] at h
    have go {l : Lang} (e : some a = ((at_ ps (p.id, l)).filter Page.indexable).map Page.canonical) :
        ∃ q ∈ ps, q.address = a ∧ q.id = p.id ∧ q.indexable = true ∧ q.links = p.links := by
      obtain ⟨q, mq, x, y, i, g⟩ := own_link ok c.2 e.symm
      exact ⟨q, mq, x, congrArg Prod.fst (x.trans y), i, g.trans k.2.symm⟩
    rcases h with h | h | h | h <;> exact go h

/-- A page with links has its own language among them, and everybody else is sent to the Portuguese page. -/
@[rule "B-BR-I18N-01"]
theorem a_page_links_itself_and_portuguese_is_for_everybody_else (ps : List Page) (ok : accepted ps = true) (p : Page)
    (m : p ∈ ps) (one : at_ ps p.address = some p) (h : p.links ≠ {}) :
    p.links.to p.lang = some p.address ∧ p.links.other = p.links.pt ∧ p.links.other = some (p.id, .pt) := by
  have k := List.all_eq_true.1 ok p m
  simp only [Bool.and_eq_true, linked] at k
  have ⟨f, k⟩ := k
  split at k
  · exact absurd (of_decide_eq_true k) h
  · next c =>
    simp only [Bool.or_eq_true, not_or, Bool.not_eq_true', Bool.not_eq_false, decide_eq_true_eq, Nat.not_le] at c
    simp only [Bool.and_eq_true, decide_eq_true_eq] at k
    have own : ((at_ ps (p.id, p.lang)).filter Page.indexable).map Page.canonical = some p.address := by
      have : at_ ps (p.id, p.lang) = some p := one
      rw [this]; simp [Option.filter, c.1, k.1]
    have self : (group ps p.id).to p.lang = some p.address := by
      cases l : p.lang <;> rw [l] at own <;> exact own
    have source : ∃ s, at_ ps (p.id, .pt) = some s ∧ s.indexable = true := by
      unfold follows at f
      cases l : p.lang with
      | pt => exact ⟨p, by rw [← l]; exact one, c.1⟩
      | en | es =>
        simp only [l, reduceCtorEq, decide_false, Bool.false_or] at f
        split at f
        · cases f
        · next s hs => exact ⟨s, hs, by simp [c.1] at f; exact f.1⟩
    obtain ⟨s, hs, is⟩ := source
    have pt : ((at_ ps (p.id, .pt)).filter Page.indexable).map Page.canonical = some s.canonical := by
      rw [hs]; simp [Option.filter, is]
    obtain ⟨q, _, x, y, _, _⟩ := own_link ok c.2 pt
    rw [k.2]
    exact ⟨self, rfl, pt.trans (congrArg some y)⟩

/-- A page that search engines may not keep never appears among the links, and has none. An address is of one page. -/
@[rule "B-BR-I18N-01" "B-BR-SEO-05"]
theorem a_closed_page_is_linked_by_no_language (ps : List Page) (ok : accepted ps = true)
    (once : ∀ x ∈ ps, at_ ps x.address = some x) (p q : Page) (mp : p ∈ ps) (mq : q ∈ ps)
    (closed : q.indexable = false) : q.links = {} ∧ q.address ∉ p.links.all := by
  constructor
  · have k := List.all_eq_true.1 ok q mq
    simp only [Bool.and_eq_true, linked, closed, Bool.not_false, Bool.true_or, ite_true, decide_eq_true_eq] at k
    exact k.2
  · intro h
    obtain ⟨_, r, mr, e, _, i, _⟩ := every_language_link_is_answered ps ok p mp q.address h
    have same := once r mr
    rw [e, once q mq] at same
    cases same
    rw [closed] at i; cases i

/-! ### Cases for the code -/

def addressJson (a : Address) : Json := toJson s!"{a.1}/{a.2.code}"
def pageJson (p : Page) : Json :=
  let link (name : String) (a : Option Address) : List (String × Json) := (a.map fun a => (name, addressJson a)).toList
  Json.mkObj [("page", p.id), ("lang", p.lang.code), ("indexable", p.indexable), ("original", p.original),
    ("canonical", addressJson p.canonical),
    ("links", Json.mkObj (link "pt-BR" p.links.pt ++ link "en" p.links.en ++ link "es" p.links.es ++
      link "x-default" p.links.other))]

def cases_ : Array Json :=
  let one (ps : List Page) : Json := vector (Json.arr (ps.map pageJson).toArray) (toJson (accepted ps))
  let page (id : Nat) (l : Lang) (links : Links) : Page := ⟨id, l, true, false, (id, l), links⟩
  let full (id : Nat) : Links := ⟨some (id, .pt), some (id, .en), some (id, .es), some (id, .pt)⟩
  let two (id : Nat) : Links := { full id with es := none }
  let three (id : Nat) : List Page := [page id .pt (full id), page id .en (full id), page id .es (full id)]
  let closed (p : Page) : Page := { p with indexable := false, links := {} }
  let first (f : Page → Page) : List Page → List Page | [] => [] | p :: t => f p :: t
  let last (f : Page → Page) (l : List Page) : List Page := (first f l.reverse).reverse
  #[one [], one (three 1), one (three 1 ++ three 2), one [page 1 .pt {}], one [page 1 .pt (full 1)],
    one [page 1 .pt (two 1), page 1 .en (two 1)], one [page 1 .pt {}, page 1 .en {}], one [page 1 .en {}],
    one [page 1 .pt (two 1), page 1 .en {}], one [page 1 .pt (full 1), page 1 .en (two 1)],
    one ((three 1).map closed), one (last closed (three 1)), one (first closed (three 1)),
    one ((three 1).map fun p => { closed p with links := full 1 }),
    one (last (fun p => { closed p with original := true }) (three 1)),
    one [page 1 .pt (two 1), page 1 .en (two 1), { closed (page 1 .es {}) with original := true }],
    one [page 1 .pt (two 1), page 1 .en (two 1), closed (page 1 .es {})],
    one [page 1 .pt {}, { closed (page 1 .en {}) with original := true }],
    one (last (fun p => { p with links := { p.links with other := none } }) (three 1)),
    one (last (fun p => { p with links := { p.links with other := some (1, .es) } }) (three 1)),
    one ((three 1).map fun p => { p with links := { p.links with other := some (1, .es) } }),
    one (first (fun p => { p with links := { p.links with en := some (2, .en) } }) (three 1 ++ three 2)),
    one (first (fun p => { p with links := two 1 }) (three 1)),
        one (last (fun p => { p with canonical := (1, .pt) }) (three 1)),
    one (first (fun p => { p with canonical := (1, .en) }) (three 1)),
    one [{ closed (page 1 .pt {}) with canonical := (2, .pt) }], one [closed (page 1 .pt {}), closed (page 1 .en {})],
    one [closed (page 1 .pt {}), { closed (page 1 .en {}) with canonical := (1, .pt) }],
    one [closed (page 1 .pt {}), page 1 .en {}]]

def vectors : List Vectors := [ ⟨"site/language-links", ["B-BR-I18N-01", "B-BR-SEO-05"], cases_⟩ ]

end Abastevo.SiteLanguage
