"""Synthetic contract tests. No actual subprocess, cluster, HTTP, SQL or receipt files."""
import contextlib
import copy
import io
import json
import unittest
from types import SimpleNamespace
from unittest.mock import MagicMock, patch

import render
import verify as v

PROFILES = {
    'public': ['none'],
    'post': ['none', 'client_secret_post'],
    'basic': ['none', 'client_secret_basic'],
    'both': ['none', 'client_secret_basic', 'client_secret_post'],
}
REV = 'a' * 40
IMG = 'ghcr.io/alexandrezanata/abastevo-api@sha256:' + 'b' * 64
STALE = IMG[:-1] + 'c'
SENTINEL = 'NEVER-OUTPUT-SYNTHETIC-DETAIL'


def memory_file(value):
    node = MagicMock()
    node.is_file.return_value = True
    node.is_symlink.return_value = False
    node.read_bytes.side_effect = lambda: json.dumps(value).encode()
    return node


def workload(name, count):
    labels = {'app': name}
    annotation = {v.REVISION: REV}
    container = {'name': 'chat' if name == v.CHAT else 'api', 'image': IMG}
    template = {'metadata': {'labels': labels, 'annotations': annotation}, 'spec': {'containers': [container]}}
    status = {'observedGeneration': 2}
    if count:
        status.update(replicas=1, readyReplicas=1, availableReplicas=1, updatedReplicas=1)
    if name == v.CHAT:
        dep = render.deployment(IMG, REV, 'primary' if count else 'standby')
        template = dep['spec']['template']
    else:
        dep = {'metadata': {'namespace': v.NS, 'name': name}, 'spec': {'template': template, 'replicas': count}}
    dep['metadata'].update(uid=name, generation=2)
    dep['status'] = status
    pod = copy.deepcopy(template)
    pod['metadata'].update(uid='pod', namespace=v.NS)
    pod['status'] = {'phase': 'Running', 'conditions': [{'type': 'Ready', 'status': 'True'}],
                     'containerStatuses': [{'name': container['name'], 'ready': True,
                                            'state': {'running': {}}, 'restartCount': 0}]}
    return dep, [pod] * count


