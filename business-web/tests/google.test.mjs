import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, json } from './support.mjs';
import { build } from '../scripts/build.mjs';
import { checkDist } from '../scripts/check.mjs';
import { mkdtempSync, readFileSync, existsSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { tmpdir } from 'node:os';

const { load, cleanup } = compile();
process.on('exit', cleanup);
const { CompanyApi } = await load('api');

test('browser identity uses company-only proof, cookie exchange and in-memory CSRF', async () => {
  const calls = [], csrf='abv_company_csrf_'+'1'.repeat(64), account_id=uuid(1);
  const now=Date.now();
  const api=new CompanyApi(async (path,init) => {
    calls.push({path,body:JSON.parse(init.body),csrf:init.headers['X-CSRF']});
    assert.equal(init.credentials,'same-origin');
    assert.equal(init.redirect,'error');
    assert.equal(init.cache,'no-store');
    if(calls.length===1)return json({},401);
    if(calls.length===2)return json({account:{account_id},session:{family_id:uuid(2),access_token:'synthetic'}});
    return json({account_id,csrf_token:csrf,authenticated_at:new Date(now).toISOString(),expires_at:new Date(now+7200000).toISOString()});
  });
  await api.signIn({credential:'synthetic.id.token',nonce:'a'.repeat(64)});
  assert.equal(api.authenticated,true);
  await api.read();
  assert.deepEqual(calls[1],{path:'/v1/accounts/providers/login',body:{provider:'google',purpose:'company_web',id_token:'synthetic.id.token',nonce:'a'.repeat(64)},csrf:undefined});
  assert.deepEqual(calls[2],{path:'/v1/org-access/session/login',body:{family_id:uuid(2),access_token:'synthetic'},csrf:undefined});
  assert.equal(calls[3].csrf,csrf);
  await assert.rejects(api.signIn({credential:'synthetic.id.token',nonce:'bad'}));
  assert.equal(calls.length,4);
  assert.equal(api.authenticated,false);
});

test('Google is absent by default and isolated from the key form when enabled',()=>{
  const outDir=mkdtempSync(join(tmpdir(),'google-build-'));
  try {
    const read=name=>readFileSync(join(outDir,name),'utf8');
    build({outDir,googleClient:''});
    assert.doesNotMatch(read('index.html'),/id="google-login"/);
    assert.equal(existsSync(join(outDir,'google/index.html')),false);
    assert.throws(()=>build({outDir,googleClient:'x" onerror="alert(1)'}));
    build({outDir,googleClient:'browser.apps.googleusercontent.com'});
    assert.match(read('index.html'),/id="google-login"/);
    assert.doesNotMatch(read('index.html'),/accounts\.google\.com/);
    assert.match(read('google/index.html'),/browser.apps.googleusercontent.com/);
    assert.doesNotMatch(read('google/index.html'),/account-key|login-form/);
    assert.ok(checkDist(outDir)>0);
  } finally {rmSync(outDir,{recursive:true,force:true});}
});
