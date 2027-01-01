// Admin API client. DOM-free: safe to import in Node tests.
// Calls relative /v1/admin/... paths with same-origin credentials; the CSRF
// token lives in a module-level variable only.

export interface Affiliate {
  partner_id: string;
  code: string;
  active: boolean;
  bps: number;
  revision: number;
}

export interface AffiliateRow extends Affiliate {
  checkouts: number;
  via_cookie: number;
  via_code: number;
  invoices: number;
  gross: number;
  refunded: number;
  commission: number;
}

export interface AffiliatePage {
  enabled: boolean;
  live: boolean;
  items: AffiliateRow[];
  next: string;
}

export interface AccountSummary {
  account_id: string;
  alias: string;
  display_name?: string;
  status: string;
  created_at: string;
  granted?: boolean;
  paid?: boolean;
}

export interface AccountPage {
  items: AccountSummary[];
  next_cursor: string;
}

export interface GrantView {
  id: string;
  account_id: string;
  tier: string;
  policy_version: number;
  state: string;
  start_at: string;
  end_at: string | null;
  reason: string;
  created_at: string;
  revoked_at: string | null;
  revoke_reason?: string;
}

export interface WaitingPilot {
  organization_id: string;
  name: string;
  revision: number;
  requested_at: string;
}

export interface PaidSummary {
  state: string;
  valid_until: string | null;
}

export interface AccountDetail {
  account_id: string;
  alias: string;
  display_name?: string;
  status: string;
  created_at: string;
  grants: GrantView[];
  paid: PaidSummary;
}

export interface GrantResult {
  grant: GrantView;
  replaced: GrantView | null;
}

export type CreateGrantInput = {
  tier: string;
  reason: string;
  replace: boolean;
  replaceId?: string;
} & ({ days: number } | { endAt: string | null });

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly retryAfter: number | null;

  constructor(status: number, code: string, message: string, retryAfter: number | null = null) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.retryAfter = retryAfter;
  }
}

// The answer did not arrive: only what fetch or the reading of a body throws.
class NetworkError extends Error {}
// The server did not answer within the limit (B-BR-BO-116).
class LateError extends NetworkError {}
// Above its own limits, of 12 seconds for an answer and 15 to write it.
const ANSWER_MS = 30_000;

export function isUnauthorized(error: unknown): boolean {
  return error instanceof ApiError && error.status === 401;
}

const ERROR_MESSAGES: Record<string, string> = {
  'admin.denied': 'Chave ou sessão inválida.',
  'admin.csrf': 'Esta página perdeu a ligação com a sua sessão. Recarregue e entre de novo.',
  'admin.invalid': 'Entrada inválida. Revise os campos.',
  'admin.too-large': 'Pedido grande demais.',
  'admin.conflict': 'Os dados mudaram ou já existem. Atualize e tente de novo.',
  'admin.forbidden': 'Seu cargo não permite esta ação.',
  'admin.code-required': 'Informe o código do seu autenticador.',
  'admin.code-refused': 'Código recusado. Espere o próximo ou use um código de recuperação.',
  'admin.key-refused': 'Chave recusada. Digite a mesma chave com que você entrou.',
  'admin.not-found': 'Recurso não encontrado.',
  'admin.sign-in-required': 'Esta ação exige uma entrada feita há menos de 15 minutos. Copie o que você escreveu, saia e entre de novo com a sua chave.',
  'admin.unreachable': 'O painel não aceitou esta conexão. O endereço da sua internet pode ter mudado; esperar não resolve. Confira a rede ou VPN autorizada.',
  'admin.no-area': 'Esta área não respondeu: ou está desligada, ou sua rede mudou. Entre de novo para conferir.',
  'account.reason-repeats-name': 'O motivo repete o nome que vai ser removido, e a auditoria não pode ser apagada depois. Escreva de outro jeito, sem citar o nome.',
  'account.no-public-name': 'A conta não tem nome público para redefinir. Atualize os dados.',
  'team.state': 'A situação mudou. Atualize a página e confira.',
  'team.stale': 'Outra mudança chegou antes desta. Atualize a página e confira.',
  'team.name-taken': 'Já existe um cargo com este nome. Escolha outro.',
  'team.limit': 'A equipe chegou ao limite de 200 pessoas ou de 50 cargos.',
  'admin.unavailable': 'Serviço indisponível. Tente mais tarde.',
  'defense.stale': 'O modo mudou enquanto a tela estava aberta. Confira o estado novo e escolha de novo.',
  'defense.state': 'O incidente já terminou, só observa, ou tem uma pergunta a caminho. A tela foi atualizada.',
  'entitlement.exists': 'A conta já tem este benefício. Abra a conta de novo para ver os dados de agora.',
  'entitlement.account-ineligible': 'Conta suspensa, excluída ou inexistente.',
  'entitlement.invalid': 'Benefício ou data final inválidos.',
  'entitlement.already-revoked': 'Este benefício já foi revogado.',
  'entitlement.not-found': 'Este benefício não existe mais. Abra a conta de novo.',
  'entitlement.unavailable': 'Serviço indisponível. Tente mais tarde.',
  'request.timeout': 'O servidor demorou demais e desistiu do pedido. Tente de novo em instantes.',
  'request.overloaded': 'O servidor tem gente demais agora. Tente de novo em instantes.',
  'usage.invalid': 'Período inválido. Escolha outro.',
  'usage.unavailable': 'Serviço indisponível. Tente mais tarde.',
  'station.bad-id': 'O ID do posto não é válido.',
  'station.unavailable': 'Serviço indisponível. Tente mais tarde.',
};

