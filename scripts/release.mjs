import { readFileSync, mkdtempSync, rmSync, appendFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { execFileSync, spawn } from "node:child_process";
import { setTimeout as sleep } from "node:timers/promises";
import { pathToFileURL } from "node:url";

const semver = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/;
const marker = "Tendstead release allocation\n";
const digestPattern = /^sha256:[a-f0-9]{64}$/;
const transientStatuses = new Set([408, 429, 500, 502, 503, 504]);
const networkCodes = new Set([
  "ECONNRESET",
  "ECONNREFUSED",
  "EPIPE",
  "ETIMEDOUT",
  "EAI_AGAIN",
  "UND_ERR_SOCKET",
  "UND_ERR_CONNECT_TIMEOUT",
  "UND_ERR_HEADERS_TIMEOUT",
  "UND_ERR_BODY_TIMEOUT",
  "TimeoutError",
]);

function transportCode(error) {
  if (networkCodes.has(error?.code)) return error.code;
  if (networkCodes.has(error?.name)) return error.name;
  if (error?.cause) return transportCode(error.cause);
  if (error instanceof AggregateError)
    return error.errors.map(transportCode).find(Boolean);
}

function isTransient(error) {
  return transientStatuses.has(error?.status) || Boolean(transportCode(error));
}

function retryAfter(value) {
  if (!value) return 0;
  if (/^\d+$/.test(value)) return Number(value) * 1000;
  return Math.max(0, Date.parse(value) - Date.now()) || 0;
}

async function retry(
  operation,
  {
    sleep: pause = sleep,
    random = Math.random,
    shouldRetry = isTransient,
    onRetry,
  } = {},
  reconcile,
) {
  let waited = 0;
  for (let attempt = 0; ; attempt++) {
    try {
      return await operation();
    } catch (error) {
      const transient = shouldRetry(error);
      if (
        !transient &&
        !(reconcile && ([409, 422].includes(error.status) || error.ambiguous))
      )
        throw error;
      const wait = Math.max(
        2000 * 2 ** attempt * (0.8 + random() * 0.4),
        error.retryAfter || 0,
      );
      const again = transient && attempt < 4 && waited + wait <= 45_000;
      if (again) {
        onRetry?.(error.message, wait);
        await pause(wait);
        waited += wait;
      }
      if (reconcile) {
        const remote = await reconcile();
        if (remote !== undefined) return remote;
      }
      if (!again) throw error;
    }
  }
}

async function requestJson(fetcher, url, options, stage, allowMissing = false) {
  let response;
  let data = null;
  try {
    response = await fetcher(url, {
      ...options,
      signal: AbortSignal.timeout(15_000),
    });
    if (response.ok && response.status !== 204) data = await response.json();
    else await response.body?.cancel().catch(() => {});
  } catch (cause) {
    // Fetch and JSON parse errors can contain credentials or response text.
    const code = transportCode(cause);
    throw Object.assign(
      Error(`${stage} failed (${code || "invalid or unavailable response"})`),
      {
        code,
        ambiguous: response?.ok && options.method === "POST",
      },
    );
  }
  if (allowMissing && response.status === 404) return null;
  if (!response.ok) {
    throw Object.assign(Error(`${stage} failed (${response.status})`), {
      status: response.status,
      retryAfter: retryAfter(response.headers.get("retry-after")),
    });
  }
  return { data, headers: response.headers };
}

export function runBuild(program, args, options) {
  return new Promise((resolve, reject) => {
    const child = spawn(program, args, options);
    child.once("error", (error) => {
      const code = ["ENOENT", "EACCES", "EPERM"].includes(error.code)
        ? ` (${error.code})`
        : "";
      reject(Error(`Could not start Docker build${code}`));
    });
    child.once("close", (code, signal) => {
      if (code === 0) resolve();
      else
        reject(
          Error(`Docker build failed with ${signal || `exit code ${code}`}`),
        );
    });
  });
}

function parts(version) {
  if (!semver.test(version)) throw Error("Invalid semantic version");
  const values = version.split(".").map(Number);
  if (values.some((n) => !Number.isSafeInteger(n)))
    throw Error("Version exceeds safe integer range");
  return values;
}
export function nextVersion(version, bump) {
  let [major, minor, patch] = parts(version);
  if (bump === "patch") patch++;
  else if (bump === "minor") {
    minor++;
    patch = 0;
  } else if (bump === "major") {
    major++;
    minor = 0;
    patch = 0;
  } else throw Error("Invalid release bump");
  const result = `${major}.${minor}.${patch}`;
  parts(result);
  return result;
}
function compare(a, b) {
  const x = parts(a),
    y = parts(b);
  for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] - y[i];
  return 0;
}
export function releaseRequest(env, event) {
  if (
    env.GITHUB_EVENT_NAME !== "workflow_dispatch" ||
    !event.repository?.default_branch ||
    env.GITHUB_REF !== `refs/heads/${event.repository.default_branch}`
  )
    throw Error("Release requires a manual dispatch on the default branch");
  if (
    !/^[a-f0-9]{40}$/.test(env.GITHUB_SHA || "") ||
    !/^\d+$/.test(env.GITHUB_RUN_ID || "")
  )
    throw Error("Invalid release identity");
  if (
    !/^[a-zA-Z0-9][a-zA-Z0-9-]*\/[a-zA-Z0-9][a-zA-Z0-9._-]*$/.test(
      env.GITHUB_REPOSITORY || "",
    )
  )
    throw Error("Invalid repository");
  const bump = event.inputs?.bump;
  if (!["patch", "minor", "major"].includes(bump))
    throw Error("Invalid release bump");
  return {
    run: env.GITHUB_RUN_ID,
    sha: env.GITHUB_SHA,
    bump,
    repository: env.GITHUB_REPOSITORY,
    image: `ghcr.io/${env.GITHUB_REPOSITORY.toLowerCase()}`,
  };
}
export async function allocateVersion(repository, request) {
  for (let attempt = 0; attempt < 20; attempt++) {
    const records = await repository.list();
    const existing = records.find((r) => r.run === request.run);
    if (existing) {
      if (existing.sha !== request.sha || existing.bump !== request.bump)
        throw Error("Allocated release identity changed");
      return existing;
    }
    const baseline = records.reduce(
      (v, r) => (compare(r.version, v) > 0 ? r.version : v),
      "0.0.0",
    );
    const record = {
      run: request.run,
      sha: request.sha,
      bump: request.bump,
      version: nextVersion(baseline, request.bump),
    };
    if (await repository.create(record)) return record;
  }
  throw Error("Concurrent allocation did not settle; rerun this workflow");
}
export async function publishRelease(record, publisher) {
  const digest = await publisher.image(record);
  if (!digestPattern.test(digest || ""))
    throw Error("Registry returned an invalid digest");
  await publisher.release(record, digest);
  return digest;
}
export function verifyImage(manifest, record, source) {
  const expected = {
    "org.opencontainers.image.source": source,
    "org.opencontainers.image.revision": record.sha,
    "org.opencontainers.image.version": record.version,
  };
  for (const [key, value] of Object.entries(expected))
    if (manifest.annotations?.[key] !== value)
      throw Error(
        "Existing image does not match this release; refusing to overwrite it",
      );
}
export function githubApi(repository, token, fetcher = fetch, retryOptions) {
  return async (path, method = "GET", body) => {
    const send = () =>
      requestJson(
        fetcher,
        `https://api.github.com/repos/${repository}${path}`,
        {
          method,
          headers: {
            Authorization: `Bearer ${token}`,
            Accept: "application/vnd.github+json",
            "X-GitHub-Api-Version": "2022-11-28",
            "Content-Type": "application/json",
          },
          body: body === undefined ? undefined : JSON.stringify(body),
        },
        `GitHub API ${method} ${path}`,
        method === "GET",
      );
    const response =
      method === "GET" || path === "/releases/generate-notes"
        ? await retry(send, retryOptions)
        : await send();
    return response?.data ?? null;
  };
}
export function tagRepository(api, retryOptions) {
  async function readRecord(ref, version) {
    if (ref.object.type !== "tag") return { version };
    const tag = await api(`/git/tags/${ref.object.sha}`);
    if (!tag) throw Error("Missing release tag object");
    if (!tag.message?.startsWith(marker)) return { version };
    let record;
    try {
      record = JSON.parse(tag.message.slice(marker.length));
    } catch {
      throw Error("Invalid release allocation tag");
    }
    if (
      record?.version !== version ||
      record.sha !== tag.object.sha ||
      tag.object.type !== "commit" ||
      !/^\d+$/.test(record.run || "") ||
      !["patch", "minor", "major"].includes(record.bump)
    )
      throw Error("Invalid release allocation tag");
    return record;
  }
  return {
    async list() {
      const records = [];
      // This GitHub endpoint returns all matching refs; it is not paginated.
      const refs = (await api("/git/matching-refs/tags/v")) || [];
      for (const ref of refs) {
        const version = ref.ref.replace("refs/tags/v", "");
        if (!semver.test(version)) continue;
        parts(version);
        records.push(await readRecord(ref, version));
      }
      return records;
    },
    async create(record) {
      // An annotated tag object does not reserve anything until its ref exists.
      const tag = await retry(
        () =>
          api("/git/tags", "POST", {
            tag: `v${record.version}`,
            message: marker + JSON.stringify(record),
            object: record.sha,
            type: "commit",
          }),
        retryOptions,
      );
      return retry(
        async () => {
          await api("/git/refs", "POST", {
            ref: `refs/tags/v${record.version}`,
            sha: tag.sha,
          });
          return true;
        },
        retryOptions,
        async () => {
          const ref = await api(`/git/ref/tags/v${record.version}`);
          if (!ref) return undefined;
          const reserved = await readRecord(ref, record.version);
          if (reserved.run !== record.run) return false;
          if (reserved.sha !== record.sha || reserved.bump !== record.bump)
            throw Error("Allocated release identity changed");
          return true;
        },
      );
    },
  };
}
// Only 404 means absent. Authentication, rate-limit and network errors fail closed.
export async function existingImage(
  request,
  record,
  token,
  actor,
  fetcher = fetch,
  retryOptions,
) {
  const repository = request.image.slice("ghcr.io/".length);
  const auth = await retry(
    () =>
      requestJson(
        fetcher,
        `https://ghcr.io/token?service=ghcr.io&scope=${encodeURIComponent(`repository:${repository}:pull,push`)}`,
        {
          headers: {
            Authorization: `Basic ${Buffer.from(`${actor}:${token}`).toString("base64")}`,
          },
        },
        "GHCR authorization GET /token",
      ),
    retryOptions,
  );
  if (!auth.data?.token) throw Error("GHCR authorization returned no token");
  const manifest = await retry(
    () =>
      requestJson(
        fetcher,
        `https://ghcr.io/v2/${repository}/manifests/${record.version}`,
        {
          headers: {
            Authorization: `Bearer ${auth.data.token}`,
            Accept:
              "application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json",
          },
        },
        `GHCR image lookup GET /v2/${repository}/manifests/${record.version}`,
        true,
      ),
    retryOptions,
  );
  if (!manifest) return null;
  verifyImage(
    manifest.data,
    record,
    `https://github.com/${request.repository}`,
  );
  const digest = manifest.headers.get("docker-content-digest");
  if (!digestPattern.test(digest || ""))
    throw Error("GHCR returned an invalid digest");
  return digest;
}

