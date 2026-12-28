#!/usr/bin/env python3
"""Read-only post-deploy checks for the connector. Intended for stdin as well.
Usage: python3 -B verify.py SHA primary|standby public|post|basic|both

Check the deploy agent's existing receipts and the live origin. The agent
performs signature verification. Inspect only references to private settings.
On errors, emit a fixed stage name and withhold command output and exceptions.
"""
import json
import re
import subprocess
import sys
from pathlib import Path

NS = 'abastevo-temp'
API = NS + '-api'
CHAT = NS + '-chat'
REVISION = 'abastevo.com/revision'
STATE = Path('/var/lib/abastevo-deploy')
HOLDS = (STATE / 'inflight.json', STATE / 'operator-hold.json', Path('/run/abastevo/hold-writes'))
RECEIPTS = (STATE / 'receipts', Path('/var/log/abastevo-deploy'), Path('/var/log/abastevo-deploy/receipts'),
            Path('/opt/abastevo-temp/agent/receipts'), STATE, Path('/opt/abastevo-temp/deploy-receipts'))
IDENTITY = 'https://github.com/AlexandreZanata/Abastevo/.github/workflows/release-staging.yml@refs/heads/main'
ORIGIN = 'https://www.abastevo.com.br'
# Preserve the order advertised by domain.Registry.Methods. The operator
# supplies the expected profile independently of the response.
PROFILES = {
    'public': ['none'],
    'post': ['none', 'client_secret_post'],
    'basic': ['none', 'client_secret_basic'],
    'both': ['none', 'client_secret_basic', 'client_secret_post'],
}
SCOPES = {'prices.read', 'budget.prepare'}


def require(value):
    if not value:
        raise ValueError()


def command(args, timeout=16):
    result = subprocess.run(args, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                            stderr=subprocess.DEVNULL, timeout=timeout, check=False)
    require(result.returncode == 0)
    return result.stdout


def state(revision):
    require(not any(p.exists() or p.is_symlink() for p in HOLDS))
    current = STATE / 'current.json'
    require(current.is_file() and not current.is_symlink())
    obj = json.loads(current.read_bytes())
    require(obj['schema'] == 'abastevo-deploy-current-v1' and obj['sha'] == revision)
    require(re.fullmatch(r'ghcr\.io/alexandrezanata/abastevo-api@sha256:[0-9a-f]{64}', obj['images']['api']))
    return obj


def receipts(current):
    expected = {n: current[n] for n in ('sha', 'images', 'landing_sha256', 'migrations_max', 'schema_min_supported')}
    for folder in RECEIPTS:
        if not folder.is_dir():
            continue
        rows = {}
        for kind in ('plan', 'deploy'):
            for path in sorted(folder.glob(kind + '-*.json'), reverse=True)[:8]:
                if path.is_symlink() or not path.is_file():
                    continue
                row = json.loads(path.read_bytes())
                if (row.get('target') or {}).get('sha') == current['sha']:
                    require(row['target'] == expected and row['host']['namespace'] == NS
                            and row['host']['api_deployment'] == API)
                    rows[kind] = row
                    break
        if len(rows) != 2:
            continue
        plan, deployed = rows['plan'], rows['deploy']
        signed = plan['manifest']
        require(plan['schema'] == 'abastevo-deploy-plan-v1' and signed['signature'] == 'verified'
                and signed['sha_reachable_from_main'] is True
                and signed['certificate_identity'] == IDENTITY
                and signed['certificate_oidc_issuer'] == 'https://token.actions.githubusercontent.com'
                and re.fullmatch(r'sha256:[0-9a-f]{64}', signed['file_digest']))
        require(deployed['schema'] == 'abastevo-deploy-receipt-v1' and deployed['stage'] == 'done'
                and deployed['result'] == 'deployed' and deployed['rollout_started'] is True
                and deployed['rollout_undone'] is False and deployed['landing_rolled_back'] is False)
        return
    raise ValueError()


def kube(*args):
    return command(['k3s', 'kubectl', '-n', NS, '--request-timeout=12s', *args])


def read(kind, name):
    require((kind, name) in {('deployment', API), ('deployment', CHAT), ('networkpolicy', CHAT)})
    obj = json.loads(kube('get', kind, name, '-o', 'json'))
    meta = obj['metadata']
    require(meta['name'] == name and meta['namespace'] == NS and not meta.get('deletionTimestamp'))
    return obj


def database(standby):
    # A single read, with no transaction override that might mask a writable role.
    sql = "SELECT pg_is_in_recovery(),current_setting('transaction_read_only');"
    result = kube('exec', NS + '-db-0', '-c', 'postgres', '--', 'sh', '-c',
                  'exec psql -XqAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "$1"',
                  'check', sql)
    require(result.strip() == (b't|on' if standby else b'f|off'))


def ready(obj, count):
    meta, spec, status = obj['metadata'], obj['spec'], obj['status']
    replicas = ('replicas', 'readyReplicas', 'updatedReplicas', 'availableReplicas')
    require(not spec.get('paused') and not meta.get('deletionTimestamp')
            and spec['replicas'] == count and status['observedGeneration'] == meta['generation']
            and all(status.get(field, 0) == count for field in replicas)
            and not status.get('unavailableReplicas') and not status.get('terminatingReplicas'))


