import Lean
import Abastevo.All

/-!
`lake env lean --run Tool.lean audit` prints every proved rule as JSON and fails
when a proof is unfinished. `… vectors DIR` writes the cases for the product.
-/

open Lean Abastevo

/-- What a finished proof may rest on. `sorryAx` and `Lean.ofReduceBool` are out. -/
def allowedAxioms : List Name := [``propext, ``Classical.choice, ``Quot.sound]

unsafe def audit : IO UInt32 := do
  initSearchPath (← findSysroot)
  enableInitializersExecution
  let env ← importModules #[{ module := `Abastevo.All }] {} (loadExts := true)
  let mut wrong := 0
  let mut rows : Array Json := #[]
  for proof in ruleProofs.getState env do
    let ctx : Core.Context := { fileName := "<audit>", fileMap := default }
    let (axioms, _) ← (collectAxioms proof.theoremName : CoreM (Array Name)).toIO ctx { env }
    let refused := axioms.filter (!allowedAxioms.contains ·)
    unless refused.isEmpty do
      wrong := wrong + 1
      IO.eprintln s!"{proof.rule}: {proof.theoremName} rests on {refused}"
    rows := rows.push (Json.mkObj [("rule", proof.rule), ("theorem", toString proof.theoremName)])
  IO.println (Json.arr rows).pretty
  return if wrong == 0 then 0 else 1

def writeVectors (dir : System.FilePath) : IO UInt32 := do
  for file in allVectors do
    let path := dir / s!"{file.name}.json"
    if let some parent := path.parent then IO.FS.createDirAll parent
    let lines := file.cases.map (·.compress)
    let body := ",\n".intercalate lines.toList
    IO.FS.writeFile path
      s!"\{\"model\":{(toJson file.name).compress},\"rules\":{(toJson file.rules).compress},\"cases\":[\n{body}\n]}\n"
  return 0

unsafe def main : List String → IO UInt32
  | ["audit"] => audit
  | ["vectors", dir] => writeVectors dir
  | _ => do IO.eprintln "usage: Tool.lean audit | vectors DIR"; return 2
