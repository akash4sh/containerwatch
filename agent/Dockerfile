FROM golang:1.26.11-alpine AS build
WORKDIR /src
ARG CW_VERSION=dev
ARG CW_REVISION=unknown
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-X main.version=${CW_VERSION} -X main.revision=${CW_REVISION}" -o /out/containerwatch-agent ./cmd/containerwatch-agent

FROM alpine:3.24
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/containerwatch-agent /usr/local/bin/containerwatch-agent
RUN install -d -m 0700 -o 65532 -g 65532 /var/lib/containerwatch-agent
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/containerwatch-agent"]
CMD ["run"]
