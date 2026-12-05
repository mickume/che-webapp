# Build from the repository root:
#
#   docker build -f build/Dockerfile -t quay.io/che-incubator/che-webapp:next .

FROM docker.io/library/golang:1.24 AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ cmd/
COPY internal/ internal/
COPY web/ web/

# A static binary: it is copied into the user's dev container, whose base
# image (and libc) we know nothing about.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/che-webapp ./cmd/server/


# The image is used as an init container that copies the binary to a shared
# volume, so it needs a shell and cp - but nothing else.
FROM registry.access.redhat.com/ubi9/ubi-micro:latest

COPY --from=builder --chmod=755 /out/che-webapp /opt/che-webapp/che-webapp
COPY --chmod=755 build/scripts/entrypoint.sh /opt/che-webapp/entrypoint.sh
COPY --chmod=755 build/scripts/entrypoint-init.sh /entrypoint-init.sh

# Workspaces on OpenShift run with an arbitrary user ID anyway.
USER 1001

EXPOSE 3100

# Running the image directly starts the server (handy for trying it out).
# In a workspace the init container overrides this with /entrypoint-init.sh.
ENTRYPOINT ["/opt/che-webapp/entrypoint.sh"]
