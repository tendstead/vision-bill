# Multi-photo receipts

Upload one photo for immediate extraction, or select/capture up to 10 ordered
photos (20 MB each) of the same receipt. Include the header and total, with a few
overlapping rows between adjacent photos. Photos can be reordered before upload.

`POST /api/v1/images` accepts repeated multipart `receipt` fields. One photo
retains synchronous processing when a model is reachable. Multiple photos return
202 with `image_id` (the submission UUID) and a `Location` header; the existing
analysis scheduler is signalled immediately. Unreachable providers leave uploads
pending for periodic recovery. The chosen model and review preference are stored.

The frontend waits at `/upload?job=<UUID>` and polls the authenticated image
resource. That URL survives reloads and browser closure. Pending/active/error
submissions are linked from Queue, and completed receipts appear in Receipts.
The receipt review screen includes every source photo. Verification and deletion
handle the additional image files as well as the original.

## Extraction and duplicate verification

Both providers send all ordered photos in one call. For multiple photos, the
prompt asks for each printed row once, in receipt order, with its zero-based
`source_image`. If the model still lists an overlapping row twice, it can name
the `duplicate_candidates` pair of `first_index`/`second_index` in `line_items`.
Asking for every overlapping row twice made long receipts overflow the context
window or repeat rows without end.

`llm.Reconcile` (`internal/llm`) removes a proposed overlap only when it is an
ordered suffix/prefix of adjacent photos and every pair has the same
description, quantity and total_price, with case and whitespace normalization
for names. A wrong hint is ignored and the rows are kept. Visual identification
of overlap still depends on the model; verification cannot recover omitted rows.

Receipts can print the same product many times (20 drinks, each with its
deposit). The model can miscount such runs. The receipt editor shows the
difference between the rows and the printed total, and can combine identical
rows into one with the summed quantity. Combining only changes the open form;
nothing is merged automatically.

A deposit is part of its item: `line_items.deposit` holds the amount paid with
the row, on top of `total_price`. A single deposit row is attached to the item
printed directly above it. Several deposit rows in a sequence and returned
deposits stay separate; the editor can attach a charged one to the item above.
The editor shows the deposit per unit and a total that includes it.
Statistics count both forms as deposits.

When the rows add up to the total, `subtotal` is set to the total without tax
and `discount_total` to 0, because every discount is then already a row.

OpenAI-compatible servers receive the reply schema as `response_format`
(`json_schema`), which also limits tags to two per item. Ollama gets the schema
in the prompt only.

## Test mode

An administrator can turn on test mode on the settings page (`llm.test_mode`,
off by default). Every new analysis then stores its steps in the table
`processing_steps`, and the receipt page lists them:

| Step | Content |
| --- | --- |
| `request` | model, temperature, prompt, type and size of the photos (not the photos) |
| `reply` | the unchanged model output and the request telemetry |
| `rejected` | why a reply was not accepted; a new request follows |
| `parsed` | the reply as a receipt |
| `reconciled` | after removing overlap rows (several photos only) |
| `settled` | after deriving subtotal and discount and attaching deposits |
| `stored` | the receipt as first stored, with categories from the history |
| `saved` | the receipt after each edit by the user |
| `failed` | the error that ended the analysis |

`GET /api/v1/images/{image_id}/steps` returns them to everyone who can see the
receipt. The record contains receipt data and is deleted with the receipt.
Turning test mode off stops recording and keeps existing records. A failed
write is logged and never fails an analysis.

## Rotating and cropping photos

Photos can be rotated and cropped by hand before the upload. The option "Rotate
and crop photos automatically" on the settings page, off by default and stored
in the browser, asks the configured model for a rotation and crop of every new
photo. The browser sends a reduced preview to
`POST /api/v1/images/suggest-edit`, applies the answer to the original and shows
the result before the upload. Contradicting answers give no suggestion, and the
crop is widened while there is still paper at its edges. White paper on a
white background has no visible edge, so such a photo is not cropped and the
upload page says so. The analysis itself
never changes the orientation of a photo.

The persisted Receipt schema remains unchanged. The model can instead return
`{"error":{"code":"unreadable","message":"Photo 2 is too blurry"}}`.
This ends extraction without JSON-repair retries or automatic reprocessing.

## Timeouts

`LLM__ANALYSIS_TIMEOUT_SECONDS` (or YAML `llm.analysis_timeout_seconds`) defaults
to 600 seconds and accepts values greater than 0 up to 600. This deadline covers
the entire extraction including JSON-repair attempts, and stays below the
existing 15-minute processing lease. Discovery is bounded to five seconds.
The deadline starts when an inference slot is acquired, so waiting behind other
analyses never counts as a timeout. Transport timeouts and deadline expiry mark
the submission `timed_out`. Single-photo uploads return HTTP 504 for timeouts or
422 for unreadable input, including `image_id`, `status`, and `detail`;
asynchronous jobs expose these outcomes through GET.

`unreadable` is final and is not retried automatically; uploading again is an
explicit retry. `timed_out` is **not** final: the submission stays in the queue
and the background worker retries it after a delay that doubles with every
timeout (10 minutes, 20, 40, ... capped at 6 hours, `images.retry_after`).
A photo the model can never process in time therefore costs little instead of
blocking an inference slot for the full deadline every cycle; delete it from the
queue to stop the retries. Photos whose longer edge exceeds 3072 px are shrunk
before they are sent to the model (when vips is installed), which removes the
most common cause of timeouts. Context overflows cannot be detected: Ollama
truncates silently instead of failing, so the model returns a bad answer rather
than a timeout. Cancelling the client request cannot guarantee that an
inference server stops its own computation.

Apply migration 0009 before running the updated app (Docker applies it on startup).
Its parent is the existing working-tree migration 0008; neither earlier migration
is modified by this feature.
