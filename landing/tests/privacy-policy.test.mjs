import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { build } from '../scripts/build.mjs';

const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-policy-'));
// Use the same edition as the CLI so the paid site's notices and links
// are verified on the actual collection of routes.
build({outDir:out, origin:'https://abastevo.com.br',
 marketDir:path.resolve(import.meta.dirname,'../../backend/internal/modules/market/snapshot/data')});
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
 assert.match(body,/data-policy-version="2026-12-28-v1.7"/);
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

test('the separate chat notice covers grants, external copies and revocation in every policy locale', () => {
 const pages = {
  'privacidade': ['chave', 'estado', 'combustível', 'litros', 'recibo', 'Revogar acesso', 'provedor', 'arquivos', 'memória', 'distância', 'viagens', 'km/L'],
  'en/privacy': ['account key', 'state', 'fuel', 'litres', 'receipt', 'Revoke access', 'provider', 'files', 'memory', 'distance', 'trips', 'km/L'],
  'es/privacidad': ['clave', 'estado', 'combustible', 'litros', 'recibo', 'Revocar acceso', 'proveedor', 'archivos', 'memoria', 'distancia', 'viajes', 'km/L'],
 };
 for (const [route, topics] of Object.entries(pages)) {
  const body = main(read(route));
  const notice = body.match(/<aside id="conexao-chat"[^>]*>([\s\S]*?)<\/aside>/);
  assert.ok(notice && notice.index > body.lastIndexOf('</article>'), route);
  for (const term of ['10 min', 'ANP', 'CSV', '120', ...topics]) assert.ok(notice[1].includes(term), route + ' ' + term);
  assert.doesNotMatch(notice[1], /<script|<form|<iframe|<img/);
 }
 assert.doesNotMatch(main(read('termos')), /id="conexao-chat"/);
});

test('Mercado explains the optional plan separately from each accepted document', () => {
 for (const [terms, privacy, price] of [
  ['termos', 'privacidade', 'R$ 49,90'], ['en/terms', 'en/privacy', 'BRL 49.90'],
  ['es/terminos', 'es/privacidad', '49,90 BRL'],
 ]) {
  for (const [route, topics] of [[terms, [price, '10', 'UTC', 'Gerenciar assinatura']], [privacy, ['IP', '10']]]) {
   const body = main(read(route));
   const notice = body.match(/<aside id="mercado-pro"[^>]*>([\s\S]*?)<\/aside>/);
   assert.ok(notice && notice.index > body.lastIndexOf('</article>'), route);
   assert.ok(notice[1].includes('href="/mercado/pro/#conta"'), route);
   assert.ok(main(read('mercado/pro')).includes('id="conta"'));
   for (const term of ['Abastevo Mercado Pro', 'Stripe', ...topics]) assert.ok(notice[1].includes(term), route + ' ' + term);
   assert.doesNotMatch(notice[1], /<script|<form|<iframe|<img/);
  }
 }
});