export function errorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.code === 'admin.rate-limited') {
      const wait = error.retryAfter === null ? '' : ` Aguarde ${error.retryAfter} s.`;
      return `Muitas tentativas.${wait}`;
    }
    const mapped = ERROR_MESSAGES[error.code] ?? extraErrorMessage(error.code);
    if (mapped !== undefined && mapped !== null) {
      return mapped;
    }
    return `O servidor não atendeu o pedido, por um motivo que esta tela não conhece. Avise a pessoa responsável e informe o código ${error.code}.`;
  }
  if (error instanceof LateError) return 'O servidor não respondeu a tempo. Tente de novo.';
  if (error instanceof NetworkError) return 'Falha de rede. Verifique a conexão e tente de novo.';
  return 'Esta parte do painel falhou. Avise a pessoa responsável pelo painel.';
}

// For a command that keeps its operation until it is answered (B-BR-BO-112).
export function commandErrorMessage(error: unknown): string {
  return `${errorMessage(error)}${error instanceof LateError ? ' A mesma ação não é feita duas vezes.' : ''}`;
}

export type FetchFunction = (input: string, init?: RequestInit) => Promise<Response>;
export type UnauthorizedHandler = () => void;

// The DOM fetch must run with the window receiver; wrap it so the client
// never depends on how it was passed in.
function defaultFetch(input: string, init?: RequestInit): Promise<Response> {
  return fetch(input, init);
}

interface ErrorEnvelope {
  error?: { code?: string; message?: string };
}

export interface StationFacts {
  station_id: string;
  display_name: string;
  legal_name?: string | null;
  address_source?: string | null;
}

export interface Whoami {
  fingerprint: string;
  expiresAt: string;
  owner: boolean;
  name: string;
  permissions: string[];
}

// What a sign-out without an answer needs to be sent again (B-BR-BO-111).
interface Leaving {
  token: string;
  operationId: string;
}

interface RequestOptions {
  body?: unknown;
  mutate?: boolean;
  allowAnonymous?: boolean;
  operationId?: string;
  // The token of a session that is not the open one.
  token?: string;
}

// The only scope a company can be asked for: counts of one card statement.
const SUPPORT_SCOPE = {
  schema_version: 1,
  category: 'FUEL_CARD_IMPORT',
  duration_minutes: 120,
  reason: 'CARD_IMPORT_EXCEPTIONS',
} as const;

export class AdminApi {
  private csrfToken: string | null = null;
  private leaving: Leaving | null = null;

  constructor(
    private readonly fetchFn: FetchFunction = defaultFetch,
    private readonly onUnauthorized: UnauthorizedHandler = () => {},
    // The server used the open session, so its idle time starts again.
    private readonly onUsed: () => void = () => {},
    private readonly limit = ANSWER_MS,
  ) {}

  hasSession(): boolean {
    return this.csrfToken !== null;
  }

  clearSession(): void {
    this.csrfToken = null;
  }

  // Later says if the session of now is still the open one.
  thisSession(): () => boolean {
    const token = this.csrfToken;
    return () => token !== null && token === this.csrfToken;
  }

  // The code goes only when the server asked for it (B-BR-BO-61).
  async login(key: string, code = ''): Promise<{ expiresAt: string }> {
    const body = await this.request<{ csrf_token: string; expires_at: string }>(
      'POST',
      '/v1/admin/session',
      { body: code === '' ? { key } : { key, code }, mutate: true, allowAnonymous: true },
    );
    if (typeof body.csrf_token !== 'string' || body.csrf_token === '') {
      throw new ApiError(500, 'admin.unavailable', 'Resposta de login inválida.');
    }
    this.csrfToken = body.csrf_token;
    return { expiresAt: body.expires_at };
  }

  // A server without employees answers no owner field: only the owner logs in.
  async whoami(): Promise<Whoami> {
    const body = await this.request<{ key_fingerprint: string; expires_at: string; owner?: boolean; member_name?: string; permissions?: string[] }>(
      'GET',
      '/v1/admin/session',
    );
    return {
      fingerprint: body.key_fingerprint, expiresAt: body.expires_at,
      owner: body.owner ?? true, name: body.member_name ?? '', permissions: body.permissions ?? [],
    };
  }

  async acceptInvitation(invitation: string): Promise<{ name: string; key: string }> {
    return this.request<{ name: string; key: string }>(
      'POST',
      '/v1/admin/team/accept',
      { body: { invitation }, allowAnonymous: true },
    );
  }

  // The backoffice views state their own paths and shapes.
  async read<T>(path: string): Promise<T> {
    return this.request<T>('GET', path);
  }

  async send<T>(path: string, body: unknown, operationId: string): Promise<T> {
    return this.request<T>('POST', path, { body, operationId });
  }

  async openDocument(path: string, reason: string): Promise<Blob> {
    return this.exchange('POST', path, { body: { reason } }, (response) => response.blob());
  }