def container(spec, component, image):
    key = 'chat' if component == CHAT else 'api'
    [item] = [c for c in spec['containers'] if c['name'] == key]
    require(item['image'] == image)
    return item


def chat_template(tpl):
    spec = tpl['spec']
    [item] = spec['containers']
    require(item['command'] == ['/chatconnect'] and not item.get('envFrom') and not spec.get('initContainers')
            and not spec.get('hostNetwork') and spec.get('automountServiceAccountToken') is False
            and spec.get('enableServiceLinks') is False)
    pod_security = spec['securityContext']
    require(pod_security['runAsNonRoot'] is True and pod_security['runAsUser'] == 65532
            and pod_security['runAsGroup'] == 65532 and pod_security['seccompProfile']['type'] == 'RuntimeDefault')
    security = item['securityContext']
    require(security['readOnlyRootFilesystem'] is True and security['allowPrivilegeEscalation'] is False
            and not security.get('privileged') and security['capabilities']['drop'] == ['ALL']
            and not security['capabilities'].get('add'))
    for suffix in ('DATABASE_URL', 'REGISTRY', 'SECRET_DIGESTS'):
        key = 'ABASTEVO_CHAT_' + suffix
        [env] = [e for e in item['env'] if e['name'] == key]
        require(set(env) == {'name', 'valueFrom'} and set(env['valueFrom']) == {'secretKeyRef'})
        ref = env['valueFrom']['secretKeyRef']
        require(ref['name'] == 'abastevo-chat-private' and ref['key'] == key
                and ref.get('optional', False) is (suffix == 'SECRET_DIGESTS'))
    probe = item['readinessProbe']['httpGet']
    require(probe['path'] == '/readyz' and probe['port'] == 8787
            and probe['httpHeaders'] == [{'name': 'Host', 'value': 'www.abastevo.com.br'}])


def policy():
    obj = read('networkpolicy', CHAT)
    spec = obj['spec']
    require(spec['podSelector'] == {'matchLabels': {'app': CHAT}}
            and set(spec['policyTypes']) == {'Ingress', 'Egress'})
    [ingress] = spec['ingress']
    require(ingress['from'] == [{'podSelector': {'matchLabels': {'app': NS + '-web'}}}]
            and ingress['ports'] == [{'port': 8787, 'protocol': 'TCP'}])
    db = {'to': [{'podSelector': {'matchLabels': {'app': NS + '-db'}}}],
          'ports': [{'port': 5432, 'protocol': 'TCP'}]}
    require(len(spec['egress']) == 2 and db in spec['egress'])
    [dns] = [rule for rule in spec['egress'] if rule != db]
    require(dns['to'] == [{'namespaceSelector': {'matchLabels': {'kubernetes.io/metadata.name': 'kube-system'}},
                            'podSelector': {'matchLabels': {'k8s-app': 'kube-dns'}}}]
            and sorted(dns['ports'], key=lambda p: p['protocol']) ==
            [{'port': 53, 'protocol': 'TCP'}, {'port': 53, 'protocol': 'UDP'}])
    return obj['metadata']['uid'], obj['metadata']['resourceVersion']


def deployment(component, count, current):
    obj = read('deployment', component)
    ready(obj, count)
    template = obj['spec']['template']
    require(template['metadata']['labels']['app'] == component)
    container(template['spec'], component, current['images']['api'])
    if component == CHAT:
        require(obj['spec']['strategy']['type'] == 'Recreate'
                and template['metadata']['annotations'][REVISION] == current['sha'])
        chat_template(template)
    else:
        recorded = obj['metadata'].get('annotations', {}).get('abastevo.com/api-source-revision')
        require(recorded is None or recorded == current['sha'])
    return obj['metadata']['uid'], obj['metadata']['generation']


def pods(component, count, current):
    require(component in (CHAT, API))
    items = json.loads(kube('get', 'pods', '-l', 'app=' + component, '-o', 'json'))['items']
    require(len(items) == count)
    if not items:
        return None
    [item] = items
    meta, status = item['metadata'], item['status']
    require(meta['namespace'] == NS and meta['labels']['app'] == component and not meta.get('deletionTimestamp'))
    require(status['phase'] == 'Running'
            and any(c['type'] == 'Ready' and c['status'] == 'True' for c in status['conditions']))
    c = container(item['spec'], component, current['images']['api'])
    [info] = [s for s in status['containerStatuses'] if s['name'] == c['name']]
    require(info['ready'] is True and 'running' in info['state'])
    if component == CHAT:
        require(meta['annotations'][REVISION] == current['sha'] and len(item['spec']['containers']) == 1)
    return meta['uid'], info['restartCount']


