import unittest
from unittest.mock import Mock

from api_reads import read_with_retry


class APIReadTests(unittest.TestCase):
    def test_transient_tls_failure_retries_and_returns_actual_response(self):
        read = Mock(side_effect=[RuntimeError("net/http: TLS handshake timeout"), "actual API response"])
        retry, pause = Mock(), Mock()
        self.assertEqual(read_with_retry(read, retry, pause), "actual API response")
        self.assertEqual(read.call_count, 2)
        retry.assert_called_once()
        pause.assert_called_once_with(2)

    def test_persistent_failure_is_bounded_and_never_returns_empty_success(self):
        read = Mock(side_effect=RuntimeError("net/http: TLS handshake timeout"))
        retry, pause = Mock(), Mock()
        with self.assertRaises(RuntimeError):
            read_with_retry(read, retry, pause)
        self.assertEqual(read.call_count, 3)
        self.assertEqual(retry.call_count, 2)
        self.assertEqual(pause.call_count, 2)

    def test_authorization_and_other_failures_are_not_retried(self):
        for error in (RuntimeError("Forbidden: cannot list pods"), RuntimeError("NotFound"), TimeoutError("process timeout")):
            read, retry, pause = Mock(side_effect=error), Mock(), Mock()
            with self.assertRaises(type(error)):
                read_with_retry(read, retry, pause)
            read.assert_called_once()
            retry.assert_not_called()
            pause.assert_not_called()