  // The session is over here at once. Its token stays aside only until the
  // server confirms, so that calling again repeats the same operation. A 401
  // is a confirmation: the server has no such session.
  async logout(reason: string): Promise<void> {
    if (this.csrfToken !== null) {
      this.leaving = { token: this.csrfToken, operationId: crypto.randomUUID() };
      this.csrfToken = null;
    }
    const { leaving } = this;
    if (leaving === null) throw new Error('admin client has no csrf token');
    try {
      await this.request<unknown>('DELETE', '/v1/admin/session', { body: { reason }, ...leaving });
    } catch (failure) {
      if (!isUnauthorized(failure)) throw failure;
    }
    if (this.leaving === leaving) this.leaving = null;
  }

  forgetLogout(): void {
    this.leaving = null;
  }

  async searchAccounts(query: string): Promise<AccountSummary[]> {
    const body = await this.request<{ items: AccountSummary[] }>(
      'GET',
      `/v1/admin/accounts?q=${encodeURIComponent(query)}`,
    );
    return body.items;
  }

  async listAccounts(query: string, status: string, access: string, cursor: string): Promise<AccountPage> {
    const params = new URLSearchParams({ q: query });
    if (status) params.set('status', status);
    if (access) params.set('access', access);
    params.set('limit', '20');
    if (cursor) params.set('cursor', cursor);
    return this.request<AccountPage>('GET', '/v1/admin/accounts?' + params.toString());
  }

  async getAccount(accountId: string): Promise<AccountDetail> {
    return this.request<AccountDetail>('GET', `/v1/admin/accounts/${encodeURIComponent(accountId)}`);
  }

  async resetPublicName(accountId: string, reason: string, operationId?: string): Promise<{ account_id: string; alias: string }> {
    return this.request<{ account_id: string; alias: string }>(
      'POST',
      `/v1/admin/accounts/${encodeURIComponent(accountId)}/public-name/reset`,
      { body: { reason }, operationId },
    );
  }

  async createGrant(accountId: string, input: CreateGrantInput, operationId?: string): Promise<GrantResult> {
    return this.request<GrantResult>('POST', `/v1/admin/accounts/${encodeURIComponent(accountId)}/grants`, {
      body: {
        tier: input.tier, ...('days' in input ? { days: input.days } : { end_at: input.endAt }),
        reason: input.reason, replace: input.replace, replace_id: input.replaceId,
      },
      operationId,
    });
  }

  async revokeGrant(grantId: string, reason: string, operationId?: string): Promise<GrantView> {
    return this.request<GrantView>(
      'POST',
      `/v1/admin/grants/${encodeURIComponent(grantId)}/revoke`,
      { body: { reason }, operationId },
    );
  }

  async githubContributors(refresh: boolean): Promise<GithubSnapshot> {
    return this.request<GithubSnapshot>(
      'GET',
      `/v1/admin/github/contributors?refresh=${refresh ? 'true' : 'false'}`,
    );
  }

  async listClaims(state: string, cursor: string): Promise<ClaimPage> {
    const params = new URLSearchParams();
    if (state !== '') {
      params.set('state', state);
    }
    if (cursor !== '') {
      params.set('cursor', cursor);
    }
    const query = params.toString();
    const body = await this.request<{ items: Record<string, unknown>[]; next_cursor: string }>(
      'GET',
      `/v1/admin/contributor-claims${query === '' ? '' : `?${query}`}`,
    );
    return { items: body.items.map(normClaim), next_cursor: body.next_cursor };
  }

  async approveClaim(claimId: string, reason: string, override: boolean, operationId?: string): Promise<ApproveResult> {
    const body = await this.request<{ claim: Record<string, unknown>; grant: GrantView | null; login: string }>(
      'POST',
      `/v1/admin/contributor-claims/${encodeURIComponent(claimId)}/approve`,
      { body: { reason, override }, operationId },
    );
    return { claim: normClaim(body.claim), grant: body.grant, login: body.login };
  }

  async rejectClaim(claimId: string, reason: string, operationId?: string): Promise<ClaimView> {
    const body = await this.request<Record<string, unknown>>(
      'POST',
      `/v1/admin/contributor-claims/${encodeURIComponent(claimId)}/reject`,
      { body: { reason }, operationId },
    );
    return normClaim(body);
  }

  async linkGitHub(accountId: string, login: string, reason: string, override: boolean, operationId?: string): Promise<{ account_id: string; github_login: string }> {
    return this.request<{ account_id: string; github_login: string }>(
      'POST',
      `/v1/admin/accounts/${encodeURIComponent(accountId)}/github-link`,
      { body: { login, reason, override }, operationId },
    );
  }

  async setProfileHidden(accountId: string, reason: string, hidden: boolean, operationId?: string): Promise<ContributorProfile> {
    const body = await this.request<Record<string, unknown>>(
      'POST',
      `/v1/admin/contributor-profiles/${encodeURIComponent(accountId)}/${hidden ? 'hide' : 'unhide'}`,
      { body: { reason }, operationId },
    );
    return normProfile(body);
  }

  async getRoles(): Promise<RoleInfo[]> {
    const body = await this.request<{ catalog_version: string; roles: RoleInfo[] }>(
      'GET',
      '/v1/admin/roles',
    );
    return body.roles;
  }

  async assignRole(accountId: string, role: string, endAt: string | null, reason: string, operationId?: string): Promise<StaffAssignment> {
    return this.request<StaffAssignment>(
      'POST',
      `/v1/admin/accounts/${encodeURIComponent(accountId)}/roles`,
      { body: { role, end_at: endAt, reason }, operationId },
    );
  }

