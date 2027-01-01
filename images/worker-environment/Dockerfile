# Build from the TIDE source root. Both inputs must be reviewed immutable pins.
# Only the tool payload crosses into the trusted runtime.
ARG TIDE_WORKER
ARG TOOL_IMAGE
FROM ${TOOL_IMAGE} AS tools
FROM ${TIDE_WORKER}
COPY --from=tools --chown=0:0 /opt/tide/environment/ /opt/tide/environment/
COPY --chown=0:0 cmd/tide-langgraph-verifier/verifier/sandbox.py /app/verifier/sandbox.py
