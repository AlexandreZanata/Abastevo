import Abastevo.Rules.AccessTrail

/-! EMP-PRIV-005: the line that is written before a private item leaves the server
(`docs/enterprise/contract.md`, `internal/modules/orgaudit/domain/access.go`). -/

namespace Abastevo.Emp2Trail

open Lean (Json toJson)
open AccessTrail

/-- `SensitiveAccess`; `category` is empty for a word that is not in the list, and so is `stage`. -/
structure Entry where
  category : Option Category
  stage : Option Stage
  account : String
  membership : String
  target : String
  grant : String
  request : String
  binding : String
  delegation : String := ""

def Entry.action (a : Entry) : Option String := a.category.bind fun c => a.stage.bind c.action

/-- `SensitiveAccess.Validate`. -/
def Entry.valid (a : Entry) : Bool :=
  a.action.isSome && [a.account, a.membership, a.target, a.grant, a.request].all isId &&
    (a.delegation == "" || isId a.delegation) && isDigest a.binding &&
    (if a.category = some .live then a.grant == a.request else !(a.stage == some .served && a.grant == a.request))

/-- `SensitiveAccess.Event`: what the trail keeps. The digest is over all the facts of the entry. -/
structure Line where
  operation : String
  actor : String
  delegation : String
  action : String
  target : String
  targetId : String
  reason : String

def Entry.line (a : Entry) : Option Line :=
  if a.valid then some ⟨a.request, a.account, a.delegation, a.action.getD "", (a.category.map (·.target)).getD "",
    a.target, "member.authorized"⟩ else none

theorem one_action_for_each (c c' : Category) (s s' : Stage) :
    (c.action s).isSome = true → c.action s = c'.action s' → c = c' ∧ s = s' := by
  cases c <;> cases s <;> cases c' <;> cases s' <;> decide

/-- The action of a stored line says which private item it was and whether it left: two different kinds never share
one, and a position has no line that only grants a link. -/
@[rule "B-BR-EMP-207"]
theorem the_action_of_a_line_says_the_category_and_the_stage (a b : Entry) (l m : Line) (ha : a.line = some l)
    (hb : b.line = some m) (same : l.action = m.action) : a.category = b.category ∧ a.stage = b.stage := by
  simp only [Entry.line, Option.ite_none_right_eq_some, Option.some.injEq] at ha hb
  obtain ⟨va, rfl⟩ := ha
  obtain ⟨vb, rfl⟩ := hb
  simp only [Entry.valid, Bool.and_eq_true, Option.isSome_iff_exists] at va vb
  obtain ⟨⟨⟨⟨⟨x, hx⟩, _⟩, _⟩, _⟩, _⟩ := va
  obtain ⟨⟨⟨⟨⟨y, hy⟩, _⟩, _⟩, _⟩, _⟩ := vb
  simp only [hx, hy, Option.getD_some] at same
  subst same
  obtain ⟨c, s, _⟩ := a
  obtain ⟨c', s', _⟩ := b
  simp only [Entry.action, Option.bind_eq_some_iff] at hx hy
  obtain ⟨i, rfl, j, rfl, hx⟩ := hx
  obtain ⟨i', rfl, j', rfl, hy⟩ := hy
  have same := one_action_for_each i i' j j' (by simp [hx]) (by rw [hx, hy])
  exact ⟨congrArg some same.1, congrArg some same.2⟩

/-- No category stands in for another one: each has its own permission, and so its own check before the read. -/
@[rule "B-BR-EMP-207"]
theorem no_two_categories_share_a_permission (a b : Category) (same : a.permission = b.permission) : a = b := by
  cases a <;> cases b <;> simp_all [Category.permission]