  async revokeRole(assignmentId: string, reason: string, operationId?: string): Promise<StaffAssignment> {
    return this.request<StaffAssignment>(
      'POST',
      `/v1/admin/role-assignments/${encodeURIComponent(assignmentId)}/revoke`,
      { body: { reason }, operationId },
    );
  }

  async listAudit(action: string, targetId: string, cursor: string, member = ''): Promise<AuditPage> {
    const params = new URLSearchParams();
    if (action !== '') {
      params.set('action', action);
    }
    if (targetId !== '') {
      params.set('target_id', targetId);
    }
    if (member !== '') {
      params.set('member', member);
    }
    if (cursor !== '') {
      params.set('cursor', cursor);
    }
    const query = params.toString();
    return this.request<AuditPage>(
      'GET',
      `/v1/admin/audit${query === '' ? '' : `?${query}`}`,
    );
  }

  async affiliates(live: boolean, after: string): Promise<AffiliatePage> {
    const params = new URLSearchParams({ live: String(live) });
    if (after !== '') params.set('after', after);
    return this.request<AffiliatePage>('GET', '/v1/admin/pauta/affiliates?' + params.toString());
  }

  async saveAffiliate(body: Affiliate & { reason: string }, operationId: string): Promise<Affiliate> {
    return this.request<Affiliate>('POST', '/v1/admin/pauta/affiliates', { body, operationId });
  }

  async ownerOverview(days: number): Promise<OwnerOverview> {
    return this.request<OwnerOverview>('GET', `/v1/admin/owner-overview?days=${days}`);
  }

  async crashes(): Promise<{ groups: CrashGroup[] }> {
    return this.request("GET", "/v1/admin/crashes");
  }

  async usage(days: number): Promise<UsageReport> {
    return this.request<UsageReport>('GET', `/v1/admin/usage?days=${days}`);
  }

  async dataSources(): Promise<DataSource[]> {
    return (await this.request<{ items: DataSource[] }>('GET', '/v1/admin/sources')).items;
  }

  async stationFacts(id: string): Promise<StationFacts> {
    return this.request<StationFacts>('GET', `/v1/stations/${encodeURIComponent(id)}`);
  }

  async listForumPosts(
    status: string = 'all',
    category: string = '',
    cursor: string = '',
    limit: number = 20,
    kind: string = '',
  ): Promise<ForumPostPage> {
    const params = new URLSearchParams();
    if (status !== '' && status !== 'all') {
      params.set('publication_state', status.toUpperCase());
    }
    if (category !== '') {
      params.set('category', category);
    }
    if (kind !== '') {
      params.set('kind', kind);
    }
    if (cursor !== '') {
      params.set('cursor', cursor);
    }
    if (limit > 0) {
      params.set('limit', String(limit));
    }
    const query = params.toString();
    const page = await this.request<{ items: ServerForumPost[]; next_cursor: string | null }>(
      'GET',
      `/v1/admin/forum/posts${query === '' ? '' : `?${query}`}`,
    );
    return { items: page.items.map(forumPost), next_cursor: page.next_cursor ?? '' };
  }

  async listPendingForumComments(cursor: string = '', limit: number = 20): Promise<ForumCommentPage> {
    const params = new URLSearchParams();
    if (cursor !== '') {
      params.set('cursor', cursor);
    }
    params.set('limit', String(limit));
    const page = await this.request<{ items: ForumCommentReview[]; next_cursor: string | null }>(
      'GET',
      `/v1/admin/forum/comments?${params.toString()}`,
    );
    return { items: page.items, next_cursor: page.next_cursor ?? '' };
  }

  async reviewForumComment(
    id: string,
    approve: boolean,
    expectedRevision: number,
    reason: string,
    operationId?: string,
  ): Promise<ForumCommentReview> {
    return this.request<ForumCommentReview>(
      'POST',
      `/v1/admin/forum/comments/${encodeURIComponent(id)}/${approve ? 'publish' : 'reject'}`,
      {
        body: {
          expected_revision: expectedRevision,
          reason,
        },
        operationId,
      },
    );
  }

  async getForumPost(id: string): Promise<ForumPostDetail> {
    return forumPost(await this.request<ServerForumPost>('GET', `/v1/admin/forum/posts/${encodeURIComponent(id)}`));
  }

  async createForumPost(input: CreateForumPostInput, operationId?: string): Promise<ForumPostDetail> {
    return this.forumCommand('/v1/admin/forum/posts', {
      kind: 'EDITORIAL',
      category: input.category,
      title: input.title,
      excerpt: input.excerpt,
      body_text: input.bodyText,
      source_id: input.sourceId ?? '00000000-0000-0000-0000-000000000001',
      ...(input.landingRoute !== undefined ? { landing_route: input.landingRoute.trim() || null } : {}),
      reason: input.reason,
    }, operationId);
  }

  // The server replaces the whole post, so what the form does not show goes back
  // as it came.
  async editForumPost(current: ForumPostDetail, input: EditForumPostInput, operationId?: string): Promise<ForumPostDetail> {
    return this.forumCommand(`/v1/admin/forum/posts/${encodeURIComponent(current.id)}/edit`, {
      category: input.category,
      title: input.title,
      excerpt: input.excerpt,
      body_text: input.bodyText,
      expected_revision: current.revision,
      ...current.kept,
      landing_route: input.landingRoute.trim() || null,
      reason: input.reason,
    }, operationId);
  }

