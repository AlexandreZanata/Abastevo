// Plain names and tones for the states the panel shows as a chip. A state
// without a name shows its code, so nothing is hidden.

import { add } from './dom.js';

const STATES: Record<string, [name: string, tone?: 'ok' | 'wait']> = {
  PENDING: ['Pendente', 'wait'],
  PENDING_REVIEW: ['Aguardando revisão', 'wait'],
  APPROVED: ['Aprovado', 'ok'],
  ACTIVE: ['Ativo', 'ok'],
  PUBLISHED: ['Publicado', 'ok'],
  DRAFT: ['Rascunho'],
  REJECTED: ['Rejeitado'],
  REMOVED: ['Removido'],
  REVOKED: ['Revogado'],
  EXPIRED: ['Expirado'],
  WITHDRAWN: ['Retirado'],
  VERIFIED: ['Prova conferida'],
  UNVERIFIED: ['Prova não conferida'],
  PUBLIC: ['Visível'],
  VISIBLE: ['Visível'],
  HIDDEN: ['Oculto'],
};

export function stateName(state: string): string {
  return STATES[state]?.[0] ?? state;
}

/** The first line of a row: its name and the state beside it. */
export function rowTitle(row: HTMLElement, name: string, state: string): void {
  const line = add(row, 'div', '', { class: 'admin-row' });
  add(line, 'strong', name);
  const tone = STATES[state]?.[1];
  add(line, 'span', stateName(state), { class: 'portal-chip', ...(tone ? { 'data-tone': tone } : {}) });
}
