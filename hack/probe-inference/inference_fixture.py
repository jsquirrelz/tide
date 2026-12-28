"""Deterministic OpenAI chat fixture; never forwards requests or calls a model."""
import json
import re
import ssl
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def two_task_emission():
    children, prompts = [], {}
    for key, path, content in [("first", "result.txt", "fixture result"), ("second", "second.txt", "fixture second")]:
        spec = {"promptPath": f"tasks/{key}.md", "declaredOutputPaths": [path], "filesTouched": [path],
                "verification": {"phase": "Locked", "version": 1, "gateCommand": f'test "$(cat {path})" = "{content}"', "requiredArtifacts": [path]}}
        prompt = f"Write {path} containing exactly {content}, with no other file changes."
        if key == "second":
            spec["executionDependencies"] = [{"childKey": "first", "evidence": "accepted"}]
            spec["verification"]["commands"] = ['test "$(cat result.txt)" = "fixture result"']
            prompt += " SECOND_TASK_SENTINEL: result.txt from the accepted prerequisite must already be present."
        children.append({"childKey": key, "spec": spec})
        prompts[spec["promptPath"]] = prompt
    return {"version": 1, "planningMarkdown": "# Two Task fixture\nAccept first before admitting second.\n",
            "manifest": {"manifestVersion": 1, "childMode": "tasks", "children": children},
            "acceptance": [{"id": "both", "description": "Both files pass independent checks, and second starts from accepted first."}],
            "taskPrompts": prompts}


def pinned_input(messages, marker):
    for message in messages:
        content = message.get("content", "")
        if message.get("role") == "user" and isinstance(content, str) and marker in content:
            return json.loads(content.split(marker, 1)[1])
    raise ValueError("nested fixture requires the pinned input")


def parallel_emission(goal):
    def child(key, goal, paths):
        return {"childKey": key, "spec": {"title": key, "goal": goal, "policy": {"verification": {"commands": [f'test "$(cat {path})" = "fixture {path[:-4]}"' for path in paths], "requiredArtifacts": paths}}}}
    prompts = {}
    if goal == "PARALLEL_ROOT":
        mode = "stages"
        children = [child("first", "PARALLEL_BRANCH", ["first.txt", "third.txt"]), child("second", "PARALLEL_DEPENDENT", ["second.txt"])]
        children[1]["spec"]["executionDependencies"] = [{"childKey": "first", "evidence": "accepted"}]
    elif goal == "PARALLEL_BRANCH":
        mode, children = "stages", [child("grandchild", "PARALLEL_LEAF", ["first.txt", "third.txt"])]
    elif goal in ("PARALLEL_LEAF", "PARALLEL_DEPENDENT"):
        mode, children = "tasks", []
        for key in (["first", "third"] if goal == "PARALLEL_LEAF" else ["second"]):
            path, content = f"{key}.txt", f"fixture {key}"
            spec = {"promptPath": f"tasks/{key}.md", "declaredOutputPaths": [path], "filesTouched": [path], "verification": {"phase": "Locked", "version": 1, "gateCommand": f'test "$(cat {path})" = "{content}"', "requiredArtifacts": [path]}}
            if key == "second":
                spec["verification"]["commands"] = ['test "$(cat first.txt)" = "fixture first"', 'test "$(cat third.txt)" = "fixture third"']
            children.append({"childKey": key, "spec": spec})
            prompts[spec["promptPath"]] = f"PARALLEL_{key.upper()}_TASK: Write {path} containing exactly {content}, with no other file changes."
    else:
        raise ValueError("unknown parallel fixture goal")
    return {"version": 1, "planningMarkdown": f"# Concurrent nested Stage fixture\nAssigned goal: {goal}.\n", "manifest": {"manifestVersion": 1, "childMode": mode, "children": children}, "acceptance": [{"id": "parallel-" + goal.removeprefix("PARALLEL_").lower(), "description": "All assigned files pass independent checks and all children have original native acceptance."}], "taskPrompts": prompts}