async function waitForImage(lookup, options) {
  const notVisible = Error("Pushed image is not visible in GHCR");
  try {
    return await retry(
      async () => {
        const digest = await lookup();
        if (!digest) throw notVisible;
        return digest;
      },
      { ...options, shouldRetry: (error) => error === notVisible },
    );
  } catch (error) {
    if (error === notVisible) return null;
    throw error;
  }
}

function buildDigest(metadata) {
  let contents;
  try {
    contents = JSON.parse(readFileSync(metadata, "utf8"));
  } catch (error) {
    if (error.code === "ENOENT") return null;
    throw Error("Could not read Docker build digest metadata");
  }
  const digest = contents?.["containerimage.digest"];
  if (!digestPattern.test(digest || ""))
    throw Error("Docker build returned an invalid digest");
  return digest;
}

export async function runWorkflow({
  env = process.env,
  command = execFileSync,
  build = command === execFileSync ? runBuild : command,
  api,
  fetcher = fetch,
  retryOptions: retryOverrides,
  lookup,
  log = console.log,
} = {}) {
  const request = releaseRequest(
    env,
    JSON.parse(readFileSync(env.GITHUB_EVENT_PATH, "utf8")),
  );
  if (
    command("git", ["rev-parse", "HEAD"], { encoding: "utf8" }).trim() !==
    request.sha
  )
    throw Error("Checkout does not match dispatch commit");
  if (!env.GITHUB_TOKEN || !env.GITHUB_ACTOR)
    throw Error("GitHub workflow credentials are required");
  const retryOptions = {
    onRetry: (message, delay) =>
      log(`${message}. Checking again in ${(delay / 1000).toFixed(1)}s`),
    ...retryOverrides,
  };
  lookup ??= (...args) => existingImage(...args, fetcher, retryOptions);
  api ??= githubApi(
    request.repository,
    env.GITHUB_TOKEN,
    fetcher,
    retryOptions,
  );
  const record = await allocateVersion(
    tagRepository(api, retryOptions),
    request,
  );
  log(`Reserved v${record.version} for run ${record.run}`);
  const source = `https://github.com/${request.repository}`;
  const digest = await publishRelease(record, {
    async image(r) {
      const findImage = () =>
        lookup(request, r, env.GITHUB_TOKEN, env.GITHUB_ACTOR);
      const existing = await findImage();
      if (existing) {
        log(`Reusing verified v${r.version} image`);
        return existing;
      }
      const directory = mkdtempSync(join(tmpdir(), "release-"));
      try {
        const metadata = join(directory, "metadata.json");
        const labels = {
          "org.opencontainers.image.source": source,
          "org.opencontainers.image.revision": r.sha,
          "org.opencontainers.image.version": r.version,
        };
        const args = [
          "buildx",
          "build",
          "--platform",
          "linux/amd64",
          "--provenance=mode=min",
          "--metadata-file",
          metadata,
          "--tag",
          `${request.image}:${r.version}`,
        ];
        for (const [key, value] of Object.entries(labels))
          args.push(
            "--label",
            `${key}=${value}`,
            "--annotation",
            `index,manifest:${key}=${value}`,
          );
        // Build subprocess receives no GitHub API token. Registry credentials are
        // managed by docker/login-action outside the build context.
        const { GITHUB_TOKEN: _token, ...buildEnv } = env;
        let pushError;
        log(`Building and pushing v${r.version}`);
        try {
          await build("docker", [...args, "--push", "."], {
            stdio: "inherit",
            env: buildEnv,
          });
        } catch (error) {
          pushError = error;
          log(
            `Docker build did not confirm the push for v${r.version}; checking GHCR`,
          );
        }
        const expected = buildDigest(metadata);
        if (!pushError && !expected)
          throw Error("Docker build returned no digest metadata");
        const digest = await waitForImage(findImage, retryOptions);
        if (!digest)
          throw (
            pushError ||
            Error("Pushed image is not visible in GHCR after polling")
          );
        if (expected && digest !== expected)
          throw Error("GHCR image digest differs from the Docker build digest");
        log(`Verified v${r.version} image in GHCR`);
        return digest;
      } finally {
        rmSync(directory, { recursive: true, force: true });
      }
    },
    async release(r, imageDigest) {
      const reference = `${request.image}@${imageDigest}`;
      const digestLine = `Digest: \`${reference}\``;
      const commitLine = `Commit: \`${r.sha}\``;
      const reconcile = async () => {
        const existing = await api(`/releases/tags/v${r.version}`);
        if (!existing) return undefined;
        const lines = existing.body?.split(/\r?\n/) || [];
        if (
          existing.draft ||
          existing.prerelease ||
          !lines.includes(digestLine) ||
          !lines.includes(commitLine)
        )
          throw Error("Existing GitHub release does not match published image");
        return true;
      };
      if (await reconcile()) return;
      log(`Publishing GitHub release v${r.version}`);
      const notes = await api("/releases/generate-notes", "POST", {
        tag_name: `v${r.version}`,
        target_commitish: r.sha,
      });
      if (typeof notes?.body !== "string")
        throw Error("GitHub returned invalid release notes");
      await retry(
        () =>
          api("/releases", "POST", {
            tag_name: `v${r.version}`,
            target_commitish: r.sha,
            name: `v${r.version}`,
            body: `${notes.body}\n\nImage: \`${request.image}:${r.version}\`\n${digestLine}\n${commitLine}`,
            draft: false,
            prerelease: false,
            make_latest: "false",
          }),
        retryOptions,
        reconcile,
      );
    },
  });
  if (env.GITHUB_STEP_SUMMARY)
    appendFileSync(
      env.GITHUB_STEP_SUMMARY,
      `Released **v${record.version}**\n\nImage: \`${request.image}:${record.version}\`\n\nDigest: \`${digest}\`\n\nCommit: \`${record.sha}\`\n`,
    );
}
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href)
  runWorkflow().catch((error) => {
    // Keep stack frames for diagnosis without logging upstream error bodies or causes.
    const frames =
      error.stack?.split("\n").filter((line) => line.startsWith("    at ")) ||
      [];
    console.error(
      [
        error instanceof SyntaxError ? "Invalid release JSON" : error.message,
        ...frames,
      ].join("\n"),
    );
    process.exitCode = 1;
  });