  async publishForumPost(id: string, expectedRevision: number, reason: string, operationId?: string): Promise<ForumPostDetail> {
    return this.forumCommand(`/v1/admin/forum/posts/${encodeURIComponent(id)}/publish`, { expected_revision: expectedRevision, reason }, operationId);
  }

  async rejectForumPost(id: string, expectedRevision: number, reason: string, operationId?: string): Promise<ForumPostDetail> {
    return this.forumCommand(`/v1/admin/forum/posts/${encodeURIComponent(id)}/reject`, { expected_revision: expectedRevision, reason }, operationId);
  }

  private async forumCommand(path: string, body: unknown, operationId?: string): Promise<ForumPostDetail> {
    return forumPost(await this.request<ServerForumPost>('POST', path, { body, operationId }));
  }

  async agenda(): Promise<Agenda> {
    return this.request<Agenda>('GET', '/v1/admin/forum/schedules');
  }

  async schedulePost(id: string, expectedRevision: number, publishAt: string, format: string, reason: string, operationId: string): Promise<AgendaEntry> {
    return this.request<AgendaEntry>('POST', `/v1/admin/forum/posts/${encodeURIComponent(id)}/schedule`, {
      body: { expected_revision: expectedRevision, publish_at: publishAt, format, reason }, operationId,
    });
  }

  async unschedulePost(id: string, reason: string, operationId: string): Promise<void> {
    await this.request<unknown>('POST', `/v1/admin/forum/posts/${encodeURIComponent(id)}/unschedule`, { body: { reason }, operationId });
  }

  async listForumSources(): Promise<ForumSource[]> {
    const body = await this.request<{ items: ForumSource[] }>(
      'GET',
      '/v1/admin/forum/sources',
    );
    return body.items;
  }

  async setForumPostVisibility(id: string, hidden: boolean, expectedRevision: number, reason: string, operationId?: string): Promise<ForumPostDetail> {
    return this.forumCommand(`/v1/admin/forum/posts/${encodeURIComponent(id)}/${hidden ? 'hide' : 'unhide'}`, { expected_revision: expectedRevision, reason }, operationId);
  }

  // B-BR-EMP-647. The view checks the shape before it shows anything.
  async waitingPilots(): Promise<unknown> {
    return this.request<unknown>('GET', '/v1/admin/pilots');
  }

  // B-BR-EMP-648. The caller repeats the operation after a lost answer.
  async approvePilot(orgId: string, revision: number, reason: string, operationId: string): Promise<void> {
    await this.request<unknown>('POST', `/v1/admin/organizations/${encodeURIComponent(orgId)}/approve`,
      { body: { schema_version: 1, revision, reason }, operationId });
  }

  // B-BR-EMP-634. The operation identifier becomes the request reference the
  // company sees, so the caller owns it and repeats it after a lost answer.
  async requestSupport(orgId: string, operationId: string): Promise<string> {
    const body = await this.request<{ request_id?: unknown }>(
      'POST',
      `/v1/admin/organizations/${encodeURIComponent(orgId)}/support/request`,
      { body: { ...SUPPORT_SCOPE, revision: 1 }, operationId },
    );
    return typeof body?.request_id === 'string' ? body.request_id : '';
  }

  // Every read spends a new receipt and is audited for the company.
  async readSupport(orgId: string, requestId: string): Promise<unknown> {
    return this.request<unknown>(
      'POST',
      `/v1/admin/organizations/${encodeURIComponent(orgId)}/support/read`,
      { body: { ...SUPPORT_SCOPE, revision: 2, request_id: requestId } },
    );
  }

  private async request<T>(method: string, path: string, options: RequestOptions = {}): Promise<T> {
    const text = await this.exchange(method, path, options, (response) => (response.status === 204 ? undefined : response.text()));
    return (text === undefined ? undefined : JSON.parse(text)) as T;
  }

  private async exchange<T>(method: string, path: string, options: RequestOptions, read: (response: Response) => T | Promise<T>): Promise<T> {
    const mutate = options.mutate ?? method !== 'GET';
    const token = options.token ?? this.csrfToken;
    const headers: Record<string, string> = {};
    let payload: string | undefined;
    if (options.body !== undefined) {
      headers['Content-Type'] = 'application/json';
      payload = JSON.stringify(options.body);
    }
    if (mutate) {
      if (token === null && !options.allowAnonymous) {
        throw new Error('admin client has no csrf token');
      }
      if (token !== null) {
        headers['X-Admin-CSRF'] = token;
      }
      headers['Idempotency-Key'] = options.operationId ?? crypto.randomUUID();
    }
    // The limit holds until the last byte: a body can stall too.
    const signal = AbortSignal.timeout(this.limit);
    const travel = async <V>(step: () => V | Promise<V>): Promise<V> => {
      try {
        return await step();
      } catch (failure) {
        if (signal.aborted) throw new LateError('admin request got no answer in time');
        throw new NetworkError(`admin request failed: ${failure instanceof Error ? failure.message : 'network error'}`);
      }
    };
    // Call without a receiver: some fetch implementations (DOM) throw on
    // illegal invocation when called as a method of another object.
    const doFetch = this.fetchFn;
    const response = await travel(() => doFetch(path, { method, headers, body: payload, credentials: 'same-origin', signal }));
    // A 401 on an authenticated call means the session is gone. On the
    // anonymous login call it only means a wrong key: the caller shows it.
    // An answer to an earlier session says nothing about the open one.
    if (!options.allowAnonymous && token === this.csrfToken) {
      if (response.status === 401) this.onUnauthorized();
      else if (response.ok && path.startsWith('/v1/admin/')) this.onUsed();
    }
    if (!response.ok) {
      throw await AdminApi.toApiError(response, options.allowAnonymous === true);
    }
    return travel(() => read(response));
  }