def nested_emission(goal):
    if goal.startswith("PARALLEL_"):
        return parallel_emission(goal)
    def stage_child(key, goal, paths):
        commands = [f'test "$(cat {path})" = "fixture {path[:-4]}"' for path in paths]
        return {"childKey": key, "spec": {"title": key, "goal": goal,
                "policy": {"verification": {"commands": commands, "requiredArtifacts": paths}}}}

    if goal == "NESTED_ROOT":
        mode = "stages"
        children = [stage_child("first", "NESTED_BRANCH", ["first.txt"]),
                    stage_child("second", "NESTED_DEPENDENT", ["second.txt"])]
        children[1]["spec"]["executionDependencies"] = [{"childKey": "first", "evidence": "accepted"}]
        prompts = {}
    elif goal == "NESTED_BRANCH":
        mode, children, prompts = "stages", [stage_child("grandchild", "NESTED_LEAF", ["first.txt"])], {}
    elif goal in ("NESTED_LEAF", "NESTED_DEPENDENT"):
        mode = "tasks"
        key = "first" if goal == "NESTED_LEAF" else "second"
        path, content = f"{key}.txt", f"fixture {key}"
        spec = {"promptPath": f"tasks/{key}.md", "declaredOutputPaths": [path], "filesTouched": [path],
                "verification": {"phase": "Locked", "version": 1, "gateCommand": f'test "$(cat {path})" = "{content}"', "requiredArtifacts": [path]}}
        if key == "second":
            spec["verification"]["commands"] = ['test "$(cat first.txt)" = "fixture first"']
        children = [{"childKey": key, "spec": spec}]
        prompts = {spec["promptPath"]: f"NESTED_{key.upper()}_TASK: Write {path} containing exactly {content}, with no other file changes."}
    else:
        raise ValueError("unknown nested fixture goal")
    return {"version": 1, "planningMarkdown": f"# Nested Stage fixture\nAssigned goal: {goal}.\n",
            "manifest": {"manifestVersion": 1, "childMode": mode, "children": children},
            "acceptance": [{"id": "nested-" + goal.removeprefix("NESTED_").lower(),
                            "description": "Assigned files pass independent checks and every child has native acceptance."}],
            "taskPrompts": prompts}


def reply_calls(name, args):
    """The calls of one reply. A planner sends each child of its plan on its own, then the final call."""
    if name != "StagePlannerEmission":
        return [(name, args)]
    manifest, calls = args["manifest"], []
    for child in manifest["children"]:
        if manifest["childMode"] == "stages":
            calls.append(("submit_stage", child))
        else:
            calls.append(("submit_task", {**child, "prompt": args["taskPrompts"][child["spec"]["promptPath"]]}))
    return calls + [(name, {key: args[key] for key in ("planningMarkdown", "acceptance", "noWork") if key in args})]


