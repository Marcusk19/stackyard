FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /stackyard .

# Brings the docker command and the compose plugin.
FROM docker:29-cli
COPY --from=build /stackyard /usr/local/bin/stackyard
EXPOSE 8420
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD wget -qO- http://127.0.0.1:8420/healthz || exit 1
ENTRYPOINT ["stackyard", "-listen", "0.0.0.0:8420", "-data", "/data/stacks.json"]
