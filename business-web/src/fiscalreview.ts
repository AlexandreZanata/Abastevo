import { isUuid, record } from './model.js';
import { check, day, known } from './reviewqueue.js';
import { integer } from './fiscalvalues.js';

export const REGIMES = {
  SIMPLES_ME_EPP: 'Simples Nacional · ME ou EPP',
  MEI: 'Microempreendedor individual (MEI)',
  OTHER: 'Outro regime',
  UNKNOWN: 'Ainda não sei',
};
export const FINDINGS = {
  OUTSIDE_SORRISO: 'O estabelecimento fica fora de Sorriso (MT). Confira as regras do município informado.',
  OTHER_SERVICE_CITY: 'Os municípios são diferentes. Verifique onde o imposto incide antes de definir o município competente.',
  FUTURE_COMPETENCE: 'A competência é posterior ao dia da conferência. Revise a data do serviço.',
  REGIME_UNKNOWN: 'Confirme o regime do prestador na data do serviço.',
  MEI_REVIEW: 'O MEI exige análise própria. Confira as regras específicas com o responsável fiscal.',
  OTHER_REGIME: 'O regime indicado está fora do cenário do beta. Solicite uma análise específica.',
  HISTORICAL_ROUTE: 'Para competências anteriores a 01/11/2026, confira as regras e o sistema da época.',
  NATIONAL_REVIEW: 'O caso pode ser analisado para um teste futuro no padrão nacional. A habilitação ainda precisa ser confirmada.',
  VERIFY_CLASSIFICATION: 'Confira os códigos nacional e municipal, a descrição do serviço e os dados do tomador.',
  VERIFY_TAX_RULES: 'Revise a incidência, as deduções, as retenções e os tributos aplicáveis.',
  VERIFY_CREDENTIALS: 'Antes de qualquer teste oficial, verifique a representação legal, a inscrição, as credenciais e a documentação oficial vigente.',
};

export interface ReviewInput {
  draft_id: string; competence: string; regime: string; provider_city: string; service_city: string; service_code: string;
}
type Finding = keyof typeof FINDINGS;
const calendar = (value: unknown): value is string => day(value) && !value.startsWith('0000-');
const city = (value: unknown): value is string => typeof value === 'string' && /^[0-9]{7}$/.test(value) && value !== '0000000';

export function reviewRequest(input: ReviewInput) {
  const data = record(input);
  const {draft_id, competence, regime, provider_city, service_city, service_code} = data;
  check(Object.keys(data).length === 6 && isUuid(draft_id) && calendar(competence) && competence.startsWith('20') && known(REGIMES, regime) &&
    city(provider_city) && city(service_city) && typeof service_code === 'string' && /^[0-9]{6}$/.test(service_code) &&
    service_code !== '000000');
  return {draft_id, competence, regime, provider_city, service_city, service_code};
}

export function parseReview(raw: unknown, input: ReturnType<typeof reviewRequest>, sale: string, visibleAmount?: number) {
  const r = record(raw);
  const amount = integer(r.amount_centavos), findings = r.findings;
  check(Object.keys(r).length === 6 && r.draft_id === input.draft_id && r.sale_id === sale && isUuid(sale) &&
    sale !== input.draft_id && amount > 0 && (visibleAmount === undefined || visibleAmount === amount) &&
    calendar(r.review_day) && r.issuance === 'BLOCKED' && Array.isArray(findings));
  // Check the complete ordered response. Never infer approval from missing findings.
  const expected: Finding[] = [];
  if (input.provider_city !== '5107925') expected.push('OUTSIDE_SORRISO');
  if (input.service_city !== input.provider_city) expected.push('OTHER_SERVICE_CITY');
  if (input.competence > r.review_day) expected.push('FUTURE_COMPETENCE');
  switch (input.regime) {
    case 'UNKNOWN': expected.push('REGIME_UNKNOWN'); break;
    case 'MEI': expected.push('MEI_REVIEW'); break;
    case 'OTHER': expected.push('OTHER_REGIME'); break;
    case 'SIMPLES_ME_EPP':
      if (input.competence < '2026-11-01') expected.push('HISTORICAL_ROUTE');
      break;
  }
  if (!expected.length) expected.push('NATIONAL_REVIEW');
  expected.push('VERIFY_CLASSIFICATION', 'VERIFY_TAX_RULES', 'VERIFY_CREDENTIALS');
  check(findings.length === expected.length && expected.every((code, index) => findings[index] === code));
  return {draft:input.draft_id, day:r.review_day, amount, findings:expected};
}