  private static async toApiError(response: Response, entering: boolean): Promise<ApiError> {
    // The network fence and a route that is not there answer a plain 404.
    let code = response.status !== 404 ? 'admin.unavailable' : entering ? 'admin.unreachable' : 'admin.no-area';
    let message = 'Serviço indisponível. Tente mais tarde.';
    try {
      const envelope = (await response.json()) as ErrorEnvelope;
      if (envelope.error?.code) {
        code = envelope.error.code;
      }
      if (envelope.error?.message) {
        message = envelope.error.message;
      }
    } catch {
      // Keep the generic code/message when the body is not JSON.
    }
    let retryAfter: number | null = null;
    if (response.status === 429) {
      const raw = response.headers.get('Retry-After');
      const parsed = raw === null ? Number.NaN : Number.parseInt(raw, 10);
      retryAfter = Number.isFinite(parsed) && parsed > 0 ? parsed : null;
      code = 'admin.rate-limited';
    }
    return new ApiError(response.status, code, message, retryAfter);
  }
}

export interface SnapshotContributor {
  login: string;
  linked_account_id?: string;
  claim_id?: string;
  claim_state?: string;
  claim_proof_status?: string;
}

export interface GithubSnapshot {
  repo: string;
  fetched_at: string;
  stale: boolean;
  contributors: SnapshotContributor[];
}

export interface ClaimView {
  claim_id: string;
  account_id?: string;
  github_login: string;
  state: string;
  proof_status: string;
  gist_id?: string;
  override: boolean;
  decision_reason?: string;
  created_at: string;
  expires_at: string;
  decided_at?: string;
}

export interface ClaimPage {
  items: ClaimView[];
  next_cursor: string;
}

export interface ApproveResult {
  claim: ClaimView;
  grant: GrantView | null;
  login: string;
}

export interface RoleInfo {
  code: string;
  label: string;
}

/** A public badge that an account has or had (STF-07). */
export type AccountBadge = Pick<StaffAssignment, 'id' | 'role' | 'label' | 'state' | 'start_at' | 'end_at' | 'revoked_at'>;

export interface StaffAssignment {
  id: string;
  account_id: string;
  role: string;
  label: string;
  state: string;
  start_at: string;
  end_at: string | null;
  reason: string;
  created_at: string;
  revoked_at: string | null;
  revoke_reason?: string;
}

export interface AuditEvent {
  member_name?: string;
  member_id?: string;
  id: number;
  at: string;
  session_id?: string;
  action: string;
  target_type: string;
  target_id: string;
  reason: string;
  before?: unknown;
  after?: unknown;
  request_id: string;
  client_ip_hash: string;
}

export interface OwnerOverview {
  generated_at: string;
  accounts_total: number;
  pauta_active: number;
  play_last_day: string;
  days: {
    day: string; visits: number; play_clicks: number; play_installs: number | null;
    requests: number; errors_5xx: number; checkouts: number; editions: number;
  }[];
  pages: { page: string; visits: number; play_clicks: number }[];
  regions: { region: string; visits: number; accounts: number; requests: number }[];
  health: {
    database: boolean; schema: boolean; pool_total: number; pool_busy: number;
    survey_end: string; pending_jobs: number; failed_jobs: number;
  };
}

export interface UsageDay {
  day: string;
  price_reads: number;
  premium_status_checks: number;
  premium_catalog_reads: number;
  purchase_verifications: number;
  accounts_created: number;
}

export interface UsageReport {
  time_zone: string;
  active_paid_accounts: number;
  days: UsageDay[];
}

export interface DataSource {
  source: string;
  state: string | null;
  reason: string;
  since: string | null;
  data_on: string | null;
  failed_days: number;
  hand_made: boolean;
  checked_at: string | null;
}

export interface AuditPage {
  items: AuditEvent[];
  next_cursor: string;
}

export interface ContributorProfile {
  account_id?: string;
  display_name: string;
  links: { platform: string; handle: string; url: string }[];
  visibility: string;
  public_consent: boolean;
  show_roles_publicly: boolean;
  hidden_by_admin?: boolean;
  created_at?: string;
  updated_at?: string;
}

export interface ForumPostSummary {
  id: string;
  kind: string;
  category: string;
  title: string;
  excerpt: string;
  publication_state: string;
  visibility: string;
  revision: number;
  created_at: string;
  updated_at: string;
  published_at: string | null;
  landing_route: string;
}

export interface ForumPostDetail extends ForumPostSummary {
  body_text: string;
  source_name: string;
  /** Fields an edit must send back, because the panel does not show them. */
  kept: Record<string, unknown>;
}

/** A post as the administrative routes answer it. */
export interface ServerForumPost {
  ID: string;
  Kind: string;
  Category: string;
  Title: string;
  Excerpt: string;
  BodyText: string;
  Source: { Name: string } | null;
  SourceAttribution: { Name: string } | null;
  FirstPublishedAt: string | null;
  LocalCreatedAt: string;
  LocalUpdatedAt: string;
  PublicationState: string;
  Visibility: string;
  Revision: number;
  CommentsEnabled: boolean;
  Correction: string | null;
  Region: { UF: string; MunicipalityIBGE: number | null } | null;
  FuelProduct: string | null;
  StationID: string | null;
  landing_route?: string;
}

