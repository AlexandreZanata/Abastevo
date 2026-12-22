// Screen of an authorized support case. The rules live in support.ts.

import { errorMessage, isUnauthorized, type AdminApi } from './api.js';
import { node, when } from './dom.js';
import { SupportDesk, SupportFormatError, type SupportState } from './support.js';
import { isUuid } from './validators.js';

export const SUPPORT_PATH = '/admin/support/';

const NOTICES: Record<SupportState['notice'], string> = {
  '': '',
  REQUESTED: 'Pedido registrado. Informe a referência à empresa e consulte depois que ela autorizar.',
  READ: 'Consulta registrada na auditoria da empresa.',
  EXPIRED: 'O prazo autorizado terminou. As quantidades foram removidas.',
};

export class SupportView {
  private readonly desk: SupportDesk;

  constructor(api: AdminApi) {
    this.desk = new SupportDesk(api, renderSupport, () => crypto.randomUUID());
    node('support-request').addEventListener('submit', (event) => {
      event.preventDefault();
      if (!api.hasSession() || window.location.pathname !== SUPPORT_PATH) return;
      const orgId = node<HTMLInputElement>('support-company').value.trim().toLowerCase();
      if (!isUuid(orgId)) {
        node('support-error').textContent = 'Informe o código da empresa, no formato exibido no painel dela.';
        return;
      }
      void this.desk.request(orgId);
    });
    node('support-read').addEventListener('click', () => { void this.desk.read(); });
    node('support-end').addEventListener('click', () => this.leave());
  }

  // Company data never outlives the view: every route change clears it.
  leave(): void {
    node<HTMLInputElement>('support-company').value = '';
    this.desk.clear();
  }
}

function failureText(error: unknown): string {
  if (error === null || isUnauthorized(error)) return '';
  return error instanceof SupportFormatError ? 'Resposta inesperada. Nenhum dado foi exibido.' : errorMessage(error);
}

function renderSupport(state: SupportState): void {
  const { counts } = state;
  const shown = (value: number | undefined): string => (value === undefined ? '' : String(value));
  node('support-current').hidden = state.requestId === '';
  node('support-reference').textContent = state.requestId;
  node('support-scope').textContent = state.orgId;
  node<HTMLButtonElement>('support-read').disabled = state.busy;
  node('support-result').hidden = counts === null;
  node('support-total').textContent = shown(counts?.total);
  node('support-linked').textContent = shown(counts?.linked);
  node('support-unmatched').textContent = shown(counts?.unmatched);
  node('support-expiry').textContent = counts === null ? '' : when(counts.expiresAt);
  node('support-status').textContent = state.busy ? 'Aguardando o servidor…' : NOTICES[state.notice];
  node('support-error').textContent = failureText(state.error);
}
