"""Narrow combined qualification profile derived from the checked component."""
import json
from pathlib import Path
import sys
import uuid

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "probe-mcp-enforcement"))
from configuration import render_gateway

NS, LEDGER, UPSTREAM = "mcp-work", "mcp-ledger", "mcp-upstream"

def gateway_config(suffix, project_uid):
    """Exact derived fixture: retain checked bounds/auth processor and change scope/backends.

    This is a separate qualification profile, not production enablement of the
    component profile. The UUID comes only from this owned cluster's Project.
    """
    if str(uuid.UUID(project_uid)) != project_uid:
        raise ValueError("invalid fixture Project UID")
    config = render_gateway(suffix)
    route = config["binds"][0]["listeners"][0]["routes"][0]
    rule = route["policies"]["authorization"]["rules"][0]
    route["policies"]["authorization"]["rules"] = [rule.replace('jwt.namespace == "fixture"', f'jwt.namespace == "{NS}"').replace('jwt.project == "fixture"', f'jwt.project == "{project_uid}"')]
    route["policies"]["mcpAuthorization"]["rules"] = ['mcp.tool.target == "alpha" && mcp.tool.name == "read" && "alpha_read" in jwt.tools']
    backend = route["backends"][0]["mcp"]
    backend["targets"] = []
    for alias in ("alpha", "beta"):
        host = f"{alias}.{UPSTREAM}.svc.cluster.local"
        headers = {"content-type": "application/json", "accept": "application/json, text/event-stream",
                   "authorization": "Bearer fixture-" + alias, "mcp-protocol-version": "2025-11-25"}
        backend["targets"].append({"name": alias, "mcp": {"host": f"https://{host}:9443/mcp"},
            "policies": {"backendTLS": {"root": "/secrets/ca.crt", "hostname": host},
                         "transformations": {"request": {"replace": json.dumps(headers, separators=(",", ":"))}}}})
    return config

