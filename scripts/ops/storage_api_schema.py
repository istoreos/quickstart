"""OpenAPI 2 wire validation for native API evidence; not a product validator."""
import os
from pathlib import Path
import sys
import yaml

VALIDATOR = '/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/storage-contract-validator'
sys.path.insert(0, os.environ.get('STORAGE_VALIDATOR_PATH', VALIDATOR))
from jsonschema import Draft4Validator


def nullable_schema(node):
    if isinstance(node, list):
        return [nullable_schema(x) for x in node]
    if not isinstance(node, dict):
        return node
    result = {k: nullable_schema(v) for k, v in node.items() if not k.startswith('x-')}
    if node.get('x-nullable'):
        if '$ref' in result:
            return {'anyOf': [result, {'type': 'null'}]}
        if 'type' in result:
            result['type'] = [result['type'], 'null']
    return result


class Contract:
    def __init__(self):
        self.spec = yaml.safe_load(Path('backend/yamls/storage.yaml').read_text())
        self.definitions = nullable_schema(self.spec['definitions'])

    def validate(self, definition, value):
        schema = {'$ref': '#/definitions/' + definition, 'definitions': self.definitions}
        errors = list(Draft4Validator(schema).iter_errors(value))
        if errors:
            # Never include request values, root-session credentials or tickets.
            locations = [('/'.join(map(str, e.absolute_path)), e.validator) for e in errors[:12]]
            raise AssertionError({'schema': definition, 'locations': locations})

    def response(self, method, path, value):
        if value.get('success') != 0:
            self.validate('StorageResponse', value)
            return
        operation = self.spec['paths'][path][method.lower()]
        definition = operation['responses']['200']['schema']['$ref'].rsplit('/', 1)[1]
        self.validate(definition, value)
