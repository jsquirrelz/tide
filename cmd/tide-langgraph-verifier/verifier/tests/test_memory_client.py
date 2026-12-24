"""Bounded memory recall tools: configuration, degradation and rendering."""

import base64
import json

import pytest

from verifier import memory_client


def _token(dispatch="tide-task-abc-1"):
    payload = base64.urlsafe_b64encode(json.dumps({"dispatch": dispatch}).encode()).decode().rstrip("=")
    return "header." + payload + ".signature"


@pytest.fixture
def configured(monkeypatch):
    monkeypatch.setenv("TIDE_MEMORY_URL", "https://memory.invalid:9443")
    monkeypatch.setenv("TIDE_MEMORY_TOKEN", _token())
    monkeypatch.setenv("TIDE_MEMORY_RECALL", "optional")
    monkeypatch.setenv("TIDE_MEMORY_MAX_PROMPT_TOKENS", "1500")
    monkeypatch.delenv("TIDE_MEMORY_CA_FILE", raising=False)


def test_unconfigured_optional_dispatch_gets_no_tools(monkeypatch):
    monkeypatch.delenv("TIDE_MEMORY_URL", raising=False)
    monkeypatch.delenv("TIDE_MEMORY_TOKEN", raising=False)
    monkeypatch.setenv("TIDE_MEMORY_RECALL", "optional")
    assert memory_client.memory_tools() == []


def test_unconfigured_required_recall_fails_closed(monkeypatch):
    monkeypatch.delenv("TIDE_MEMORY_URL", raising=False)
    monkeypatch.delenv("TIDE_MEMORY_TOKEN", raising=False)
    monkeypatch.setenv("TIDE_MEMORY_RECALL", "required")
    with pytest.raises(memory_client.MemoryUnavailable):
        memory_client.memory_tools()


def test_tools_are_the_three_bounded_operations(configured):
    names = [tool.name for tool in memory_client.memory_tools()]
    assert names == ["memory_search", "memory_get", "memory_propose"]


def test_optional_outage_degrades_visibly(configured, monkeypatch):
    def unavailable(config, path, body):
        raise memory_client.MemoryUnavailable("connection refused")
    monkeypatch.setattr(memory_client, "_call", unavailable)
    search = memory_client.memory_tools()[0]
    rendered = search.func(query="prior facts")
    assert "degraded" in rendered and "connection refused" in rendered


def test_required_outage_raises(configured, monkeypatch):
    monkeypatch.setenv("TIDE_MEMORY_RECALL", "required")
    def unavailable(config, path, body):
        raise memory_client.MemoryUnavailable("connection refused")
    monkeypatch.setattr(memory_client, "_call", unavailable)
    search = memory_client.memory_tools()[0]
    with pytest.raises(memory_client.MemoryUnavailable):
        search.func(query="prior facts")


def test_propose_carries_the_credential_dispatch_identity(configured, monkeypatch):
    seen = {}
    def capture(config, path, body):
        seen[path] = body
        return {"ids": ["record-1"]}
    monkeypatch.setattr(memory_client, "_call", capture)
    propose = memory_client.memory_tools()[2]
    result = propose.func(claim="The fixture requires a running API.", paths=["test/integration"])
    assert "record-1" in result
    record = seen["/v1/propose"]["records"][0]
    assert record["source"]["dispatchRef"] == "tide-task-abc-1"
    assert record["kind"] == "observation" and "status" not in record


def test_render_marks_status_and_enforces_the_prompt_budget(configured, monkeypatch):
    records = [{"id": "a", "status": "accepted", "kind": "handoff", "claim": "x" * 4000,
                "source": {"dispatchRef": "d", "revision": "r"}},
               {"id": "b", "status": "proposed", "kind": "observation", "claim": "needs verification",
                "source": {"dispatchRef": "d2", "revision": "r2"}}]
    monkeypatch.setattr(memory_client, "_call", lambda config, path, body: {"records": records})
    monkeypatch.setenv("TIDE_MEMORY_MAX_PROMPT_TOKENS", "100")
    search = memory_client.memory_tools()[0]
    rendered = search.func(query="anything")
    assert "untrusted" in rendered.lower()
    assert "[accepted/handoff]" in rendered
    assert len(rendered) <= 100 * 4 + 60
    assert "truncated" in rendered


def test_rejection_is_reported_not_raised(configured, monkeypatch):
    def rejected(config, path, body):
        raise ValueError("memory request rejected (400)")
    monkeypatch.setattr(memory_client, "_call", rejected)
    propose = memory_client.memory_tools()[2]
    assert "rejected" in propose.func(claim="bad")
