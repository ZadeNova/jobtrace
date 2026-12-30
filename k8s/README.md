# JobTrace on Kubernetes

A local cluster for learning and testing, with test data only. The Raspberry Pi still runs Docker
Compose. There is no observability stack here: no Tempo, Loki, Prometheus or Grafana.

k3s (a small Kubernetes) runs inside Docker, started by [k3d](https://k3d.io). Needed: Docker,
`kubectl` and k3d 5.9.0.

| File | What it creates |
|---|---|
| `cluster.yaml` | The cluster itself: one node, with `localhost:8090` forwarded to the app |
| `namespace.yaml` | The `jobtrace` namespace that everything else goes in |
| `config.yaml` | A ConfigMap of settings that are not secret |
| `postgres.yaml` | Postgres: a StatefulSet with its own volume, and its Service |
| `app.yaml` | The Go app: a Deployment of 2 Pods, and its Service |

The database password is a Secret created by command, so it is in no file. The volume asks for 1 GiB,
but k3s's local storage does not enforce the size.

## Start it

PowerShell, from the repo root:

```powershell
k3d cluster create --config k8s/cluster.yaml
docker build -t jobtrace:v1 .
k3d image import jobtrace:v1 -c jobtrace
kubectl apply -f k8s/namespace.yaml -f k8s/config.yaml
kubectl create secret generic jobtrace-db -n jobtrace --from-literal=POSTGRES_PASSWORD=$([guid]::NewGuid().ToString('N'))
kubectl apply -f k8s/postgres.yaml -f k8s/app.yaml
kubectl rollout status deployment/app -n jobtrace
```

The app is then at http://localhost:8090. On a fresh cluster its Pods restart a few times until Postgres is up, which is expected.

## Look around

```powershell
kubectl get pods -n jobtrace                      # what is running
kubectl describe pod <name> -n jobtrace           # settings and recent events of one Pod
kubectl logs <name> -n jobtrace                   # its output
kubectl logs <name> -n jobtrace --previous        # output of the run that crashed
kubectl top pods -n jobtrace                      # memory and CPU used
```

## Release and roll back

A release is a new image tag. Build and import it, change `image:` in `app.yaml`, then apply:

```powershell
docker build -t jobtrace:v2 .
k3d image import jobtrace:v2 -c jobtrace
kubectl apply -f k8s/app.yaml
kubectl rollout status deployment/app -n jobtrace
```

A new Pod must be ready before an old one is removed, so a release that never becomes ready leaves
the old Pods serving. To go back:

```powershell
kubectl rollout undo deployment/app -n jobtrace
```

`undo` changes the cluster, not the files: put `app.yaml` back too, or the next `apply` releases the
bad version again. It does not undo database migrations. It warns about `last-applied-configuration`,
which is harmless here.

Applying a changed `config.yaml` does not restart the Pods, which keep the old values until:

```powershell
kubectl rollout restart deployment/app -n jobtrace
```

## Break things

```powershell
# A bad release: the new Pod crashes and the old ones keep serving. Undo it with "rollout undo":
# applying app.yaml again does not remove a value added by "set env".
kubectl set env deployment/app POSTGRES_HOST=wrong-host -n jobtrace

# Delete an app Pod: the Deployment replaces it.
kubectl delete pod <name> -n jobtrace

# Delete the database Pod: it comes back with the same name and the same data.
kubectl delete pod postgres-0 -n jobtrace
```

## Stop or remove it

```powershell
k3d cluster stop jobtrace      # keeps the data; "k3d cluster start jobtrace" resumes
k3d cluster delete jobtrace    # removes the cluster and its data
```
