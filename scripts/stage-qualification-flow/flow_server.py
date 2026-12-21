"""Flow fixture layer for A08-A10. It never forwards a request or calls a model.

The reviewed endpoint, loaded unchanged from /script/server.py, answers every
request. Only its fixed pacing changes: on the parallel path each request waits
on a hold, through fault_server.Holds, where the reviewed endpoint would sleep;
every other request answers at once. A held request ends by itself at
fault_server.HOLD_SECONDS, below the worker's 60 s timeout, so a lost release
costs at most that per request. A released hold answers at once until the
driver closes it again.

An executor whose prompt carries FLOW_HOLD:<name> waits on <name>.executor; a
reviewed INSPECT_WORKTREE executor waits on inspect.executor; every other
executor waits on plain.executor. Executor holds start closed. A planner, an
outcome and a Task check wait on planner.seat, outcome.seat and check.seat;
seats start open, so they wait only while a driver keeps one closed to hold work
in flight. Each request that a closed hold kept prints one fixture-hold line.
"""
import io
import json
import os
import re
import ssl
import sys
import threading
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import fault_server  # noqa: E402

FLOW_HOLD = re.compile(r'FLOW_HOLD:([a-z]+)')
SEATS = {'StagePlannerEmission': 'planner.seat', 'StageOutcomeDecision': 'outcome.seat', 'GateDecision': 'check.seat'}


def hold_name(body):
    """The hold a request waits on: its seat for planning and verification, its executor hold otherwise."""
    tools = {t['function']['name'] for t in body.get('tools', [])}
    if set(fault_server.PLANNING) & tools:
        return next((seat for tool, seat in SEATS.items() if tool in tools), None)
    text = json.dumps(body.get('messages', []))
    marker = FLOW_HOLD.search(text)
    if marker:
        return marker.group(1) + '.executor'
    return ('inspect' if 'INSPECT_WORKTREE' in text else 'plain') + '.executor'


def open_seats(directory=fault_server.RELEASES):
    """Every seat starts released: planning and verification answer at once until a driver closes a seat."""
    os.makedirs(directory, exist_ok=True)
    for seat in SEATS.values():
        open(os.path.join(directory, seat), 'a').close()


class Pacing:
    """Stands in for the reviewed module's time: a claimed request waits on its hold where it would sleep."""

    def __init__(self, holds, emit):
        self.local, self.holds, self.emit = threading.local(), holds, emit

    def __getattr__(self, name):
        return getattr(time, name)

    def sleep(self, seconds):
        name = getattr(self.local, 'hold', None)
        if name is None:
            return
        result = self.holds.wait(name)
        if result['released'] and not result['seconds'] and name.endswith('.seat'):
            return
        self.emit(json.dumps(dict(event='fixture-hold', **result), sort_keys=True), flush=True)


def handler(reviewed, holds=None, emit=print):
    pacing = Pacing(holds or fault_server.Holds(), emit)
    reviewed['time'] = pacing
    base = reviewed['Handler']

    class FlowHandler(base):
        def do_POST(self):
            raw = self.rfile.read(int(self.headers.get('Content-Length') or 0))
            try:
                body = json.loads(raw)
            except ValueError:
                body = None
            claimed = self.path == fault_server.PATH and isinstance(body, dict) and body.get('model') == 'fixture-coder'
            # Each request sets its own thread's hold before the reviewed endpoint can pace it.
            pacing.local.hold = hold_name(body) if claimed else None
            self.rfile = io.BytesIO(raw)
            return base.do_POST(self)

    return FlowHandler


def main():
    from http.server import ThreadingHTTPServer
    authorization = 'Bearer ' + os.environ['FIXTURE_API_KEY']
    with open(fault_server.REVIEWED) as source:
        reviewed = fault_server.load_reviewed(source.read(), authorization)
    open_seats()
    server = ThreadingHTTPServer(('0.0.0.0', 9443), handler(reviewed))
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain('/tls/tls.crt', '/tls/tls.key')
    server.socket = context.wrap_socket(server.socket, server_side=True)
    server.serve_forever()


if __name__ == '__main__':
    main()
