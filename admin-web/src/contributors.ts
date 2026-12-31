// Contributors: their requests to link an account to GitHub, the list that
// GitHub gives, and the visibility of a profile (B-BR-CTB).

import { errorMessage, isUnauthorized, type AdminApi, type ClaimView, type SnapshotContributor } from './api.js';
import { add, clear, Commands, facts, node, PagedList, restButtons, restInside, setAlert, when } from './dom.js';
import { rowTitle, stateName } from './labels.js';
import { recount } from './overview.js';
import { githubLoginError, isClaimState, isUuid, reasonError } from './validators.js';

export const CONTRIBUTORS_PATH = '/admin/contributors/';

const input = (id: string): HTMLInputElement => node<HTMLInputElement>(id);
const LINK = ['link-account', 'link-login', 'link-reason'];
const linkText = (): string => JSON.stringify(LINK.map((id) => input(id).value));

export class ContributorsView {
  // The state that the list shows. An edited filter waits for its button.
  private state = '';
  // Whether the page is on screen: only then a decision reads it again.
  private active = false;
  private generation = 0;
  private readonly claims: PagedList<ClaimView>;
  private readonly decisions = new Commands('claims-status', 'claims-error', restInside('claims-list'));
  private readonly links = new Commands('link-status', 'link-error', restButtons('link-btn'));
  private readonly visibility = new Commands('visibility-status', 'visibility-error', restButtons('visibility-hide', 'visibility-unhide'));

  constructor(private readonly api: AdminApi, private readonly allows: (permission: string) => boolean) {
    this.claims = new PagedList<ClaimView>('claims', (cursor) => api.listClaims(this.state, cursor), (list, claim) => this.claimRow(list, claim), 'Nenhuma solicitação com este filtro.');
    node('snapshot-form').addEventListener('submit', (event) => {
      event.preventDefault();
      void this.snapshot(true);
    });
    node('claims-filter-form').addEventListener('submit', (event) => {
      event.preventDefault();
      if (!isClaimState(input('claims-state').value)) {
        setAlert('claims-error', 'Estado inválido.');
        return;
      }
      this.state = input('claims-state').value;
      void this.claims.load();
    });
    node('link-form').addEventListener('submit', (event) => {
      event.preventDefault();
      this.link();
    });
    node('visibility-form').addEventListener('click', (event) => {
      const button = (event.target as HTMLElement).closest('button[name="visibility-action"]');
      if (button === null) return;
      event.preventDefault();
      this.setVisibility(button.getAttribute('value') === 'hide');
    });
  }

  load(): void {
    const asked = input('claims-state').value;
    this.state = isClaimState(asked) ? asked : '';
    this.active = true;
    // GitHub may take ten seconds, and the queue does not need it.
    void this.snapshot(false);
    void this.claims.load();
  }

  leave(): void {
    this.active = false;
    ++this.generation;
    this.claims.leave();
    input('link-override').checked = false;
    clear(node('snapshot-list'));
    for (const id of ['repo', 'fetched']) node(`snapshot-${id}`).textContent = '—';
    node('snapshot-stale').hidden = true;
    for (const id of ['snapshot-error', 'link-status', 'link-error', 'visibility-status', 'visibility-error']) node(id).textContent = '';
  }

  reset(): void {
    for (const commands of [this.decisions, this.links, this.visibility]) commands.reset();
    for (const id of ['claims-state', 'visibility-account', 'visibility-reason']) input(id).value = '';
    this.emptyLink();
  }

  private emptyLink(): void {
    for (const id of LINK) input(id).value = '';
    input('link-override').checked = false;
  }

  private async snapshot(refresh: boolean): Promise<void> {
    const ticket = ++this.generation;
    setAlert('snapshot-error', '');
    try {
      const snapshot = await this.api.githubContributors(refresh);
      if (ticket !== this.generation) return;
      node('snapshot-repo').textContent = snapshot.repo;
      node('snapshot-fetched').textContent = when(snapshot.fetched_at);
      node('snapshot-stale').hidden = !snapshot.stale;
      const list = node('snapshot-list');
      clear(list);
      if (snapshot.contributors.length === 0) add(list, 'li', 'Nenhum contribuidor na lista.');
      for (const item of snapshot.contributors) this.snapshotRow(list, item);
    } catch (failure) {
      if (ticket === this.generation && !isUnauthorized(failure)) setAlert('snapshot-error', errorMessage(failure));
    }
  }

  private snapshotRow(list: HTMLElement, item: SnapshotContributor): void {
    const row = add(list, 'li');
    add(row, 'strong', item.login);
    add(row, 'p', item.linked_account_id ? `Vinculado à conta ${item.linked_account_id}` : 'Sem vínculo');
    if (item.claim_id) add(row, 'p', `Pedido: ${stateName(item.claim_state ?? '')} · ${stateName(item.claim_proof_status ?? '')}`);
  }

