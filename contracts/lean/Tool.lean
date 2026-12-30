import Abastevo.All
import Lean.Util.CollectAxioms
import Lean.Elab.Command

/-!
`lake env lean Tool.lean` refuses a proof that is unfinished or that rests on
anything but Lean's own axioms, and prints every proved rule as JSON.
`lake env lean --run Tool.lean DIR` writes the cases for the product.
-/

open Lean Abastevo

/-- What a finished proof may rest on. `sorryAx` and `Lean.ofReduceBool` are out. -/
def allowedAxioms : List Name := [``propext, ``Classical.choice, ``Quot.sound]

run_cmd
  let mut rows : Array Json := #[]
  for proof in ruleProofs.getState (← getEnv) do
    let refused := (← collectAxioms proof.theoremName).filter (!allowedAxioms.contains ·)
    unless refused.isEmpty do
      logError m!"{proof.rule}: {proof.theoremName} rests on {refused.toList}"
    rows := rows.push (Json.mkObj [("rule", proof.rule), ("theorem", toString proof.theoremName)])
  IO.println (Json.arr rows).compress

def main (args : List String) : IO UInt32 := do
  let [dir] := args | do IO.eprintln "usage: lean --run Tool.lean DIR"; return 2
  for file in allVectors do
    let path := System.FilePath.mk dir / s!"{file.name}.json"
    if let some parent := path.parent then IO.FS.createDirAll parent
    let body := ",\n".intercalate (file.cases.map (·.compress)).toList
    IO.FS.writeFile path
      s!"\{\"model\":{(toJson file.name).compress},\"rules\":{(toJson file.rules).compress},\"cases\":[\n{body}\n]}\n"
  return 0
