# REVIEWED TEMPLATE ONLY: bind a fresh credential at execution; no original authorization value retained.
import os, pathlib
source = pathlib.Path('/script/server.py').read_text()
assert source.count('__FRESH_INFERENCE_AUTHORIZATION__') == 1
exec(compile(source.replace('__FRESH_INFERENCE_AUTHORIZATION__', 'Bearer ' + os.environ['FIXTURE_API_KEY']), '/script/server.py', 'exec'))
