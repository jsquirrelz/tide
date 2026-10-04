# Native Stage artifact fixture

Captured from the first native Task accepted through the real CLI, manager,
Jobs and deterministic inference in the isolated `tide-stage-check-20261001`
Kind cluster. Runtime provenance is retained in
[stage-executor-native-acceptance.json](../../../../../docs/design/tide-reimagined/evidence/stage-executor-native-acceptance.json).

`scopes.json` retains only the Project, Stage and Task identity/spec/status
needed to authenticate their original Git evidence. Kubernetes managed fields,
annotations, Secrets and signed Job transport inputs are excluded. `repo.tar.gz`
is the original bare Git store, including immutable inputs, outputs, charges,
integration and acceptance. The archive has regular files/directories only.
Seven captured signed transports were scanned privately against these files
and every uncompressed archive member; none was present.

Project UID: `65921267-6696-49b1-b479-36a89700f0f7`  
Task UID: `b970591a-81d3-42ca-bd3d-834a59fd4e86`  
Accepted result: `result.txt`, 14 bytes, exactly `fixture result`  
Result SHA-256: `bc4e5d54eb57cccf71e6b1e926ea7fe979ee04cdc883ba550ac827f576e89787`

Fixture SHA-256:

- `scopes.json`: `f3a83b30463250e79eb602101b10f834649ce580753fc1e387a63c357d9cccf6`
- `repo.tar.gz`: `f4ac0b9a2771790c1672a3f3552bd1ca17610a11e882d8cb74e2f7da079b0479`
