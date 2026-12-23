/* Field rules, messages and terms layout of the developer console.
 * No page access: the build and the tests run this file in Node. Each rule
 * mirrors the backend, which stays the authority; here it only answers
 * before a request that the backend would refuse.
 */
(() => {
  const bytes = (text) => new TextEncoder().encode(text).length;
  const digits = (text) => text.replace(/[.\/-]/g, '');

  /** account/domain/keyaccount.go ValidUsername. */
  const USERNAME = /^[a-z][a-z0-9]{2,19}$/;
  const username = (raw) => raw.trim().toLowerCase();

  /** The closest accepted name, or '' when there is none to suggest. */
  function suggestUsername(raw) {
    const name = username(raw).normalize('NFD').replace(/[^a-z0-9]/g, '').replace(/^[0-9]+/, '').slice(0, 20);
    return USERNAME.test(name) ? name : '';
  }

  function usernameError(raw) {
    const name = username(raw);
    if (!name) return 'Digite um nome de usuário.';
    if (USERNAME.test(name)) return '';
    const hint = suggestUsername(raw);
    const example = hint && hint !== name ? ` Sugestão: ${hint}.` : '';
    if (/\s/.test(name)) return `O nome não pode ter espaços.${example}`;
    if (/[^a-z0-9]/.test(name)) return `Use só letras sem acento e números, sem símbolos.${example}`;
    if (/^[0-9]/.test(name)) return `O nome precisa começar com uma letra.${example}`;
    if (name.length < 3) return 'O nome precisa ter pelo menos 3 caracteres.';
    return `O nome pode ter no máximo 20 caracteres. O seu tem ${name.length}.`;
  }

  /** account/domain/keyaccount.go CanonicalKey: separators are for reading only. */
  const accountKey = (raw) => raw.replace(/[\s_-]/g, '').toLowerCase();

  function accountKeyError(raw) {
    const key = accountKey(raw);
    if (!key) return 'Cole a chave da sua conta.';
    if (/[^a-z0-9]/.test(key)) return 'A chave tem só letras e números. Copie de novo, sem outros símbolos.';
    if (key.length !== 32) return `A chave tem 32 caracteres e a digitada tem ${key.length}. Confira se copiou inteira.`;
    // account/domain/keyaccount.go leaves these out because they are easy to misread.
    const misread = key.match(/[ilo01]/);
    return misread ? `A chave nunca usa i, l, o, 0 ou 1, e a digitada tem “${misread[0]}”. Copie de novo.` : '';
  }

  /** commercialapi/adapters/store.go CreateWorkspace and cleanCNPJ. */
  function workspaceNameError(raw) {
    const size = bytes(raw.trim());
    if (size === 0) return 'Digite o nome da empresa ou do projeto.';
    if (size < 2) return 'O nome precisa ter pelo menos 2 caracteres.';
    return size > 120 ? 'O nome está longo demais. Use até 120 caracteres; os acentuados contam como 2.' : '';
  }

  const cnpjError = (raw) => (raw.trim() === '' || /^[0-9]{14}$/.test(digits(raw.trim()))
    ? '' : 'O CNPJ tem 14 números, como 00.000.000/0000-00. Corrija ou deixe em branco.');

  /** commercialapi/domain/key.go ValidateLabel. */
  function labelError(raw) {
    const label = raw.trim();
    if (!label) return 'Dê um nome para reconhecer a chave, como erp-prod.';
    return bytes(label) > 100 ? 'O nome está longo demais. Use até 100 caracteres; os acentuados contam como 2.' : '';
  }

  const allowlist = (raw) => raw.split(',').map((entry) => entry.trim()).filter(Boolean);

  function isAddress(entry) {
    const [address, prefix, ...rest] = entry.split('/');
    const v6 = address.includes(':');
    if (rest.length || (prefix !== undefined && !(/^(?:0|[1-9][0-9]{0,2})$/.test(prefix) && Number(prefix) <= (v6 ? 128 : 32)))) return false;
    // The backend parses IPv6 in full; a wrong one still comes back refused.
    if (v6) return /^[0-9a-f:.]{2,45}$/i.test(address);
    const parts = address.split('.');
    return parts.length === 4 && parts.every((part) => /^(?:0|[1-9][0-9]{0,2})$/.test(part) && Number(part) <= 255);
  }

  /** commercialapi/domain/key.go NormalizeCIDRs. */
  function allowlistError(raw) {
    const entries = allowlist(raw);
    if (entries.length > 32) return `A lista aceita até 32 endereços. A sua tem ${entries.length}.`;
    const wrong = entries.find((entry) => !isAddress(entry));
    return wrong ? `"${wrong}" não é um IP válido. Exemplos: 203.0.113.10 ou 198.51.100.0/24.` : '';
  }

  const MESSAGES = {
    'account.username-taken': 'Esse nome de usuário já está em uso. Escolha outro.',
    'account.username-invalid': 'Use de 3 a 20 letras sem acento e números, começando com uma letra.',
    'account.bad-body': 'O servidor não aceitou os dados enviados. Confira o campo e tente de novo.',
    'account.key-invalid': 'Nenhuma conta usa essa chave. Confira se você copiou a chave inteira.',
    'account.account-suspended': 'Esta conta está suspensa. Fale com o suporte do Abastevo.',
    'account.account-deleted': 'Esta conta foi excluída. Crie uma nova conta.',
    'developer.unauthorized': 'Sua sessão terminou. Entre de novo com a chave da conta.',
    'developer.signup_closed': 'O cadastro de novos workspaces está fechado no momento.',
    'developer.origin_refused': 'Abra o console pelo endereço oficial do Abastevo e tente de novo.',
    'developer.invalid_input': 'O servidor não aceitou os dados enviados. Confira os campos e tente de novo.',
    'developer.malformed': 'O servidor não aceitou os dados enviados. Confira os campos e tente de novo.',
    'developer.not_found': 'Este item não está mais disponível. Entre de novo para ver a lista atual.',
    'developer.conflict': 'Os dados mudaram enquanto você usava o console. Entre de novo para ver a versão atual.',
    'developer.forbidden': 'O seu plano ou o estado do workspace não permite esta ação.',
  };

  /** The same code means different things in different forms. */
  const BY_ACTION = {
    workspace: {
      'developer.invalid_input': 'O servidor não aceitou os dados. Confira o nome e o CNPJ.',
    },
    key: {
      'developer.forbidden': 'O seu plano não permite esta chave. Confira o limite de chaves ativas e se a lista de IPs faz parte do plano.',
      'developer.invalid_input': 'O servidor não aceitou os dados. Confira a identificação e os endereços IP.',
    },
    'billing/checkout': {
      'developer.conflict': 'Este workspace já tem uma assinatura. Para trocar de plano, use "Gerenciar assinatura".',
      'developer.unavailable': 'O pagamento não abriu e nada foi cobrado. Tente de novo em alguns minutos.',
    },
    'billing/portal': {
      'developer.conflict': 'Ainda não há assinatura para gerenciar.',
    },
  };

  /** What to do when the answer never came: the request may have been done. */
  const NO_ANSWER = {
    account: 'Sem resposta do servidor, e a conta pode ter sido criada sem mostrar a chave. Confira a conexão e tente de novo; se o nome aparecer em uso, escolha outro.',
    key: 'Sem resposta do servidor. Confira a conexão e veja a lista abaixo: se a chave aparecer nela, revogue-a e emita outra.',
    'billing/checkout': 'O pagamento não abriu e nada foi cobrado. Confira a conexão e tente de novo.',
  };

  /** Message for a failed request: { status, code, retryAfter }. No status means no answer at all. */
  function failure({ status, code, retryAfter } = {}, action = '') {
    if (!status) return NO_ANSWER[action] || 'Sem resposta do servidor. Confira a conexão e tente de novo.';
    if (status === 429) {
      const minutes = Math.ceil(Number(retryAfter) / 60);
      const wait = minutes > 1 ? `Espere ${minutes} minutos` : 'Espere um minuto';
      return `Muitas tentativas seguidas. ${wait} e tente de novo.`;
    }
    const known = BY_ACTION[action]?.[code] || MESSAGES[code];
    if (known) return known;
    if (status >= 500) return 'O serviço está fora do ar no momento. Tente de novo em alguns minutos.';
    return `Não deu certo. Tente de novo e, se continuar, informe o código ${code} ao suporte.`;
  }

  /** Splits the numbered terms for reading. Null when a single character would change. */
  function parseTerms(text) {
    const [title, ...blocks] = text.split('\n').filter((line) => line !== '');
    const items = blocks.map((line) => /^([0-9]+)\. ([^:]+): (.+)$/.exec(line))
      .map((match) => match && { number: match[1], heading: match[2], body: match[3] });
    if (!title || items.length === 0 || items.includes(null)) return null;
    const rebuilt = `${title}\n\n${items.map((item) => `${item.number}. ${item.heading}: ${item.body}`).join('\n')}`;
    return rebuilt === text ? { title, items } : null;
  }

  globalThis.consoleForms = {
    username, usernameError, accountKey, accountKeyError, workspaceNameError, cnpjError,
    labelError, allowlist, allowlistError, failure, parseTerms,
  };
})();
