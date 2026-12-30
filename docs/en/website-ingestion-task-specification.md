# Website Ingestion Task Specification

[English] | [简体中文](../网站取用任务-约定.md)

| Version | Version 7 |
|---|---|
| Written | 2026-12-23; revised to version 4 on 2026-12-24 00:05 (Beijing time, read from the clock) according to architecture session, item 149; revised to version 5 on 2026-12-29 01:13 (Beijing time, read from the clock) according to the chief architect's architecture alignment note of 2026-12-29 (OPE-237); revised to version 6 on 2026-12-29 20:12 (Beijing time, read from the clock) according to the chief architect's report of 2026-12-29 (OPE-745, part 2); revised to version 7 on 2026-12-31 00:53 (Beijing time, read from the clock) according to the three things decided by the platform portal session on 2026-12-30 (its completion report OPE-744, section 1, item 4, relayed by the coordinator: OPE-1537) |
| Basis | Architecture session, item 101 (reply to platform portal session, item 61), and items 104, 105, 106, 107, 147, and 149; the chief architect's *Architecture Alignment Note: Two Cross-Session Matters Raised by the Artifact Repository* of 2026-12-29 (OPE-237; version 5); [*Artifact Collection Pipeline and Release Design*](artifact-collection-pipeline-and-release-design.md), version 5; [*Artifact Collection Component Design*](artifact-collection-component-design.md), section 5.1; [*Data Release Format Specification*](data-release-format-specification.md), section 3.6 (version 2), section 3.7 (version 4), and section 3.8 (version 2); the chief architect's report of 2026-12-29 (OPE-745), part 2; the platform portal session's completion report of 2026-12-30 (OPE-744), section 1, item 4 |
| Intended users | The "OHPCD-Backend Rewrite" session implements the ingestion task in the Go-based gateway; the "OHPCD-Artifact Collection" session aligns the release format |
| Scope | The ingestion task is implemented only in the Go-based gateway, which is being rewritten; nothing is done in the Python-based gateway. The step in which the website ingests from Releases is scheduled after the Go-based gateway replaces the one in production; until then, the old export and the old scheduled tasks on production keep running as usual |
| What changed in version 7 | Revised according to the three things decided by the platform portal session on 2026-12-30 (its completion report OPE-744, section 1, item 4, relayed by the coordinator). First, the directory where attachments are stored: after being fetched, attachments are stored under the names recorded in the manifest file, which include the directory, all under `platform/`, without adding `tables/` (the directory tree in section 5.1; the statement in step 3 of section 6.1 is unchanged) — this is the place not changed in version 6. Second, the installation location of the component's program is decided as `/opt/ohpcd-artifacts/bin/ohpcd-artifacts` (the default on the platform portal side, set accordingly in the operation that puts it into production); which version to use remains to be decided (step 5 of section 9, item 4 of section 13). Third, the most recent 200 history entries are retained, counted by number of entries; the hourly verification that finds "no new release" does not record a history entry (section 2.2, item 5 of section 13). In addition, the name of the environment variable that carries the path of the credential file to the subcommand is decided as `OHPCD_DB_CREDENTIAL_FILE` (the `ARTIFACTS_TABLES_CREDENTIAL_FILE` row of the table in section 3, rule 1 of section 3, item 3 of section 13). |
| What changed in version 6 | Revised according to the chief architect's report of 2026-12-29 (OPE-745), part 2. The secret used to receive release notifications (the HMAC key used to verify `X-Hub-Signature-256`) was changed from the credential file to the platform's secrets table, kept the same way as the kernel's service tokens; the database identity used to update the platform tables stays in the credential file as before, with its path passed to the subcommand through an environment variable (the `ARTIFACTS_WEBHOOK_SECRET` row of the table in section 3, rule 1 of section 3, and step 3 of section 9). Test case A2 gains one more procedure: sending when the secrets table has no such row, with the same result as an incorrect signature (401), and the hourly verification runs as usual (section 12.1). Three of the four statements inconsistent with *Artifact Collection Pipeline and Release Design* were corrected as well: the owner of the credential file follows this document (the gateway's user; the subcommand is started by the gateway's user), and the pipeline design is corrected accordingly; the procedure and the expected result of test case E3 are changed according to rule 1 of section 3 (section 12.5); how the component's program gets to production is changed to the decided route, with the installation location and which version to use marked as not yet decided (step 5 of section 9, item 4 of section 13). One place not changed this time: the directory where attachments are stored (section 5.1 says `tables/`, while section 6.1 says the name with the directory, as given in the manifest file); it will be changed after the platform portal side has decided. |
| What changed in version 5 | Revised according to the chief architect's architecture alignment note of 2026-12-29 (OPE-237). Judging whether the pipeline has stalled was changed to "how long since the last successful run", no longer looking at Releases: the meaning of `ARTIFACTS_STALL_SECONDS` was changed to "how long without a successful run counts as the pipeline having stalled", its suggested value was changed to `129600` (36 hours), and the setting `ARTIFACTS_WORKFLOW_FILE` was added (section 3); the state record gained `last_run_success_at`, `stalled` is judged from it, and `latest_release` is for information only (section 7); the procedure of test case B3 was changed accordingly (section 12.2); the last paragraph of section 2.1 was changed to the current practice; section 13, item 6 was changed to decided. The accompanying changes are in *Artifact Collection Pipeline and Release Design* and in the workflow `publish.yml`: a run in which the artifact registry token has failed now ends as a failure after the state has been saved and stored in the cache — when judging by runs, if this run showed as successful, nothing else would report the token failure |
| Corrections in version 4 (2026-12-24, without a further version bump) | Five places corrected to match the current approach in *Artifact Collection Pipeline and Release Design*: the data packages are published by the component repository, not the distro repository (the content verified in section 2.1, `ARTIFACTS_DISTRO_REPO` in section 3, and the verification in section 6.1); the signature file is not fetched before it has been added to the Release (section 4); the first version of the pipeline does not push the `data` branch and the manifest file has no `data_branch` entry, and the ingestion task does not refuse to ingest for this reason (section 6.1) |
| Note of 2026-12-24 (without a version bump) | From 2026-12-24 the pipeline runs completely once a day (triggered every 3 hours from 04:00 UTC, decided by day), so in normal operation there is at most one issue a day and no longer "at most one issue every 6 hours" (section 2.1); from 2026-12-25 a Release is created only when the primary data has changed, so there is no upper limit to the gap between two issues, and judging whether the pipeline has stalled by "how long since the last release" (`ARTIFACTS_STALL_SECONDS`, 9 hours, sections 3 and 7) is no longer reliable. The way of judging was changed in version 5 to "how long since the last successful run", no longer looking at Releases (sections 3 and 7; 2026-12-29, based on the chief architect's architecture alignment note, OPE-237) |
| What changed in version 4 | Revised according to architecture session, item 149, based on section 3.7, version 4, of *Data Release Format Specification* (an additive change): the Release published by the pipeline has one additional state archive, `state.tar.gz`, and the manifest file has one additional entry, `state`, which is used only by the pipeline's next run to retrieve its state. The ingestion task does not fetch it, does not verify it, and does not check whether it is present; it is not counted in the "no more and no fewer" attachment list in section 6.1; the manifest file is not rejected when read just because it has an additional `state` entry (section 6.1). The control plane likewise does not reject it when reading the manifest file (section 5.4). The rule that "names are mutually distinct after the directory is removed" still counts it. Test cases C22 and C23 are added (section 12.3), and one sentence each is added to C3 and C21. When implementing the ingestion task, the test data must include a Release that carries a state archive. |
| What changed in version 3 | Revised according to architecture session, item 147: attachment names in the Release do not include the directory; they are the segment that remains when the directory is removed from the attachment's name in the data package; the names recorded in the manifest file and the checksum file are unchanged (they include the directory); after being fetched, attachments are stored under the names recorded in the manifest file and then verified against the checksum file; when two attachments in the same Release have the same name after the directory is removed, the whole batch is rejected (section 6.1); which name the local path is built from and what counts as unsafe are clarified accordingly (section 6.1 and C4 in section 12.3, plus the added C21). For what changed in version 2, see the previous version of this document (workspace commit `a8d1f487`); the numbering of the test cases was corrected according to architecture session, item 148: the newly added case was originally written as C14, which duplicated an existing number, so it was changed to C21 and placed at the end of the table. |

## 1. Conclusion

The ingestion task is a separate module in the Go-based gateway. It does four things: on receiving a release notification or on an hourly verification, it discovers new Releases on GitHub; in the background, it ingests the files among them that the website needs and verifies them; it swaps in the five files the gateway reads in a single step; and it calls a subcommand of the artifact-collection component to update the 9 platform tables. Its status can be queried on the admin page.

Four rules to follow (architecture session, item 101, section 2, point 1):

1. An error in the ingestion task must not bring down the gateway: on an error, it writes a log entry and stops the current run, and the run is redone at the next verification.
2. Progress and fetched files are recorded on disk; after an interruption caused by a gateway restart or redeployment, fetching resumes from the breakpoint instead of starting over.
3. Only one Release is ingested at a time.
4. The directories in which files are written are handed over to the gateway's user.

Names marked "suggested" in this document (endpoint paths, setting names, directory locations) may be adjusted by the "OHPCD-Backend Rewrite" session to follow the conventions of the Go version; their meaning and value ranges do not change. After an adjustment, the version of this document is updated.

## 2. Endpoints

### 2.1 Endpoint That Receives Release Notifications

| Item | Specification |
|---|---|
| Path (suggested) | `POST /api/webhooks/releases` |
| Who may call it | No login is required. The public network reaches the gateway through the site server, so it trusts only requests whose signatures have been verified |
| Signature verification | Compute HMAC-SHA256 over the raw request body (the bytes before any transcoding) with the webhook secret as the key; compare it with the value in the request header `X-Hub-Signature-256` (`sha256=` followed by lowercase hexadecimal), using a comparison whose running time does not vary with the content |
| Which notifications are processed | Only notifications whose request header `X-GitHub-Event` is `release` and whose request body has `action` equal to `published` are processed |
| Content verified | `repository.full_name` in the request body equals the component repository in the settings; `release.tag_name` conforms to the tag format (`catalog-` followed by the UTC date, hour, and minute, for example `catalog-20261221-1559`); `release.draft` and `release.prerelease` are both false |
| Deduplication | Deduplicated by tag: if the tag is currently being ingested, has already been ingested, or is the one currently in use, it is not ingested again |
| Response | Respond within 10 seconds (if GitHub waits longer than 10 seconds, it records the delivery as failed and does not resend automatically). After verifying and registering the notification, respond with only "registered"; downloading is done in the background and the response does not wait for it |
| Response status codes | Registered: 202; nothing done because the notification is a duplicate, is not a published event, or for another reason that requires no processing: 200; incorrect signature: 401; request body cannot be parsed or lacks a required field: 400 |

The action taken after a notification is received is the same as the action taken after the hourly verification discovers a new tag (section 4).

The pipeline does not create a Release on every successful run: the pipeline runs completely once a day, a Release is created only when the primary data has changed, and there is no upper limit to the gap between two issues (*Artifact Collection Pipeline and Release Design*, sections 4.1 and 5). Therefore, however long there is no new Release, it does not mean that the pipeline has stalled; whether the pipeline has stalled is judged from how long ago the last successful run was (`stalled` in section 7).

### 2.2 Endpoint for Querying the Ingestion Task

| Item | Specification |
|---|---|
| Path (suggested) | `GET /api/admin/artifacts/intake` |
| Who may call it | Administrators (the same permission check as the other endpoints of the admin page) |
| Returns | The state record described in section 7 |
| History | A separate endpoint lists the most recent ingestions (suggested: `GET /api/admin/artifacts/intake/runs`, one entry per ingestion: tag, start and end times, result, and reason). The most recent 200 history entries are retained, counted by number of entries (decided by the platform portal session on 2026-12-30); the hourly verification that finds "no new release" does not record a history entry |

### 2.3 Entry in the Scheduled Task List

An entry for the ingestion task (suggested ID `artifact-intake`) is added to the "Scheduled Tasks" list on the admin page (`GET /api/admin/scheduler/tasks`), with the same content as the other entries: name, interval (hourly), time of the last run, time of the next run, and whether it is enabled. It additionally carries two fields: the latest tag found by the most recent verification, and whether the pipeline has stalled (`stalled` in section 7).

When the four old timers and the old export are disabled (section 9), the four entries `ohpcd-collector`, `ohpcd-catalog-export`, `ohpcd-brew-sync`, and `ohpcd-support-sync` are removed from the list, and the internal trigger endpoints and the background verification of the reporting endpoint are stopped as well.

## 3. Settings and Credentials

| Setting (suggested name) | Meaning | Where it is stored | Suggested value |
|---|---|---|---|
| `ARTIFACTS_INTAKE_ENABLED` | Whether the ingestion task is enabled | Environment variable | `false` (not enabled when the Go-based gateway first goes to production; changed to `true` when ingestion goes live) |
| `ARTIFACTS_SIGNING_PUBLIC_KEY` | The public key used to verify release signatures | Environment variable or configuration file (it is not a secret) | Provided by the artifact-collection session |
| `ARTIFACTS_WEBHOOK_SECRET` | The webhook secret | The platform's secrets table (the Go-based gateway reads it from the secrets table in the main database, under the name `ARTIFACTS_WEBHOOK_SECRET`) | Generated on production |
| `ARTIFACTS_DISTRO_REPO` | The name of the repository on GitHub that publishes the data packages (organization plus repository). The variable name keeps the wording chosen when it was decided; the data packages are published by the component repository `OpenHarmonyPCDeveloper/ohpcd-artifacts`, not the distro repository | Environment variable | When left empty, the ingestion task is not enabled. The current value is `OpenHarmonyPCDeveloper/ohpcd-artifacts` |
| `ARTIFACTS_RELEASES_DIR` | Release root directory (section 5) | Environment variable | `<平台放制品数据的目录>` |
| `ARTIFACTS_INTAKE_CHECK_SECONDS` | Interval of the fallback verification | Environment variable | `3600` (decided: once per hour) |
| `ARTIFACTS_SMALL_FILE_TIMEOUT_SECONDS` | How long to wait at most for each small file (the three small files, the volatile-data attachments, the fingerprint file, the brew formula manifest, and the three site manifests) | Environment variable | `300` |
| `ARTIFACTS_LARGE_FILE_TIMEOUT_SECONDS` | How long to wait at most for each large attachment | Environment variable | `3600` |
| `ARTIFACTS_UPDATE_TIMEOUT_SECONDS` | The total time limit for one update; when it is exceeded, ingestion is split into two runs: the small files are swapped in first and the platform tables are updated on the next run | Environment variable | `7200` |
| `ARTIFACTS_RETRY_DELAYS_SECONDS` | Delays between retries after a failure | Environment variable | `60,300,900` |
| `ARTIFACTS_STALL_SECONDS` | How long without a successful run counts as the pipeline having stalled (judged from how long ago the last successful run was, not from Releases) | Environment variable | `129600` (36 hours). Reasons for the value: the pipeline runs completely once a day; it follows the website's current rule for timers, where the expected interval is 1.5 times the period; and it is more than 20 hours longer than the longest interval between two successful runs measured so far (14 hours 20 minutes, observed only over the 5 days from 2026-12-24 to 12-28). Increase this value if the interval becomes clearly longer |
| `ARTIFACTS_WORKFLOW_FILE` | The name of the workflow file to query (when judging whether the pipeline has stalled, the most recent successful run of this workflow is queried; `last_run_success_at` in section 7) | Environment variable | `publish.yml` |
| `ARTIFACTS_TABLES_CREDENTIAL_FILE` | The path of the credential file used by the component's subcommand (it contains the database identity used to update the platform tables) | Environment variable (only the path is passed; when the gateway starts the subcommand, it hands the path to it under the name `OHPCD_DB_CREDENTIAL_FILE`, see rule 1 below) | The credential file is owned by the gateway's user with permission 600 and is a separate file outside the environment file |
| `ARTIFACTS_TABLES_COMMAND` | The subcommand of the component that updates the platform tables (the program and the subcommand name) | Environment variable | Decided by the artifact-collection session |

Rules:

1. The database identity appears only in the credential file. The path of the credential file is passed to the subcommand through an environment variable, and the name of the environment variable is `OHPCD_DB_CREDENTIAL_FILE` (decided on 2026-12-31); when the gateway starts the subcommand, it hands it only this one environment variable and does not pass on the gateway's own environment, and the subcommand reads the path of the credential file only from this variable; the path does not go into command arguments, and credential values are not written to logs and do not appear in responses. The webhook secret appears only in the platform's secrets table; it does not enter environment variables, does not enter any file, and is not passed to the subcommand.
2. The production gateway currently has only one environment file (`<平台凭据文件>`) and environment variables written directly in the unit. It is suggested that settings that are not secrets be written as a separate section of unit settings, kept apart from the secrets (this is the approach used on 2026-12-22 when settings were added for the pull request synchronization fix).
3. Every setting has a default value; when a value is invalid (not an integer, or negative), the ingestion task is not enabled, and the startup log states which setting it is.

## 4. Ingestion Process

The two entry points (release notification and hourly verification) do the same thing:

1. **Determine the tag to ingest.** On the hourly verification, query the tag of the latest Release once (a request of a few KB). Compare it with `current_tag`, `previous_tag`, and the tag currently being ingested in the state record; ingest it only if it is new.
2. **Fetch the small files**: the manifest file `release.json` and the checksum file `SHA256SUMS`, over a direct connection (route ①), placed in the temporary directory. The signature file `SHA256SUMS.jws.json` is fetched together with them once it has been added to the Release.
3. **Verify the three small files** (section 6.1): first confirm that the checksum file has not been altered, then trust the manifest file. If verification fails, the whole batch is rejected and the reason is recorded.
4. **Fetch the files the website needs** (section 6.2): the fingerprint file, the brew formula manifest, the three site manifests, and the data for the 9 platform tables (the two attachment classes: primary data and volatile data). Every Release carries all attachments; only attachments whose content differs from what is already on hand are downloaded (compared by the SHA-256 of each attachment given in `release.json`).
5. **Verify each fetched file individually** (section 6.3).
6. **Swap in the five files the gateway reads** (section 5.2), then have the gateway rebuild the discovery document and verify its identifier.
7. **Update the 9 platform tables** (section 5.3).
8. **Update the state record** (section 7).

Waiting and retries (design document, section 7.1, step 2): at most 5 minutes for each small file; at most 60 minutes for each large attachment; at most 2 hours in total for one update; on failure, retry three times after 1 minute, 5 minutes, and 15 minutes. When an update fails midway, the website continues to use the data fetched the previous time, the reason is recorded, and the update is redone at the next verification.

## 5. How Files Are Swapped In

### 5.1 Directories

```
<版本根目录>/                          Owned by the gateway user (ohpcd on production); directory 755
  releases/
    catalog-20261221-1559/             One release that has been fetched and has passed verification
      release.json                    The manifest file for this issue
      SHA256SUMS                      The checksum file for this issue
      SHA256SUMS.jws.json             The signature of the checksum file
      task-index.jsonl.gz             Small index for looking up release results by task ID
      fingerprints.json               Fingerprint file
      brew-manifest.json              Brew formula manifest
      docs-manifest.json              Manifest of the documentation site
      skills-manifest.json            Manifest of the skills marketplace
      software-manifest.json          Manifest of the software center
      platform/                       Data for the 9 platform tables (primary-data and volatile-data attachments); stored under the names recorded in release.json, which include the directory
    catalog-20261221-1801/
  current -> releases/catalog-20261221-1801    The release currently in use (a symlink)
  previous -> releases/catalog-20261221-1559   The previous release (a symlink)
  tmp/                                Files that have been fetched but have not yet passed verification; readable and writable only by the gateway user (700)
  intake-state.json                   State record (section 7)
```

The attachments of the 9 platform tables are stored under the names recorded in the manifest file, which include the directory, all under `platform/`, and not placed in any other directory (step 3 of section 6.1; decided by the platform portal session on 2026-12-30).

Only two release directories are kept on the local machine, the one currently in use and the previous one; after a new release is swapped in, older directories are deleted (before deleting a directory, verify that it is the target of neither `current` nor `previous`).

The website does not download or read the release record files in the `publications/` directory on the `data` branch of the distro repository (*Data Release Format Specification*, section 3.9).

### 5.2 The Five Files the Gateway Reads

- The locations from which the gateway reads these five files are changed to the five files under `<版本根目录>/current/`. The paths of the three site manifests can already be configured through environment variables (`DOCS_MANIFEST_PATH`, `SKILLS_MANIFEST_PATH`, `SOFTWARE_MANIFEST_PATH`); the path of the fingerprint file (currently hard-coded in `gateway/routers/runtimes.py`) and the path of the brew formula manifest (currently hard-coded in `gateway/routers/brew.py`) become configurable in the Go version.
- Swapping in is a single rename: the new symlink is first written under another name, then renamed to replace `current`. The gateway never reads a set of files that is half swapped.
- After the swap, the ingestion task accesses the gateway process's own discovery endpoint directly (`http://127.0.0.1:8098/api/discovery` on production, without going through the site server — accessing it through the site server returns a static snapshot) and verifies that the returned identifier matches the one in the new fingerprint file. If the endpoint cannot be reached or the identifiers do not match, the state is recorded as "files swapped in, discovery document not rebuilt", and this step is redone at the next verification.
- Caching: in the Go-based gateway, the caches for all five files are rebuilt whenever the file's modification time or size changes (the Python version's cache for the brew formula manifest merely expires after 5 minutes).
- Files and directories: swapped-in files have permission 644 and directories 755, and the owner is the gateway's user. Other readers, such as the site server, read them by virtue of being "readable by other users".

