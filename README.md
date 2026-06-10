# che-webapp

A minimal custom "editor definition" for Eclipse Che / Red Hat Dev Spaces that serves a simple web page with browser-based terminal access instead of a full IDE.

## What is this?

Eclipse Che lets you plug in different editors (VS Code, JetBrains, etc.) as DevWorkspaceTemplates. This project creates the simplest possible editor: a Go HTTP server that serves a Hello World page and provides a browser terminal via WebSocket + xterm.js.

It follows the same init-container + container-contribution pattern used by [che-code](https://github.com/che-incubator/che-code), but replaces the entire VS Code stack with a single ~10 MB static Go binary.

## How it works

1. An **init container** copies the Go binary to a shared volume
2. The **container-contribution** mechanism merges endpoints and volume mounts into the user's dev container
3. A **postStart** hook starts the Go server on port 3100 inside the dev container
4. The Che gateway detects the `type: main` endpoint and routes browser traffic to it

The user opens their workspace and sees the Hello World page. Clicking "Open Terminal" gives them a shell inside the dev container.

## Build

### Local development

```bash
# Run locally (opens on localhost:3100)
make run

# Or with custom host/port
CODE_HOST=0.0.0.0 WEBAPP_PORT=8080 go run ./cmd/server/
```

### Container image

```bash
make image          # Build: quay.io/che-incubator/che-webapp:next
make push           # Push to registry
```

Override the image name:
```bash
make image IMAGE=my-registry/che-webapp TAG=latest
```

## Deploy in Eclipse Che

### Option 1: Inline editor in a devfile

Add the editor definition inline in your project's `.che/che-editor.yaml`:

```yaml
inline:
  schemaVersion: 2.2.2
  metadata:
    name: che-webapp
  commands:
    - id: init-che-webapp
      apply:
        component: che-webapp-injector
    - id: start-che-webapp
      exec:
        component: che-webapp-runtime
        commandLine: nohup /chewebapp/entrypoint.sh > /chewebapp/entrypoint-logs.txt 2>&1 &
  events:
    preStart:
      - init-che-webapp
    postStart:
      - start-che-webapp
  components:
    - name: chewebapp
      volume: {}
    - name: che-webapp-injector
      container:
        image: quay.io/che-incubator/che-webapp:next
        command: ["/entrypoint-init.sh"]
        memoryLimit: 128Mi
        memoryRequest: 32Mi
        cpuLimit: 500m
        cpuRequest: 30m
        volumeMounts:
          - name: chewebapp
            path: /chewebapp
    - name: che-webapp-runtime
      attributes:
        controller.devfile.io/container-contribution: true
      container:
        image: quay.io/che-incubator/che-webapp:next
        memoryLimit: 256Mi
        memoryRequest: 64Mi
        cpuLimit: "1"
        cpuRequest: 100m
        volumeMounts:
          - name: chewebapp
            path: /chewebapp
        endpoints:
          - name: che-webapp
            targetPort: 3100
            exposure: public
            secure: false
            protocol: https
            attributes:
              type: main
              cookiesAuthEnabled: true
              urlRewriteSupported: true
              discoverable: false
        env:
          - name: WEBAPP_PORT
            value: "3100"
```

### Option 2: Register as a ConfigMap

```bash
kubectl create configmap che-webapp-editor \
  --from-file=che-webapp.yaml=editor-definition.yaml \
  -n eclipse-che

kubectl label configmap che-webapp-editor \
  app.kubernetes.io/part-of=che.eclipse.org \
  app.kubernetes.io/component=editor-definition \
  -n eclipse-che
```

Then reference it in a devfile with:
```yaml
# .che/che-editor.yaml
id: che-incubator/che-webapp/0.1.0
```

### Option 3: Set as default editor

In the CheCluster CR:
```yaml
apiVersion: org.eclipse.che/v2
kind: CheCluster
spec:
  devEnvironments:
    defaultEditor: https://raw.githubusercontent.com/che-incubator/che-webapp/main/editor-definition.yaml
```

## Architecture

```
Browser
  |
  |  HTTPS (via Che gateway, cookie auth)
  v
Go HTTP Server (port 3100, inside dev container)
  |
  +-- GET /              -> Hello World page (embedded HTML)
  +-- GET /healthz       -> 200 "ok"
  +-- GET /terminal/ws   -> WebSocket -> PTY -> $SHELL
```

The Go binary is statically compiled (`CGO_ENABLED=0`), so it runs on any Linux container regardless of libc version.

## Project structure

```
cmd/server/main.go           HTTP server with 3 routes
internal/terminal/pty.go     WebSocket <-> PTY bridge
web/                         Embedded HTML assets
build/Dockerfile             Multi-stage container build
build/scripts/               Init container + runtime entrypoints
editor-definition.yaml       DevWorkspaceTemplate for Che
```
