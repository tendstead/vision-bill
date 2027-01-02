FROM golang:1.26-bookworm AS photos
WORKDIR /src
ARG TARGETARCH
RUN set -eu; case "$TARGETARCH" in \
 amd64) arch=x64; hash=1fa4dcaef22f6f7d5cd81b28c2800414350c10116f5fdd46a2160082551c5f9b ;; \
 arm64) arch=aarch64; hash=7c63c73560ed76b1fac6cff8204ffe34fe180e70d6582b5332ec094810241e5c ;; \
 *) exit 1 ;; esac; \
 curl --retry 3 -fsSL "https://github.com/microsoft/onnxruntime/releases/download/v1.23.2/onnxruntime-linux-$arch-1.23.2.tgz" -o ort.tgz; \
 echo "$hash  ort.tgz" | sha256sum -c -; \
 mkdir /ort; tar xzf ort.tgz -C /ort --strip-components=1
RUN mkdir /models && cd /models && \
 curl --retry 3 -fsSL https://huggingface.co/PaddlePaddle/PP-LCNet_x1_0_doc_ori_onnx/resolve/7330ab7039123e46af2dc03154b9969aa412c61d/inference.onnx -o PP-LCNet_x1_0_doc_ori_onnx.onnx && \
 curl --retry 3 -fsSL https://huggingface.co/PaddlePaddle/UVDoc_onnx/resolve/3bcf535371727d11e783101f79a504c68848aae3/inference.onnx -o UVDoc_onnx.onnx
RUN cd /models && printf "%s  %s\n" \
 af9a0a4f317ff0709ce752067807f819cb15d883f8ecad89f28df1c6ee2d9c92 PP-LCNet_x1_0_doc_ori_onnx.onnx \
 54cab30dc2cf347b4f3d6971c833b1c3d84f5ef17280f1f6d15796bff20e63d6 UVDoc_onnx.onnx | sha256sum -c -
COPY go.mod go.sum ./
COPY internal/preprocessing ./internal/preprocessing
COPY cmd/photo-worker ./cmd/photo-worker
RUN CGO_ENABLED=1 go build -trimpath -o /worker ./cmd/photo-worker

# ── Stage 1: build the SvelteKit SPA ──────────────────────────────────────
# The built frontend is a git-ignored artifact, so a bare `git clone` has no
# static files. It is compiled here so the image is self-contained.
FROM node:26-slim AS web
WORKDIR /build/web

# Locked dependencies first so this layer is cached until the lockfile changes.
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN npm ci --no-audit --no-fund

COPY web/ ./
RUN npm run build

# ── Stage 2: Go server (static binary, SPA embedded) ──────────────────────
FROM golang:1.27 AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=web /build/web/out/. cmd/server/static/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /vision-bill ./cmd/server \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /vbctl ./cmd/vbctl

# ── Stage 3: runtime ──────────────────────────────────────────────────────
# The static server launches the optional CGO worker as a separate process.
# used for thumbnails and HEIC/HEIF decoding. The build fails when it is
# missing or lacks HEIF support, so every image supports HEIC/HEIF uploads.
FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates tzdata libvips-tools libheif1 \
 && rm -rf /var/lib/apt/lists/* \
 && vips --version \
 && vips -l | grep -q heifload \
 && vips -l | grep -q webpsave

COPY --from=photos /ort/lib/libonnxruntime.so.1.23.2 /opt/libonnxruntime.so
COPY --from=photos /ort/LICENSE /ort/ThirdPartyNotices.txt /usr/share/doc/onnxruntime/
COPY --from=photos /models /models
COPY --from=photos /worker /app/photo-worker
RUN test -x /usr/bin/nice && test -f /usr/share/common-licenses/Apache-2.0 && \
    echo 'PaddlePaddle PP-LCNet_x1_0_doc_ori_onnx and UVDoc_onnx (Apache-2.0, see /usr/share/common-licenses/Apache-2.0)' > /models/NOTICE

WORKDIR /app
COPY --from=server /vision-bill /app/vision-bill
COPY --from=server /vbctl /app/vbctl

EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=4s --start-period=20s --retries=3 CMD ["/app/vision-bill", "-healthcheck"]
ENTRYPOINT ["/app/vision-bill"]