test('the published legal documents carry one day',()=>{
 const landing=name=>fs.readFileSync(new URL('../'+name,import.meta.url),'utf8');
 const day=landing('static/privacidade/index.html').match(/data-policy-version="(\d{4}-\d\d-\d\d)-v/)[1];
 const [year,month,date]=day.split('-').map(Number);
 const written=(language)=>new Intl.DateTimeFormat(language,{day:'numeric',month:'long',year:'numeric',timeZone:'UTC'}).format(new Date(Date.UTC(year,month-1,date)));
 const pages={
  'static/privacidade/index.html':'pt-BR','static/excluir-conta/index.html':'pt-BR',
  'content/translations/en/legais/privacy.md':'en-US','content/translations/en/legais/terms.md':'en-US','content/translations/en/legais/delete-account.md':'en-US',
  'content/translations/es/legais/privacidad.md':'es-ES','content/translations/es/legais/terminos.md':'es-ES','content/translations/es/legais/eliminar-cuenta.md':'es-ES',
 };
 for(const [name,language] of Object.entries(pages)) {
  const page=landing(name);
  assert.ok(page.includes(written(language)),`${name} must show ${written(language)}`);
  for(const [,found] of page.matchAll(/(?:<time datetime="|^(?:dateModified|sourceRevision|reviewedAt): )(\d{4}-\d\d-\d\d)/gm)) assert.equal(found,day,name);
 }
 const {staticPages}=JSON.parse(landing('content/manifest.json'));
 for(const route of ['/privacidade/','/excluir-conta/','/termos/']) assert.equal(staticPages.find(item=>item.route===route).lastmod,day,route);
});

test('the policy tells which marks of a sent photo stay',()=>{
 const repo=new URL('../../',import.meta.url);
 const code=name=>fs.readFileSync(new URL(name,repo),'utf8');
 // Two rows end: the one with the numeric digest and the record that refuses the same file again. The upload record stays and
 // loses the SHA-256 after the same months. The pages and the inventory give the months of the code.
 const queries='backend/db/queries/evidence/';
 const sql=fs.readdirSync(new URL(queries,repo)).filter(name=>name.endsWith('.sql')).map(name=>code(queries+name)).join('\n');
 const deleted=[...sql.matchAll(/DELETE\s+FROM\s+(\w+)/gi)].map(([,table])=>table).sort();
 assert.deepEqual(deleted,['evidence_final_outputs','evidence_objects'],'with another deletion the policy must give its period');
 assert.match(sql,/-- name: ClearPhotoClaims :one[\s\S]*?UPDATE evidence_sessions s SET claimed_sha256 = ''/);
 const worker=code('backend/cmd/worker/main.go');
 for(const job of ['PurgePhotoRegistry','ClearPhotoClaims']) assert.ok(worker.includes(`evidenceStore.${job})`),`${job} runs every day`);
 const months=code('backend/internal/modules/evidence/application/photo_registry.go').match(/PhotoRegistryMonths = (\d+)/)[1];
 assert.ok(code('docs/security/privacy-notice.md').includes(`| ${months} months after the first submission, in the output registry (and so the refusal) and in the upload record |`),'the inventory gives the months of the code');
 for(const [route,sentence] of [['privacidade',`código calculado a partir do arquivo (hash), por ${months} meses a partir do primeiro envio, inclusive depois da exclusão da conta`],['en/privacy',`code calculated from the file (hash), for ${months} months from the first time it was sent, even after the account is deleted`],['es/privacidad',`código calculado a partir del archivo (hash), durante ${months} meses desde el primer envío, incluso después de eliminar la cuenta`]]) assert.ok(main(read(route)).includes(sentence),route);
 // What a coins visit keeps for the life of the account.
 const forget=code('backend/db/queries/coins/coins.sql').match(/-- name: ForgetVisits[\s\S]*?SET ([\s\S]*?)\nWHERE/)[1];
 assert.deepEqual([...forget.matchAll(/(\w+) = NULL/g)].map(([,column])=>column).sort(),['capture_id','station_id']);
 for(const [route,facts] of [['privacidade',['o motivo quando o valor é zero, se a foto veio da câmera do app, os motivos e o resultado da conferência, quem decidiu, se você','as moedas, o motivo quando o valor é zero, se a foto veio da câmera do app, os motivos e o resultado da conferência, quem decidiu e']],['en/privacy',['the reason when the amount is zero, whether the photo came from the app’s camera, the reasons for a check, its result, who decided, and','the coins, the reason when the amount is zero, whether the photo came from the app’s camera, the reasons for a check, its result, who decided and']],['es/privacidad',['el motivo cuando el valor es cero, si la foto vino de la cámara de la aplicación, los motivos y el resultado de la revisión, quién decidió, si','las monedas, el motivo cuando el valor es cero, si la foto vino de la cámara de la aplicación, los motivos y el resultado de la revisión, quién decidió y']]])
  for(const fact of facts) assert.ok(main(read(route)).includes(fact),`${route}: ${fact}`);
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

test('help reports are described with what the code keeps, for how long and who sees it', () => {
 const repo = new URL('../../', import.meta.url);
 const code = name => fs.readFileSync(new URL(name, repo), 'utf8');
 const domain = code('backend/internal/modules/helpdesk/domain/helpdesk.go') + code('backend/internal/modules/helpdesk/domain/limits.go');
 const days = name => Number(domain.match(new RegExp(`\\b${name}\\s+= (\\d+) \\* 24 \\* time\\.Hour`))[1]);
 const [unused, closed, atMost, text, resolved, unanswered] = ['UnfinishedExpires', 'FilesKeptAfter', 'FilesKeptAtMost', 'TextKeptAfter', 'ResolvedCloses', 'UnansweredCloses']
  .map(name => name === 'UnfinishedExpires' ? Number(domain.match(/UnfinishedExpires\s+= (\d+) \* time\.Hour/)[1]) : days(name));
 assert.equal(text, 365, 'the pages say 12 months');
 assert.match(domain, /CodeLifetime\s+= 10 \* time\.Minute/);
 assert.match(domain, /SessionLifetime\s+= time\.Hour/);
 const notice = Number(code('backend/internal/modules/notifications/domain/notification.go').match(/TTL\s+= (\d+) \* 24 \* time\.Hour/)[1]);
 const tables = code('backend/db/migrations/000450_helpdesk.sql').replace(/--.*$/gm, '');
 assert.doesNotMatch(tables, /latitude|longitude|accuracy|installation|ip_address|email/i, 'a report keeps no position, identifier or address');
 for (const column of ['app_version', 'os_version', 'device_model', 'code_sha256', 'token_sha256']) assert.ok(tables.includes(column), column);
 const body = main(read('privacidade'));
 const entry = id => body.match(new RegExp(`<div id="${id}">[\\s\\S]*?</div>`))[0].replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ');
 const data = entry('ajuda-e-chamados'), kept = entry('retencao-ajuda-e-chamados');
 for (const fact of ['assunto', 'título', 'mensagens', 'versão do app', 'versão do sistema', 'modelo do aparelho', 'capturas de tela', 'gravações de tela',
  'pode mostrar qualquer coisa que estava na tela', 'notificações', 'também pode ter som', 'não anexa localização', 'código de uso único', 'resumo criptográfico',
  'pessoas autorizadas da equipe', 'nome público', 'não o e-mail nem a chave', 'fica registrada']) assert.ok(data.includes(fact), fact);
 for (const fact of [`${closed} dias depois do encerramento`, `${atMost} dias depois do envio`, `depois de ${unused} horas`, '12 meses depois do encerramento',
  `após ${resolved} dias`, `após ${unanswered} dias`, `expira em ${notice} dias`, '10 minutos', '1 hora', 'Excluir a conta apaga', 'cópias de segurança', 'sem os anexos']) assert.ok(kept.includes(fact), fact);
 assert.match(body, /gravação de tela dentro do chamado[^<]*não usa o microfone/);
 assert.match(main(read('excluir-conta')), /Ajuda e chamados:<\/strong> os chamados, as mensagens e os anexos são apagados junto com a conta/);
 const terms = main(read('termos'));
 assert.match(terms, /<h2 id="ajuda-e-chamados">9\. Ajuda e chamados<\/h2>/);
 assert.match(terms, /href="\/privacidade\/#ajuda-e-chamados"/);
 assert.match(terms, /qualquer coisa que estava na tela/);
 assert.ok(terms.includes(`menos de ${Number(domain.match(/MaxOpenReports\s+= (\d+)/)[1])} sem solução`), 'the limit of open reports');
 for (const [route, facts] of [
  ['en/privacy', ['Help reports', 'device model', 'screen recordings', 'anything that was on the screen', 'may also carry sound', `${closed} days after`, `${atMost} days after`, '12 months after', 'without the attachments']],
  ['es/privacidad', ['Ayuda y reportes', 'modelo del dispositivo', 'grabaciones de pantalla', 'cualquier cosa que estuviera en la pantalla', 'también puede tener sonido', `${closed} días después`, `${atMost} días después`, '12 meses después', 'sin los adjuntos']],
  ['en/delete-account', ['Help reports']], ['es/eliminar-cuenta', ['Ayuda y reportes']],
  ['en/terms', ['9. Help reports', 'anything that was on the screen']], ['es/terminos', ['9. Ayuda y reportes', 'cualquier cosa que estuviera en la pantalla']],
 ]) {
  const page = main(read(route));
  for (const fact of facts) assert.ok(page.includes(fact), `${route}: ${fact}`);
 }
});

test('private OCR evaluation needs a new decision and an opt-in for every new capture', () => {
 const requirements = {
  privacidade: ['avaliação privada do OCR', 'desativada por padrão', 'cada foto nova', 'fotos anteriores', '24 horas', 'sem criar outra cópia', 'revogar', 'confirmação do servidor', 'IA de terceiros'],
  'en/privacy': ['private OCR evaluation', 'off by default', 'each new photo', 'earlier photos', '24 hours', 'no additional copy', 'withdraw', 'server confirmation', 'third-party AI'],
  'es/privacidad': ['evaluación privada del OCR', 'desactivada por defecto', 'cada foto nueva', 'fotos anteriores', '24 horas', 'sin crear otra copia', 'revocar', 'confirmación del servidor', 'IA de terceros'],
 };
 for (const [route, phrases] of Object.entries(requirements)) {
  const body = main(read(route)).replace(/<[^>]+>/g, '').replace(/\s+/g, ' ').toLowerCase();
  for (const text of ['1.7', 'training-terms-v2', ...phrases]) {
   assert.ok(body.includes(text.toLowerCase()), route + ' ' + text);
  }
 }
});

// B-BR-SAFE-09. A store accepts an app with a community only while its terms say these three things.
test('the terms list what is forbidden, how to report and block, and what moderation may do', () => {
 const requirements = {
  termos: {
   forbidden: ['É proibido publicar', 'spam', 'assédio', 'discurso de ódio', 'sexual ou pornográfico', 'conteúdo ilegal', 'difamação', 'dados pessoais de terceiros', 'direitos autorais', 'informações falsas de preços', 'passem por outra pessoa'],
   report: ['denunciar um conteúdo', 'denunciar um usuário', 'bloquear um usuário', 'No aplicativo'],
   moderation: ['ocultar ou remover conteúdos', 'restringir a participação', 'não excluem automaticamente', 'não é identificado para a pessoa denunciada'],
  },
  'en/terms': {
   forbidden: ['You must not post', 'Spam', 'harassment', 'Hate speech', 'Sexual or pornographic', 'Illegal content', 'Defamation', 'personal data', 'copyrights', 'False price information', 'impersonate'],
   report: ['Report content', 'Report a user', 'Block a user', 'In the app'],
   moderation: ['hide or remove content', 'restrict', 'do not automatically', 'not told who'],
  },
  'es/terminos': {
   forbidden: ['Está prohibido publicar', 'Spam', 'acoso', 'Discursos de odio', 'sexual o pornográfico', 'Contenido ilegal', 'Difamación', 'Datos personales de terceros', 'derechos de autor', 'Información falsa sobre precios', 'pasar por otra persona'],
   report: ['Denunciar contenido', 'Denunciar a un usuario', 'Bloquear a un usuario', 'en la aplicación'],
   moderation: ['ocultar o retirar contenido', 'restringir la participación', 'no eliminan automáticamente', 'no recibe la identidad'],
  },
 };
 for (const [route, parts] of Object.entries(requirements)) {
  const text = main(read(route)).replace(/<\/(?:p|li|h2|ul)>/g, '\n').replace(/<[^>]+>/g, '').replace(/[ \t]+/g, ' ');
  // The second and the third section: what is forbidden, then what is done about it.
  const [, rules, moderation] = text.split(/\n\s*(?=[1-9]\. )/).filter(part => /^[1-9]\. /.test(part));
  for (const phrase of parts.forbidden) assert.ok(rules.includes(phrase), `${route}: ${phrase}`);
  for (const phrase of [...parts.report, ...parts.moderation]) assert.ok(moderation.includes(phrase), `${route}: ${phrase}`);
  assert.ok((rules.match(/^ ?\S.*[;.]\s*$/gm) ?? []).length >= 10, route);
 }
});