The current situation on production (read-only inspection on 2026-12-22): the five files are located in two directories (the three site manifests and the fingerprint file in `<平台暂存目录>/`, and the brew formula manifest in `<平台数据目录>/`), all owned by root with permission 644, and the directories are owned by root with permission 755; the gateway runs as `ohpcd`. When ingestion goes live, the release root directory must be created and its ownership handed over to `ohpcd` (section 9).

### 5.3 The 9 Platform Tables

- The platform tables are a separate batch and are updated separately; they do not affect section 5.2.
- Attachments fall into two classes (*Data Release Format Specification*, section 3.6, version 2): primary data (new only when the content has changed) and volatile data (included in every collection: the count columns, the synchronization time of each row, and two small tables whose entire contents change every time). Both classes are in every Release.
- The update uses a subcommand of the artifact-collection component (approach A in section 7.2 of the design document): it reads the verified attachments and writes the platform tables according to the existing rules. The ingestion task calls it once after verification has passed, passing it the path of the credential file through an environment variable.
- When writing the platform tables, follow the rules in section 3.6, version 2, of which two are new requirements for how writes are done from now on: `reg_packages.updated_at` is changed to the time of the write only when the row's primary data differs from the value in the platform, and rows whose primary data has not changed keep their existing value; `python_packages.uploaded_at` keeps the value in the platform when it is null in the attachment.
- The database identity is the one in *Artifact Collection Component Design*, section 5.1 (a separate identity). Granting this identity on production requires the user's approval (section 9).
- One transaction per table. Only after all 9 tables have been written is "the platform tables are now using this tag" recorded in the state record. On a midway failure, the per-table status in the state record must show how many tables are already up to date (`tables` in section 7); the tables that were not finished are redone at the next verification.
- The situation in which the update and the reporting endpoint write at the same time is handled according to the rules in *Artifact Collection Component Design*, section 5.1 (rows written by the reporting endpoint are left untouched).
- When the subcommand fails: the ingestion task records the reason, does not swap the files back, and does not retry more times than stated in section 4; the admin page must show that "the files have been swapped in, but the tables have not all been updated".

