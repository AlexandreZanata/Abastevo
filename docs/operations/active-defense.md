# Active defence: install, switch and stop

How the owner turns the [active defence](../security/active-defense.md) on and
off. What to do during an incident: [incident response](../security/incident-response.md).
Thresholds and addresses stay in the owner's private folder, never here.

Every command runs on **both** servers, as an operator with `sudo`. The mode has
two switches, and the lower one counts: the highest mode allowed (a Secret on
each server) and the mode chosen in the backoffice (one value for both).

## Stop everything

Fastest first. Each line works without the ones after it.

1. Backoffice, area **Defesa**, `Parar tudo`. It reaches both servers in up to 20
   seconds. A server that the area shows without news did not receive the order:
   run line 2 on it, or its measures end only at their own time.
2. On each server. It needs neither the database nor the backoffice:

   ```bash
   sudo k3s kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c api -- /ops defense stop
   ```

   The answer says two things: that this process stopped, and whether `off` was
   stored for the other server too. When it was not, this process stays stopped,
   but a restart would read the old choice again, so run line 3 as well.
3. For good, also across restarts. It restarts the API, with no interruption:

   ```bash
   sudo k3s kubectl -n abastevo-temp patch secret abastevo-defense -p '{"stringData":{"ANPFUEL_DEFENSE_MODE":"off"}}'
   ```

   ```bash
   sudo k3s kubectl -n abastevo-temp rollout restart deploy/abastevo-temp-api
   ```

Stopping ends every measure at once and nothing else changes: allowances, rooms,
attempt limits and the edge go on. After line 2 the defence comes back only when
somebody chooses a mode again in the backoffice.

## Install

The release brings the code and migration `000491` by itself, with everything off.
The rest is by hand, because a release changes only the images.

1. **Files.** In a private folder of the server (`0700`, owned by root), put the
   policy (`policy.json`) and the networks that are never slowed (`exempt.txt`, one
   per line): the addresses of both servers and the published ranges of the search
   engines. Cloudflare and private networks are already in the code.
2. **Secret**, equal on both servers. It starts at `observe`, which slows nobody:

   ```bash
   sudo k3s kubectl -n abastevo-temp create secret generic abastevo-defense --from-literal=ANPFUEL_DEFENSE_MODE=observe --from-file=ANPFUEL_DEFENSE_POLICY=/root/abastevo-defense/policy.json --from-file=ANPFUEL_DEFENSE_EXEMPT=/root/abastevo-defense/exempt.txt
   ```

3. **Variables of the Deployment.** Take only these from the manifest, so nothing
   else of the live Deployment changes. On the computer with the repository:

   ```bash
   jq '{spec:{template:{spec:{containers:[.spec.template.spec.containers[]|{name,env:[.env[]|select(.name|test("^ANPFUEL_(DEFENSE_|MONITORING_WEBHOOK$)"))]}]}}}}' infra/k8s/staging/api-deployment.yaml > defense-env.json
   ```

   Copy the file to each server, then on the second server first:

   ```bash
   sudo k3s kubectl -n abastevo-temp patch deploy abastevo-temp-api --type strategic --patch-file defense-env.json
   ```

   ```bash
   sudo k3s kubectl -n abastevo-temp rollout status deploy/abastevo-temp-api --timeout=300s
   ```

   The variables are optional: without the Secret they stay unset, which is `off`.
4. **Same on both.** `replica.sh settings` must give the same lines on the two
   servers ([two servers](two-servers.md)). A difference stops a change of the
   primary.
5. **Check.** `/ops defense status` answers `mode: off (chosen)` until a mode is chosen, and the
   area Defesa shows both servers. When it says that the configuration has an
   error, the log of the API names the field:

   ```bash
   sudo k3s kubectl -n abastevo-temp logs deploy/abastevo-temp-api -c api --since=10m | grep '"code":"defense'
   ```

6. **Notice.** In Defesa, `IA e avisos`, send the test notice and see it on the
   phone. It uses the route of the [monitoring](monitoring.md).
7. Make a new encrypted copy of the server keys, as after every change of a Secret.

## Switch

One step at a time. Raising the highest mode allowed needs the Secret and a restart
on both servers; choosing a mode up to it needs only the backoffice.

