# Kubernetes deployment example

This deploys the API only. It does not deploy Geth, Postgres, or Redis. Use a
managed/external Postgres and Redis service, and an external Sepolia JSON-RPC
provider. The application rejects an RPC endpoint whose chain ID is not the
configured Sepolia chain ID (`11155111`).

1. Build and push the application image, then update `image` in
   `deployment.yaml` to the pushed image reference.
2. Create the non-secret settings and secret:

   ```bash
   kubectl apply -f deploy/k8s/configmap.yaml
   cp deploy/k8s/secret.example.yaml deploy/k8s/secret.yaml
   # Edit secret.yaml with your provider URLs, test wallet key, DB and Redis URLs.
   kubectl apply -f deploy/k8s/secret.yaml
   ```

3. Apply the workload:

   ```bash
   kubectl apply -f deploy/k8s/deployment.yaml
   kubectl apply -f deploy/k8s/service.yaml
   kubectl rollout status deployment/blockchain-insight
   ```

4. Check readiness:

   ```bash
   kubectl get pods -l app=blockchain-insight
   kubectl port-forward service/blockchain-insight 5050:5050
   curl http://127.0.0.1:5050/readyz
   ```

`/healthz` is a liveness check and does not restart the pod during a temporary
provider outage. `/readyz` checks RPC and Postgres. Redis is intentionally not
a readiness dependency: the API can still serve reads and watch deposits while
`POST /send` fails closed with HTTP 503 if Redis is unavailable.

Do not commit `secret.yaml`. The example values are placeholders, not usable
credentials. Use a dedicated Sepolia test wallet; never put a mainnet private
key in this deployment.

## Kubernetes concepts used here

- **Deployment** keeps the requested Pod count and image version in the
  desired state. It also tracks revisions so a rollout can be inspected or
  rolled back.
- **Service** gives the Pod a stable in-cluster address (`blockchain-insight:5050`)
  even when Kubernetes replaces the Pod.
- **ConfigMap** contains non-secret settings such as the network name, chain ID,
  confirmation depth and port.
- **Secret** injects provider URLs, the test wallet key, and database/Redis
  connection strings. Kubernetes Secret values are not automatically encrypted
  in every cluster; enable encryption at rest and restrict RBAC access.
- **Readiness probe** (`/readyz`) removes the Pod from Service traffic while
  RPC or Postgres is unavailable. **Liveness probe** (`/healthz`) only checks
  that the HTTP process is alive, avoiding restart loops during provider outages.
- **Resource requests** are what the scheduler reserves; **limits** cap CPU and
  memory usage. Adjust them from observed usage rather than guessing.
- **Rollouts** normally use a rolling update and can be watched with
  `kubectl rollout status` or rolled back with `kubectl rollout undo`. This
  sample intentionally uses `Recreate` and one replica: this application also
  runs watcher/confirmation workers inside the API process, and its withdrawal
  worker does not yet have cross-replica leader election. Running old and new
  Pods at once could duplicate background work. Move to a rolling strategy and
  multiple replicas only after workers are separated or protected by a
  distributed lock/leader-election mechanism.