### 5.4 The Four Files That the Control Plane of the New Server Reads (Read-Only)

Architecture session, items 104 and 105: under the new approach, whether a contributor task has been completed is determined from the signed manifest. After the website has swapped in the files, the control plane of the new server reads only these four files in the release directory:

- `release.json`, `SHA256SUMS`, and `SHA256SUMS.jws.json`: the manifest file, the checksum file, and the signature file for this issue.
- `task-index.jsonl.gz`: a small index for looking up release results by task ID (*Data Release Format Specification*, section 3.8, version 2). Every Release carries it; it is complete data, not an incremental delta.

Rules:

1. Location: under `<版本根目录>/current/`, in the same release directory as the five files the gateway reads.
2. Ownership and permissions: the same as the other files — files 644, directories 755, and the owner is the gateway's user. The control plane runs as its own system user and reads them by virtue of being "readable by other users"; it does not write any of the files here.
3. How the control plane reads them: verify the three small files according to *Data Release Format Specification*, section 3.7 (verify the signature file first, then trust the manifest file based on the checksum file), then unpack the small index and look for the row with the same `task_id`. When verification fails, treat it as "not found" and write a log entry; the file is not used. When the manifest file has a `state` entry (*Data Release Format Specification*, section 3.7, version 4), it is read as usual and is not rejected because of this additional entry; the control plane does not fetch the state archive.
4. The control plane reads only the release directory that `current` points to; after a rollback (section 8), what it reads is the previous release.
5. The control plane also does not read the release record files in the `publications/` directory on the `data` branch of the distro repository.

