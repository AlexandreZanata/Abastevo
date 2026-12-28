#!/usr/bin/env python3
"""Render a private, primary-only connector from the local deploy agent state.

Run under the deploy lock *after* checking the signed plan and successful
deploy receipts. No DSN, client data or credential is an argument or output.
"""
import argparse
import json
from pathlib import Path
import re
import sys

NAME = 'abastevo-temp-chat'
ORIGIN = 'www.abastevo.com.br'
SELECTOR = {'app': NAME}


def resource(kind, spec):
    return {
        'apiVersion': {'Deployment': 'apps/v1', 'NetworkPolicy': 'networking.k8s.io/v1'}.get(kind, 'v1'),
        'kind': kind, 'metadata': {'name': NAME, 'namespace': 'abastevo-temp'}, 'spec': spec,
    }


def peer(app):
    return {'podSelector': {'matchLabels': {'app': 'abastevo-temp-' + app}}}


def network():
    dns = {'namespaceSelector': {'matchLabels': {'kubernetes.io/metadata.name': 'kube-system'}},
           'podSelector': {'matchLabels': {'k8s-app': 'kube-dns'}}}
    return resource('NetworkPolicy', {
        'podSelector': {'matchLabels': SELECTOR}, 'policyTypes': ['Ingress', 'Egress'],
        'ingress': [{'from': [peer('web')], 'ports': [{'protocol': 'TCP', 'port': 8787}]}],
        'egress': [
            {'to': [peer('db')], 'ports': [{'protocol': 'TCP', 'port': 5432}]},
            {'to': [dns], 'ports': [{'protocol': p, 'port': 53} for p in ('UDP', 'TCP')]},
        ],
    })


def environment():
    variables = [
        {'name': 'POD_IP', 'valueFrom': {'fieldRef': {'fieldPath': 'status.podIP'}}},
        {'name': 'ABASTEVO_CHAT_LISTEN', 'value': '$(POD_IP):8787'},
        {'name': 'ABASTEVO_CHAT_ENABLED', 'value': 'true'},
        {'name': 'ANPFUEL_PRICE_RANKING_ENABLED', 'value': 'true'},
        {'name': 'ABASTEVO_CHAT_ORIGIN', 'value': 'https://' + ORIGIN},
        {'name': 'ABASTEVO_CHAT_PORTAL', 'value': '/chat-portal'},
    ]
    for suffix in ('DATABASE_URL', 'REGISTRY', 'SECRET_DIGESTS'):
        key = 'ABASTEVO_CHAT_' + suffix
        ref = {'name': 'abastevo-chat-private', 'key': key, 'optional': suffix == 'SECRET_DIGESTS'}
        variables.append({'name': key, 'valueFrom': {'secretKeyRef': ref}})
    return variables


def deployment(image, sha, role):
    container = {
        'name': 'chat', 'image': image, 'imagePullPolicy': 'IfNotPresent',
        'command': ['/chatconnect'], 'ports': [{'containerPort': 8787}], 'env': environment(),
        'securityContext': {'allowPrivilegeEscalation': False, 'readOnlyRootFilesystem': True,
                            'capabilities': {'drop': ['ALL']}},
        'readinessProbe': {'httpGet': {'path': '/readyz', 'port': 8787,
                                       'httpHeaders': [{'name': 'Host', 'value': ORIGIN}]},
                           'timeoutSeconds': 3, 'periodSeconds': 10},
        'resources': {'requests': {'cpu': '25m', 'memory': '48Mi'},
                      'limits': {'cpu': '500m', 'memory': '256Mi'}},
    }
    pod = {
        'automountServiceAccountToken': False, 'enableServiceLinks': False,
        'securityContext': {'runAsNonRoot': True, 'runAsUser': 65532, 'runAsGroup': 65532,
                            'seccompProfile': {'type': 'RuntimeDefault'}},
        'containers': [container],
    }
    return resource('Deployment', {
        'replicas': 1 if role == 'primary' else 0, 'strategy': {'type': 'Recreate'}, 'selector': {'matchLabels': SELECTOR},
        'template': {'metadata': {'labels': SELECTOR, 'annotations': {'abastevo.com/revision': sha}},
                     'spec': pod},
    })


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--sha', required=True)
    parser.add_argument('--role', required=True, choices=('primary', 'standby'))
    parser.add_argument('--state', type=Path, default=Path('/var/lib/abastevo-deploy'))
    args = parser.parse_args()
    if any((args.state / name).exists() for name in ('inflight.json', 'operator-hold.json')):
        parser.error('deploy in progress or on hold')
    try:
        receipt = json.loads((args.state / 'current.json').read_text())
        image = receipt['images']['api']
        if not re.fullmatch('[0-9a-f]{40}', args.sha) or receipt['sha'] != args.sha:
            parser.error('release revision mismatch')
        if not re.fullmatch(r'ghcr\.io/alexandrezanata/abastevo-api@sha256:[0-9a-f]{64}', image):
            parser.error('expected the pinned API release image')
    except (KeyError, TypeError, OSError, ValueError):
        parser.error('invalid release state')
    service = resource('Service', {'type': 'ClusterIP', 'selector': SELECTOR,
                                   'ports': [{'port': 8787, 'targetPort': 8787}]})
    json.dump({'kind': 'List', 'apiVersion': 'v1',
               'items': [network(), service, deployment(image, args.sha, args.role)]}, sys.stdout)


if __name__ == '__main__':
    main()
