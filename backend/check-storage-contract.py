#!/usr/bin/env python3
"""Check actual storage HTTP registration, YAML integration and generated boundaries."""
import json
from pathlib import Path
import re
import subprocess
import yaml


def main():
    root = Path(__file__).resolve().parent
    spec = yaml.safe_load((root / 'yamls/storage.yaml').read_text())
    main = yaml.safe_load((root / 'yamls/quickstart.yaml').read_text())
    files = [p for p in (root / 'modules/storage').glob('*.go') if not p.name.endswith('_test.go')]
    files.append(root / 'server/storage_raid_routes.go')
    registered = set()
    for file in files:
        text = file.read_text()
        for method, path in re.findall(r'httpapi\.(Get|Post)JSON\(router,\s*"(/cgi-bin/luci/istore/storage/v1/[^" ]+)"', text):
            registered.add((method.lower(), path))
        if file.name == 'backup_routes.go':
            # Both branches are registered by the existing finite loop.
            assert 'for _, restore := range []bool{false, true}' in text
            for path in ['backups/apply/', 'backups/restore/apply/']:
                registered.add(('post', '/cgi-bin/luci/istore/storage/v1/' + path))
    declared = {(method, path) for path, methods in spec['paths'].items() for method in methods}
    assert registered == declared, {'missing': sorted(registered - declared), 'extra': sorted(declared - registered)}
    generated = dict(re.findall(r'// swagger:model (\w+)\s+type (\w+)', (root / 'models/storage.gen.go').read_text()))
    matrix = []
    for method, path in sorted(declared):
        reference = 'storage.yaml#/paths/' + path.replace('~', '~0').replace('/', '~1')
        assert main['paths'][path] == {'$ref': reference}, path
        operation = spec['paths'][path][method]
        assert operation['security'] == [{'RootSession': []}]
        request = next((p['schema']['$ref'].rsplit('/', 1)[1] for p in operation.get('parameters', []) if p['in'] == 'body'), None)
        response = operation['responses']['200']['schema']['$ref'].rsplit('/', 1)[1]
        if request:
            assert request in generated, request
            assert any('models.' + generated[request] in file.read_text() for file in files), request
        assert spec['definitions'][response]['properties']['result'], response
        matrix.append({'method': method.upper(), 'path': path, 'request': request, 'response': response,
                       'effect': operation['x-storage-effect']})
    subprocess.run(['swagger', 'validate', str(root / 'yamls/storage.yaml')], check=True, capture_output=True)
    print(json.dumps({'status': 'passed-storage-route-schema-boundary-audit', 'operations': len(matrix),
                      'schemas': len(spec['definitions']), 'routes': matrix}, indent=2))


if __name__ == '__main__':
    main()