class Lab:
    def __init__(self, role='primary', profile='post'):
        self.profile = profile
        self.role = role
        self.db = b'f|off' if role == 'primary' else b't|on'
        self.api, self.api_pods = workload(v.API, 1)
        self.chat, self.chat_pods = workload(v.CHAT, int(role == 'primary'))
        self.netpol = render.network()
        self.netpol['metadata'].update(uid='policy', resourceVersion='1')
        self.policy_race = False
        self.challenge_field = 'resource_metadata'
        self.calls, self.urls = [], []
        self.current = {'schema': 'abastevo-deploy-current-v1', 'sha': REV, 'images': {'api': IMG},
                        'landing_sha256': 'c' * 64, 'migrations_max': '000200', 'schema_min_supported': '000100'}
        row = {'target': {key: copy.deepcopy(val) for key, val in self.current.items() if key != 'schema'},
               'host': {'namespace': v.NS, 'api_deployment': v.API}}
        self.plan = dict(row, schema='abastevo-deploy-plan-v1', manifest={
            'signature': 'verified', 'sha_reachable_from_main': True, 'certificate_identity': v.IDENTITY,
            'certificate_oidc_issuer': 'https://token.actions.githubusercontent.com',
            'file_digest': 'sha256:' + 'd' * 64})
        self.deployed = dict(copy.deepcopy(row), schema='abastevo-deploy-receipt-v1', stage='done', result='deployed',
                             rollout_started=True, rollout_undone=False, landing_rolled_back=False)
        self.hold = self.race = self.failed = self.redirect = False
        self.issuer = v.ORIGIN
        self.token, self.revoke = list(PROFILES[profile]), list(PROFILES[profile])
        self.challenge, self.cache = 401, 'no-store'

    def http(self, args):
        url = args[-1]
        self.urls.append(url)
        code, data = 200, {}
        if url.endswith('/readyz'):
            code = 404
        elif url.endswith('/oauth-authorization-server'):
            data = {'issuer': self.issuer, 'authorization_endpoint': v.ORIGIN + '/authorize',
                    'token_endpoint': v.ORIGIN + '/token', 'revocation_endpoint': v.ORIGIN + '/revoke',
                    'token_endpoint_auth_methods_supported': self.token,
                    'revocation_endpoint_auth_methods_supported': self.revoke, 'scopes_supported': list(v.SCOPES),
                    'authorization_response_iss_parameter_supported': True,
                    'code_challenge_methods_supported': ['S256']}
        elif '/.well-known/oauth-protected-resource' in url:
            data = {'resource': v.ORIGIN + '/mcp', 'authorization_servers': [v.ORIGIN],
                    'bearer_methods_supported': ['header'], 'scopes_supported': list(v.SCOPES)}
        elif url.endswith('/mcp'):
            code = self.challenge
            if self.policy_race:
                self.netpol['metadata']['resourceVersion'] = '2'
            if self.race:
                self.chat['metadata']['generation'] += 1
                self.chat['status']['observedGeneration'] += 1
        resource = v.ORIGIN + '/.well-known/oauth-protected-resource/mcp'
        headers = [f'HTTP/1.1 {code} detail', 'Cache-Control: ' + self.cache, 'Referrer-Policy: no-referrer',
                   f'WWW-Authenticate: Bearer {self.challenge_field}="{resource}"']
        if self.redirect:
            headers += ['Location: ' + SENTINEL]
        return ('\r\n'.join(headers) + '\r\n\r\n' + json.dumps(data)).encode()

    def command(self, args, **options):
        self.calls.append((args, options))
        if self.failed:
            raise RuntimeError(SENTINEL)
        if args[0] == 'curl':
            raw = self.http(args)
        elif 'exec' in args:
            raw = self.db
        else:
            i = args.index('get')
            kind, name = args[i+1:i+3]
            if kind == 'deployment':
                obj = self.api if name == v.API else self.chat
            elif kind == 'pods':
                obj = {'items': self.api_pods if 'app=' + v.API in args else self.chat_pods}
            elif kind == 'networkpolicy':
                obj = self.netpol
            else:
                raise RuntimeError(SENTINEL)
            raw = json.dumps(obj).encode()
        return SimpleNamespace(returncode=0, stdout=raw)

    def invoke(self):
        folder, hold, agent = MagicMock(), MagicMock(), MagicMock()
        agent.__truediv__.return_value = memory_file(self.current)
        hold.exists.return_value, hold.is_symlink.return_value = self.hold, False
        folder.is_dir.return_value = True
        folder.glob.side_effect = lambda pat: [memory_file(self.plan if pat.startswith('plan') else self.deployed)]
        buf = io.StringIO()
        argv = ['-', REV, self.role, self.profile]
        with patch.multiple(v, STATE=agent, HOLDS=(hold,), RECEIPTS=(folder,)), \
             patch.object(v.subprocess, 'run', self.command), patch.object(v.sys, 'argv', argv), \
             contextlib.redirect_stdout(buf), contextlib.redirect_stderr(buf):
            rc = v.main()
        if SENTINEL in buf.getvalue() or len(buf.getvalue().splitlines()) != 1:
            raise AssertionError('expected a single sanitized result')
        return rc, json.loads(buf.getvalue())


