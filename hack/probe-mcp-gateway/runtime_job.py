"""Actual executor entrypoint with a deterministic model; local qualification only."""
import json
import os
from pathlib import Path
import subprocess

from langchain_core.language_models.chat_models import BaseChatModel
from langchain_core.messages import AIMessage, ToolMessage
from langchain_core.outputs import ChatGeneration, ChatResult
from verifier.__main__ import main
from verifier import sandbox


def git(*args):
    return subprocess.run(["git", *args], check=True, capture_output=True, text=True).stdout.strip()


root = Path("/workspace")
seed = root / "seed"
seed.mkdir()
git("init", "-b", "main", str(seed))
git("-C", str(seed), "config", "user.name", "Fixture")
git("-C", str(seed), "config", "user.email", "fixture@example.invalid")
(seed / "README.md").write_text("fixture repository\n")
git("-C", str(seed), "add", ".")
git("-C", str(seed), "commit", "-m", "fixture")
git("clone", "--bare", str(seed), str(root / "repo.git"))
worktree = root / "worktrees" / "fixture-executor"
git("-C", str(root / "repo.git"), "worktree", "add", "-b", "tide/wt-fixture-executor", str(worktree), "main")
os.environ["TIDE_WORKTREE_DIR"] = str(worktree)
os.environ["TIDE_MCP_TOKEN"] = json.loads(Path("/secrets/tokens.json").read_text())["valid"]
os.environ["TIDE_MCP_CA_FILE"] = "/secrets/ca.crt"
snapshot = json.loads(Path("/secrets/grant.json").read_text())
own = snapshot["tools"][0]["server"]
envelope_dir = root / "envelopes" / "fixture-executor"
envelope_dir.mkdir(parents=True)
envelope = {"apiVersion": "tideproject.k8s/v1alpha1", "kind": "TaskEnvelopeIn", "taskUID": "fixture-executor",
            "role": "executor", "level": "task", "branch": "main", "declaredOutputPaths": ["result.txt"],
            "provider": {"vendor": "openai", "model": "fixture"}, "prompt": "Read the fixture fact and save it.", "mcp": snapshot}
# Match the production wire version, with no private paths or configuration.
from verifier.envelope import API_VERSION
envelope["apiVersion"] = API_VERSION
(envelope_dir / "in.json").write_text(json.dumps(envelope))


class Model(BaseChatModel):
    @property
    def _llm_type(self):
        return "deterministic-mcp-qualification"

    def bind_tools(self, tools, **kwargs):
        return self

    def _generate(self, messages, **kwargs):
        results = [message for message in messages if isinstance(message, ToolMessage)]
        if not results:
            response = AIMessage(content="", tool_calls=[{"name": own + "_read", "args": {"key": "fact"}, "id": "read-1"}])
        elif len(results) == 1:
            value = json.loads(results[0].content)
            assert value == {"server": own, "key": "fact", "tool": "read"}
            response = AIMessage(content="", tool_calls=[{"name": "write_file", "args": {"path": "result.txt", "content": results[0].content}, "id": "write-1"}])
        else:
            response = AIMessage(content="Saved the approved fixture fact.")
        return ChatResult(generations=[ChatGeneration(message=response)])


code = main(in_path=str(envelope_dir / "in.json"), termination_message_path="/tmp/termination.json", build_model=lambda env: Model())
if code:
    print((envelope_dir / "out.json").read_text())
    raise SystemExit(code)
assert json.loads((worktree / "result.txt").read_text())["server"] == own
out = json.loads((envelope_dir / "out.json").read_text())
assert out["exitCode"] == 0 and out["git"]["headSHA"]
receipts = json.loads((envelope_dir / "mcp-receipts.json").read_text())["receipts"]
assert len(receipts) == 1 and receipts[0]["outcome"] == "success"
# Verify the new bridge did not remove command isolation or expose its bearer
# to sandboxed children. These are real Bubblewrap probes in the actual image.
command = '''test -z "$TIDE_MCP_TOKEN" && ! touch /workspace/envelopes/fixture-executor/forged && ! sh -c 'printf forged > .git' '''
probe = subprocess.run(sandbox.wrap(["/bin/sh", "-c", command], str(worktree)), capture_output=True)
assert probe.returncode == 0
print(json.dumps({"check": "actual-executor-mcp-result-commit-and-sandbox", "passed": True, "receipts": receipts}))
