#!/usr/bin/env python3
"""Show that negative design fixtures detect weakened checks (not runtime proof)."""
import contextlib
import io
import json
from pathlib import Path
import runpy

results = []
for mutation in ('depth-5-allowed', 'parent-uid-check-removed'):
    namespace = runpy.run_path(str(Path(__file__).with_name('check_fixtures.py')))
    globals_ = namespace['inspect'].__globals__
    if mutation == 'depth-5-allowed':
        globals_['LIMITS']['depth'] = 5
    else:
        original = globals_['require']

        def weakened(condition, reason):
            if reason != 'ParentUIDMismatch':
                original(condition, reason)

        globals_['require'] = weakened
    capture = io.StringIO()
    with contextlib.redirect_stdout(capture):
        code = namespace['main']()
    report = json.loads(capture.getvalue())
    failed = [r['fixture'] for r in report['results'] if not r['passed']]
    expected = ['reject-depth'] if mutation == 'depth-5-allowed' else ['reject-parent-uid']
    if code != 1 or failed != expected:
        raise SystemExit(f'{mutation}: expected detector {expected}, exit 1; got {failed}, exit {code}')
    results.append(dict(mutation=mutation, expectedExit=1, actualExit=code, detectedBy=failed))
print(json.dumps(dict(scope='Design checker discrimination only; no production code was mutated', results=results), indent=2))