  private claimRow(list: HTMLElement, claim: ClaimView): void {
    const row = add<HTMLLIElement>(list, 'li');
    rowTitle(row, claim.github_login, claim.state);
    facts(row, [
      ['Conta', claim.account_id ?? ''],
      ['Prova', `${stateName(claim.proof_status)}${claim.override ? ' · aprovado com a opção de aceitar sem prova ou fora da lista' : ''}`],
      ['Gist da prova', claim.gist_id ?? ''],
      ['Pedido em', when(claim.created_at)],
      ['Vence em', when(claim.expires_at)],
      ['Decidido em', claim.decided_at ? when(claim.decided_at) : ''],
      ['Motivo da decisão', claim.decision_reason ?? ''],
    ]);
    if (claim.state !== 'PENDING' || !this.allows('contributors.manage')) return;
    for (const action of ['approve', 'reject'] as const) {
      const form = add(row, 'form', '', { class: 'inline-form' });
      const reason = add<HTMLInputElement>(form, 'input', '', { type: 'text', name: `${action}-reason`, placeholder: 'Motivo da decisão', 'aria-label': 'Motivo da decisão' });
      let override: HTMLInputElement | null = null;
      if (action === 'approve') {
        const label = add(form, 'label', '', { class: 'checkbox' });
        override = add<HTMLInputElement>(label, 'input', '', { type: 'checkbox', name: 'override' });
        add(label, 'span', 'Aceitar sem prova ou fora da lista');
      }
      add<HTMLButtonElement>(form, 'button', action === 'approve' ? 'Aprovar' : 'Rejeitar', { type: 'submit' }).disabled = this.decisions.busy;
      form.addEventListener('submit', (event) => {
        event.preventDefault();
        this.decide(claim, action, reason.value, override?.checked === true);
      });
    }
  }

  private decide(claim: ClaimView, action: 'approve' | 'reject', reason: string, override: boolean): void {
    const invalid = reasonError(reason);
    if (invalid !== null) {
      setAlert('claims-error', invalid);
      return;
    }
    if (!window.confirm(`${action === 'approve' ? 'Aprovar' : 'Rejeitar'} o vínculo de ${claim.github_login}?`)) return;
    const body = { reason: reason.trim(), override };
    void this.decisions.run(`${claim.claim_id}/${action}`, body, async (operation, waited) => {
      if (action === 'approve') await this.api.approveClaim(claim.claim_id, body.reason, override, operation);
      else await this.api.rejectClaim(claim.claim_id, body.reason, operation);
      if (!waited()) return;
      void recount(this.api, 'contributors');
      if (this.active) await this.claims.load(`Vínculo de ${claim.github_login} ${action === 'approve' ? 'aprovado' : 'rejeitado'}.`);
    });
  }

  private link(): void {
    const account = input('link-account').value.trim();
    const login = input('link-login').value.trim();
    const reason = input('link-reason').value.trim();
    const invalid = isUuid(account) ? githubLoginError(login) ?? reasonError(reason) : 'ID da conta inválido.';
    if (invalid !== null) {
      setAlert('link-error', invalid);
      return;
    }
    const override = input('link-override').checked;
    if (!window.confirm(`Vincular ${login} à conta${override ? ' sem conferir a lista do GitHub' : ''}?`)) return;
    void this.links.run(`${account}/link`, { login, reason, override }, async (operation, waited) => {
      const sent = linkText();
      await this.api.linkGitHub(account, login, reason, override, operation);
      if (!waited()) return;
      // GitHub may take ten seconds: the next link may be on the form by then.
      if (linkText() === sent) this.emptyLink();
      else input('link-override').checked = false;
      node('link-status').textContent = `Conta vinculada a ${login}.`;
      if (this.active) void this.snapshot(false);
    });
  }

  private setVisibility(hidden: boolean): void {
    const account = input('visibility-account').value.trim();
    const reason = input('visibility-reason').value.trim();
    const invalid = isUuid(account) ? reasonError(reason) : 'ID da conta inválido.';
    if (invalid !== null) {
      setAlert('visibility-error', invalid);
      return;
    }
    if (!window.confirm(`${hidden ? 'Ocultar' : 'Exibir'} perfil da conta?`)) return;
    void this.visibility.run(`${account}/${hidden ? 'hide' : 'unhide'}`, { reason }, async (operation, waited) => {
      await this.api.setProfileHidden(account, reason, hidden, operation);
      if (!waited()) return;
      input('visibility-reason').value = '';
      node('visibility-status').textContent = hidden ? 'Perfil ocultado.' : 'Perfil visível de novo.';
    });
  }
}
