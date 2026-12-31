import Abastevo.Rules.Forum
import Abastevo.Rules.ModuleHealth

-- Written by scripts/rule_contracts.py sync. Do not edit.
namespace Abastevo
def allVectors : List Vectors :=
  Forum.vectors ++
  ModuleHealth.vectors
end Abastevo
