# vision-bill — Your Private Invoice Tracker

### 🛡️ Privacy First
**vision-bill** is a local-first tool designed to process receipts without ever uploading your data to the cloud. Receipts contain highly sensitive personal and financial information (PII); this project ensures that everything—from image processing to LLM reasoning—stays on your machine by default.

### 🚀 Core Features
- **Multi-modal Local LLMs:** Uses Ollama by default to run vision-capable models (like Llama-3-Vision, Moondream, or Gemma) directly on your hardware; an OpenAI-compatible endpoint is optional.
- **Local Extraction:** The vision model reads receipt photos and extracts structured data in one step.
- **Privacy-Preserving Architecture:** A single Go binary serves the API and the bundled SvelteKit SPA as a local backend for personal use.
- **Multi-user & Admin:** Argon2-hashed passwords, stateless session cookies, per-user data ownership, an admin Settings page, and a registration toggle.
- **Model Benchmarking:** Admins can queue benchmark runs that re-examine your verified receipts with any vision model and compare the results field by field.
- **Insights:** Product search with price history and spending statistics (per currency, merchant, category, payment method, weekday, and week).
- **Non-sequential identifiers:** Users, receipts, images, line items, taxes, tags, and benchmark runs use UUIDs throughout the database and API.

### 🛠️ Quickstart (Docker)
Versioned container publishing is available through the manual Release workflow;
see [release setup, image references, and recovery](RELEASES.md).
Switching from the Python image, migrations and rollbacks are described in [UPGRADING.md](UPGRADING.md).