## 6. Verification and Download

### 6.1 The Three Small Files

What is signed is the checksum file, not the manifest file (*Data Release Format Specification*, section 3.7). The order of verification:

1. **Verify the signature file**: verify `SHA256SUMS.jws.json` with the published public key (its format is the same as the signed brew manifest; `payload` is the full text of `SHA256SUMS`). If it passes, the checksum file has not been altered.
2. **Trust the manifest file**: `release.json` is trusted only if it has a line in `SHA256SUMS` and both its byte count and its SHA-256 match.
3. **Verify the content of the manifest file**:
   1. The `tag` in `release.json` equals the tag being ingested, and `repository` equals the component repository in the settings.
   2. The attachment list: the attachments listed in `files` of `release.json`, plus the three small files (`release.json`, `SHA256SUMS`, `SHA256SUMS.jws.json`), must be exactly the same as the attachments actually present in the Release, no more and no fewer. The manifest file cannot list its own byte count and checksum, so the three small files are not in `files`. The state archive is not counted in this list (*Data Release Format Specification*, section 3.7, version 4): when comparing the lists, remove `state.tar.gz` first and then compare, and do not judge it as "one attachment too many" just because it is in the Release.
      What the manifest file and the checksum file record is the attachment's name in the data package (with the directory, for example `platform/python_packages.jsonl.gz`); attachment names in the Release do not include the directory and are the segment that remains after the directory is removed (`python_packages.jsonl.gz`), and the lists are compared according to this correspondence. **The attachment name is the segment that remains after the directory is removed from the attachment's name in the data package; after being fetched, the attachment is stored under the name recorded in the manifest file (with the directory) and then verified against the checksum file** (decided in *Data Release Format Specification*, section 3.7, version 3, and not changed in version 4). When two attachments in the same Release have the same name after the directory is removed, the whole batch is rejected: they cannot be told apart when stored under the names recorded in the manifest file.
      **The state archive** (*Data Release Format Specification*, section 3.7, version 4): `state.tar.gz` is the state saved by this run of the pipeline and is used only by the pipeline's next run to retrieve state. Accordingly, the manifest file `release.json` has one additional entry, `state` (after `files`, recording its name, byte count, and SHA-256); it is not listed in `files` and not listed in `SHA256SUMS`. The ingestion task fetches only the attachments listed in `files` and the three small files: it does not download `state.tar.gz`, does not verify it, and does not check whether it is present (when the manifest file has a `state` entry but the Release does not have this attachment, detecting that is the responsibility of the component's verification program). The manifest file is not rejected because of the additional `state` entry when it is read. Releases published before version 4 have neither this entry nor this attachment and are ingested as usual. The rule that "names are mutually distinct after the directory is removed" still counts it: when the manifest file has a `state` entry, `files` must not contain an attachment whose name after the directory is removed is `state.tar.gz`; if it does, the whole batch is rejected.
   3. Local paths and directory names: the storage location is the path built under the release directory from the name recorded in the manifest file (with the directory); no segment may be `..`, no segment may contain a backslash or a null byte, and the whole path must not be absolute; the attachment name (the segment remaining after the directory is removed) must not be `.` or `..` and must not contain a path separator. The tag must conform to the format that starts with `catalog-`.
   4. Ingestion proceeds as usual even when the manifest file has no record of the `data` branch: the first version of the pipeline does not push the `data` branch and the manifest file has no `data_branch` entry; pushing the `data` branch is put into the plan for later, and at that time this rule will be used for verification.
