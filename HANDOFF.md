# Handoff do Abastevo — 24/12/2026, atualizado às 07:45 (horário local, UTC-4)

Para a IA que vai continuar. Leia primeiro `AGENTS.md` na raiz do repositório.
Este ramo (`handoff/2026-12-24`) só guarda notas. **Nunca faça merge dele.**

Fale com o dono em português do Brasil, simples e curto. Código, documentos,
commits e pull requests em inglês.

## 1. Resumo

| Trabalho | Onde está | Situação |
|---|---|---|
| Primeira parte da noite (exclusão de conta, histórico de preços, comunidade) | PR 351, na `main` (`cbac6b587`) | No ar nos 2 servidores e na Google Play. **Falta conferir as páginas de histórico** |
| Segunda parte (alertas, trabalhos agendados das empresas, exportação dos dados da pessoa) | PR 357, ramo `night/release2-coins`, `02271a88b` (inclui o conserto das visitas das Moedas, `d81e96fe4`) | Código pronto e desligado por padrão. **Faltam uma revisão, os testes do GitHub e o merge** |
| Conserto de testes que falhavam por acaso (sessão `93249cef-1351-4365-84a3-6a7559e15d82`) | Ramo `claude/modest-mahavira-921034`, `0e3deeabf`, sem PR | Pronto e testado. **Falta entrar na `main`** |
| Segundo fator do painel de administração | PR 352, rascunho, ramo `night/secondfactor`, `85eaba07a` | **Não publicar** sem o dono presente |

Todos os outros ramos `night/*` já estão contidos na `main` ou em
`night/release2-coins`. Não é preciso buscá-los.

## 2. Regras que não podem ser quebradas

- **Merge na `main` publica tudo**: instala nos dois servidores e envia o
  Android a 100 % na Google Play. O dono autorizou publicar durante a missão
  desta noite. Na conversa nova, peça de novo a confirmação dele antes do merge.
- Todos os testes do PR verdes, no commit exato que vai entrar. A proteção do
  GitHub só obriga `Quick verification`; a regra do projeto pede também
  `backend` e `CI`. O ramo precisa conter a `main`.
- PR em rascunho não roda os testes.
- Merge: `gh pr merge N --merge --match-head-commit <sha completo>`.
- Nada de force push, `--no-verify`, merge de administrador ou teste enfraquecido.
- O repositório é **público**: nenhum segredo, dado pessoal, endereço de
  servidor, foto de produção ou material de treino de OCR.
- Só o dono: ligar chaves nos servidores, mudar configuração, credenciais ou
  arquivos instalados à mão, e escrever no banco de produção.
- `gh pr edit` falha neste repositório. Use
  `gh api -X PATCH repos/AlexandreZanata/Abastevo/pulls/N -F body=@arquivo`.

## 3. O que fazer, em ordem

### Passo 1 — Conferir as páginas de histórico (a partir das 08:00)

O servidor exporta a cada 6 horas; a próxima é às **08:00** e depois ele
reconstrói o site inteiro. A previsão, não garantida, é entre 08:30 e 09:15.
Às 07:35 as páginas ainda respondiam 404, como esperado.

1. Esperar `https://abastevo.com.br/precos/gasolina-comum/historico/` dar 200.
2. Conferir `/precos/{combustível}/historico/{uf}/` e o `noindex` de
   `/precos/boletim-gasolina/{data}/`.
3. Comparar um valor de cidade, um de estado e um do Brasil com os dados
   públicos da mesma semana.
4. Conferir que o worker não reiniciou. Limite de memória: 1 GiB; a
   reconstrução já chegava perto de 640 MiB antes desta versão.
5. Comparar as 24 páginas públicas com o retrato de antes
   (`urls.py compare`, seção 6).

Se nada mudar até as 10:00, procurar a causa nas agendas
`enterprise-export-reconcile` (6 h) e `enterprise-portal-refresh` (15 min), em
`backend/cmd/worker/main.go`. Se algo piorar,
`ANPFUEL_ENTERPRISE_EXPORT_PRICE_HISTORY=false` no worker devolve o site
anterior. Quem muda isso no servidor é o dono.

**Não publique nada durante a reconstrução.** O deploy reinicia o worker e
joga o trabalho dele fora.

