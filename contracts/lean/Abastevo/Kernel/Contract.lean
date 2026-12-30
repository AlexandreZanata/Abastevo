import Lean.Attributes
import Lean.Data.Json

/-!
The link between a written business rule, its model and the code.

* `@[rule "B-BR-…"]` marks the theorem that proves a rule. The audit lists
  them and refuses a proof that rests on anything but Lean's own axioms.
* `Vectors` are the cases that the model answers. The tests of the product
  replay them against the real function, so the code and the model cannot
  drift apart in silence.
-/

namespace Abastevo

open Lean

/-- One rule and the theorem that proves it. -/
structure RuleProof where
  rule : String
  theoremName : Name
  deriving Inhabited

initialize ruleProofs : SimplePersistentEnvExtension RuleProof (Array RuleProof) ←
  registerSimplePersistentEnvExtension {
    addEntryFn := Array.push
    addImportedFn := fun imported => imported.foldl (· ++ ·) #[]
  }

/-- The shape of a rule identifier: `B-BR-FOR-20`, `BR-TEN-001`, `BO-01`. -/
def isRuleId (id : String) : Bool :=
  let parts := (id.splitOn "-").map String.toList
  let number := parts.getLastD []
  decide (2 ≤ parts.length) && (number.headD 'x').isDigit &&
    parts.dropLast.all fun part => !part.isEmpty && part.all fun c => c.isUpper || c.isDigit

syntax (name := ruleAttr) "rule" str+ : attr

initialize registerBuiltinAttribute {
  name := `ruleAttr
  descr := "the theorem proves these business rules"
  applicationTime := .afterTypeChecking
  add := fun decl stx _ => do
    let `(attr| rule $ids:str*) := stx | throwError "rule: expected the rule identifiers"
    unless (← getConstInfo decl) matches .thmInfo _ do
      throwError "rule: {decl} is not a theorem"
    for id in ids do
      unless isRuleId id.getString do
        throwErrorAt id "rule: {id.getString} is not a rule identifier"
      modifyEnv fun env => ruleProofs.addEntry env ⟨id.getString, decl⟩
}

/-- The cases of one modelled function, written to `<name>.json`. -/
structure Vectors where
  /-- `area/function`, also the path of the file. -/
  name : String
  /-- The rules that the function decides. -/
  rules : List String
  cases : Array Json

/-- One case: the input that the code receives and the answer of the model. -/
def vector (input output : Json) : Json := Json.mkObj [("in", input), ("out", output)]

end Abastevo
