"""Bounded retries for an observed transient kubectl read failure."""
import time


def read_with_retry(read, on_retry, pause=time.sleep):
    for attempt in range(3):
        try:
            return read()
        except RuntimeError as error:
            if attempt == 2 or "net/http: TLS handshake timeout" not in str(error):
                raise
            on_retry(attempt + 1, str(error))
            pause(2)
