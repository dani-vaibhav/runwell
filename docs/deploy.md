# Runwell deploy paths

Git, GitHub, image publishing, and Argo CD installation remain user-owned. This repository templates the deploy path.

## Local k3d with Kustomize

```bash
make cluster-up
make cluster-api
make cluster-verify
```

This path builds `runwell-api:dev` and `runwell-frontend:dev`, imports them into the `runwell` cluster, and applies `deploy/k8s/base`.

## Helm

```bash
make helm-lint
make helm-template
make cluster-helm
make cluster-verify
```

`make cluster-helm` builds the local images, annotates any existing Kustomize objects for Helm adoption, and runs `helm upgrade --install --force-conflicts` with `values-local.yaml`.

Local values keep `AI_PROVIDER=mock` and may create the development Secret. Production values expect an existing Secret and enable API and worker HTTPS egress for OpenAI.

## CI/CD

- `.github/workflows/ci.yaml` tests and builds without paid APIs
- `.github/workflows/cd.yaml` lints the chart, renders local and production manifests, and rebuilds images
- These workflows assume the Git repository root is the `runwell/` tree

The CD workflow does not push images or change Git remotes.

## Argo CD

1. Publish this repository to the Git remote you control.
2. Update `repoURL` in `deploy/argocd/project.yaml` and `deploy/argocd/application.yaml` if it differs from `https://github.com/dani-vaibhav/runwell.git`.
3. Install Argo CD in the target cluster.
4. Apply the project and application manifests.

Argo CD then syncs `deploy/helm/runwell` with `values-local.yaml`.
