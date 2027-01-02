# Receipt photo preprocessing

The private Go worker in `cmd/photo-worker` accepts JPEG and PNG photos.
It runs one request at a time. Select stages in the following order.

- `r` uses PP-LCNet to identify quarter turns.
- `d` estimates fine skew from text rows in both halves of the image.
- `u` runs UVDoc to flatten curved paper. Check the edges of long receipts.

POST the photo body to a path such as `/rd` or `/rdu`. A 204 response
keeps the original. A 200 response contains a corrected PNG.

Only the worker requires CGO and the ONNX Runtime shared library.
The root Dockerfile pins the runtime and both models. Keep the Go binding
compatible with the runtime C API. Check both architecture-specific hashes
and run the bundled worker browser test when changing these pins.
The image includes ONNX Runtime notices and the Apache 2.0 license for
[PP-LCNet](https://huggingface.co/PaddlePaddle/PP-LCNet_x1_0_doc_ori_onnx)
and [UVDoc](https://huggingface.co/PaddlePaddle/UVDoc_onnx).

The Linux server opens a Unix socket in a private temporary directory and
passes the listener as fd 3. It starts the worker with a minimal environment
and drops to UID/GID 65534 when running as root. The worker checks nice 19
and oom_score_adj 1000 before loading models. GOMEMLIMIT is 360 MiB and
excludes native ONNX allocations. The supervisor samples process RSS and host
and container headroom every half second. It stops above 1.5 GiB RSS or below
256 MiB free. Three consecutive ordinary crashes suspend processing. An admin
can reapply the mode to retry. These are best-effort protections in a shared
container. The main server can run without the worker executable.

A SIGKILL together with a new Linux cgroup `oom_kill` count suspends the
worker on the first exit. The supervisor reads `memory.events.local` or
`memory.events` in a private cgroup v2 namespace, with a fallback to
`memory.oom_control` where available on v1. The counter covers the cgroup,
so attribution is probable. Without a readable counter, ordinary crash
handling applies. The warning log contains no receipt or account data.

Run `go test -race ./internal/photoworker` to exercise real child exits
with simulated counters. To diagnose a suspected kill, compare
`docker events --since 1h --filter event=oom --filter container=NAME`
with `journalctl -k --since "1 hour ago" --grep "Killed process.*photo-worker"`
on a systemd host. The kernel journal identifies the victim. Docker's event
alone cannot tell which process died.

Run `go test ./internal/preprocessing` for model-free tests. For migration
checks, set VB_PHOTO_REFERENCE to the directory containing the legacy
benchmark's input/, models/ and ref/ (including report.json), and
VB_ONNX_LIBRARY to the shared library path. TestReference compares angles
and decoded pixels across 17 synthetic samples and eight modes.