### Passo 2 — Juntar os testes consertados ao PR 357

Recomendo juntar os dois, porque cada merge na `main` é uma publicação inteira,
e os mesmos testes podem falhar por acaso no 357. A junção foi simulada e não
tem conflito.

```bash
git fetch origin
git switch night/release2-coins
git merge --no-ff origin/claude/modest-mahavira-921034
git push origin night/release2-coins
```

Se o dono preferir separado, abra um PR só com o ramo dos testes.

### Passo 3 — Revisão que falta no PR 357

Peça uma revisão independente de `3c709d00a..f759eca7c`. São cinco correções
que ninguém revisou depois de prontas, mais a junção:

| Commit | O que fez | Onde olhar |
|---|---|---|
| `7dc4a2814` | Grava o desligamento do aparelho quando a conta é excluída | `account/adapters/pgstore.go` |
| `6f546b654` | Decide uma vez por vínculo o momento da troca de dono na exportação | `privacy/adapters/account_export_sections.go` |
| `eb7ef7ecf` | Teste das três ligações que descartam uma exportação pronta | `cmd/api/account_export_erasure_integration_test.go` |
| `f4840d266` | Trava a conta antes do vínculo ao ligar e desligar aparelho | `account/adapters/pgstore.go` |
| `9469b3ca8` | Trava a conta antes da linha de consentimento nas leituras do diário | `ledger/adapters/owner.go` |

Pontos a provar:
- a exportação nunca mostra dado de quem usou o aparelho antes;
- `f4840d266` e `9469b3ca8` **valem com tudo desligado** e não podem mudar
  nenhuma resposta aos apps instalados;
- as três linhas `DiscardExports` continuam em `backend/cmd/api/main.go`.

Depois disso entrou `d81e96fe4`, a pedido da sessão das Moedas: uma visita cuja
gravação falhou passa de 5 tentativas em minutos para 24 em quase 20 horas, e é
gravada mesmo se o programa for desligado no meio. Mexe em 9 arquivos, sem
migração nem mudança de API. Aquela sessão informou duas revisões independentes.

### Passo 4 — Testes e merge do PR 357

1. Se a `main` andou, juntar `origin/main` no ramo e enviar.
2. Esperar todos os testes verdes no commit final.
3. Guardar o retrato das respostas públicas antes (seção 6).
4. Confirmar com o dono e fazer o merge.
5. Depois: mesmo commit nos dois servidores, migração `000420` aplicada nos
   dois, nenhum reinício, respostas públicas iguais e Play concluída.

Migrações `000400` a `000403`, `000410` e `000420` só acrescentam; a versão
anterior funciona com elas.

Chaves, todas **desligadas** por padrão:
`ANPFUEL_ALERT_EVALUATION_ENABLED`,
`ANPFUEL_ENTERPRISE_SCHEDULED_WORK_ENABLED`,
`ANPFUEL_ACCOUNT_EXPORT_ENABLED`.

### Passo 5 — Fechar

Entregar ao dono a lista da seção 5.

## 4. O que foi testado e o que não foi

**PR 357**
- Passou no commit final, `02271a88b`: `scripts/check-backend-fast.sh` (compilação,
  análise, todos os testes de unidade, contrato da API, busca de segredos).
- Passou também nele, com banco real e `-race`: Moedas, conta e permissões do
  banco. O teste de conta que tinha falhado por computador sobrecarregado
  (`TestTheCountryCreatesMoreThanAHundredAccountsAnHour`) agora passa.
- `cmd/worker` com banco: 5 testes não rodam neste computador porque faltam os
  programas em Rust que o GitHub compila (`tools/station-prep`). Os demais passam.
- Passou com banco real e `-race` antes da junção (`9469b3ca8`): diário, cópia
  na nuvem, privacidade, permissões do banco, painel, assinatura e pagamentos.
- Empresas (`organization/adapters`): passou dos 12 minutos e **não terminou**.
  Outra execução falhou por faltar o armazenamento de teste
  (`ANPFUEL_TEST_STORAGE_ENDPOINT`). **Sem resultado válido depois da junção.**
