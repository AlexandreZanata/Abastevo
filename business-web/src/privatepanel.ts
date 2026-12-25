import { ApiError, type CompanyTransport } from './api.js';
import { type Authority, isUuid, may, validOrganization } from './model.js';

interface Context {
  authority: Authority | null; busy: boolean; message: string;
}
export type PanelState<T> = Context & T;
export type Work<T> = (base: string, signal: AbortSignal, received: () => void) => Promise<Partial<T> & { message: string }>;

// A selected company owns the entire request lifetime. A command may be
// retried only before its acknowledgement. Its follow-up read never sends
// the command again, including after a conflict or a lost read response.
export abstract class CompanyPanel<T extends object> {
  state: Context & T;
  #scope = new AbortController();
  #retry: Work<T> | null = null;
  constructor(protected readonly api: CompanyTransport, private readonly render: (state: Context & T) => void,
    private readonly lost: (message: string) => void, private readonly access: string[], private readonly initial: () => T) {
    this.state = this.#empty();
  }
  #empty(): Context & T { return { ...this.initial(), authority: null, busy: false, message: '' }; }
  get retryable(): boolean { return !!this.#retry; }
  get locked(): boolean { return !this.state.authority || this.state.busy || this.retryable; }
  get active(): boolean { return !!this.state.authority && (this.state.authority.organization.state ?? 'ACTIVE') === 'ACTIVE'; }
  // Held for the whole company or for a part of it; `whole` is for what no part allows.
  has(key: string): boolean { return may(this.state.authority, key); }
  whole(key: string): boolean { return !!this.state.authority?.permissions?.includes(key); }
  protected message(value: string): void { this.state.message = value; this.render(this.state); }
  clear(): void {
    this.#scope.abort(); this.#scope = new AbortController(); this.#retry = null;
    this.state = this.#empty(); this.render(this.state);
  }
  select(authority?: Authority): void {
    this.clear();
    if (authority && isUuid(authority.accountId) && validOrganization(authority.organization) &&
        this.access.some(key => may(authority, key))) {
      this.state.authority = authority; this.render(this.state);
    }
  }
  async retry(): Promise<void> { if (this.#retry) await this.run(this.#retry, true); }
  protected refused(error: ApiError): string {
    if (error.code === 'PERIOD_LOCKED') return 'O período financeiro está fechado. Consulte o responsável financeiro.';
    if (error.code === 'SELF_APPROVAL') return 'Outra pessoa autorizada precisa analisar este registro.';
    if (error.kind === 'conflict') return 'Esse registro mudou. Consulte a situação atual antes de continuar.';
    if (error.kind === 'denied') return 'O servidor recusou o acesso. Confira a empresa e as permissões atuais.';
    if (error.kind === 'limited') return 'Muitas solicitações. Aguarde um instante e tente novamente.';
    if (error.kind === 'invalid') return 'O servidor recusou os dados. Confira os campos e tente novamente.';
    return 'Não foi possível confirmar os dados. Consulte novamente.';
  }
  // What a refusal leaves on screen. Nothing by default: the record may be stale.
  protected kept(_error: ApiError): Partial<T> { return {}; }
  protected async run(work: Work<T>, command = false): Promise<void> {
    const { authority, busy } = this.state;
    if (!authority || busy || this.#retry && this.#retry !== work) return;
    const signal = this.#scope.signal;
    let received = false;
    this.state.busy = true; this.render(this.state);
    try {
      const patch = await work('/v1/orgs/' + authority.organization.id + '/', signal, () => { received = true; });
      if (signal.aborted) return;
      this.#retry = null; Object.assign(this.state, patch);
    } catch (e) {
      if (signal.aborted) return;
      const error = e instanceof ApiError ? e : new ApiError('unavailable');
      if (error.kind === 'fresh' || error.kind === 'unauthenticated') {
        this.clear(); this.lost('Entre novamente para confirmar sua identidade.'); return;
      }
      this.#retry = command && !received && error.kind === 'unavailable' ? work : null;
      if (this.#retry) this.state.message = 'Sem confirmação. Tente novamente com o mesmo pedido.';
      else {
        this.state = { ...this.#empty(), ...this.kept(error), authority, message: received && error.kind === 'unavailable'
          ? 'A resposta chegou, mas a situação atual está indisponível. Consulte novamente.' : this.refused(error) };
      }
    } finally {
      if (!signal.aborted) { this.state.busy = false; this.render(this.state); }
    }
  }
}

// One part of a record that another panel shows. Another record, another version
// of it or another company drops what was typed.
export abstract class RecordPanel<T extends object> extends CompanyPanel<T> {
  protected id = '';
  #key = '';
  protected abstract follows(authority: Authority): boolean;
  follow(shown: { id: string; revision: number } | null, authority: Authority | null): void {
    const wanted = shown && authority && this.follows(authority) ? shown : null, key = wanted ? wanted.id + ':' + wanted.revision : '';
    if (key === this.#key && (!key || authority === this.state.authority)) { if (key) this.message(this.state.message); return; }
    this.#key = key; this.id = wanted?.id ?? '';
    this.select(wanted ? authority! : undefined);
  }
}

// Create only labelled, local controls. No named fields or native query
// strings are needed in the private workspace.
// A host holds the controls of one part of a record, under its title.
export function controls(doc: Document, prefix: string, host?: HTMLElement, level: 'h3' | 'h4' = 'h4') {
  const make = <K extends keyof HTMLElementTagNameMap>(parent: HTMLElement, tag: K, id = '', text = '', style = '') => {
    const node = doc.createElement(tag);
    if (id) node.id = prefix + '-' + id;
    node.textContent = text; node.className = style; parent.append(node); return node;
  };
  const area = (parent: HTMLElement, style = '') => make(parent, 'div', '', '', style);
  const form = (parent: HTMLElement, id: string, style = '') => {
    const node = make(parent, 'form', id, '', style); node.setAttribute('autocomplete', 'off'); return node;
  };
  const button = (parent: HTMLElement, id: string, title: string, click?: () => void) => {
    const node = make(parent, 'button', id, title, click ? 'button-quiet' : 'button-primary');
    node.type = click ? 'button' : 'submit'; if (click) node.onclick = click; return node;
  };
  const input = (parent: HTMLElement, id: string, title: string, type = 'text', required = true) => {
    const field = area(parent);
    make(field, 'label', '', title).htmlFor = prefix + '-' + id;
    const el = make(field, 'input', id);
    el.type = type; el.required = required; return el;
  };
  const options = (el: HTMLSelectElement, choices: Record<string, string>) => {
    el.replaceChildren();
    for (const [value, title] of Object.entries(choices)) make(el, 'option', '', title).value = value;
  };
  const select = (parent: HTMLElement, id: string, title: string, choices: Record<string, string>, required = true) => {
    const field = area(parent);
    make(field, 'label', '', title).htmlFor = prefix + '-' + id;
    const el = make(field, 'select', id); el.required = required; options(el, choices); return el;
  };
  const panel = make(host ?? doc.getElementById('workspace')!, 'section', 'panel', '', host ? '' : 'mission-board');
  panel.hidden = true; panel.setAttribute('aria-labelledby', prefix + '-title');
  const heading = area(panel, 'section-heading'), banner = area(heading);
  const company = make(banner, 'p', 'company', '', 'eyebrow');
  const title: HTMLElement = make(banner, host ? level : 'h2', 'title'); title.tabIndex = -1;
  company.hidden = !!host;
  const status = make(panel, 'p', 'status'); status.setAttribute('role', 'status'); status.setAttribute('aria-live', 'polite');
  const retry = button(panel, 'retry', 'Repetir o mesmo pedido', () => {});
  const update = (state: Context, retryable: boolean) => {
    panel.hidden = !state.authority;
    company.textContent = state.authority?.organization.name ?? '';
    status.textContent = state.busy ? 'Consultando o servidor…' : state.message;
    retry.hidden = !retryable;
    for (const el of panel.querySelectorAll<HTMLButtonElement | HTMLSelectElement | HTMLInputElement>('input,button,select')) {
      el.disabled = state.busy || retryable && el !== retry;
    }
    if (retryable && !state.busy) retry.focus();
  };
  return { make, area, form, button, input, select, options, panel, heading, company, title, status, retry, update };
}
