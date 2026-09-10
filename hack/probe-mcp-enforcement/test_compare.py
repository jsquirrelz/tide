"""Regression tests for benchmark failure propagation; no Docker or network."""
import threading
import unittest

from compare import control_probe


class ControlProbeTests(unittest.TestCase):
    def test_background_failure_cannot_report_partial_success(self):
        def failed(_stop, samples):
            samples.append(1)
            raise RuntimeError("injected API failure")
        with self.assertRaisesRegex(RuntimeError, "injected API failure"):
            with control_probe(failed):
                pass

    def test_foreground_failure_stops_and_joins_probe(self):
        joined = threading.Event()
        def running(stop, _samples):
            stop.wait(2)
            if stop.is_set():
                joined.set()
        with self.assertRaisesRegex(ValueError, "foreground failure"):
            with control_probe(running):
                raise ValueError("foreground failure")
        self.assertTrue(joined.is_set())


if __name__ == "__main__":
    unittest.main()