/-- The line of a content that left through a link names the link, which is another request. Only a position, which
has no link, names itself. -/
@[rule "B-BR-EMP-207"]
theorem content_that_left_names_the_link_it_used (a : Entry) (ok : a.valid = true) (served : a.stage = some .served) :
    a.grant = a.request ↔ a.category = some .live := by
  simp only [Entry.valid, Bool.and_eq_true] at ok
  have link := ok.2
  by_cases live : a.category = some .live
  · simp only [live, ite_true, beq_iff_eq] at link; simp [live, link]
  · simp only [live, ite_false, served, beq_self_eq_true, Bool.true_and, Bool.not_eq_true', beq_eq_false_iff_ne] at link
    simp [live, link]

/-- Whatever the caller puts in the entry, only identifiers and a digest pass: a name, an address, a coordinate, a
token or the content itself has no field where it fits. -/
@[rule "B-BR-EMP-209"]
theorem an_entry_is_only_references_and_a_digest (a : Entry) (ok : a.valid = true) :
    (∀ text ∈ [a.account, a.membership, a.target, a.grant, a.request], isId text = true) ∧
      (a.delegation = "" ∨ isId a.delegation = true) ∧ isDigest a.binding = true := by
  simp only [Entry.valid, Bool.and_eq_true, List.all_eq_true, Bool.or_eq_true, beq_iff_eq] at ok
  exact ⟨ok.1.1.1.2, ok.1.1.2, ok.1.2⟩

/-- Every text of the entry and of its line is short and made only of the characters of identifiers and codes. -/
@[rule "B-BR-EMP-209"]
theorem no_field_can_hold_content (a : Entry) (ok : a.valid = true) :
    ∀ text ∈ [a.account, a.membership, a.target, a.grant, a.request, a.binding, a.delegation],
      text.toList.length ≤ 64 ∧ ∀ c ∈ text.toList, plain c = true := by
  obtain ⟨ids, delegation, digest⟩ := an_entry_is_only_references_and_a_digest a ok
  have bound : a.binding.toList.length ≤ 64 ∧ ∀ c ∈ a.binding.toList, plain c = true := by
    simp only [isDigest, Bool.and_eq_true, beq_iff_eq, List.all_eq_true] at digest
    exact ⟨by omega, fun c mem => hex_plain c (digest.2 c mem)⟩
  have given : a.delegation.toList.length ≤ 64 ∧ ∀ c ∈ a.delegation.toList, plain c = true := by
    rcases delegation with none_ | id
    · simp [none_]
    · exact id_small _ id
  intro text mem
  by_cases reference : text ∈ [a.account, a.membership, a.target, a.grant, a.request]
  · exact id_small _ (ids text reference)
  · simp only [List.mem_cons, List.not_mem_nil, or_false, not_or] at mem reference
    rcases mem with h | h | h | h | h | rfl | rfl
    · exact absurd h reference.1
    · exact absurd h reference.2.1
    · exact absurd h reference.2.2.1
    · exact absurd h reference.2.2.2.1
    · exact absurd h reference.2.2.2.2
    · exact bound
    · exact given

/-! ### Cases -/

def id3 : String := "7b0e2a54-0000-4000-8000-000000000003"
def sampleEntry : Entry :=
  { category := some .document, stage := some .served, account := id1, membership := id2, target := id3, grant := id2,
    request := id1, binding := digest1 }

def entryCases : Array Json := Id.run do
  let mut out := #[]
  let one (category stage : String) (a : Entry) :=
    vector (Json.mkObj [("category", category), ("stage", stage), ("account", a.account),
        ("membership", a.membership), ("target", a.target), ("grant", a.grant), ("request", a.request),
        ("binding", a.binding), ("delegation", a.delegation)])
      (match a.line with
        | none => Json.mkObj [("stored", false)]
        | some l => Json.mkObj [("stored", true), ("operation", l.operation), ("actor", l.actor),
            ("delegation", l.delegation), ("action", l.action), ("target", l.target), ("targetId", l.targetId),
            ("reason", l.reason)])
  let categories := Category.all.map (fun c => (some c, c.code)) ++ [(none, ""), (none, "CONTACT_LIST")]
  let stages := [(some Stage.issued, "ISSUED"), (some Stage.served, "SERVED"), (none, ""), (none, "OPENED")]
  for (category, written) in categories do
    for (stage, name) in stages do
      for grant in [id1, id2] do
        for delegation in ["", id3] do
          out := out.push (one written name { sampleEntry with category, stage, grant, delegation })
  for text in "" :: digest1 :: strangers do
    for a in [{ sampleEntry with account := text }, { sampleEntry with membership := text },
        { sampleEntry with target := text }, { sampleEntry with grant := text }, { sampleEntry with request := text },
        { sampleEntry with binding := text }, { sampleEntry with delegation := text }] do
      out := out.push (one "DOCUMENT_CONTENT" "SERVED" a)
  return out

def vectors : List Vectors := [⟨"emp2/trail-entry", ["B-BR-EMP-207", "B-BR-EMP-209"], entryCases⟩]

end Abastevo.Emp2Trail
