FROM golang:1.27-trixie AS build
WORKDIR /src
ENV CGO_ENABLED=1 GOFLAGS=-tags=purego
COPY go.mod go.sum ./
RUN go mod download
COPY tools/prepare/ ./tools/prepare/
COPY internal/native/assets/README.md ./internal/native/assets/
RUN go run ./tools/prepare
COPY cmd/ ./cmd/
COPY internal/ ./internal/
ARG ADMIN=builtin
ARG VERSION=dev
ARG COMMIT=unknown
RUN if [ "$ADMIN" = official ]; then export GOFLAGS=-tags=purego,oce_admin; fi; go build -trimpath -ldflags="-s -w -X main.version=$VERSION -X main.commit=$COMMIT" -o /oce-go ./cmd/oce-go

FROM debian:trixie-slim
LABEL org.opencontainers.image.source="https://github.com/lizhian/oce-go" \
      org.opencontainers.image.licenses="Apache-2.0"
RUN apt-get update && apt-get install --no-install-recommends -y ca-certificates libstdc++6 libgomp1 \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /home/oce/.oce-go && chown -R 10001:10001 /home/oce
COPY --from=build /oce-go /usr/local/bin/oce-go
COPY LICENSE NOTICE /usr/share/doc/oce-go/
COPY third_party/ /usr/share/doc/oce-go/third_party/
USER 10001:10001
ENV HOME=/home/oce HOST=0.0.0.0
VOLUME ["/home/oce/.oce-go"]
EXPOSE 8986
ENTRYPOINT ["oce-go"]
CMD ["serve"]