function forumPost(post: ServerForumPost): ForumPostDetail {
  return {
    id: post.ID, kind: post.Kind, category: post.Category, title: post.Title, excerpt: post.Excerpt, body_text: post.BodyText,
    source_name: post.SourceAttribution?.Name ?? post.Source?.Name ?? '—', publication_state: post.PublicationState,
    visibility: post.Visibility, revision: post.Revision, created_at: post.LocalCreatedAt, updated_at: post.LocalUpdatedAt,
    published_at: post.FirstPublishedAt, landing_route: post.landing_route ?? '',
    kept: {
      comments_enabled: post.CommentsEnabled, correction: post.Correction, fuel_product: post.FuelProduct,
      region_uf: post.Region?.UF ?? null, region_municipality_ibge: post.Region?.MunicipalityIBGE ?? null, station_id: post.StationID,
    },
  };
}

export interface AgendaEntry {
  post_id: string;
  title: string;
  kind: string;
  category: string;
  landing_route: string;
  format: string;
  publish_at: string;
  state: string;
  failure_code: string;
  approved_revision: number;
  revision: number;
  publication_state: string;
  visibility: string;
  published_at: string | null;
}

export interface Agenda {
  waiting: AgendaEntry[];
  published: AgendaEntry[];
  limit: number;
}

export interface ForumSource {
  id: string;
  code: string;
  name: string;
  kind: string;
  origin_url: string;
  fetch_url?: string;
  fetch_format?: string;
  collection_enabled: boolean;
  publication_enabled: boolean;
  rights_status: string;
  title_allowed: boolean;
  excerpt_allowed: boolean;
  image_allowed: boolean;
  terms_url: string;
  terms_sha256?: string;
  attribution: string;
  checkpoint_etag?: string;
  checkpoint_last_modified?: string;
  checkpoint_last_status?: string;
  checkpoint_failures: number;
  checkpoint_last_success_at?: string;
}

export interface ForumPostPage {
  items: ForumPostSummary[];
  next_cursor: string;
}

export interface ForumCommentReview {
  id: string;
  post_id: string;
  parent_id?: string;
  // Of the queue only. The parent has no text when it was removed.
  post_title?: string;
  parent_text?: string;
  public_alias: string;
  body_text: string;
  revision: number;
  publication_state: string;
  visibility: string;
  created_at: string;
  updated_at: string;
  published_at?: string;
}

export interface ForumCommentPage {
  items: ForumCommentReview[];
  next_cursor: string;
}

export interface CreateForumPostInput {
  category: string;
  title: string;
  excerpt: string;
  bodyText: string;
  sourceId?: string;
  landingRoute?: string;
  reason: string;
}

export interface EditForumPostInput {
  category: string;
  title: string;
  excerpt: string;
  bodyText: string;
  landingRoute: string;
  reason: string;
}

function asString(value: unknown): string {
  return typeof value === 'string' ? value : '';
}

function asOptionalString(value: unknown): string | undefined {
  return typeof value === 'string' && value !== '' ? value : undefined;
}

// The admin claim/profile endpoints predate the lowercase list views: field
// names may arrive capitalized. Normalize both shapes into the documented
// lowercase view.
function normClaim(raw: Record<string, unknown>): ClaimView {
  const pick = (...keys: string[]): string => {
    for (const key of keys) {
      const value = raw[key];
      if (typeof value === 'string' && value !== '') {
        return value;
      }
    }
    return '';
  };
  return {
    claim_id: pick('claim_id', 'ID'),
    account_id: asOptionalString(raw['account_id'] ?? raw['AccountID']),
    github_login: pick('github_login', 'GitHubLogin'),
    state: pick('state', 'State'),
    proof_status: pick('proof_status', 'ProofStatus'),
    gist_id: asOptionalString(raw['gist_id'] ?? raw['GistID']),
    override: raw['override'] === true || raw['Override'] === true,
    decision_reason: asOptionalString(raw['decision_reason'] ?? raw['DecisionReason']),
    created_at: pick('created_at', 'CreatedAt'),
    expires_at: pick('expires_at', 'ExpiresAt'),
    decided_at: asOptionalString(raw['decided_at'] ?? raw['DecidedAt']),
  };
}

function normProfile(raw: Record<string, unknown>): ContributorProfile {
  const links = Array.isArray(raw['links']) ? raw['links'] : raw['Links'];
  return {
    account_id: asOptionalString(raw['account_id'] ?? raw['AccountID']),
    display_name: asString(raw['display_name'] ?? raw['DisplayName']),
    links: (Array.isArray(links) ? links : []) as ContributorProfile['links'],
    visibility: asString(raw['visibility'] ?? raw['Visibility']),
    public_consent: (raw['public_consent'] ?? raw['PublicConsent']) === true,
    show_roles_publicly: (raw['show_roles_publicly'] ?? raw['ShowRolesPublicly']) === true,
    hidden_by_admin: (raw['hidden_by_admin'] ?? raw['HiddenByAdmin']) === true ? true : undefined,
  };
}

