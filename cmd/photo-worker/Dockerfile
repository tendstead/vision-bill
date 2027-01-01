FROM golang:1.26-bookworm AS build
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

FROM debian:bookworm-slim
COPY --from=build /ort/lib/libonnxruntime.so.1.23.2 /opt/libonnxruntime.so
COPY --from=build /ort/LICENSE /ort/ThirdPartyNotices.txt /opt/
COPY --from=build /models /models
COPY --from=build /worker /worker
USER 65534
ENTRYPOINT ["/worker"]
