// Company-approved help with card import exceptions (B-BR-EMP-634,
// BUC-EMP-345). DOM-free. The operator learns only how many statement rows
// are linked or unmatched, for one company, until the approved window ends.
// Nothing here outlives the admin session, the view or the window.

import { isUuid } from './validators.js';

export const SUPPORT_WINDOW_MS = 2 * 60 * 60 * 1000;
const CLOCK_SKEW_MS = 5 * 60 * 1000;

export interface SupportCounts {
  total: number;
  linked: number;
  unmatched: number;
  expiresAt: string;
}

export interface SupportPort {
  requestSupport(orgId: string, operationId: string): Promise<string>;
  readSupport(orgId: string, requestId: string): Promise<unknown>;
}

export interface SupportState {
  orgId: string;
  requestId: string;
  counts: SupportCounts | null;
  busy: boolean;
  notice: '' | 'REQUESTED' | 'READ' | 'EXPIRED';
  error: unknown;
}

const FIELDS = ['category', 'expires_at', 'linked', 'request_id', 'total', 'unmatched'];
const count = (value: unknown): value is number => typeof value === 'number' && Number.isSafeInteger(value) && value >= 0;

// Exact shape only: an unexpected field could carry data outside the consent.
export function parseCounts(raw: unknown, requestId: string, now: number): SupportCounts {
  const value = raw as Record<string, unknown> | null;
  if (value === null || typeof value !== 'object' || Object.keys(value).sort().join() !== FIELDS.join()) {
    throw new SupportFormatError();
  }
  const { total, linked, unmatched, expires_at: expiresAt } = value;
  const end = typeof expiresAt === 'string' ? Date.parse(expiresAt) : Number.NaN;
  if (value.request_id !== requestId || value.category !== 'FUEL_CARD_IMPORT' || !count(total) || !count(linked) ||
    !count(unmatched) || unmatched < 1 || linked + unmatched !== total || typeof expiresAt !== 'string' ||
    !(end > now) || end > now + SUPPORT_WINDOW_MS + CLOCK_SKEW_MS) {
    throw new SupportFormatError();
  }
  return { total, linked, unmatched, expiresAt };
}

export class SupportFormatError extends Error {
  constructor() {
    super('unexpected support response');
    this.name = 'SupportFormatError';
  }
}

const empty = (): SupportState => ({ orgId: '', requestId: '', counts: null, busy: false, notice: '', error: null });

export class SupportDesk {
  state: SupportState = empty();
  // A request whose answer was lost keeps its identifier until it is known.
  private pending: { orgId: string; operationId: string } | null = null;
  private generation = 0;
  private timer: ReturnType<typeof setTimeout> | null = null;

  constructor(
    private readonly port: SupportPort,
    private readonly render: (state: SupportState) => void,
    private readonly newId: () => string,
  ) {}

  // Leaving the view, ending the case or losing the session drops everything.
  clear(): void {
    this.pending = null;
    this.show(empty());
  }

  async request(orgId: string): Promise<void> {
    if (!isUuid(orgId)) {
      return;
    }
    if (this.pending === null || this.pending.orgId !== orgId) {
      this.pending = { orgId, operationId: this.newId() };
    }
    const { operationId } = this.pending;
    const turn = this.show({ ...empty(), busy: true });
    try {
      const requestId = await this.port.requestSupport(orgId, operationId);
      if (turn !== this.generation) return;
      if (requestId !== operationId) throw new SupportFormatError();
      this.pending = null;
      this.show({ ...empty(), orgId, requestId, notice: 'REQUESTED' });
    } catch (error) {
      if (turn === this.generation) this.show({ ...empty(), error });
    }
  }

  async read(): Promise<void> {
    const { orgId, requestId, busy } = this.state;
    if (busy || requestId === '') {
      return;
    }
    // The previous answer is dropped first. Access may have ended meanwhile.
    const turn = this.show({ ...empty(), orgId, requestId, busy: true });
    try {
      const raw = await this.port.readSupport(orgId, requestId);
      if (turn !== this.generation) return;
      const counts = parseCounts(raw, requestId, Date.now());
      const shown = this.show({ ...empty(), orgId, requestId, counts, notice: 'READ' });
      this.timer = setTimeout(() => {
        if (shown === this.generation) this.show({ ...empty(), orgId, requestId, notice: 'EXPIRED' });
      }, Math.min(Date.parse(counts.expiresAt) - Date.now(), SUPPORT_WINDOW_MS));
    } catch (error) {
      if (turn === this.generation) this.show({ ...empty(), orgId, requestId, error });
    }
  }

  private show(state: SupportState): number {
    if (this.timer !== null) {
      clearTimeout(this.timer);
      this.timer = null;
    }
    this.generation += 1;
    this.state = state;
    this.render(state);
    return this.generation;
  }
}
