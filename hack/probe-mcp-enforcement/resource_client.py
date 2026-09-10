"""Bounded real TLS/HTTP2 probe; no protocol fallback or production imports."""
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import socket
import ssl
import sys
import threading
import time

from h2.config import H2Configuration
from h2.connection import H2Connection
from h2.events import (ConnectionTerminated, DataReceived, RemoteSettingsChanged,
                       ResponseReceived, StreamEnded, StreamReset)
from h2.exceptions import ProtocolError


def allowed(response):
    raw = response.get('body', b'')
    if raw.startswith((b'event:', b'data:')):
        raw = next((line[5:].strip() for line in raw.splitlines() if line.startswith(b'data:')), b'')
    try:
        value = json.loads(raw)
    except ValueError:
        return False
    return response.get('status') == 200 and isinstance(value, dict) and isinstance(value.get('result'), dict) and not value['result'].get('isError', False)


class Connection:
    def __init__(self, target, ca='/secrets/ca.crt'):
        self.host = f'gateway-{target}.mcp-ledger.svc.cluster.local'
        tls = ssl.create_default_context(cafile=ca)
        tls.set_alpn_protocols(['h2'])
        raw = socket.create_connection((self.host, 8443), timeout=8)
        self.socket = None
        try:
            self.socket = tls.wrap_socket(raw, server_hostname=self.host)
            assert self.socket.selected_alpn_protocol() == 'h2', 'HTTP/2 ALPN required'
            self.h2 = H2Connection(config=H2Configuration(client_side=True, header_encoding='utf-8'))
            self.h2.initiate_connection()
            self.socket.sendall(self.h2.data_to_send())
            deadline = time.monotonic() + 8
            while time.monotonic() < deadline:
                if any(isinstance(event, RemoteSettingsChanged) for event in self.receive()):
                    break
            else:
                raise AssertionError('missing HTTP/2 server settings')
        except BaseException:
            (self.socket or raw).close()
            raise

    def close(self):
        self.socket.close()

    def receive(self):
        raw = self.socket.recv(65536)
        if not raw:
            raise ConnectionError('HTTP/2 connection closed')
        events = self.h2.receive_data(raw)
        for event in events:
            if isinstance(event, DataReceived):
                self.h2.acknowledge_received_data(event.flow_controlled_length, event.stream_id)
            if isinstance(event, ConnectionTerminated):
                raise ConnectionError('HTTP/2 connection terminated')
        outgoing = self.h2.data_to_send()
        if outgoing:
            self.socket.sendall(outgoing)
        return events

    def request(self, token, key, method='tools/call'):
        stream = self.h2.get_next_available_stream_id()
        params = {'name': 'docs_read', 'arguments': {'key': key}} if method == 'tools/call' else {}
        data = json.dumps({'jsonrpc': '2.0', 'id': stream, 'method': method, 'params': params}).encode()
        self.h2.send_headers(stream, [(':method', 'POST'), (':scheme', 'https'),
            (':authority', self.host + ':8443'), (':path', '/mcp'),
            ('authorization', 'Bearer ' + token), ('content-type', 'application/json'),
            ('accept', 'application/json, text/event-stream'), ('mcp-protocol-version', '2025-11-25')])
        for offset in range(0, len(data), self.h2.max_outbound_frame_size):
            chunk = data[offset:offset+self.h2.max_outbound_frame_size]
            self.h2.send_data(stream, chunk, end_stream=offset+len(chunk) == len(data))
        self.socket.sendall(self.h2.data_to_send())
        return stream

    def responses(self, streams, timeout=10):
        pending = set(streams)
        result = {stream: {'status': None, 'body': b''} for stream in pending}
        deadline = time.monotonic() + timeout
        total = 0
        while pending:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise TimeoutError('HTTP/2 response deadline')
            self.socket.settimeout(remaining)
            for event in self.receive():
                stream = getattr(event, 'stream_id', None)
                if stream not in result:
                    continue
                if isinstance(event, ResponseReceived):
                    result[stream]['status'] = int(dict(event.headers)[':status'])
                if isinstance(event, DataReceived):
                    total += len(event.data)
                    assert total <= 131072, 'probe response capture exceeded bound'
                    result[stream]['body'] += event.data
                if isinstance(event, (StreamEnded, StreamReset)):
                    pending.discard(stream)
        return [result[stream] for stream in streams]


