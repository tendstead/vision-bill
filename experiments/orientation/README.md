# Receipt orientation, deskew and unwarping experiment

[Tendstead Roadmap #31](https://github.com/tendstead/Roadmap/issues/31) explores correction before extraction.
This standalone Linux CPU benchmark runs a local child process over a private pipe.
Only setup downloads packages and weights. Use synthetic or explicitly approved
non-private JPEG/PNG inputs. Keep models, inputs and reports outside the checkout.

## Reproduce

From the repository root with Go, uv and Python 3.12 on Linux x86-64, use a fresh directory.

```sh
run=$(mktemp -d)
go run ./cmd/receipt-fixtures -seed 42 -out "$run/short"
go run ./cmd/receipt-fixtures -seed 42 -scenario long-grocery -out "$run/long"
cd experiments/orientation
uv venv --python 3.12 "$run/env"
uv pip sync --python "$run/env/bin/python" requirements.txt
. "$run/env/bin/activate"
python worker.py "$run/models"
python -m unittest -v
python samples.py "$run/short" "$run/long" "$run/input"
python bench.py --models "$run/models" --orientation --deskew --unwarping --out "$run/results" "$run/input/"*.png
sha256sum "$run/results/"0[1-4]-orientation.png
echo "$run/results/index.html"
```

Open the gallery locally and click any image for full resolution. The first four
orientation checksums should agree. Photos 1–4 show clockwise rotations of
0/90/180/270°, then 5–7 simulate skew, perspective and curved paper. Photo 8
is a long receipt. Photos 9–12 are overlapping views of that receipt in order.

Photos 13–17 add +2°, −2°, a long +2°, +92° and −12° counterclockwise.

The three switches generate every subset of enabled stages (eight modes
with all switches). Processing order is EXIF, PP-LCNet, deskew, then UVDoc.
The original `both` mode skips deskew. Compare `orientation-deskew` with
`all` to isolate the effect of UVDoc. Every variant starts from the same
input bytes, applies EXIF once and writes a lossless PNG. Original
files stay in place. The JSON report groups by 1-based input position and
includes source SHA-256, counterclockwise correction in degrees, elapsed
milliseconds including IPC and encoding, and worker RSS in KiB. Peak RSS is
cumulative. The first request includes startup.

One request runs at a time. The worker has 30 seconds to start and 15 seconds
per response (override with --timeout 1 through 60). On timeout the client
kills the worker and starts a fresh one for the next request. Missing models,
decode failures, invalid dimensions, worker errors and timeouts produce a
byte-for-byte .original fallback with an explicit status and a failing batch
exit code. Exclude these from quality comparisons. Inputs above 20 MiB abort
the batch before transfer. Decoding is limited to 12.5 MP and 16,000 pixels
per side. Use a fresh output directory for each run.

## Observations

On an i7-12700KF with two ONNX intra-op threads, all 48 outputs succeeded
and matched a repeat run byte for byte. Idle worker RSS was 198 MiB and
peak was 501 MiB. The cold baseline took 281 ms. Warm timings in ms follow.

| Mode | Median | Maximum |
| --- | ---: | ---: |
| EXIF baseline | 30 | 119 |
| PP-LCNet | 36 | 124 |
| UVDoc | 208 | 569 |
| Both | 214 | 524 |

PP-LCNet recovered identical upright pixels for all four quarter turns.
UVDoc visibly reduced skew and curvature, but tightened margins on straight
paper. On photo 8 it warped the VAT rows, clipped footer text and lost the
barcode and square code. Inspect the bottom of the full-size images.
These synthetic cases share a layout. Real camera performance and resource
use require separate maintainer review before any production decision.

The [#12 extraction baseline](https://github.com/tendstead/Roadmap/issues/12)
was unavailable in this isolated run. Extraction accuracy remains unmeasured.
For a later paired evaluation, group photos 9–12 as one ordered submission,
hold model, prompt and provider options fixed, and compare each mode against
the same generator expected JSON using the existing detailed receipt scorer.
Review name/price associations, missing rows and invented items alongside
the scores. Exclude any submission with a fallback in any compared mode.

## Models

PaddlePaddle lists both ONNX exports under Apache-2.0.
The setup command pins revisions and verifies SHA-256 before saving and loading.

- [PP-LCNet document orientation](https://huggingface.co/PaddlePaddle/PP-LCNet_x1_0_doc_ori_onnx/tree/7330ab7039123e46af2dc03154b9969aa412c61d) uses a normalized RGB center crop. Sparse or unusual center regions can mislead it.
- [UVDoc](https://huggingface.co/PaddlePaddle/UVDoc_onnx/tree/3bcf535371727d11e783101f79a504c68848aae3) receives full-resolution BGR values scaled to [0,1]. Its output dimensions can conceal lost content.

## Fine deskew

Use `--deskew` alone to run without model weights. The worker samples dark
pixels relative to the local background on a thumbnail. It searches for the
angle that concentrates those pixels into horizontal rows in each half.
Weak evidence, disagreement above 0.6°, angles outside 0.4–15° and rotations
that would exceed the image limits leave the photo unchanged. A correction
expands the canvas with white margins. On long receipts this can increase
memory use and reduce text resolution if a later step downsizes the image.
The report separates quarter turns (`ccw`) from fine rotation (`deskew_ccw`).
Zero fine rotation can also mean the worker abstained.

Two runs in a two-core CPU container with 1.5 GiB RAM produced identical
PNG files across all 136 comparisons. Photos 5 and 13–17 received the
expected fine corrections in the full pipeline. Photo 16 received a 270°
counterclockwise turn followed by −2°. The other photos received no fine
rotation. Warm medians on photos 1–12 were 54–56 ms for baseline, 74–75 ms
for deskew, 85 ms for orientation plus deskew and 353–354 ms for all three.
Photo 15 took about 2 seconds with all stages. Peak worker RSS across the
eight modes reached 732 MiB. These measurements cover image processing only.
