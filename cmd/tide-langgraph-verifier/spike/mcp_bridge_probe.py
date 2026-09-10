"""In-process MCP/LangChain compatibility experiment; no LLM or remote calls.

Run in a temporary environment with TIDE's direct requirements plus mcp==2.2.0.
This is not a production adapter, authorization test, or HTTP transport test.
"""
import asyncio
import importlib.metadata
import json

from langchain_core.tools import StructuredTool
from mcp import Client
from mcp.server import MCPServer


async def probe():
    server = MCPServer("compatibility-fixture")

    @server.tool()
    def add(a: int, b: int) -> int:
        """Add two integers."""
        return a + b

    async with Client(server, read_timeout_seconds=5) as client:
        catalog = await client.list_tools()
        spec = catalog.tools[0]

        async def invoke(**arguments):
            result = await client.call_tool(spec.name, arguments)
            if result.is_error:
                raise RuntimeError("fixture tool failed")
            return json.dumps(result.structured_content)

        tool = StructuredTool.from_function(
            coroutine=invoke, name="fixture__add", description=spec.description, args_schema=spec.input_schema,
        )
        result = await tool.ainvoke({"a": 6, "b": 7})
        if json.loads(result) != {"result": 13}:
            raise RuntimeError("unexpected fixture result")
        print(json.dumps({
            "scope": "in-process-sdk-bridge", "passed": True,
            "versions": {name: importlib.metadata.version(name) for name in
                         ["mcp", "langchain", "langchain-core", "langgraph", "pydantic"]},
        }))


if __name__ == "__main__":
    asyncio.run(probe())