def burst(token, target, key, barrier=None):
    connection = Connection(target)
    try:
        if barrier:
            barrier.wait(timeout=10)
        start = time.monotonic()
        keys = [key+'-'+str(index) for index in range(32)]
        streams = [connection.request(token, value) for value in keys]
        responses = connection.responses(streams)
        successes = sum(allowed(response) for response in responses)
        processed = sum(response['status'] != 503 for response in responses)
        assert (barrier is not None or successes > 0) and processed <= 16, f'gateway HTTP/2 ceiling failed: {processed}/32 on {target}'
        return {'target': target, 'attempts': 32, 'completed': successes, 'processed': processed,
                'seconds': time.monotonic()-start,
                'requests': [{'key': key, 'status': response['status'], 'completed': allowed(response)}
                             for key, response in zip(keys, responses)]}
    finally:
        connection.close()


def main():
    data = json.loads(Path('/secrets/grants.json').read_text())
    action = sys.argv[1]
    if action == 'hold':
        connection = Connection('b')
        try:
            responses = connection.responses([connection.request(data['tokens']['recovery'], '', 'tools/list')])
            assert allowed(responses[0]), 'old connection positive control failed'
            print(json.dumps({'ready': True}), flush=True)
            assert sys.stdin.readline().strip() == 'resume', 'missing bounded orchestrator handoff'
            try:
                responses = connection.responses([connection.request(data['tokens']['recovery'], 'old-connection')], timeout=3)
                assert not any(allowed(response) for response in responses), 'old connection forwarded after fence'
                outcome = 'denied-response'
            except (ConnectionError, OSError):
                outcome = 'transport-closed-or-unavailable'
            except ProtocolError:
                # The pinned client observed a PING after GOAWAY in the same
                # read and rejected it in CLOSED state. That connection is
                # unusable. The independent upstream capture must also contain
                # zero old-connection requests; this alone cannot prove it.
                outcome = 'protocol-rejected-after-shutdown'
            print(json.dumps({'check': 'old-http2-connection-denied', 'passed': True, 'outcome': outcome}), flush=True)
        finally:
            connection.close()
        return
    assert action == 'resources'
    single = burst(data['tokens']['resource'], 'a', 'slow-single')
    # This fixture has a known three-second remote lifetime. Let timed-out work
    # drain before the next independent burst; gateway cancellation is not it.
    time.sleep(3.1)
    barrier = threading.Barrier(4)
    with ThreadPoolExecutor(max_workers=4) as pool:
        # Two simultaneous HTTP/2 connections to each replica distinguish a
        # process-wide ceiling from a per-connection stream limit.
        futures = [pool.submit(burst, data['tokens']['resource'], target, f'slow-{target}-{index}', barrier)
                   for index, target in enumerate(('a', 'a', 'b', 'b'))]
        # Observe every exception; a partial background run must never pass.
        aggregate = [future.result(timeout=20) for future in futures]
    for target in ('a', 'b'):
        total = sum(result['processed'] for result in aggregate if result['target'] == target)
        assert 0 < total <= 16, f'replica aggregate HTTP/2 ceiling failed: {total}/64 on {target}'
        assert sum(result['completed'] for result in aggregate if result['target'] == target) > 0, 'no aggregate positive control'
    bounds = []
    for key in ('x'*25000, 'large', 'deadline', 'upstream-error', 'resource-positive'):
        connection = Connection('b')
        try:
            start = time.monotonic()
            response = connection.responses([connection.request(data['tokens']['bounds'], key)])[0]
            elapsed = time.monotonic()-start
            assert allowed(response) == (key == 'resource-positive'), 'byte/deadline/error behavior failed'
            if key == 'deadline':
                assert 4 <= elapsed <= 7, 'gateway deadline not enforced'
            bounds.append({'case': 'oversized-input' if len(key)>100 else key,
                           'status': response['status'], 'seconds': elapsed, 'bytes': len(response['body'])})
        finally:
            connection.close()
    print(json.dumps({'check': 'resources', 'passed': True, 'alpn': 'h2',
                      'single': single, 'aggregate': aggregate, 'bounds': bounds}), flush=True)


if __name__ == '__main__':
    main()
