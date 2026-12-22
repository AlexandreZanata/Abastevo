import { type CompanyTransport } from './api.js';
import { cents } from './expensereviews.js';
import { isUuid } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant } from './reviewqueue.js';

const ROOT = 'approvals/policy/', LARGEST = 1_000_000_000_000;
const whole = (v: unknown, max: number): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0 && v <= max;

// B-BR-EMP-746: from which amount a second and a third person approve. 0 is no limit.
export function parseApprovalLimits(v: Record<string, unknown>) {
  const { policy_revision: revision, default_levels: levels, second_from_centavos: second, third_from_centavos: third, changed_at: at } = v;
  check(whole(revision, Number.MAX_SAFE_INTEGER) && whole(levels, 3) && levels > 0 && whole(second, LARGEST) && whole(third, LARGEST) &&
    (third === 0 || second > 0 && third > second) && (revision ? instant(at) : at === undefined && second === 0));
  return { revision, levels, second, third, at: (at ?? '') as string };
}
type Limits = ReturnType<typeof parseApprovalLimits>;
interface State { limits: Limits | null }

export class ApprovalLimits extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: ApprovalLimits['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, ['org.settings.manage'], () => ({ limits: null }));
  }
  async #read(base: string, signal: AbortSignal) { return parseApprovalLimits(await this.api.privatePost(base + ROOT + 'read', {}, signal)); }
  async load() {
    if (this.locked) return;
    await this.run(async (base, signal) => {
      const limits = await this.#read(base, signal);
      return { limits, message: limits.second ? 'Alçadas da empresa consultadas.' : 'A empresa não tem um valor que exija outra aprovação.' };
    });
  }
  async save(from: { second: string; third: string }, operation: string) {
    const { limits } = this.state;
    if (this.locked || !this.active || !limits || !isUuid(operation)) return;
    const [second, third] = [from.second, from.third].map(text => text.trim() === '' ? 0 : Number(cents(text) ?? NaN) || NaN);
    if (Number.isNaN(second) || Number.isNaN(third)) { this.message('Informe os valores em reais, maiores que zero e sem separador de milhar, ou deixe em branco.'); return; }
    if (third && (!second || third <= second)) { this.message('O valor da terceira aprovação precisa ser maior que o da segunda.'); return; }
    if (second === limits.second && third === limits.third) { this.message('Os valores são os que já estão em uso.'); return; }
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + ROOT + 'save', { schema_version: 1, operation_id: operation, policy_revision: limits.revision, second_from_centavos: second, third_from_centavos: third }, signal);
      check(typeof ack.replayed === 'boolean' && ack.policy_revision === limits.revision + 1);
      received(); check(!signal.aborted);
      const current = await this.#read(base, signal);
      check(current.revision > limits.revision);
      return { limits: current, message: second ? 'Alçadas salvas. Valem também para o que está em análise.' : 'Alçadas retiradas. Os valores voltam a depender do padrão da empresa.' };
    }, true);
  }
}
