import Abastevo.Rules.Access

/-! When the panel offers the file of a document (`docs/enterprise/contract.md`, B-BR-EMP-507). Assignments and
records are the ones of `Access`. -/

namespace Abastevo.Emp5Content

open Lean AccessCatalog Access

def content : Row := rowOf "doc.document.view_content"

/-- The company as a whole: nobody wrote it and it belongs to no part. -/
def theCompany : Record := {}

/-- `ContextHints`, for the content of documents. -/
def hint (member now : Nat) (grants : List Grant) : Bool :=
  match answer content member now theCompany grants with
  | .roles _ => true
  | _ => false

/-- Who may open every document of the company. -/
def readers : List Role := [.owner, .admin, .fleetManager, .finance, .approver]

theorem hint_iff (member now : Nat) (grants : List Grant) :
    hint member now grants = true ↔ allows content member now theCompany grants := by
  unfold hint allows
  cases answer content member now theCompany grants <;> simp

theorem cells (role : Role) :
    (content.cell role).needs = [] ∧ ((content.cell role).coverage = .assigned ↔ role ∈ readers) := by
  have checked : Role.all.all (fun role => decide ((content.cell role).needs = [] ∧
      ((content.cell role).coverage = .assigned ↔ role ∈ readers))) = true := by decide +kernel
  simpa using List.all_eq_true.mp checked role role.mem_all

/-- The right of an assignment is over the whole company only with one of the five roles; a passed one needs it at the
person who passed it too. -/
theorem assigned_iff (g : Grant) :
    (g.cell content).needs = [] ∧ ((g.cell content).coverage = .assigned →
      g.role ∈ readers ∧ ∀ s, g.source = some s → s.role ∈ readers) := by
  unfold Grant.cell
  cases e : g.source with
  | none => exact ⟨(cells g.role).1, fun h => ⟨(cells g.role).2.mp h, by simp⟩⟩
  | some s =>
    simp only [delegatedCell]
    split
    · rename_i h
      simp only [Bool.and_eq_true, beq_iff_eq] at h
      exact ⟨(cells g.role).1, fun _ => ⟨(cells g.role).2.mp h.1.1.2, by
        intro s' same; cases same; exact (cells s.role).2.mp h.1.2⟩⟩
    · exact ⟨rfl, by simp⟩

/-- The file is offered only to a person who holds now one of the five roles for the whole company. A role over one
unit, over own records, that ended or that is of a colleague offers nothing. -/
@[rule "B-BR-EMP-507"]
theorem the_file_is_offered_only_with_a_role_for_the_company (member now : Nat) (grants : List Grant)
    (person : member ≠ 0) (h : hint member now grants = true) :
    ∃ g ∈ grants, g.member = member ∧ g.live now = true ∧ g.scope = .org ∧ g.role ∈ readers ∧
      ∀ s, g.source = some s → s.role ∈ readers := by
  obtain ⟨-, -, g, mem, opens⟩ := (allows_iff _ _ _ _ _).mp ((hint_iff member now grants).mp h)
  simp only [Grant.opens, Bool.and_eq_true, beq_iff_eq, bne_iff_ne, Bool.or_eq_true] at opens
  obtain ⟨⟨⟨⟨⟨mine, live⟩, some_⟩, reach⟩, own⟩, -⟩ := opens
  have stranger : theCompany.own member = false := by simp [theCompany, Record.own, Ne.symm person]
  have whole : (g.cell content).coverage = .assigned := by
    cases c : (g.cell content).coverage with
    | denied => exact absurd c some_
    | assigned => rfl
    | own => simp [c, stranger] at own
  obtain ⟨role, source⟩ := (assigned_iff g).2 whole
  refine ⟨g, mem, mine, live, ?_, role, source⟩
  cases s : g.scope <;> simp [Grant.reaches, s, theCompany, Scope.structural, Record.own, Ne.symm person] at reach ⊢

/-- What is offered is also answered: with the hint the same person may open the file of every document of the company,
whoever sent it and whatever unit it belongs to. -/
@[rule "B-BR-EMP-507"]
theorem the_offer_is_never_refused_for_a_document_of_the_company (member now : Nat) (grants : List Grant)
    (person : member ≠ 0) (h : hint member now grants = true) (document : Record) (ours : document.company = 1) :
    allows content member now document grants := by
  obtain ⟨-, here, g, mem, opens⟩ := (allows_iff _ _ _ _ _).mp ((hint_iff member now grants).mp h)
  refine (allows_iff _ _ _ _ _).mpr ⟨ours, here, g, mem, ?_⟩
  simp only [Grant.opens, Bool.and_eq_true, beq_iff_eq, bne_iff_ne, Bool.or_eq_true] at opens ⊢
  obtain ⟨⟨⟨⟨⟨mine, live⟩, some_⟩, reach⟩, own⟩, -⟩ := opens
  have stranger : theCompany.own member = false := by simp [theCompany, Record.own, Ne.symm person]
  have scope : g.scope = .org := by
    cases s : g.scope <;> simp [Grant.reaches, s, theCompany, Scope.structural, Record.own, Ne.symm person] at reach ⊢
  refine ⟨⟨⟨⟨⟨mine, live⟩, some_⟩, ?_⟩, ?_⟩, by simp [(assigned_iff g).1]⟩
  · simp [Grant.reaches, scope, Scope.structural]
  · rcases own with own | own
    · exact .inl own
    · simp [stranger] at own

/-! ### Cases -/

def case_ (fresh : Bool) (now : Nat) (grants : List Grant) : Json :=
  vector (Json.mkObj [("fresh", fresh), ("now", now), ("grants", Json.arr (grants.map (·.json)).toArray)])
    (toJson (hint 1 now grants))

def lead : Grant := grant .fleetManager

/-- The limits of the time, a colleague, a passed role, and several roles together. -/
def special : List (List Grant) := [
  [], [{ lead with since := 200 }], [{ lead with since := 201 }], [{ lead with until_ := some 200 }],
  [{ lead with until_ := some 201 }], [{ lead with ended := some 200 }], [{ lead with ended := some 201 }],
  [{ lead with member := 2 }], [{ lead with member := 2 }, grant .driver .self], [lead, grant .auditor],
  [grant .supervisor, grant .finance], [grant .admin .unit, grant .approver .costCentre],
  [{ grant .approver with until_ := some 300, source := some ⟨.owner, .org, 0⟩ }],
  [{ grant .supervisor with until_ := some 300, source := some ⟨.owner, .org, 0⟩ }]]

/-- The roles that a company gives over all of it, and the driver, whose role is over the own records. -/
def given : List Grant := [grant .owner, grant .admin, grant .fleetManager, grant .supervisor, grant .finance,
  grant .approver, grant .operationsStaff, grant .auditor, grant .driver .self]

def cases : Array Json :=
  ((given.map ([·])) ++
    ([Role.admin, .fleetManager, .supervisor, .finance, .approver].flatMap fun role =>
      [Scope.self, .unit, .costCentre, .team, .asset].map fun scope => [grant role scope]) ++ special
  |>.flatMap fun grants => [true, false].map fun fresh => case_ fresh 200 grants).toArray

def vectors : List Vectors := [⟨"emp5/document-content", ["B-BR-EMP-507"], cases⟩]

end Abastevo.Emp5Content