4. **Verify the remaining attachments**: verify them against `SHA256SUMS` and `release.json` (section 6.3).

If any step fails, the whole batch is rejected.

### 6.2 Download

- Routes (architecture session, item 101, section 2, point 3, and item 106):
  - The three small files and the volatile-data attachments use the direct connection to the Release (route ①); they are all small files.
  - Primary-data attachments (those among the files the website needs that are primary data, and the primary-data attachments of the 9 platform tables) are fetched from AtomGit by ID first (route ③, with an address of the form `raw.atomgit.com/<仓库>/blobs/<编号>/<文件名>`, where the ID is taken from the `data_blob_sha` of this entry in `release.json`); when route ③ cannot fetch it, the direct connection to the Release is used.
  - The jsDelivr route is not used by the website.
- Whichever route a file is fetched over, its content is verified against the signed checksum file.
- Until signature verification has passed, downloaded content is treated as untrusted data: it is kept in the temporary directory (700), is not executed, and is not parsed into code; only after verification passes is it moved into the release directory.
- Resuming after an interruption: HTTP range requests are used, and progress is recorded on disk. With a direct connection to the Release, the attachment's address redirects to a signed, time-limited address; after an interruption, a new request must be made to the original address to obtain a new redirect address before resuming, and the redirect address obtained the previous time must not be reused.
- When fetching from AtomGit, if one attempt fails (a timeout or a status code other than 200), it switches to the direct connection and retries; the attempt counts as failed only if both fail.
- The hourly verification uses the GitHub API, which allows 60 requests per hour per source address when no credentials are sent. The ingestion task must recognize the response to exceeding the limit (status code 403 with `x-ratelimit-reset`): wait until the next round at the time it gives, rather than treating it as a failure and retrying.

### 6.3 Verifying Each File

For each file: the SHA-256 matches the one given in `SHA256SUMS`; the byte count matches the one given in `release.json`. The attachments of the platform tables are additionally checked for row count: it must equal the `rows` of this entry in `release.json`. If any of them does not match, the whole batch is rejected: the files for this run in the temporary directory are deleted, a log entry is written, and nothing is swapped in.

Measurements of the two routes on production (2026-12-22, platform portal session, item 61): the direct connection is slow and its speed varies (about 8 to 25 KB per second, and the first connection may time out); fetching from AtomGit by ID runs at about 3 to 4 MB per second. Therefore, when only small files use the direct connection, the time of one update is spent mainly on fetching the primary-data attachments from AtomGit.

## 7. State Record

The state record is a small file (`<版本根目录>/intake-state.json`); each change is first written to another file and then renamed over the original. It is not lost when the gateway restarts. Both the query endpoint and the scheduled task list read it.

| Field | Meaning |
|---|---|
| `current_tag`, `current_applied_at` | The tag currently used by the five files the gateway reads, and the time it was swapped in |
| `previous_tag` | The previous release (used when rolling back) |
| `latest_release` | The tag and publication time of the latest Release (updated on each verification). For information only, not treated as an anomaly: no Release is created when the primary data has not changed, so two issues may be far apart |
| `last_run_success_at` | The time the most recent successful run ended. On each hourly verification, the GitHub workflow runs API `GET /repos/<component repository>/actions/workflows/<workflow file>/runs?status=success&per_page=1` is queried once (the component repository is the value of `ARTIFACTS_DISTRO_REPO` and the workflow file is the value of `ARTIFACTS_WORKFLOW_FILE`), and the `updated_at` of the first entry returned is taken. When the run records cannot be fetched (the API is unreachable, or the rate limit is exceeded), the pipeline is not judged as stalled on that basis: the previously recorded value is kept and this verification is recorded as failed (the same rule as for querying the latest Release). When the repository has no successful run yet, it is empty; then `stalled` is false and the admin page states "no successful run yet" |
| `last_check_at`, `last_check_result` | The time and result of the most recent verification (a new tag was found, there is nothing new, or verification failed, with the reason) |
| `last_intake` | The most recent ingestion: tag, start and end times, result (completed, failed, or not swapped in), and reason |
| `in_progress` | The tag currently being ingested, its start time, and for each file the number of bytes fetched so far and the total number of bytes; empty when no ingestion is in progress |
| `tables` | The 9 platform tables: which tag all 9 tables are using and the time of the update; the status of each table individually (not updated, updated, update failed with the reason, and the number of rows written) and its time |
| `stalled` | Whether the pipeline has stalled: true when `last_run_success_at` is more than `ARTIFACTS_STALL_SECONDS` (suggested: 36 hours) ago; false when the repository has no successful run yet (see `last_run_success_at`). When it is true, this is flagged both in the response of the query endpoint and in the scheduled task list, and the admin page states "no successful run for 36 hours" |
| `discovery_rebuilt` | Whether, after the swap, the discovery document was rebuilt and its identifier was verified |