- Não rodaram depois das cinco correções: os testes de integração de `cmd/api`.
- Quem resolve essas lacunas são os testes do GitHub no 357. Eles recomeçaram
  com `02271a88b`; no commit anterior, 12 tinham passado, 15 rodavam e nenhum
  tinha falhado.
- A primeira revisão da junção achou um ponto grave e três menores; todos já
  tinham correção em `night/release2` e entraram em `f759eca7c`. A segunda
  revisão foi interrompida sem parecer.

**Testes que falhavam por acaso** — só arquivos de teste mudaram

| Commit | Teste | Antes, com atraso forçado | Depois |
|---|---|---|---|
| `aa9d03cad` | `infra/deploy/agent/tests/test-agent.sh`, retomada após queda | 10 de 408 falhavam | 408 de 408 |
| `7d12a5810` | `TestOrganizationSyncLateSourceDenialWithholdsCommittedPrefix` | falhava 5 de 5 | 10 de 10, e 100 de 100 sem atraso |
| `0e3deeabf` | `test-agent.sh`, "concurrent lock defers" | 2 de 408 falhavam | 408 de 408, com e sem atraso |

Não rodou: a bateria completa do GitHub neste ramo, porque ele não tem PR.

**Segundo fator (352)**: faltam o teste das telas num navegador com a função
ligada, renumerar as regras (hoje repetem números usados pelo 357) e gerar de
novo as permissões do banco. Está em conflito com a `main`.

## 5. Decisões do dono

- **Alertas:** o alerta do servidor substitui ou soma ao alerta local do
  Android? Corrigir antes o texto do iPhone que diz que o serviço não existe.
- **Empresas:** confirmar (a) aviso de pendência sem responsável após 15 dias;
  (b) o papel AUDITOR pode agendar relatório; (c) empresa com plano vencido
  continua recebendo os já agendados. Antes de ligar, esperar as abas antigas
  do painel recarregarem.
- **Exportação dos dados da pessoa:** antes de ligar, instalar à mão os
  arquivos novos de backup nos dois servidores (`docs/operations/backup.md`).
  Nenhuma tela chama a função ainda.
- **Nome público ofensivo:** nenhum papel tem a permissão nova
  `accounts.names`; o dono precisa conceder.
- **Memória do worker:** sugestão de subir o limite de 1 GiB para 1,5 GiB.
- **Consenso v3 da comunidade:** só observa, desligado. Ligar exige fotos reais
  rotuladas.
- **Segundo fator:** publicar com tempo e com os códigos de recuperação guardados.
- **Endereço do histórico por estado:** ficou
  `/precos/{combustível}/historico/{uf}/`; difícil de mudar depois de indexado.

## 6. Ferramentas neste computador

Pasta da missão: `/data/dev/tmp/abastevo-noite` (vale só se a outra IA rodar
neste mesmo computador).

- `source env.sh other` prepara o ambiente em `wt-other`, que está no ramo
  `night/release2-coins`. `pg up` e `pg down` ligam e removem um banco
  descartável. `heavy <comando>` evita sobrecarregar a máquina.
- `python3 -I bin/urls.py compare reports/urls-before-351.json`
- `bin/watch-release <sha completo>` acompanha a instalação nos dois servidores.
- `reports/` tem o relatório de cada unidade e `DECISOES.md` as dúvidas.
- O ramo dos testes está em `.claude/worktrees/modest-mahavira-921034`.

Erro antigo de documento, não corrigido: `docs/operations/monitoring.md` diz que
`verify-evidence` espera 1, 4, 15 e 40 minutos; o código
(`evidence/adapters/jobs/verify.go`) usa 1, 4, 10 e 30.

Defeito antigo, não causado por este trabalho: com
`ANPFUEL_TEST_RUNTIME_GRANTS=script`, testes de `organization`, `orgexport`,
`membership` e `document` falham também na `main`. O GitHub não usa esse modo.

## 7. Outros trabalhos em andamento, de outras sessões

PRs 354 (localização), 355 (equivalência com iPhone) e 356 (Moedas) têm dono
próprio; não mexa. 354 e 355 não conflitam com o 357. O **356 conflita em dois
arquivos**: quem entrar por último resolve. O programa de Moedas está no ar,
desligado.
