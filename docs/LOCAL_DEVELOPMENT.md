# Local development: running the whole pipeline on one machine

Status: Proposed developer harness; nothing here is deployed, authoritative or gate evidence

Last reviewed: 2026-10-11

This is the walk-through for running the proposed platform end to end on a
laptop, with no cloud account and no credential of any kind. It uses the local
operator console (`test/localconsole`, ADR-0033 decision 4): one process that
composes every bounded context's real inbound adapter over its in-memory
store, serves plain HTML pages that act only through those adapters' `/v1`
routes, and adds one harness-only Relay stage that carries each context's
committed facts to the next context's inbound adapter, as the relay
deployables would in the target.

What runs here is the code written under the owner's implementation exception
in `docs/gates/G0.md`. It is Proposed. G0 is `Not held`, so there is no test,
staging or production environment anywhere: this console is the only place
the pipeline runs, and nothing that happens in it is evidence that any gate
passed. The status vocabulary in `AGENTS.md` applies to every sentence below.

## Start it

```sh
make run-local
```

That serves the console on `http://127.0.0.1:8090` with two seeded tenants,
one validated cover asset and a data directory under `build/localconsole`
for what the harness keeps on disk: collected item bodies, reading audio, and
the journal that lets the console come back where you left it (see
[What the console remembers](#what-the-console-remembers)). `make
run-console` is the same with one tenant and nothing on disk, so it
remembers nothing. Both refuse to start where a deployed-runtime marker
(`AWS_LAMBDA_FUNCTION_NAME` and friends) is set.

Everything is configuration, read once at start:

| Variable | Default under `make run-local` | What it is |
| --- | --- | --- |
| `CONSOLE_ADDR` | `127.0.0.1:8090` | Where to listen. Loopback only is the intended use. |
| `CONSOLE_TENANTS` | Tenant A and Tenant B of the paired fixtures | The tenant ids the in-memory Tenant Management store is seeded with. Every configured subject is a member of every configured tenant; the seed is the harness's one liberty (`test/localconsole/admission.go`). |
| `CONSOLE_SUBJECTS` | `op-editor,op-chief,op-reader` | The operators the console can mint a local development credential for (ADR-0029). A subject whose name contains `reader` holds only the `:read` grants. |
| `CONSOLE_PLACEMENT` | `cell-local` | The cell every store commits in. |
| `CONSOLE_COVER_ASSETS` | one `mca_` id | The cover assets the development Media gateway validates. Without one, approval is unreachable, exactly as in `cmd/content-editorial-api`. |
| `CONSOLE_DATA_DIR` | `build/localconsole` | Where collected bodies are kept (`<dir>/raw-items/<tenantId>/<rawItemId>.json`), with reading audio and the journal (`<dir>/journal.jsonl`, `<dir>/journal-reads/`). Unset, a temporary directory and no journal. |
| `CONSOLE_JOURNAL` | `on` | `off` stops the console remembering even with a data directory: it starts empty and keeps nothing. |
| `CONSOLE_LOCAL_KEY`, `CONSOLE_CURSOR_KEY`, `CONSOLE_CURSOR_PREVIOUS_KEYS` | generated per process | The credential signing key and the page-cursor key ring (DKP-17). A key that is never written down cannot be committed. |
| `CONSOLE_TTS_ENDPOINT` | `LOCAL_TTS_ENDPOINT`, empty by default | The loopback URL of the speech model the audio reader calls (ADR-0034), for example `http://127.0.0.1:8765/tts`. A host that is not loopback is a startup failure. Unset, no model is called. |
| `CONSOLE_TTS_VOICES`, `CONSOLE_TTS_MODEL` | `default`, `ema-lightning` | The voices the model answers for and the model name recorded when the wrapper names none. |

Open `http://127.0.0.1:8090/`, pick an operator and a tenant on
`/console/operator`, and the stage tabs are the pipeline in order: Session,
Acquire, Relay, Deduplicate, Review, Assemble, Runs, Catalog, CPO and
Administration. The credential is a cookie the console copies into the
`Authorization` header the real verifier reads; it names a subject and a
session and confers no authority. Whether that subject may act in the tenant
you picked, and with which grants, is Tenant Management's answer on every
request, as the Session tab shows.

## What the console remembers

The stores behind every stage are in memory, so on their own they would be
empty at every start. With a data directory, the console keeps a journal
(`test/localconsole/journal.go`) and replays it before serving the first
page, so a restart, or the two-hour limit of a background process, does not
lose the story:

- **What is kept.** Every command a page sends that a route accepts, in the
  order they were accepted, and every press of the Relay's *Deliver now*.
  Each line records the instant, the operator who sent it, the route and the
  JSON body, and the identities the use cases minted for it. A refused
  command changed nothing and is not kept. Neither is choosing an operator or
  a tenant, or validating a source, because none of them changes a store.
- **How it comes back.** At start the console re-sends each command through
  the same `/v1` route, under a credential minted at that moment for the
  operator who sent it, with the clock at the instant it was first sent and
  the use cases handed the identities they minted the first time. The pages
  therefore show the same articles, issues, runs and decisions, under the
  same ids. The home page says how many commands were replayed.
- **What a replay never does.** It never reads a source again and never calls
  a speech model again. What a collection read and what the model rendered
  the first time are kept beside the journal in `journal-reads/` and handed
  back. A reading's rendering comes back only when the console starts with
  `LOCAL_TTS_ENDPOINT` set, because without a synthesizer the Review stage
  refuses synthesis outright. Even then the model is not called.
- **What it refuses.** A journal naming an operator or tenant the console
  was not started with, or with instants out of order or later than the
  machine's clock, stops the start with the reason. Replaying past such an
  entry would build a state nobody made. Move the file aside, or start empty.
  A command a route refuses during replay is logged with its code, and the
  replay goes on to the next one.
- **Starting empty.** `make run-local-reset` deletes the data directory. It
  only deletes a directory under `build/`. To carry a session to another
  machine, copy `build/localconsole` there before `make run-local`.

It is a developer harness's memory, Proposed like the rest of the console.
It is not an event store, not a backup and not evidence: git never sees it,
and nothing in it reaches a cloud service.

## The business story, through the pages

This is the walk the console's own test
(`TestTheRelayCarriesACollectionThroughToAnApprovedIssue` in
`test/localconsole/stage_relay_test.go`) makes in process, and that
`make run-local` makes over HTTP. Act as `op-editor` in Tenant A.

1. **Acquire.** Register a private feed source (key, method `feed`, an
   `https://` endpoint, source type, the compliance fields the form asks
   for), then enable it from its detail page. Start a run from the same page
   (`batchLimit` 2). The run page is harness-only: in the target FN-WRK-03
   starts, feeds and ends a run as a system principal. Record two items on
   it, each with a headline, a body and a locale (`tr` or `en`), under two
   different source item ids; then complete the run. The page renders each
   item the way Content's normalizer expects a collected item (headline,
   body and locale as JSON), posts the hash of those bytes as the receipt,
   and keeps the bytes under `CONSOLE_DATA_DIR` for the tenant the route
   admitted you to.
2. **Relay.** The Relay tab counts the facts pending in Acquisition's and
   Content's outboxes for your tenant: three after the step above, two raw
   item receipts and one run completion. Press *Deliver now*. The relay
   reloads each pending row under your tenant, delivers `raw.item.accepted.v1`
   to Content's `RawItemNormalizer`, dispatches the run completion to nobody
   (nothing in the harness subscribes to it), then delivers the
   `article.normalized.v1` facts the normalization just committed to
   Duplicate resolution's `ArticleProjector`, and marks each row dispatched.
   The receipts table says exactly what happened to each fact. A second press
   dispatches nothing: the rows are marked, and the consumers' inbox claims
   would make a redelivery a recorded no-op anyway.
3. **Review.** Two drafts now exist, normalized by `svc_content_normalizer`
   (a service identity: nobody wrote them, so the provenance says so, P-23).
   Open one, submit it for review, approve it (the form carries the revision
   and the content hash it read back, and the cover asset), then publish it
   with the page's default time. Publication answers `202`: a receipt of
   committed intent, never a claim that anything was posted anywhere.
4. **Deduplicate.** Start a pass (threshold 3 bits). It compares the two
   candidates the relay offered and records one cluster with one duplicate;
   the Clusters tab shows the primary and the members. A model's merge
   proposal can be recorded and answered on the Merge proposals tab; only a
   named person answers, and the stand-in form is labelled harness-only.
5. **Assemble.** Create an issue with the published article as its one item
   (`<articleId> 1`) and a body, then approve the version you read: the form
   carries the version number, its hash and its items back exactly. The
   issue is `APPROVED`; marking it sent records that it went to readers and
   performs nothing.

6. **Listen.** On the published article's page, follow *Audio reader
   (sesli okuma)*. Start a reading: its script is the headline and the body,
   and you may edit it — the article does not change. *Read aloud* sends the
   script to the speech model (next section); the answer is a rendering the
   page labels model-generated and unreviewed, with a player. Listen, then
   accept it (your name is bound to the exact audio hash you heard) or reject
   it with a reason. Without a model connected the page says so, and *Read
   aloud* is refused with `speech_unavailable` while everything else works.

Then pick `op-editor` in Tenant B. The Relay tab counts nothing, Review lists
nothing, Clusters has no decision: Tenant A's facts were never read under
Tenant B's context, and the collected bodies on disk sit under Tenant A's
directory alone. Pick `op-reader` in Tenant A and press *Deliver now* with
facts pending: every raw item fact stays pending with Content's refusal on
its receipt (`editorial_not_admitted`), because the relay acts under the
operator's own admission here, where the target's relay is a system
principal. The editor's next press delivers what was left — at least once,
nothing lost, never twice.

## The audio reader (sesli okuma)

A reading is a spoken rendering of one approved revision, made by a speech
model on your own machine and accepted or rejected by a person
([ADR-0034](adr/ADR-0034-article-audio-readings.md), NEWS-022). The model
this is built against is **EMA Lightning** (`canberkkkkkk/ema-lightning` on
Hugging Face, `pip install ema-lightning`): Turkish only, one voice, 8.6
million parameters, Apache-2.0 for code and weights, 48 kHz mono output. It
runs about six times faster than real time on a CPU, and far faster on an
NVIDIA GPU with `.lightning()`.

**Where the compute comes from.** Neither LM Studio nor ComfyUI can serve this
model. LM Studio's local API serves text models (GGUF through llama.cpp, MLX)
and embeddings; it has no speech-output endpoint. No ComfyUI node pack loads
this architecture. What serves it is the model's own Python package, which
uses your GPU through PyTorch (CUDA when available, the CPU otherwise). The
wrapper below puts the one HTTP contract the console speaks in front of it, on
loopback, on your machine. The console never reaches anything else: the
adapter refuses a host that is not loopback, and the request carries the
script, its locale, the voice and the speed — no tenant, no subject, no
article identifier. A cloud session cannot reach your machine; you run the
wrapper yourself.

The contract: `POST /tts` with `{"text", "locale", "voice", "speed"}`
answers `200` with `Content-Type: audio/wav` and the optional headers
`X-Sample-Rate`, `X-Duration-Ms` and `X-Model`. Anything else — another
status, another media type, no bytes, more than 96 MiB, a redirect, no answer
within 180 seconds — is `speech_unavailable`, records nothing, and after three
in a row the console pauses for thirty seconds before calling again.

A reference wrapper, standard library plus the model's package, saved as
`ema_lightning_wrapper.py` anywhere outside the repository:

```python
"""Loopback speech endpoint for the local console's audio reader (ADR-0034)."""
import io
import json
import wave
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import numpy as np
from ema_lightning import EMA

HOST, PORT, MAX_BODY, MODEL = "127.0.0.1", 8765, 64 * 1024, "ema-lightning"
tts = EMA()  # downloads the weights on first use; on an NVIDIA GPU: EMA().lightning()


def wav_bytes(audio, rate):
    pcm = (np.clip(audio, -1.0, 1.0) * 32767.0).astype("<i2").tobytes()
    out = io.BytesIO()
    with wave.open(out, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(rate)
        w.writeframes(pcm)
    return out.getvalue()


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        if self.path != "/tts":
            return self.send_error(404)
        length = int(self.headers.get("Content-Length") or 0)
        if not 0 < length <= MAX_BODY:
            return self.send_error(413)
        try:
            body = json.loads(self.rfile.read(length))
            text, speed = str(body["text"]), float(body["speed"])
            if body["locale"] != "tr" or body["voice"] != "default":
                return self.send_error(422)  # Turkish, one voice: all this model has
            speech = tts.say(text, speed=speed, sample_rate=48000)
        except (ValueError, KeyError, TypeError):
            return self.send_error(400)
        if speech.audio.size == 0:
            return self.send_error(422)
        data = wav_bytes(speech.audio, speech.sample_rate)
        self.send_response(200)
        self.send_header("Content-Type", "audio/wav")
        self.send_header("Content-Length", str(len(data)))
        self.send_header("X-Sample-Rate", str(speech.sample_rate))
        self.send_header("X-Duration-Ms", str(round(speech.duration * 1000)))
        self.send_header("X-Model", MODEL)
        self.end_headers()
        self.wfile.write(data)


ThreadingHTTPServer((HOST, PORT), Handler).serve_forever()
```

It logs the request line and status only, never the text. Run it, check it,
and start the console against it:

```sh
python3 -m venv ~/.venvs/ema && . ~/.venvs/ema/bin/activate   # Python 3.11–3.13
python -m pip install ema-lightning                            # pulls PyTorch
python ema_lightning_wrapper.py                                # first run downloads ~34 MB of weights

# in another terminal
curl -s -X POST http://127.0.0.1:8765/tts -H 'Content-Type: application/json' \
  -d '{"text":"Merhaba, bugün elektrikli araç haberleri var.","locale":"tr","voice":"default","speed":1.0}' \
  -o merhaba.wav
make run-local LOCAL_TTS_ENDPOINT=http://127.0.0.1:8765/tts
```

The console logs `speech synthesizer connected` with the endpoint and voices
at start. The renderings are kept under `build/localconsole/audio/<tenantId>/`,
re-hashed on every read; the reader's history lists every reading and who
decided it.

What this is not: the production model seam. ADR-0034 was accepted by the
owner on 2026-10-07, which is what lets this model call exist at all; the
adapter is still a development-only, default-off harness component (AI-05),
and the task registry, DLP and budgets a production provider needs are
WP-5.4's (N-68).

## What runs, and what does not

Runs, in memory, in one process:

- every bounded context's domain, use cases and inbound HTTP adapter, over
  its in-memory repository, outbox and inbox (`internal/<context>/...`);
- Tenant Management's real admission use case over a seeded store;
- Acquisition's real feed connector, reading the public internet or nothing
  (`sources.validate` and *collect* on the Acquire tab);
- the Relay stage described above, over the stores' pending outbox indexes
  (DKP-10, DKP-13), with at-least-once delivery and idempotent consumers;
- the audio reader, over an in-memory reading repository and a file-backed
  audio store, calling the speech model only when `CONSOLE_TTS_ENDPOINT`
  names one on loopback;
- the console's journal under the data directory, which replays the
  accepted commands and relay presses through the routes at start.

Does not run, and cannot before Gate G0:

- any deployable as a process. `cmd/content-editorial-api` is the one
  deployable with a composition root and needs the cloud data tier;
  `cmd/pipeline-worker` refuses to start by design (it has no admitted
  principal source), which is how the worker is kept honest until the
  tenant-admission adapter exists;
- any cloud adapter, bus, queue, table, bucket, key or credential — there is
  no AWS account in this repository and the artifact verifier refuses cloud
  material until the gate record reads `Approved`;
- the dashboard of `DEVELOPMENT_PLAN.md` §8.3; the console is a developer
  harness and is not it (ADR-0033 decision 4).

Feed entries the connector collects (Proposed, [ADR-0035](adr/ADR-0035-feed-entry-normalization-and-source-language.md)):
the connector stores each RSS `<item>` or Atom `<entry>` as the bytes it
read, and the receipt hashes exactly those bytes. Content's raw item adapter
verifies the hash first and then reads the entry: the title becomes the
headline, `content:encoded` or Atom `content` (else `description` or
`summary`) becomes the body with its markup reduced to text, and scripts,
styles and embedded frames are dropped with their content. Hand-fed items on
the run page keep the JSON shape and the JSON path. The article's language
is the entry's own (`xml:lang`, `dc:language`) when it names one, otherwise
the language the source declared on the register form (or the platform
definition it subscribes to), and the run page shows which. A source that
declares none and an entry that names none is refused (`neither the
collected item nor its source states a language`); the item stays pending
on the Relay with that refusal, and nothing defaults. Content still accepts
only `en` and `tr`.

## Verifying before a change goes anywhere

```sh
make verify
```

runs everything the pull-request gate runs: format, vet, unit and race
tests, the fuzz targets, the tenant isolation gate, `archcheck`,
`repocheck`, the traceability subset, tidy, coverage floors, the Arm64 build
of every deployable, the Python script tests and the artifact verifier. The
console's own tests are in `test/localconsole/*_test.go`; the relay's are
`TestTheRelay*`, and the journal's are in `journal_test.go`. After any artifact change, regenerate the manifest last:

```sh
python3 scripts/verify_artifacts.py --write-manifest
python3 scripts/verify_artifacts.py
```

## Running the pull-request checks on a Mac you own

Both workflows run on `${{ vars.CI_RUNNER || 'self-hosted' }}`. That is a
runner registered to this repository, on a computer the owner owns.

GitHub's hosted runners are never requested unless the repository variable
`CI_RUNNER` names one, such as `ubuntu-24.04`. Hosted runners draw on the
account's billed Actions minutes. The owner chose a runner of their own on
2026-10-10, and ruled out billed minutes on 2026-10-11 (review log, both
dates).

The runner executes every pull request's code, agent-written code included,
before anyone has reviewed it. So it runs as its own standard macOS user. That
user holds no key, token or cloud login, and your home folder is closed to it.
[ADR-0008](adr/ADR-0008-ci-identity-artifact-provenance-and-promotion.md)
decision 1 (Proposed) already allows no long-lived AWS key or other static
credential in a runner image.

One-time setup, from your own administrator account on the Mac:

1. Close your home folder to other users: `chmod 700 ~`.
2. Check that `java -version` prints a version. If it does not,
   `brew install --cask temurin` installs a JDK that every user can run.
   Python 3, git and make come with the Xcode command line tools
   (`xcode-select --install`). The scripts run on the Python 3.9 those tools
   ship.
3. Create the runner user in System Settings, Users & Groups, Add User: a
   Standard account named `ci-runner`. Never sign it in to GitHub, a cloud
   provider or anything else.
4. Open a shell as that user with `sudo -iu ci-runner`. If it reports a missing
   home folder, run `sudo createhomedir -c -u ci-runner` first.
5. In your browser, open the repository's Settings, Actions, Runners, New
   self-hosted runner, and choose macOS and ARM64. Paste its Download and
   Configure commands into that shell, accepting each default. The
   registration token on that page is short-lived. It never goes into chat, a
   file in this repository or a pull request.
6. Start the runner and leave the shell:
   `nohup ./run.sh > runner.log 2>&1 &`, then `disown` and `exit`.

When the Runners page shows the runner as Idle, it picks up the queued checks
by itself; no variable needs setting.

After the Mac restarts, start the runner again: `sudo -iu ci-runner`,
`cd actions-runner`, then step 6. While the Mac is off or asleep, jobs wait in
the queue. GitHub fails a job that no runner picks up within 24 hours; re-run
it from the pull request's Checks tab.

What changes: the checks run on macOS arm64 instead of Linux x64.
- The Arm64 step still cross-compiles every deployable for `linux/arm64` with
  `CGO_ENABLED=0`.
- The tests now pass on a different operating system than the Lambda target.
  That is acceptable before G0, because nothing deploys.
- A push uses about five minutes of the Mac's processors.

GitHub does not charge for self-hosted runner minutes today. In December 2025
it announced a per-minute platform charge for self-hosted runners on private
repositories. It postponed that charge but did not cancel it. If it returns,
this section is revisited.

## Where the design lives

- [ADR-0033](adr/ADR-0033-operator-surfaces-and-the-local-console.md) — the
  console and the operator surfaces.
- [Operator surfaces](aws-serverless/operator-surfaces/README.md) — one
  derived document per context, in pipeline order, and the Relay row.
- [Architecture principles](aws-serverless/ARCHITECTURE_PRINCIPLES.md) —
  P-32 is why a harness that runs on a laptop with no credential exists at
  all.
- [Gate G0](gates/G0.md) — the record that decides what may run beyond this.