Rules:

1. `current_tag` is changed only after the five files have been swapped in; the tag in `tables` is changed only after all 9 tables have been written.
2. If the state record contains `in_progress` when the gateway starts, fetching resumes from the progress recorded on disk (provided the files in the temporary directory are still there); if the files in the temporary directory are gone, this Release is fetched from the beginning.
3. If the state record cannot be parsed, the ingestion task is not enabled and writes a log entry; it does not overwrite the files currently in use on the assumption that "nothing has been ingested yet".

## 8. Rollback

1. The five files the gateway reads: change the `current` link to point to the previous release (a single rename), then redo the rebuild of the discovery document and the identifier verification; `previous` and `current` are swapped. No re-download is needed. The four files the control plane reads switch to those of the previous release along with the release directory.
2. The platform tables: update them once more using the attachments of the previous Release. This requires that in every Release the attachment of each table is the complete data of that table, not an incremental delta (this is already stated in *Data Release Format Specification*, section 3.6, version 2).
3. Rollback is an administrative action: the rollback procedure and its verification are written into the going-live materials, and an entry is made in the work log both before and after the rollback.
4. When there is no previous release either (the very first ingestion fails): the website continues to use the original files on production — therefore, until the first ingestion succeeds, the files in their current locations are not deleted and the old export is not disabled.

## 9. What Must Be Done to Go Live

In order:

1. **Create the directories**: create the release root directory, make the five files in their current locations, with their current content, into the first release directory, and point `current` to it; hand over ownership of the directories and files to the gateway's user. This is the step "change ownership and permissions on the day of cutover" and requires the user's approval.
2. **Settings**: write them into a separate section of unit settings as described in section 3; do not enable the ingestion task yet.
3. **Credentials**: generate the webhook secret on production and write it into the secrets table through the platform's secure storage management interface (under the name `ARTIFACTS_WEBHOOK_SECRET`); create a separate credential file for the component's subcommand (owned by the gateway's user, permission 600).
4. **Database identity**: grant on production the database identity described in *Artifact Collection Component Design*, section 5.1 (reading and writing the 9 tables, using the public schema, creating temporary tables, and querying, using, and setting values on three sequences). Requires the user's approval.
5. **The component's program**: pin a version and install it at the fixed location on production `/opt/ohpcd-artifacts/bin/ohpcd-artifacts` (decided by the platform portal session on 2026-12-30; which version to use is not yet decided; section 13, item 4), to be run by the gateway's user; after installation, verify it against the SHA-256 in the release notes. When the component's repository is public, it is taken from the published attachment; when it is not public, it is copied to production via scp.
6. **Add the webhook in the GitHub repository's settings**: the URL is the address of the endpoint that receives release notifications, via the official domain, and the secret is the one generated in step 3; choose JSON as the content type; select only the `release` event. Adding the webhook requires administrator permission on the repository. When the webhook is added, GitHub sends a verification request; the ingestion task's log must show that it was handled correctly (signature verification passed, the event type is not `release`, and nothing was done).
7. **The first ingestion**: enable the ingestion task, trigger a verification manually (or wait for the next round), and check the state record: a new tag was found, the ingestion completed, `current_tag` is the new tag, the discovery document was rebuilt, and all 9 tables in `tables` are updated.
8. **Disable the old ones** (requires the user's approval): disable the four old timers (`ohpcd-collector`, `ohpcd-catalog-export`, `ohpcd-brew-sync`, `ohpcd-support-sync`) and the unit of the old export; disable the internal trigger endpoints (`POST /api/internal/registry/sync` and `POST /api/admin/scheduler/tasks/cnb-sync/trigger`: when a request arrives, they state that the pipeline has taken over) and the background verification of the reporting endpoint; remove these four entries from the scheduled task list and add an entry for the ingestion task. Until the three site manifests are put into the pipeline, the part of the old export that generates the three site manifests cannot be stopped yet (design document, section 7.4).
9. **Verify**: the ingestion task's status on the admin page is normal; the three site manifests, the brew formula page, and the discovery document are all up to date; the row counts of the 9 platform tables match the row counts in the attachments; there are no persistent errors in the logs.

## 10. The "Data for Each Platform Table" Section

This section is section 3.6 of *Data Release Format Specification*; it is the responsibility of the artifact-collection session and is currently at version 2 (workspace commit `39889391`). The platform side's requirements have all been written into that section; where this document disagrees with it, that section prevails. The requirements are:

1. In every Release, the attachment of each table is the complete data of that table, not an incremental delta.
2. The column names of each table match the columns in the platform table; the type of each column and how nulls are written (the format and time zone of time columns, Boolean values, and how JSON columns are serialized) are stated explicitly.
3. Which columns form the unique key (or primary key) of each table is the same as in the tables in *Artifact Collection Component Design*, section 5.1.
4. How rows written by the reporting endpoint are recognized, so that they are left untouched during updates.
5. The deletion rules and safeguards (for example, do not delete when the number of packages in the list is less than 60% of the number in the database) are the same as the rules by which the component currently writes the platform tables.
6. When the number fetched for a count column is 0, the existing number is kept; `python_packages.uploaded_at` keeps the value in the platform when it is null in the attachment.
7. The row count, byte count, and SHA-256 of each attachment are written into the signed manifest file and checksum file.
8. This section has its own version number; when the columns, unique keys, or deletion rules of the platform tables are to be changed, this section is changed first and then the programs.

## 11. Placement in the Go-Based Gateway

- The ingestion task is a separate module; if it is enabled when the gateway starts, it registers the hourly verification.
- The hourly verification must be performed by only one process: when the gateway has multiple worker processes, only the process holding the leader lock registers and runs this item (worker processes that are not the leader also register an item but do not run it, following the approach on the Python version's branch `artifacts-component`).
- Downloads wait on the network in goroutines and do not occupy the threads that handle requests; errors in a goroutine are caught by the module and do not propagate outward.
- The endpoint that receives release notifications is in the gateway; after signature verification passes, the tag is handed to the ingestion task in the same process.

## 12. Test Cases

After implementation, verify the cases one by one; for each case, write down the time and result of the verification. Cases marked "test machine" are performed on the test machine; cases marked "production" are performed when going live.

### 12.1 Endpoint That Receives Release Notifications

| ID | What is verified | How | Expected result |
|---|---|---|---|
| A1 | Correct signature, `release` event, `action` is `published`, correct repository and tag | Compute the signature with the secret and send | 202; the tag being ingested appears in the state record; the response arrives within 10 seconds |
| A2 | Incorrect signature | Compute the signature with a different secret, or alter the request body before sending; or send when the secrets table has no `ARTIFACTS_WEBHOOK_SECRET` row | 401; the state record is unchanged; there is one line in the log (the secret is not written). When the secrets table has no such row, the hourly verification runs as usual |
| A3 | The event type is not `release`, or `action` is not `published` | Send a `push` event, or `action` equal to `edited` or `deleted` | 200; nothing is done |
| A4 | The repository is not the distro repository | Replace `repository.full_name` in the request body with a different one | 200; nothing is done |
| A5 | The tag does not conform to the format, or the release is a draft or a pre-release | Replace the tag with `v1`; replace `release.draft`, `release.prerelease` with true | 200; nothing is done |
| A6 | The same tag is sent twice | Send the A1 request twice in a row | The second time gets 200; it is ingested only once (there is only one in-progress record in the state record) |
| A7 | A notification arrives again for the tag currently being ingested | Send it once more while an ingestion is in progress | 200; it is not ingested again |
| A8 | The request body cannot be parsed | Send content that is not JSON | 400 |
| A9 | The verification request GitHub sends when the webhook is added | Add the webhook in the repository settings when going live | The log shows that signature verification passed and no action was taken |
| A10 | The response to the notification is not held up when the download is slow | Make the download wait for 1 minute and send a notification at the same time | The response still returns within a few seconds |

### 12.2 Query Endpoint and Scheduled Task List

| ID | What is verified | How | Expected result |
|---|---|---|---|
| B1 | Permissions | Call it once each without login, as a regular user, and as an administrator | The first two get 401 or 403; the administrator gets 200 |
| B2 | Each field of the state record | Call it after one ingestion | All the fields in section 7 are present; `current_tag` matches the release that was swapped in |
| B3 | The flag for a stalled pipeline | Change `last_run_success_at` to 36 hours ago (test machine) | `stalled` is true; this item is also flagged in the scheduled task list |
| B4 | No credential content | Inspect the response and the logs | No secrets and no credential content other than the path of the credential file |
| B5 | Scheduled task list | Call `GET /api/admin/scheduler/tasks` | There is an entry for the ingestion task; after the old ones are disabled, the four entries are gone |

### 12.3 Ingestion and Verification

| ID | What is verified | How | Expected result |
|---|---|---|---|
| C1 | A normal ingestion | Create a Release on the test machine (or a stand-in) and trigger a verification | The files are fetched and verification passes; `current` points to the new release directory; `previous` points to the previous one |
| C2 | The tag or repository in the manifest file is wrong | Change the tag or repository in `release.json` to something else and regenerate the checksum file and signature according to sections 3.6 and 3.7 (when the stand-in can sign) | The whole batch is rejected; the reason is recorded; `current` is unchanged. When the stand-in cannot sign, the modified `release.json` fails at step 2 and the result is the same |
| C3 | The attachment list does not match | The Release has one attachment too many or one too few (including the three small files; one extra state archive does not count, see C22) | Same as C2 |
| C4 | Unsafe attachment name | Change the name recorded in the manifest file so that it starts with `/` or contains `..` or a backslash (when the stand-in can sign); or give one attachment in the Release a name containing a path separator | Same as C2; no file is written outside the temporary directory |
| C5 | The SHA-256 of some file is wrong | Change one byte | Same as C2 |
| C6 | The signature of the checksum file is wrong | Sign with a different private key; or alter `SHA256SUMS` without re-signing | Same as C2 (fails at step 1) |
| C7 | It is not recorded that both sides have been pushed | Remove one entry from `data_branch` in `release.json` (when the stand-in can sign) | Same as C2 |
| C8 | The manifest file is not in the checksum file, or does not match | Remove the `release.json` line from `SHA256SUMS`, or alter it (when the stand-in can sign) | Same as C2 (fails at step 2) |
| C9 | Only changed attachments are fetched | Two Releases in a row, where the second changes the data of only one table | Only that one attachment is downloaded the second time (volatile-data attachments are downloaded every time) |
| C10 | Resuming after an interruption | Stop the gateway in the middle of a download and start it again | Fetching resumes from the breakpoint instead of starting over; the progress in `in_progress` matches the files on disk |
| C11 | The redirect address of the direct connection expires | Wait after fetching halfway until the redirect address expires, then continue | Fetching resumes after a new request is made to the original address |
| C12 | Route ③ cannot fetch | Make the AtomGit address time out | It switches to the direct connection; the fetched file passes verification |
| C13 | The GitHub API rate limit is exceeded | Make the verification request receive 403 with `x-ratelimit-reset` | It waits until the given time; the state record does not record it as failed |
| C14 | One update exceeds the total time limit | Make the download slower than the limit (lower the limit on the test machine) | The five files are swapped in first; the platform tables are updated the next time; this can be seen in the state record |
| C15 | An error does not bring down the gateway | Cause an error in the ingestion goroutine | The gateway responds as usual; the error is in the log; the run is redone at the next verification |
| C16 | Only one is ingested at a time | Discover a newer tag while an ingestion is in progress | It is queued and ingested after the previous one is finished |
| C17 | Untrusted content is not executed | Put an executable file among the attachments | Before verification passes it is only kept in the temporary directory and is not executed |
| C18 | State is not lost when the gateway restarts | Restart the gateway after an ingestion completes | The state record is the same as before the restart |
| C19 | The row count of a platform table's primary-data attachment is wrong | Make the `rows` of one entry in `release.json` differ from the attachment's row count (when the stand-in can sign) | The whole batch is rejected; the reason is recorded |
| C20 | Volatile-data attachments are fetched every time | Two Releases in a row with the same primary data | The volatile-data attachments are still downloaded the second time; the volatile columns in the platform tables are up to date, and `reg_packages.updated_at` is unchanged |
| C21 | The same name after removing the directory | List two names in the manifest file that differ only in directory (for example `a/x.jsonl.gz` and `b/x.jsonl.gz`), with two attachments of the same name accordingly in the Release (when the stand-in can sign); when the manifest file has a `state` entry, list in `files` an attachment whose name after removing the directory is `state.tar.gz` (when the stand-in can sign) | Same as C2 |
| C22 | The Release carries a state archive (*Data Release Format Specification*, section 3.7, version 4) | Use a Release with a state archive in the test data: the Release has `state.tar.gz` and the manifest file has a `state` entry (when the stand-in can sign, generate the manifest file, checksum file, and signature according to section 3.7, version 4); trigger a verification | Ingestion and verification pass as usual, with the same result as C1; `state.tar.gz` is not downloaded (it is absent from the download records, and the file is absent from both the temporary directory and the release directory) |
| C23 | A Release published before version 4 (without a state archive) | Use a Release in the test data whose manifest file has no `state` entry and which has no `state.tar.gz` in the Release; trigger a verification | It passes as usual, with the same result as C1 |

### 12.4 Swapping In and the Discovery Document

| ID | What is verified | How | Expected result |
|---|---|---|---|
| D1 | Swapping in with a single rename | Read the five files repeatedly while the swap is taking place | The five files that are read always belong to the same release, never half new and half old |
| D2 | Rebuild of the discovery document | Check the discovery endpoint after the swap | The returned identifier matches the new fingerprint file |
| D3 | The discovery endpoint cannot be reached | Make the discovery endpoint time out (test machine) | The state record records it as not rebuilt; it is redone at the next verification |
| D4 | Ownership and permissions of the files | Inspect the directories and files after the swap | Directories 755, files 644, owner is the gateway's user; other users can read them |
| D5 | Only two releases are kept | Perform three ingestions in a row | Only two directories remain, the one currently in use and the previous one |
| D6 | The control plane reads the four files on a read-only basis | After the swap, read `release.json`, `SHA256SUMS`, `SHA256SUMS.jws.json`, and `task-index.jsonl.gz` in the release directory as the control plane's system user; then try to write a file into the directory | All four files can be read; the write does not succeed |
| D7 | Looking up a release result by task ID | The control plane verifies the three small files and unpacks the small index as described in section 5.4, and looks up a known task ID | Verification passes; the corresponding row is found; after `SHA256SUMS` is altered, verification fails and the file is not used |
| D8 | After a rollback the control plane reads the previous release | Roll back once, then read as in D7 | What is read is the four files in the previous release directory |

### 12.5 Updating the Platform Tables and Rollback

| ID | What is verified | How | Expected result |
|---|---|---|---|
| E1 | All 9 tables are updated | Use PostgreSQL 16 and the component's subcommand on the test machine | One transaction per table; all 9 tables are updated; the tag in `tables` is the new one |
| E2 | A midway failure | Make the write of the 5th table fail | The first 4 tables are updated and from the 5th on they are not updated; the tag in `tables` is unchanged; the reason is in the logs and the state record |
| E3 | Credentials do not go into command arguments or logs | Inspect the process's arguments and environment variables while the subcommand is being called, and inspect the logs | The arguments contain neither the path of the credential file nor any credential content; the path of the credential file is passed to the subcommand only through an environment variable; the logs contain no credential content |
| E4 | Rows written by the reporting endpoint are not modified | First write a row through the reporting endpoint, then update the platform tables | The row is retained |
| E5 | Rolling back the five files | Trigger a rollback | `current` points to the previous release; the discovery document is rebuilt; `current_tag` in the response is the previous one |
| E6 | Rolling back the platform tables | Trigger a rollback | The 9 tables are updated again with the attachments of the previous Release; the tag in `tables` is the previous one |
| E7 | The website works as usual when the first ingestion fails | Deliberately use an incorrect signature for the first ingestion after going live | The gateway still reads the files in their original locations; the site works as usual |

### 12.6 At Going Live (Production)

| ID | What is verified | Expected result |
|---|---|---|
| F1 | The settings take effect | The state record and the logs show that the ingestion task runs with the configured values; no credentials are shown |
| F2 | GitHub's "last delivery" is successful after the webhook is added | On the webhook page of the GitHub repository settings, the last delivery is green |
| F3 | The first ingestion | The items in section 9, step 7 |
| F4 | After the old ones are disabled | The four entries are absent from the scheduled task list; the old export has not run again; the three site manifests and the brew formula manifest are updated after a new Release |
| F5 | Inventory of credentials and secrets | Before and after the cutover, verify against the inventory that nothing is missing (compare only counts and fingerprints) |

## 13. Undecided Matters

1. The endpoint paths, setting names, and directory locations are suggestions (section 1); once the backend rewrite session has decided them, the version of this document is updated.
2. The name of the distro repository on GitHub (`ARTIFACTS_DISTRO_REPO`): the architecture session will announce it after the user has decided the pipeline's P1 and P2.
3. What the subcommand of the component that updates the platform tables is called and how it is invoked is decided by the artifact-collection session. One place already decided: when it is invoked, the path of the credential file is handed to the subcommand through the environment variable `OHPCD_DB_CREDENTIAL_FILE` (rule 1 of section 3, decided on 2026-12-31); the name and arguments of the subcommand will be written into this document once its development task has decided them.
4. How the component's program gets to production (section 9, step 5): the route is decided (2026-12-29, *Artifact Collection Pipeline and Release Design*, sections 7.5 and 10.1) — when the repository is public, it is taken from the Release attachments published publicly by the component repository; when it is not public, it is copied to production via scp at going-live time; the component's repository is already public, so the former applies. The installation location is decided (2026-12-30, platform portal session): `/opt/ohpcd-artifacts/bin/ohpcd-artifacts`; the operation that puts it into production sets it accordingly (step 5 of section 9). One place not yet decided: which version to use (no formal release with the subcommand that updates the platform tables has been published yet; the version number awaits the user's decision).
5. How many history entries are retained (section 2.2): decided (2026-12-30, platform portal session) — the most recent 200 entries are retained, counted by number of entries; the hourly verification that finds "no new release" does not record a history entry.
6. How a stalled pipeline is detected (decided in version 5 on 2026-12-29, based on the chief architect's architecture alignment note, OPE-237): judged from how long ago the last successful run was, no longer from Releases — no Release is created when the primary data has not changed and there is no upper limit to the gap between two issues, so looking only at the publication time would take "no change" as "stalled". The settings `ARTIFACTS_STALL_SECONDS` (36 hours) and `ARTIFACTS_WORKFLOW_FILE` are in section 3; `last_run_success_at` and `stalled` in the state record are in section 7.