The fastest way to get started is using Docker Compose:
```bash
cp .env.example .env   # then set AUTH__SECRET_KEY (required) and your model/DB values
docker compose up -d
```
*Note: You must have [Ollama](https://ollama.com/) installed and running on your host machine with vision-capable models downloaded.*

Sign in at `http://localhost:8080`. By default, self-service registration is open; alternatively set `AUTH__BOOTSTRAP_USERNAME` / `AUTH__BOOTSTRAP_PASSWORD` in `.env` to have the first admin created on an empty database.

### Photo processing

The Vision Bill image includes the [CPU photo worker](internal/preprocessing/README.md),
both models and ONNX Runtime. No extra service, open port or runtime download is needed.
In **Settings → Photo worker**, an administrator can choose **On demand** (start on
first use and stop after ten idle minutes), **Start** (keep running) or **Stop**
(disable correction by the worker). The default is **On demand**. An explicit
choice applies to everyone and survives restarts. On demand waits for at least
1,792 MiB of free memory before the first correction and checks again automatically.
If memory limits cannot be read, it waits until they can be verified. Settings
shows available memory and CPU capacity. Fewer than two cores may slow processing.
Set `IMAGES__PHOTO_WORKER` to `disabled`, `on_demand` or `always` to lock the mode.

With the worker enabled, previews stay inside Vision Bill.
When you select a JPEG or PNG, the browser sends it for automatic rotation and
straightening before upload. Open **Edit photo → Photo processing settings** to
change the defaults on this device. Unwarping is off by default because it can
clip the edges of long receipts. Review the result or restore the original before
uploading. Only the chosen version is saved. Other formats, oversized images
and worker failures leave the original available for upload.

With the worker off, optional model-based rotation and crop suggestions use the
configured inference endpoint. Manual editing is always available.

Allow at least 1.5 GiB for the worker plus 256 MiB free beyond existing use.
The worker shares the app's memory limit. Linux priority and sampled memory checks
reduce risk but cannot guarantee that the server survives an out-of-memory event.
Size the container for peak use during login, processing and uploads. Idle usage
alone can substantially underestimate what the server needs.

When Linux likely killed the worker for lack of memory, both operating modes
pause immediately. Users can edit and upload the originals. Administrators
see a warning in **Settings → Photo worker** and can free memory and select
**Retry**. Restarting Vision Bill also clears the pause and loads the saved mode.

For external monitoring, watch Docker's `oom` events and the host kernel journal.
Vision Bill emits a warning with `event=photo_worker_oom` when it detects the
kill. A worker can die while the container stays healthy, so restart alerts
alone can miss this. Vision Bill sends no external notifications.

### ⚙️ Configuration
The application persists its resolved settings in `/app/config/config.yaml`,
which Docker stores on the host at `./server_data/config`. The file is created
on first startup from environment defaults. Environment variables always take
precedence and are marked as environment-controlled in the admin Settings page.
The page can change the default model, provider connection settings, and
registration policy without exposing database credentials or secrets. Model,
temperature, context size, and registration changes apply immediately; changing the
provider or host requires a server restart.

### 🧠 Recommended model settings
Any vision model that Ollama or an OpenAI-compatible server offers can be used.
A long receipt in several photos goes to the model in one request, so a few
settings decide whether it is read completely:

| Setting | Ollama | llama.cpp and other OpenAI-compatible servers |
|---|---|---|
| Context size | Vision Bill requests 16384 tokens (`LLM__CONTEXT_SIZE` or the Settings page). Ollama's own default can be 4096, which is too small. | Set it on the server, for example `--ctx-size 16384`. |
| Thinking | Vision Bill turns it off. | Turn it off on the server, for example `--reasoning off`. It costs time and can use up the context. |
| Image detail | Ollama chooses it. In our test it rose with the context size. | llama.cpp limits Gemma 4 to `--ubatch-size` tokens per photo. Use `--ubatch-size 1120`, the model's maximum. Small print is lost at 256. |
| Vision support | Choose a model with the `vision` capability. | llama.cpp also needs the model's `--mmproj` file. |
| Temperature | `0` | `0` |

How much context a receipt needs depends on its photos and rows. As a guide:

| Photos of one receipt | Suggested context size |
|---|---|
| 1-2 | 8192 |
| 3-5 | 16384 |
| 6-10 | 32768 |

This was measured with Gemma 4 12B for up to four photos and is estimated above
that; other models can need more. Vision Bill warns on the Settings and upload
pages when the context size is probably too small, if the model server reveals
it. The warnings never block an upload.

If at least two of the last five reviewed receipts needed many corrections,
admins see a hint on the dashboard with a link to tips. For this, Vision Bill
stores only how many rows were read and how many values were corrected. The
hint starts again when it is dismissed or the model settings change.

Tested with Gemma 4 12B, which read a receipt of 65 rows in four photos on a
16 GB graphics card. Gemma 4 E4B missed rows on the same receipt. Use a
[benchmark](#-model-testing--benchmarking) to compare models on your own receipts.

### 📊 Model Testing & Benchmarking
Since different LLMs perform differently at image extraction, the project includes a benchmark system:
- **Benchmark Runs:** Admins queue runs via the API (`POST /api/v1/benchmarks`) or `make script-create-benchmark` (the `vbctl` tool). Each run re-extracts your **verified** receipts with the selected vision models — verified receipts serve as the ground truth.
- **Scoring:** Extracted data is compared against the verified values field by field; runs report per-model summaries (score, confidence, attempts, latency) and are durable across restarts.
- **Checked fields:** Each run chooses which fields count, from whole groups down to a single field, and can count credit and debit card as the same. Reruns keep the choice; your saved receipts stay as they are.
- **Results by field:** The results page lists every value from the run next to your saved one and marks it correct or wrong. Try other fields there and the scores follow at once, without running the model again.
- **Customization:** Swap the provider, model, or temperature from the admin Settings page (or via `LLM__*` environment variables); `make script-context-budget` measures prompt token usage of a model.

For hands-on extraction tests with a real vision model, use the [synthetic receipt generator](testdata/receipts/README.md).

### 📦 Tech Stack
- **Backend:** Go (`net/http`, pgx), PostgreSQL with embedded SQL migrations
- **Frontend:** SvelteKit SPA (TypeScript, Tailwind CSS)
- **Inference:** Ollama (local LLM execution; optional OpenAI-compatible endpoint)
- **Authentication:** Argon2id password hashing, stateless session cookies
- **Deployment:** Docker (static binary; the image adds `vips` for thumbnails and HEIC/HEIF)
- **Testing:** Go tests with a real PostgreSQL, black-box API e2e (Go), Vitest + Playwright (frontend)

### 📄 License
vision-bill is source-available under the [Elastic License 2.0](LICENSE) (`Elastic-2.0`); see [NOTICE](NOTICE). Self-hosting, internal use and modification are permitted subject to its terms; offering substantial vision-bill functionality to others as a hosted or managed service requires separate permission. This is not an OSI-approved open-source license. Releases up to v0.1.2 were published under AGPL-3.0. Third-party dependencies retain their own licenses.
