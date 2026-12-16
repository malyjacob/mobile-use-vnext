"""In-memory audit for the paired runner (one sample per worker at a time)."""
from collections import Counter
from contextlib import contextmanager
from contextvars import ContextVar


_current = ContextVar("delivery_audit", default=None)


@contextmanager
def audit_delivery():
    audit = Delivery()
    token = _current.set(audit)
    try:
        yield audit
    finally:
        _current.reset(token)


def produced(kind, value):
    if (audit := _current.get()) is not None:
        audit.expected[kind, value] += 1


class Delivery:
    def __init__(self):
        self.expected = Counter()
        self.sent = Counter()
        self.missing = False

    def check(self, body):
        # Both transports send the conversation history. Match occurrences, not
        # requests: the same frame may be produced twice and replayed many times.
        seen = Counter()
        for msg in body.get("input", body.get("messages", [])):
            content = msg.get("content", msg.get("output", []))
            for item in content if isinstance(content, list) else [content]:
                if isinstance(item, dict) and "image_url" in item:
                    url = item["image_url"]
                    if isinstance(url, dict):
                        url = url["url"]
                    if url.startswith("data:image/") and ";base64," in url:
                        seen["image", url.split(";base64,", 1)[1]] += 1
                if msg.get("role") == "user":
                    value = item.get("text", "") if isinstance(item, dict) else item
                    if isinstance(value, str):
                        seen["user", value] += 1
        self.sent |= seen & self.expected
        self.missing |= bool(self.expected - self.sent)

    def count(self, kind):
        return sum(n for (k, _), n in self.sent.items() if k == kind)