const EXTRA_ERROR_MESSAGES: Record<string, string> = {
  'contributor.invalid': 'Entrada inválida. Revise os campos.',
  'contributor.forbidden': 'Esta é a sua própria conta. Outra pessoa da equipe precisa decidir.',
  'contributor.not-found': 'Pedido ou perfil não encontrado.',
  'contributor.conflict': 'Já existe um registro concorrente.',
  'contributor.quota': 'Cota esgotada. Tente mais tarde.',
  'contributor.override-required': 'Falta a prova ou o login não está na lista do GitHub. Marque a opção de aceitar mesmo assim e escreva o motivo.',
  'contributor.claim-state': 'Este pedido já foi decidido, retirado ou venceu. Atualize a lista.',
  'contributor.unavailable': 'Serviço indisponível. Tente mais tarde.',
  'staff.invalid': 'Papel ou data inválidos.',
  'staff.account-ineligible': 'Conta suspensa, excluída ou inexistente.',
  'staff.exists': 'A conta já tem este papel.',
  'staff.already-revoked': 'Este papel já foi revogado.',
  'staff.not-found': 'Este papel não existe mais.',
  'staff.unavailable': 'Serviço indisponível. Tente mais tarde.',
  'forum.not-found': 'Publicação do fórum não encontrada.',
  'forum.revision-conflict': 'A publicação foi alterada por outro usuário. Recarregue os dados antes de salvar.',
  'forum.missing-rights': 'A fonte selecionada não possui direitos de publicação aprovados.',
  'forum.schedule-invalid': 'Escolha uma data entre agora e um ano à frente.',
  'forum.not-scheduled': 'Este post não está mais na agenda. Atualize a página.',
  'forum.agenda-full': 'A agenda está cheia: já há 200 posts esperando. Publique ou retire algum.',
  'forum.bulletin-immutable': 'O texto deste boletim é feito pelos números da pesquisa e não pode ser editado.',
  'forum.body-empty': 'Escreva o texto da publicação antes de agendar ou publicar.',
  'forum.invalid': 'Dados da publicação inválidos. Revise os campos.',
  'forum.disabled': 'O fórum está desligado neste servidor.',
  'forum.unavailable': 'Serviço de fórum indisponível. Tente mais tarde.',
  'moderation.closed': 'Este caso já foi decidido. Atualize a lista.',
  'moderation.action-refused': 'Esta decisão não vale para este tipo de conteúdo.',
  'moderation.target-state': 'O conteúdo mudou e não aceita mais esta decisão. Abra o caso de novo.',
  'station-claim.checks-required': 'Marque as três conferências antes de aprovar.',
  'station-claim.changed': 'O pedido mudou depois que você o abriu. Abra de novo e confira os documentos antes de decidir.',
  'station-claim.message-required': 'Escreva o texto que a pessoa vai ler sobre a suspensão.',
  'station-claim.closed': 'Este pedido já foi decidido ou cancelado. Atualize a lista.',
  'station-claim.no-document': 'O pedido não tem mais um documento disponível. Peça o envio de novo.',
  'station-claim.account-inactive': 'A conta de quem pediu não está ativa.',
  'station-claim.registry-changed': 'O CNPJ do posto no registro oficial não é o do pedido.',
  'station-claim.own-request': 'Você não pode decidir o seu próprio pedido.',
  'station-claim.representation-state': 'A situação da representação mudou. Atualize a lista.',
  'station-claim.document-unavailable': 'O documento não pôde ser lido com segurança. Tente mais tarde.',
  'coins.closed': 'Esta visita já foi decidida ou encerrada. Veja a situação atual.',
  'coins.review-not-ready': 'Esta visita não pode mais ser aprovada: a foto venceu ou a análise já terminou.',
  'coins.own-visit': 'Você não pode decidir sobre a conta ligada a você. Peça a outra pessoa da equipe.',
  'coins.photo-unavailable': 'A foto não pôde ser lida com segurança. Tente mais tarde.',
  'organization.conflict': 'A empresa mudou depois que a lista foi aberta. Confira a situação atual na lista e tente de novo.',
  'organization.invalid': 'Dados inválidos. Revise o motivo.',
  'organization.not-found': 'A empresa não está mais nesta situação. Atualize a lista.',
  'organization.unavailable': 'Serviço indisponível. Nada foi alterado na empresa.',
  'support.not-found': 'Acesso indisponível. Confira o código da empresa, a atribuição deste atendente e se a empresa autorizou e ainda mantém o acesso.',
  'support.conflict': 'Este pedido mudou de situação. Confirme com a empresa e consulte de novo.',
  'support.invalid': 'O pedido não corresponde ao acesso permitido.',
  'support.unavailable': 'Suporte indisponível. Nenhum dado da empresa foi liberado.',
  'helpdesk.invalid': 'Entrada inválida. Revise o texto e o motivo.',
  'helpdesk.not-found': 'Chamado ou anexo indisponível. Atualize a lista.',
  'helpdesk.conflict': 'O chamado mudou e não aceita mais esta ação. Confira a situação atual.',
  'helpdesk.too-large': 'Texto grande demais.',
  'helpdesk.unavailable': 'Serviço indisponível. Tente mais tarde.',
};

export function extraErrorMessage(code: string): string | null {
  return EXTRA_ERROR_MESSAGES[code] ?? null;
}

export interface CrashGroup {
  signature: string;
  count: number;
  report: { version: string; android: number; model: string; screen: string; frames: string[] };
}