def origin(path, code=200, *, api=False):
    host = 'abastevo.com.br' if api else 'www.abastevo.com.br'
    require(path in ('/health/ready', '/readyz', '/.well-known/oauth-authorization-server',
                     '/.well-known/oauth-protected-resource', '/.well-known/oauth-protected-resource/mcp', '/mcp'))
    args = ['curl', '-q', '--silent', '--http1.1', '--proto', '=https', '--max-redirs', '0',
            '--noproxy', '*', '--connect-timeout', '3', '--max-time', '9', '--max-filesize', '65536',
            '--resolve', host + ':443:127.0.0.1', '--cacert', '/etc/caddy/abastevo/origin.crt', '-D', '-']
    if path == '/mcp':
        # No identity, cookies, bearer, grant, tool call or user data.
        args += ['-H', 'Content-Type: application/json', '-H', 'Accept: application/json, text/event-stream',
                 '--data', '{"jsonrpc":"2.0","method":"initialize","id":1,"params":{}}']
    response = command(args + ['https://' + host + path], timeout=12)
    head, sep, body = response.partition(b'\r\n\r\n')
    require(sep and len(body) <= 65536)
    lines = head.decode('iso-8859-1').splitlines()
    require(lines[0].split()[1] == str(code))
    headers = {}
    for line in lines[1:]:
        name, delim, value = line.partition(':')
        require(delim)
        headers.setdefault(name.strip().lower(), []).append(value.strip())
    require('location' not in headers)
    if not api and path != '/readyz':
        require(all('no-store' in [v.strip().lower() for v in row.split(',')] for row in headers['cache-control'])
                and all(v.lower() == 'no-referrer' for v in headers['referrer-policy'])
                and not any(v.upper() in ('HIT', 'STALE', 'REVALIDATED') for v in headers.get('cf-cache-status', [])))
    return headers, body


def discovery(methods):
    oauth = json.loads(origin('/.well-known/oauth-authorization-server')[1])
    require(oauth['issuer'] == ORIGIN and oauth['authorization_endpoint'] == ORIGIN + '/authorize'
            and oauth['token_endpoint'] == ORIGIN + '/token' and oauth['revocation_endpoint'] == ORIGIN + '/revoke'
            and oauth['token_endpoint_auth_methods_supported'] == methods
            and oauth['revocation_endpoint_auth_methods_supported'] == methods
            and oauth['code_challenge_methods_supported'] == ['S256']
            and oauth['authorization_response_iss_parameter_supported'] is True
            and set(oauth['scopes_supported']) == SCOPES)
    for suffix in ('', '/mcp'):
        doc = json.loads(origin('/.well-known/oauth-protected-resource' + suffix)[1])
        require(doc['resource'] == ORIGIN + '/mcp' and doc['authorization_servers'] == [ORIGIN]
                and doc['bearer_methods_supported'] == ['header'] and set(doc['scopes_supported']) == SCOPES)


def challenge():
    headers, _ = origin('/mcp', 401)
    [header] = headers['www-authenticate']
    require(header == f'Bearer resource_metadata="{ORIGIN}/.well-known/oauth-protected-resource/mcp"')


def verify(argv):
    stage = 'arguments'
    try:
        revision, role, profile = argv
        require(re.fullmatch('[a-f0-9]{40}', revision) and role in ('primary', 'standby'))
        methods = PROFILES[profile]
        standby = role == 'standby'
        chat_count = int(not standby)
        stage = 'agent_state'
        current = state(revision)
        stage = 'receipts'
        receipts(current)
        stage = 'database_role'
        database(standby)
        stage = 'api_deployment'
        api = deployment(API, 1, current)
        stage = 'api_pods'
        api_pod = pods(API, 1, current)
        stage = 'chat_deployment'
        chat = deployment(CHAT, chat_count, current)
        stage = 'chat_pods'
        chat_pod = pods(CHAT, chat_count, current)
        stage = 'network_policy'
        network = policy()
        stage = 'api_https'
        origin('/health/ready', api=True)
        stage = 'private_readiness'
        origin('/readyz', 404)
        stage = 'oauth_discovery'
        discovery(methods)
        stage = 'anonymous_mcp'
        challenge()
        stage = 'stability'
        require(policy() == network)
        require(deployment(API, 1, current) == api and pods(API, 1, current) == api_pod)
        require(deployment(CHAT, chat_count, current) == chat and pods(CHAT, chat_count, current) == chat_pod)
        database(standby)
        require(state(revision) == current)
        return {'result': 'OK', 'revision': revision, 'role': role, 'profile': profile,
                'api_pods': 1, 'chat_pods': chat_count,
                'receipts': 'ok', 'images': 'ok', 'references': 'ok', 'network_policy': 'ok', 'api_https': 200,
                'public_readyz': 404, 'oauth_methods': methods, 'anonymous_mcp': 401}
    except (Exception, KeyboardInterrupt):
        return {'result': 'FAIL', 'stage': stage}


def main():
    result = verify(sys.argv[1:])
    print(json.dumps(result, separators=(',', ':'), ensure_ascii=True))
    return 0 if result['result'] == 'OK' else 1


if __name__ == '__main__':
    sys.exit(main())