def check_records(messages):
    """The call that records something for the requirement a check asks for, or None when it asks for the final call.

    Every record quotes the declared commands, which these fixtures leave to decide."""
    for message in reversed(messages):
        text = message.get('content')
        if message.get('role') not in ('tool', 'user') or not isinstance(text, str):
            continue
        if 'Make the final call.' in text:
            return None
        if 'of the instructions with list_requirements' in text:
            prompt = next(m['content'] for m in messages if m.get('role') == 'user')
            instructions = prompt.partition('\nTask instructions:\n')[2] or prompt
            return 'list_requirements', {'sentences': [line for line in instructions.splitlines() if line.strip()][:1]}
        asked = re.search(r'[Rr]equirement (\S+?)(?: still has sentences without a record)?:\n((?:\d+\. .*(?:\n|$))+)', text)
        if asked:
            return 'record_observations', {'requirement': asked[1], 'observations': [{
                'sentences': [int(n) for n in re.findall(r'^(\d+)\. ', asked[2], re.M)], 'situation': 'the declared checks ran',
                'result': 'their exit codes decide', 'kind': 'command', 'quote': 'exit_code='}]}
    return None


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        if self.path not in ("/api/v1/chat/completions", "/api/two/v1/chat/completions", "/api/nested/v1/chat/completions", "/api/parallel/v1/chat/completions") or self.headers.get("Authorization") != "Bearer fixture-only-key":
            self.send_error(403)
            return
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if body.get("model") != "fixture-coder":
            self.send_error(403)
            return
        two_tasks = self.path == "/api/two/v1/chat/completions"
        parallel = self.path == "/api/parallel/v1/chat/completions"
        nested = self.path in ("/api/nested/v1/chat/completions", "/api/parallel/v1/chat/completions")
        if two_tasks or nested:
            time.sleep(12 if parallel and not {"StagePlannerEmission", "StageOutcomeDecision", "GateDecision", "ChildCRDEmission"} & {t["function"]["name"] for t in body.get("tools", [])} else 2)  # Make independent executor overlap observable within original 60s caps.
        tools = {t["function"]["name"] for t in body.get("tools", [])}
        completed_tool = any(m.get("role") == "tool" for m in body["messages"])
        call = None
        if not completed_tool:
            call = ("git_read", {"git_args": "show HEAD:README.md"})
            if not {"GateDecision", "StageOutcomeDecision", "ChildCRDEmission", "StagePlannerEmission"} & tools:
                second = two_tasks and "SECOND_TASK_SENTINEL" in json.dumps(body["messages"])
                call = ("write_file", {"path": "second.txt" if second else "result.txt", "content": "fixture second" if second else "fixture result"})
        elif {"StageOutcomeDecision", "GateDecision"} & tools and check_records(body["messages"]):
            call = check_records(body["messages"])
        elif "StageOutcomeDecision" in tools:
            call = ("StageOutcomeDecision", {
                "verdict": "APPROVED", "summary": "deterministic Stage outcome fixture", "findings": [],
                "criteria": [{"id": "both" if two_tasks else "result", "verdict": "APPROVED",
                              "reason": "fixture criterion; worker independently checks committed command and artifact evidence"}],
            })
        elif "GateDecision" in tools:
            call = ("GateDecision", {"verdict": "APPROVED", "summary": "deterministic fixture", "findings": []})
        elif "ChildCRDEmission" in tools:
            call = ("ChildCRDEmission", {"planning_markdown": "# Fixture plan\n", "children": [{"kind": "Task", "name": "fixture-task", "prompt": "write result", "spec": {"planRef": "fixture-plan", "promptPath": "children/task.json", "declaredOutputPaths": ["result.txt"], "filesTouched": ["result.txt"]}}]})
        elif "StagePlannerEmission" in tools:
            call = ("StagePlannerEmission", {
                "version": 1, "planningMarkdown": "# Stage fixture plan\nCreate and independently check result.txt.\n",
                "manifest": {"manifestVersion": 1, "childMode": "tasks", "children": [{"childKey": "result", "spec": {"promptPath": "tasks/result.md", "declaredOutputPaths": ["result.txt"], "filesTouched": ["result.txt"]}}]},
                "acceptance": [{"id": "result", "description": "result.txt contains fixture result and passes independent command/artifact checks"}],
                "taskPrompts": {"tasks/result.md": "Write result.txt containing exactly fixture result, with no other file changes."},
            })
        if two_tasks and completed_tool and "StagePlannerEmission" in tools:
            call = ("StagePlannerEmission", two_task_emission())
        if nested:
            if not completed_tool and "write_file" in tools:
                first = "NESTED_FIRST_TASK" in json.dumps(body["messages"]) or "PARALLEL_FIRST_TASK" in json.dumps(body["messages"])
                third = parallel and "PARALLEL_THIRD_TASK" in json.dumps(body["messages"])
                key = "first" if first else "third" if third else "second"
                call = ("write_file", {"path": key + ".txt", "content": "fixture " + key})
            elif completed_tool and "StagePlannerEmission" in tools:
                pinned = pinned_input(body["messages"], "Author the Stage proposal from this immutable planning input:\n")
                call = ("StagePlannerEmission", nested_emission(pinned["scope"]["goal"]))
            elif call and call[0] == "StageOutcomeDecision":
                pinned = pinned_input(body["messages"], "Pinned Stage outcome subject:\n")
                call[1]["criteria"] = [{"id": item["id"], "verdict": "APPROVED", "reason": "worker independently checks committed commands, artifacts and native child evidence"}
                                       for item in pinned["subject"]["scope"]["priorPlan"]["acceptance"]]
        message = {"role": "assistant", "content": "completed"}
        if call:
            message = {"role": "assistant", "content": None, "tool_calls": [
                {"id": f"fixture_call_{n}", "type": "function", "function": {"name": name, "arguments": json.dumps(args)}} for n, (name, args) in enumerate(reply_calls(*call))]}
        response = {"id": "fixture", "object": "chat.completion", "created": 1, "model": "fixture-coder", "choices": [{"index": 0, "message": message, "finish_reason": "tool_calls" if call else "stop"}], "usage": {"prompt_tokens": 8, "completion_tokens": 2, "total_tokens": 10}}
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(response).encode())
        print(json.dumps({"event": "fixture-request", "tool": call[0] if call else "final", "tokens": 10, "scenario": "parallel" if parallel else "nested" if nested else "two-task" if two_tasks else "single-task"}), flush=True)


server = ThreadingHTTPServer(("0.0.0.0", 9443), Handler)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("/tls/tls.crt", "/tls/tls.key")
server.socket = context.wrap_socket(server.socket, server_side=True)
server.serve_forever()
