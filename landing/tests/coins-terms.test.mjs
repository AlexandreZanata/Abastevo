import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { build } from '../scripts/build.mjs';
import { loadSite } from '../scripts/content/site.mjs';

// The program terms, the server's policy and the rules inside the app are one
// text with one version (docs/product/community/coins.md, B-BR-COIN-01).
const repo = new URL('../../', import.meta.url);
const file = (name) => fs.readFileSync(new URL(name, repo), 'utf8');
const policy = file('backend/internal/modules/coins/domain/policy.go');
const presence = file('backend/internal/modules/coins/domain/presence.go');
const kotlin = file('domain/src/main/kotlin/com/anpfuel/domain/coins/CoinsWallet.kt');
const app = file('app/src/main/res/values-pt-rBR/coins.xml');
const links = file('app/src/main/kotlin/com/anpfuel/app/ui/privacy/PrivacyDocumentLinks.kt');
const ROUTE = '/regulamento-abastevo-coins/';

const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-coins-terms-'));
build({ outDir: out, origin: 'https://abastevo.com.br' });
test.after(() => fs.rmSync(out, { recursive: true, force: true }));
const html = () => fs.readFileSync(path.join(out, ROUTE, 'index.html'), 'utf8');
const words = (raw) => raw.replace(/<[^>]+>/g, ' ').replace(/&nbsp;/g, ' ').replace(/\s+/g, ' ');
const article = () => words(html().match(/<article\b[\s\S]*?<\/article>/)[0]);

/** A constant of the Go policy: a count, or a number of hours. */
function go(name, source = policy) {
  const value = source.match(new RegExp(`^\\s*${name}\\s*=\\s*(.+?)(?:\\s*//.*)?$`, 'm'))?.[1];
  assert.ok(value, `policy has no ${name}`);
  return value.replace(' * time.Hour', '').split('*').reduce((product, factor) => product * Number(factor), 1);
}
const text = (name) => app.match(new RegExp(`<string name="${name}">([^<]*)</string>`))[1];

test('the program terms are a public legal page with one version everywhere', () => {
  const page = html();
  const version = page.match(/data-terms-version="([^"]+)"/)[1];
  assert.equal(policy.match(/CurrentTermsVersion = "([^"]+)"/)[1], version);
  assert.equal(kotlin.match(/TERMS_VERSION = "([^"]+)"/)[1], version);
  assert.ok(article().includes(version), 'the reader sees the version that joining records');
  assert.match(page, /rel="canonical" href="https:\/\/abastevo\.com\.br\/regulamento-abastevo-coins\/"/);
  assert.doesNotMatch(page.match(/<main\b[\s\S]*?<\/main>/)[0], /<form\b|<iframe\b|<script\b/);
  assert.equal(loadSite(new URL('landing', repo).pathname).registry.get(ROUTE).legal, true);
  assert.match(links, /COINS_TERMS = "https:\/\/abastevo\.com\.br\/regulamento-abastevo-coins\/"/);
});

test('every amount, limit and period of the terms is the one of the server', () => {
  const body = article();
  const days = (name) => go(name) / 24;
  for (const sentence of [
    `${go('CoinsStaleStation')} moedas`,
    `${go('CoinsNewPrice')} moedas`,
    `${go('CoinsConfirmation')} moedas`,
    `nos últimos ${days('StationStaleAfter')} dias`,
    `não teve preço daquele combustível nas últimas ${go('FuelStaleAfter')} horas`,
    `até ${go('DailyVisits')} visitas por dia`,
    `até ${go('WeeklyCoins')} moedas por semana`,
    `${go('ReviewedVisits')} visitas aprovadas`,
    `${go('ReleaseDelay')} horas`,
    `${go('OfferWeekCoins')} moedas por ${go('OfferWeekDays')} dias de Premium`,
    `pelo menos ${days('FirstExchangeAge')} dias`,
    `${go('FirstExchangeVisits')} visitas que valeram moedas`,
    `${go('FirstExchangeDays')} dias diferentes`,
    `${days('PremiumBank')} dias`,
    `${days('Retention')} dias`,
    `${go('NearRadiusM', presence)} metros`,
    `até ${go('MaxAccuracyM', presence)} metros`,
    `${24 - go('PhotoCleanupMargin')} horas depois`,
    `mais de ${24 - go('PhotoCleanupMargin') - go('PhotoReviewWindow')} horas depois`,
  ]) assert.ok(body.includes(sentence), sentence);
  // The two limits of one station are written in words.
  assert.equal(go('DailyStationVisits'), 1);
  assert.equal(go('WeekStationVisits'), 2);
  assert.ok(body.includes('No mesmo posto, uma visita por dia e duas por semana'));
});

test('the rules inside the app say the same as the terms', () => {
  const worth = text('coins_rules_worth');
  for (const [coins, about] of [['CoinsStaleStation', 'posto sem preço'], ['CoinsNewPrice', 'preço que mudou'], ['CoinsConfirmation', 'primeira confirmação']]) {
    assert.ok(worth.includes(`${go(coins)} moedas: ${about}`), about);
  }
  assert.ok(text('coins_rules_limits').includes(`Até ${go('DailyVisits')} visitas por dia e ${go('WeeklyCoins')} moedas por semana`));
  assert.ok(text('coins_rules_limits').includes('uma visita por dia e duas por semana'));
  const review = text('coins_rules_review');
  assert.ok(review.includes(`suas ${go('ReviewedVisits')} primeiras visitas`));
  assert.ok(review.includes(`até ${go('ReleaseDelay')} horas`));
  assert.match(review, /sem conferência a tempo pode valer zero/);
  const exchange = text('coins_rules_exchange');
  assert.ok(exchange.includes(`${go('OfferWeekCoins')} moedas valem ${go('OfferWeekDays')} dias de Premium`));
  assert.ok(exchange.includes(`conta de ${go('FirstExchangeAge') / 24} dias e ${go('FirstExchangeVisits')} visitas que valeram moedas, em ${go('FirstExchangeDays')} dias diferentes`));
  assert.ok(exchange.includes(`se somam até ${go('PremiumBank') / 24}`));
  assert.match(text('coins_rules_account'), /Conta bloqueada guarda o saldo, mas não ganha nem troca/);
  for (const promise of ['vendidas', 'transferidas', 'trocadas por dinheiro', 'não dá prêmio', 'com aviso']) {
    assert.ok(text('coins_rules_money').includes(promise), promise);
    assert.ok(article().includes(promise), promise);
  }
});

test('sending a price is a choice, never work, a bet or a prize draw', () => {
  const body = article();
  assert.match(body, /Participar é opcional e gratuito/);
  assert.match(body, /não é trabalho, emprego nem prestação de serviço/);
  assert.match(body, /não há sorteio, aposta nem concurso/i);
  assert.doesNotMatch(body, /salário|remunera|ganhe dinheiro|renda extra|vale R\$|cashback|garantimos/i);
  assert.match(html(), /href="\/privacidade\/#abastevo-coins"/);
  assert.match(html(), /href="https:\/\/wa\.me\/556696314240\?/);
  assert.match(body, /ZAFLAS INOVA SIMPLES/);
});

test('the general terms lead to the terms of the program', () => {
  for (const route of ['termos', 'en/terms', 'es/terminos']) {
    const page = fs.readFileSync(path.join(out, route, 'index.html'), 'utf8');
    assert.match(page, /id="[a-z0-9-]*abastevo-coins[a-z0-9-]*"/, route);
    assert.match(page, new RegExp(`href="${ROUTE}"`), route);
  }
});
