# Receipt photo preprocessing

The private Go worker in `cmd/photo-worker` accepts JPEG and PNG photos.
It runs one request at a time. Select stages in the following order.

- `r` uses PP-LCNet to identify quarter turns.
- `d` estimates fine skew from text rows in both halves of the image.
- `u` runs UVDoc to flatten curved paper. Check the edges of long receipts.

POST the photo body to a path such as `/rd` or `/rdu`. A 204 response
keeps the original. A 200 response contains a corrected PNG.

Only the worker requires CGO and the ONNX Runtime shared library.
The worker Dockerfile pins the runtime and both models. Keep the Go
binding compatible with the runtime C API when updating dependencies.

Run `go test ./internal/preprocessing` for model-free tests. For migration
checks, set VB_PHOTO_REFERENCE to the directory containing the legacy
benchmark's input/, models/ and ref/ (including report.json), and
VB_ONNX_LIBRARY to the shared library path. TestReference compares angles
and decoded pixels across 17 synthetic samples and eight modes.