class Tests(unittest.TestCase):
    def test_explicit_method_profiles(self):
        for profile, methods in PROFILES.items():
            with self.subTest(profile=profile):
                lab = Lab(profile=profile)
                rc, result = lab.invoke()
                self.assertEqual(rc, 0)
                self.assertEqual(result['oauth_methods'], methods)

    def test_profile_is_mandatory_and_checked_before_host_access(self):
        for argv in ([REV, 'primary'], [REV, 'standby', 'unexpected'],
                     [REV, 'primary', 'post', 'extra'], [REV, 'unknown', 'post']):
            with self.subTest(argv=argv), patch.object(v, 'state') as state:
                self.assertEqual(v.verify(argv), {'result': 'FAIL', 'stage': 'arguments'})
                state.assert_not_called()

    def test_discovery_requires_the_expected_order_and_exact_methods(self):
        for field in ('token', 'revoke'):
            for profile, methods in PROFILES.items():
                wrong = list(reversed(methods)) if len(methods) > 1 else PROFILES['post']
                for advertised in (wrong, methods + ['none'], methods[:-1]):
                    with self.subTest(field=field, profile=profile, advertised=advertised):
                        lab = Lab(profile=profile)
                        setattr(lab, field, advertised)
                        self.denied(lab, 'oauth_discovery')

    def test_primary_and_standby(self):
        for role in ('primary', 'standby'):
            lab = Lab(role)
            rc, result = lab.invoke()
            self.assertEqual((rc, result['result'], result['chat_pods']), (0, 'OK', int(role == 'primary')))
            self.assertEqual(len(lab.urls), 6)
            for args, options in lab.calls:
                self.assertEqual(options['stdin'], v.subprocess.DEVNULL)
                self.assertEqual(options['stderr'], v.subprocess.DEVNULL)
                if args[0] == 'curl':
                    self.assertNotIn('?', args[-1])
                    self.assertIn('--resolve', args)
                    self.assertIn('--cacert', args)
                    self.assertFalse({'-L', '--location', '-k', '--insecure', '--user'} & set(args))
                    self.assertEqual('--data' in args, args[-1] == v.ORIGIN + '/mcp')
                    self.assertFalse(any('authorization:' in x.lower() or 'cookie:' in x.lower() for x in args))
                elif 'get' in args:
                    self.assertIn(args[args.index('get')+1], ('deployment', 'pods', 'networkpolicy'))
                else:
                    self.assertIn('exec', args)
                    self.assertEqual(args[-1], "SELECT pg_is_in_recovery(),current_setting('transaction_read_only');")

    def denied(self, lab, stage):
        self.assertEqual(lab.invoke(), (1, {'result': 'FAIL', 'stage': stage}))

    def test_no_primary(self):
        lab = Lab()
        lab.chat_pods.clear()
        self.denied(lab, 'chat_pods')

    def test_stale_ready_image(self):
        lab = Lab()
        lab.chat['spec']['template']['spec']['containers'][0]['image'] = STALE
        self.denied(lab, 'chat_deployment')
        lab = Lab()
        lab.chat_pods[0]['spec']['containers'][0]['image'] = STALE
        self.denied(lab, 'chat_pods')

    def test_duplicate_primary(self):
        lab = Lab()
        lab.chat_pods *= 2
        self.denied(lab, 'chat_pods')

    def test_live_standby(self):
        lab = Lab('standby')
        lab.chat_pods = Lab().chat_pods
        self.denied(lab, 'chat_pods')

    def test_guards_and_receipts(self):
        lab = Lab()
        lab.plan['manifest']['signature'] = 'not-verified'
        self.denied(lab, 'receipts')
        lab = Lab()
        lab.deployed['target']['images']['api'] = STALE
        self.denied(lab, 'receipts')
        lab = Lab()
        lab.deployed['rollout_undone'] = True
        self.denied(lab, 'receipts')
        lab = Lab()
        lab.hold = True
        self.denied(lab, 'agent_state')
        lab = Lab()
        lab.db = b'f|on'
        self.denied(lab, 'database_role')
        lab = Lab()
        lab.race = True
        self.denied(lab, 'stability')

    def test_network_change_during_discovery(self):
        lab = Lab()
        lab.policy_race = True
        self.denied(lab, 'stability')

    def test_network_policy_must_restrict_dns_to_port_53(self):
        lab = Lab()
        lab.netpol['spec']['egress'][1]['ports'][0]['endPort'] = 54
        self.denied(lab, 'network_policy')

    def test_challenge_must_use_the_exact_resource_metadata_parameter(self):
        lab = Lab()
        lab.challenge_field = 'other_resource_metadata'
        self.denied(lab, 'anonymous_mcp')

    def test_template_and_network(self):
        lab = Lab()
        lab.api['status']['availableReplicas'] = 0
        self.denied(lab, 'api_deployment')
        lab = Lab()
        lab.chat['spec']['template']['metadata']['annotations'][v.REVISION] = 'old'
        self.denied(lab, 'chat_deployment')
        lab = Lab()
        env = lab.chat['spec']['template']['spec']['containers'][0]['env']
        env[-1]['valueFrom']['secretKeyRef']['optional'] = False
        self.denied(lab, 'chat_deployment')
        lab = Lab()
        lab.netpol['spec']['ingress'][0]['from'] = []
        self.denied(lab, 'network_policy')

    def test_reject_inline_or_duplicate_configuration_without_echoing_it(self):
        for mode in ('inline', 'duplicate'):
            with self.subTest(mode=mode):
                lab = Lab()
                env = lab.chat['spec']['template']['spec']['containers'][0]['env']
                entry = next(e for e in env if e['name'] == 'ABASTEVO_CHAT_REGISTRY')
                if mode == 'duplicate':
                    env.append(dict(entry))
                else:
                    del entry['valueFrom']
                    entry['value'] = SENTINEL
                self.denied(lab, 'chat_deployment')

    def test_https_and_sanitization(self):
        for key, val, stage in [('issuer', SENTINEL, 'oauth_discovery'), ('token', ['none'], 'oauth_discovery'),
                                ('revoke', ['none'], 'oauth_discovery'), ('cache', 'public', 'oauth_discovery'),
                                ('challenge', 200, 'anonymous_mcp'), ('redirect', True, 'api_https'),
                                ('failed', True, 'database_role')]:
            lab = Lab()
            setattr(lab, key, val)
            self.denied(lab, stage)
        self.assertEqual(v.verify([SENTINEL, 'wrong']), {'result': 'FAIL', 'stage': 'arguments'})


if __name__ == '__main__':
    unittest.main()