| Step | When | How |
|---|---|---|
| `observe` | After the installation | Choose `Só observar`. Read *Quão perto do limite cada regra chegou* every few days |
| Correct the policy | A rule passes about half of its limit on ordinary days | New `policy.json` in the Secret of both servers, restart |
| Publish the paragraph below | Before the first mode that touches a person | Public policy, new version, acceptance in the apps |
| Decide about shared addresses | Before the first mode that touches a person | Read [the limits](../security/active-defense.md#7-limits-of-this-design): people behind the address of an attacker may wait. Keep `alone` empty in the policy when that is not acceptable |
| `suggest` | Two weeks of `observe` in which no ordinary day opened an incident that could slow somebody | Highest mode `suggest` in the Secret, restart, choose `Sugerir` |
| `act` | One month of `suggest`, or a real attack in which every suggestion was right | Highest mode `act`, restart, choose `Agir` |

Judge every incident with `Ataque de verdade` or `Alarme falso`: without the answers
nobody knows whether the rules are right. One false alarm that slowed people sends
the mode one step back.

To raise the highest mode allowed:

```bash
sudo k3s kubectl -n abastevo-temp patch secret abastevo-defense -p '{"stringData":{"ANPFUEL_DEFENSE_MODE":"suggest"}}'
```

```bash
sudo k3s kubectl -n abastevo-temp rollout restart deploy/abastevo-temp-api
```

A restart empties the counts and ends the measures in force. During an attack,
choose a mode in the backoffice instead.

### Paragraph of the privacy policy

Observing keeps an address only in memory, as the limits of today already do.
Slowing one connection by its behaviour, and sending counts to an AI provider, must
be in the public policy first. It is a new version of the policy, so the site and
both apps change together; join it to the next planned change of the policy.

> Para proteger o serviço, o servidor conta na memória as consultas e as
> tentativas de acesso de cada conexão e pode tornar mais lentas, por tempo
> limitado, as que passam muito do uso comum. Guardamos por até 180 dias o
> registro do ocorrido, com totais, horários e estado aproximado, sem o endereço
> IP, e um serviço de inteligência artificial pode receber só esses totais para
> sugerir a causa.

## AI provider (optional)

The defence works the same without it. Before turning one on, the owner reads and
accepts the terms of the provider, and uses a **prepaid balance without automatic
top-up**: that is the one ceiling that no error of ours can pass.

`ANPFUEL_DEFENSE_AI_PROVIDERS` is a JSON list, at most four, asked in this order:

```json
[{"name": "opencode-go", "format": "decisions",
  "url": "https://opencode.ai/inference/go/systemone/v1/systemone",
  "model": "jev-1.14", "key_env": "ANPFUEL_DEFENSE_AI_KEY",
  "timeout_seconds": 20, "input_usd_per_million": 0.042,
  "daily_usd": 0.05, "monthly_usd": 1, "daily_calls": 20}]
```

| Field | Meaning |
|---|---|
| `format` | `decisions`, `openai` (any address compatible with chat completions) or `anthropic` (messages) |
| `url` | The complete address, `https` only |
| `key_env` | The **name** of the variable with the key: `ANPFUEL_DEFENSE_AI_KEY`, or `ANPFUEL_DEFENSE_AI_KEY_2` for the second one |
| prices | Dollars for a million tokens. Also for a free model: the ceiling counts with them |
| `daily_usd`, `monthly_usd`, `daily_calls` | Ceilings of this provider, reserved before each call |

Type the key on the server; it is not shown and stays out of the history. One
Secret, on both servers:

```bash
read -rsp 'Key: ' KEY; echo; printf %s "$KEY" | sudo k3s kubectl -n abastevo-temp create secret generic abastevo-defense-ai --from-file=ANPFUEL_DEFENSE_AI_PROVIDERS=/root/abastevo-defense/providers.json --from-file=ANPFUEL_DEFENSE_AI_KEY=/dev/stdin; unset KEY
```

```bash
sudo k3s kubectl -n abastevo-temp rollout restart deploy/abastevo-temp-api
```

Then, in Defesa, `Testar a IA`. The test uses an invented incident and costs a
fraction of a cent. Only after a good answer choose `Ligar os palpites automáticos`.
A provider that charged more than expected stays out until the next day (UTC).

To change the provider, a ceiling or a key, edit the Secret on both servers and
restart as above. To end it, delete the Secret and restart.

## Look from the server

```bash
sudo k3s kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c api -- /ops defense status
```

`/ops defense clients` lists the connections of recent incidents, slowed or only
watched, **with their addresses**. It is the only place that shows them: do not
paste it anywhere, and take it as evidence only for a real incident. The memory
forgets them some hours after the incident ends, and at once when the defence is
turned off: save the list before.

## Problems

| Sign | Cause | Do |
|---|---|---|
| Defesa says `Sem notícias` | The API restarted, or lost the primary database | Indicadores and the host check first; the defence is not the cause |
| `Parada em um servidor`, "falhou várias vezes" | The defence turned itself off after repeated errors | Read the log (`defense.`), report the defect, restart later |
| People complain of slowness and an incident is open | A shared address passed a limit | `Liberar`, mark `Alarme falso`, go back to `Sugerir`, correct the policy |
| Defesa says that the memory was full | More connections at one time than the defence follows, usually an attack from many addresses | The totals still count everybody: follow [overload](overload.md) and use the edge |
| The log says `defense` with an unknown mode | The variable of the mode has a typing error, so it counts as `off` | Correct the Secret on both servers, restart |
| Notices do not arrive | Address of the notices missing in the worker, or the worker is stopped | Step 3 of the installation, then the test |
| `Sem palpite` | The words after it say why: ceiling, key, balance, time | Nothing else depends on it |
| A change of the primary refuses the settings | The Secrets differ | Make them equal, or delete them on both |

## Undo the installation

Stop, delete the Secrets `abastevo-defense` and `abastevo-defense-ai` on both
servers and restart. The tables stay empty of new rows and the old ones leave by
their terms ([retention](../security/retention.md)).
