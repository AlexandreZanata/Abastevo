// Contributors: their requests to link an account to GitHub, the list that
// GitHub gives, and the visibility of a profile (B-BR-CTB).

import { errorMessage, isUnauthorized, type AdminApi, type ClaimView, type SnapshotContributor } from './api.js';
import { add, clear, node, PagedList, setAlert, when } from './dom.js';
import { rowTitle, stateName } from './labels.js';
import { githubLoginError, isClaimState, isUuid, reasonError } from './validators.js';

export const CONTRIBUTORS_PATH = '/admin/contributors/';

const input = (id: string): HTMLInputElement => node<HTMLInputElement>(id);

export class ContributorsView {
  // The state that the list shows. An edited filter waits for its button.
  private state = '';
  private readonly claims: PagedList<ClaimView>;

  constructor(private readonly api: AdminApi) {
    this.claims = new PagedList<ClaimView>('claims', (cursor) => api.listClaims(this.state, cursor), (list, claim) => this.claimRow(list, claim), '');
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

  async load(): Promise<void> {
    const asked = input('claims-state').value;
    this.state = isClaimState(asked) ? asked : '';
    await this.snapshot(false);
    await this.claims.load();
  }

  private async snapshot(refresh: boolean): Promise<void> {
    setAlert('snapshot-error', '');
    try {
      const snapshot = await this.api.githubContributors(refresh);
      node('snapshot-repo').textContent = snapshot.repo;
      node('snapshot-fetched').textContent = when(snapshot.fetched_at);
      node('snapshot-stale').hidden = !snapshot.stale;
      const list = node('snapshot-list');
      clear(list);
      if (snapshot.contributors.length === 0) add(list, 'li', 'Nenhum contribuidor na lista.');
      for (const item of snapshot.contributors) this.snapshotRow(list, item);
    } catch (failure) {
      if (!isUnauthorized(failure)) setAlert('snapshot-error', errorMessage(failure));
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
    add(row, 'p', stateName(claim.proof_status));
    if (claim.state !== 'PENDING') return;
    for (const action of ['approve', 'reject'] as const) {
      const form = add(row, 'form', '', { class: 'inline-form' });
      const reason = add<HTMLInputElement>(form, 'input', '', { type: 'text', name: `${action}-reason`, placeholder: 'Motivo da decisão', 'aria-label': 'Motivo da decisão' });
      let override: HTMLInputElement | null = null;
      if (action === 'approve') {
        const label = add(form, 'label', '', { class: 'checkbox' });
        override = add<HTMLInputElement>(label, 'input', '', { type: 'checkbox', name: 'override' });
        add(label, 'span', 'Aceitar sem prova ou fora da lista');
      }
      add(form, 'button', action === 'approve' ? 'Aprovar' : 'Rejeitar', { type: 'submit' });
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
    void (async () => {
      try {
        if (action === 'approve') await this.api.approveClaim(claim.claim_id, reason.trim(), override);
        else await this.api.rejectClaim(claim.claim_id, reason.trim());
        await this.claims.load();
      } catch (failure) {
        if (!isUnauthorized(failure)) setAlert('claims-error', errorMessage(failure));
      }
    })();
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
    if (!window.confirm(`Vincular ${login} à conta?`)) return;
    void (async () => {
      try {
        await this.api.linkGitHub(account, login, reason, input('link-override').checked);
        setAlert('link-error', '');
        input('link-reason').value = '';
        await this.snapshot(false);
      } catch (failure) {
        if (!isUnauthorized(failure)) setAlert('link-error', errorMessage(failure));
      }
    })();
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
    void (async () => {
      try {
        await this.api.setProfileHidden(account, reason, hidden);
        setAlert('visibility-error', '');
        input('visibility-reason').value = '';
      } catch (failure) {
        if (!isUnauthorized(failure)) setAlert('visibility-error', errorMessage(failure));
      }
    })();
  }
}
