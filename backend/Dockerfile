FROM golang:1.26.11-alpine AS build
WORKDIR /src
ARG CW_VERSION=dev
ARG CW_REVISION=unknown
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-X main.version=${CW_VERSION} -X main.revision=${CW_REVISION}" -o /out/containerwatch ./cmd/server

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/containerwatch /containerwatch
USER 65532:65532
ENTRYPOINT ["/containerwatch"]
CMD ["serve"]
