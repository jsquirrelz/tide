# Adopted ExtMCP wire contract

These three files are byte-for-byte copies of the Apache-2.0-licensed
[agentgateway v1.5.0](https://github.com/agentgateway/agentgateway/tree/fe6732474a96a0363dfb9822859af4e9bab360fa)
protocol and published Go stubs. Do not hand-edit generated files. The upstream
Go API module combines these with unrelated Istio resource types and omits some
transitive requirements; an unpinned resolution attempted a Go 1.27 dependency.
TIDE uses only this protocol and its existing gRPC/protobuf runtime.

Update through `python3 hack/update-extmcp.py`. The updater fetches the three
pinned upstream files, verifies all hashes before writing, and preserves their
contents. Updating the gateway version requires a reviewed pin/hash change and
fresh wire/forwarding qualification. This is no authorization or gateway fork.
