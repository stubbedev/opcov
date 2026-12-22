# syntax=docker/dockerfile:1.10
ARG GO_VERSION
ARG VERIFY_IMAGE=debian:bookworm-slim
FROM golang:${GO_VERSION}-alpine AS build
RUN apk add --no-cache bash coreutils file just
ENV JUST_UNSTABLE=1
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY Cargo.toml justfile ./
COPY cmd cmd
COPY internal internal
RUN just go-build /src/opcov \
    && file opcov | grep -q 'statically linked' \
    && case "$(uname -m)" in x86_64) arch=x86_64 ;; aarch64) arch=arm64 ;; *) echo "unsupported machine $(uname -m)" >&2; exit 1 ;; esac \
    && just dist-cli /src/opcov "$(just version)" "${arch}-linux-musl" /out

FROM ${VERIFY_IMAGE} AS verify
COPY --from=build /out /out
RUN cd /out && sha256sum --check --strict ./*.sha256 \
    && for asset in ./*.sha256; do "./${asset%.sha256}" --version; done

FROM scratch
COPY --from=verify /out /
