import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { build } from '../scripts/build.mjs';

const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-policy-'));
build({outDir:out, origin:'https://abastevo.com.br'});
const read = route => fs.readFileSync(path.join(out,route,'index.html'),'utf8');
const main = html => html.match(/<main\b[\s\S]*?<\/main>/)?.[0] ?? '';
test.after(()=>fs.rmSync(out,{recursive:true,force:true}));

test('privacy remains public static HTML with controller identity, actual rights contact and working section links',()=>{
 const html=read('privacidade'),body=main(html);
 assert.match(body,/ZAFLAS INOVA SIMPLES/);
 assert.match(body,/67\.852\.667\/0001-93/);
 assert.match(body,/9631-4240/);
 assert.match(body,/href="https:\/\/wa\.me\/556696314240(?:\?[^"<>]*)?"/);
 assert.match(body,/href="tel:\+556696314240"/);
 assert.match(body,/data-policy-version="2026-12-23-v1.4"/);
 assert.match(body,/id="privacidade-pauta"/);
 assert.match(body,/cookie de indicação/);
 assert.match(body,/id="anuncios-recompensados"/);
 assert.match(body,/AdMob/);
 assert.match(body,/não personalizados/);
 for(const id of ['controlador','dados','localizacao','fotos','bases-legais','compartilhamento','transferencias','retencao','direitos','exclusao','seguranca','criancas','alteracoes']) assert.ok(body.includes(`id="${id}"`),id);
 for(const [,anchor] of body.matchAll(/href="#([^"]+)"/g)) assert.ok(body.includes(`id="${anchor}"`),anchor);
 assert.doesNotMatch(body,/<form\b|<iframe\b|<script\b|type="password"/);
 assert.match(html,/rel="canonical" href="https:\/\/abastevo\.com\.br\/privacidade\/"/);
});

test('published privacy policies describe aggregate counts, opt-outs and offline state estimates',()=>{
 for (const route of ['privacidade','en/privacy','es/privacidad']) {
  const body = main(read(route));
  for (const topic of ['Google Play','Do Not Track','Global Privacy Control','400','IP-to-City Lite','CC BY 4.0','https://db-ip.com/']) {
   assert.ok(body.includes(topic),route+' '+topic);
  }
 }
});

test('account deletion has a private outside-app route and never asks for a public issue or credentials',()=>{
 const body=main(read('excluir-conta'));
 assert.match(body,/href="https:\/\/wa\.me\/556696314240\?/);
 assert.match(body,/href="tel:\+556696314240"/);
 assert.match(body,/sem reinstalar/i);
 assert.match(body,/Gerenciar conta/);
 assert.match(body,/Excluir minha conta/);
 assert.match(body,/href="\/privacidade\/#retencao"/);
 assert.doesNotMatch(body,/href="https:\/\/github\.com\/[^"\s]+\/issues/);
 assert.doesNotMatch(body,/nome de usuário através|excluídos imediatamente dos bancos|garantimos.*todas as cópias/i);
 assert.match(body,/não envie[^<]*(?:chave|senha)/i);
});

test('the current notice distinguishes SDK diagnostics, local tracks and long-lived records from transient evidence',()=>{
 const body=main(read('privacidade'));
 for(const topic of ['Google ML Kit','Nominatim','WhatsApp','EXIF','trajetos','24 horas','Brasil','registros financeiros','treinamento','6 meses','Stripe','Asaas']) assert.ok(body.includes(topic),topic);
 assert.match(body,/coleta para treinamento[^<]*desativada/i);
 assert.doesNotMatch(body,/não (?:coleta|coletamos|transmite|transmitimos) (?:quaisquer )?dados pessoais|somente uma vez|todas as fotos[^<]*24 horas/i);
 assert.doesNotMatch(body,/example\.invalid|\[(?:CONTATO|EMAIL|PROVEDOR|PRAZO|CONTROLADOR)\]/i);
 assert.match(body,/novas finalidades[^<]*consentimento/i);
});

test('company pilot describes approval, company data, personal separation and limits', () => {
 const privacy = fs.readFileSync(new URL('../static/privacidade/index.html',import.meta.url),'utf8');
 const terms = fs.readFileSync(new URL('../static/termos/index.html',import.meta.url),'utf8');
 assert.match(terms,/Piloto gratuito do Abastevo Empresas/);
 assert.match(terms,/administrador do Abastevo precisa aprovar/);
 assert.match(privacy,/Esse vínculo não dá acesso à sua chave/);
 assert.match(privacy,/histórico operacional e de auditoria/);
});

test('Abastevo Coins is described with what the code keeps, for how long and who sees it', () => {
 const repo = new URL('../../', import.meta.url);
 const code = name => fs.readFileSync(new URL(name, repo), 'utf8');
 const days = Number(code('backend/internal/modules/coins/domain/policy.go').match(/Retention = (\d+) \* 24 \* time\.Hour/)[1]);
 const hashDays = Number(code('backend/internal/modules/evidence/application/sweep.go').match(/HashRetention\s*=\s*(\d+) \* 24 \* time\.Hour/)[1]);
 const tables = code('backend/db/migrations/000391_abastevo_coins.sql').replace(/--.*$/gm,'');
 assert.doesNotMatch(tables, /latitude|longitude|distance|accuracy|installation_id\b/i, 'the program stores no position and no raw identifier');
 const body = main(read('privacidade'));
 const entry = id => body.match(new RegExp(`<div id="${id}">[\\s\\S]*?</div>`))[0].replace(/<[^>]+>/g,' ').replace(/\s+/g,' ');
 const data = entry('abastevo-coins'), kept = entry('retencao-abastevo-coins');
 for (const fact of ['identificador aleatório','resumo criptográfico','uma só conta por celular','perto do posto, longe','saldo','movimentos','suspensão','cada abertura fica registrada','podem ver o saldo','começa desligada']) assert.ok(data.includes(fact), fact);
 assert.match(body, /href="\/regulamento-abastevo-coins\/"/);
 assert.match(body, /Não guardamos coordenadas, distância nem precisão/);
 assert.match(body, /Quem não participa não envia posição com a foto/);
 assert.ok(body.includes(`até ${hashDays} dias um resumo numérico da imagem`));
 assert.ok(kept.includes(`Depois de ${days} dias, a visita deixa de guardar o posto`));
 assert.match(kept, /Excluir a conta apaga/);
 assert.match(main(read('excluir-conta')), /Abastevo Coins/);
 for (const [route, near] of [['en/privacy','near the station'], ['es/privacidad','cerca de la estación']]) {
  const text = main(read(route));
  for (const topic of ['Abastevo Coins', near, `${days} d`, 'href="/regulamento-abastevo-coins/"']) assert.ok(text.includes(topic), route+' '+topic);
 }
});
