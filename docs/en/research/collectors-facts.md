# Collection Code for Language-Runtime Artifacts and Third-Party Libraries: Fact Notes

[English] | [简体中文](../../research/collectors-facts.md)

- Research time: 2026-12-20 22:52 to 23:23 (`date` printed `2026-12-20 22:52:45` and `2026-12-20 23:23:32 +0800`).
- Code baseline: the platform repository `ECS/` is a standalone git repository nested in the workspace, with HEAD at `0a31476`; for the files under `ECS/backend/` cited in this document, `git status --short` prints nothing for these paths. The Go repository's HEAD is `ebc1eaa`.
- Path conventions: unless noted otherwise, paths are relative to the workspace root (the repository `<私有工作区仓库>`); "the Go repository" refers to the `ohpcd-platform-go` repository in the `ohpcd-system` directory, which is a sibling of the workspace. Sources are written as "path:line". When only ":line" is given without a file, it refers to the file mentioned most recently earlier in the same line (this may be a bare file name, e.g. `084_support_sync.sql`); when no file appears earlier in the same line, it refers to the file named in the heading of the enclosing subsection (for the tables in Section 2 this is `ECS/backend/shared/schema_pg.sql`; migration script file names are under `ECS/backend/migrations/`; the unit files in Section 4.4 are under `ECS/_archive/ops-history/systemd/`).
- Line-count conventions: "total lines" is the number of newline characters in the file; "non-empty non-comment lines" are lines that do not start with `#` and are not blank, with docstrings counted among them.
- Method: read-only. No collection script, platform backend code, or test was run (a temporary script was used only to verify the sources cited in this document); no server or database was connected to; the credential file listed in the task was not opened, and no file under the `ECS/_ops/` directory was read; no environment variable value was read; the `20261218/` directory was not read. Network access was used only for the 5 pages listed in Section 7.
- Another research document, `dev/backend-go/调研/采集器脚本-调研.md`, was written at platform repository HEAD `b5cb3d8`; the line numbers in this document follow `0a31476`, the commit actually read this time.

## Conclusions First

1. The code that writes these tables is in three places: the scheduled script `ECS/backend/collector/support_sync.py` writes `python_support`, `python_support_daily`, `npm_packages`, `npm_daily`, and `support_sync_state`; `ECS/backend/collector/hot_packages.py` writes `hot_packages_stats`; and `ECS/backend/gateway/services/cnb_sync_service.py` in the gateway process writes `python_packages` and `reg_packages`. `ECS/backend/collector/registry_collector.py` writes `reg_packages` through the gateway's `registry_repo`. `brew_sync.py` only writes one JSON file and `package_classifier.py` is a pure-function library; neither writes the database.
2. No non-test code anywhere in the repository writes the `python_wheels` table; non-test code reads it in only one place (the package detail endpoint).
3. CNB synchronization runs in the gateway process as an in-process periodic task with a default interval of 21600 seconds (6 hours) and has no command-line entry point; by default it synchronizes only the two types `conan` and `pypi`; deleting old data is enabled by default only for `pypi`.
4. The rule that rows whose source is the report endpoint are not overwritten appears only where `support_sync.py` writes `python_support`, and it protects only the two columns `flag` and `success_date`; `version` and `last_seen` in the same statement are still rewritten, and `category` is also rewritten when the new value is not `other`. When the report endpoint writes rows itself, it does not distinguish by source, always overwrites, and writes `source` as `api_report`.
5. The "Adapted Python Versions" column added at the end of the upstream support list table is currently not read: the parsing function takes only the first 5 cells of each row.
6. The Go repository contains no Go implementation of this collection code; `backend-go/` and `portalapi/` contain only endpoint code that reads these tables. The Go repository's `backend/` directory is a copy of the Python backend and contains the same Python collection scripts.
7. The statement in `ECS/backend/gateway/routers/report.py` that writes `python_packages` after verifying against the artifact registry has two places that do not match the current CREATE TABLE statement: the conflict column is given as `name`, whereas the table's unique constraint is `(name, version)`; and the INSERT statement does not supply the `category` column, which is NOT NULL and has no default value. The actual behavior of these two places at runtime was not verified (see Section 7).

## 1. Facts About Each of the Six Collection Scripts

### 1.1 `ECS/backend/collector/support_sync.py`

803 lines in total, 700 non-empty, 666 non-empty non-comment.

**Entry point and command-line arguments**

- The entry point is `python -m collector.support_sync`, which can take `--only python` or `--only npm`; without arguments, both sources are processed (`:22-25`, `:763-766`, `:777`, `:783`).
- Whether or not `--only` is given, popular-artifact collection is called once at the end of the flow (`:789-796`).
- The file header states that it is triggered at 04:40 by the systemd timer `ohpcd-support-sync.timer` (`:1`).

**External addresses read**

The environment variable names and the default addresses in the code are listed below; no environment variable value was read.

| Purpose | Environment variable name | Default address in code | Source |
|---|---|---|---|
| Python support list (Markdown) | `OHPCD_SUPPORT_LIST_URL` | `https://ohos-python.github.io/ohos-python-support-list/support_list.md` | `:51-54` |
| npm search API | `OHPCD_NPM_SEARCH_URL` | `https://registry.npmjs.org/-/v1/search` | `:55-57` |
| Directory listing of the no-adaptation-needed list on GitHub | `OHPCD_GH_CONTENTS_URL` | `https://api.github.com/repos/ohos-ports/ohos-compatible-packages/contents/data` | `:61-64` |
| Raw file base URL of the same list | `OHPCD_GH_RAW_BASE` | `https://raw.githubusercontent.com/ohos-ports/ohos-compatible-packages/main/data` | `:65-68` |
| Base URL of the category files | `OHPCD_PY_CATEGORY_BASE` | `https://raw.githubusercontent.com/ohos-python/ohos-python-support-list/main/data/categories` | `:200-204` |

- Fixed parameters of the npm search: the search term is the quoted `"@ohos-ports"`, with 250 results per page and the starting offset increasing page by page (`:58-59`, `:357-361`).
- There are 8 category files in total, with the file names `ai-ml`, `data-science`, `database`, `dev-test`, `office`, `other`, `system-cloud`, and `web-network` plus `.json` (`:205-208`, `:336`).
- No-adaptation-needed list: the directory listing is fetched first, and then, for each `.jsonl` file, the `download_url` from the response is used; when that field is absent, the address is assembled as "base URL/file name" (`:393-400`).
- The only request headers are `User-Agent: ohpcd-support-sync/1.0` and `Accept: application/json`; no credential is sent (`:72`, `:751-756`).
- It also reads this database's `python_packages` (`name` and `version`; `:653-661`) and the two tables `python_support` and `npm_packages` (to compute the daily snapshots; `:494-507`, `:587-599`).

**Tables, columns, and how they are written**

| Table | Method | Columns | Source |
|---|---|---|---|
| `python_support` | INSERT; on conflict by `name`, UPDATE | Insert: `name`, `version`, `flag`, `success_date`, `category`, `first_seen`, `last_seen`. Update: `version`, `flag`, `prev_success_date`, `success_date`, `category`, `last_seen` | `:443-479` |
| `python_support` (artifact-registry supplemental rows) | INSERT; on conflict by `name`, UPDATE | Insert: `name`, `version`, `flag` (fixed `'是'`), `success_date` (fixed NULL), `category`, `source` (fixed `'registry_only'`), `first_seen`, `last_seen`. Update: `version`, `last_seen` | `:672-685` |
| `python_support` | DELETE | Delete condition: `source = 'registry_only'` and `name` not in `python_packages`; executed on every run | `:687-692` |
| `python_support_daily` | INSERT; on conflict by `date`, UPDATE | `date`, `total`, `native`, `pure`, `in_progress`, `new_rows`, `newly_succeeded` | `:490-517` |
| `npm_packages` | INSERT; on conflict by `name`, UPDATE | Insert: `name`, `version`, `type`, `is_platform_binary`, `published_at`, `first_seen`, `last_seen`. Update: `version`, `type`, `is_platform_binary`, `published_at` (the old value is kept when the new value is null), `last_seen` | `:550-567` |
| `npm_packages` | DELETE | Delete condition: `type = 'adapted'` and `name` does not start with `@ohos-ports/`; executed each time after the npm packages have been written | `:568-573` |
| `npm_daily` | INSERT; on conflict by `date`, UPDATE | `date`, `adapted_total`, `adapted_main`, `adapted_platform`, `compatible`, `new_adapted` | `:583-606` |
| `support_sync_state` | INSERT; on conflict by `key`, UPDATE | `key`, `value`; the key names are `python_last_sync_at` and `npm_last_sync_at` | `:622-634`, `:75-76` |

- The criterion for "in the artifact registry" (used for the daily snapshots): a row with the same name exists in `python_packages`, and at least one of `uploaded_at` and `registry_address` is non-null (`:414-420`).
- The daily snapshots count only rows seen on the current day (`last_seen` not earlier than the current day; `:507`, `:599`); the date is the UTC date (`:174-179`).
- Artifact-registry supplemental rows: the package names taken are those "present in `python_packages` but absent from `python_support`" (`:655-659`); this query has no ordering and does not filter by `uploaded_at` or `registry_address`.

**Source protection**

- When `python_support` is updated, if the existing row's `source` is `api_report`, `flag` and `success_date` keep their old values (`:455-459`, `:468-472`).
- In the same UPDATE statement, `version` is rewritten unconditionally (`:451`); `category` is rewritten when the new value is not `other` (`:473-477`); `last_seen` is rewritten unconditionally (`:478`); the `source` column is not in the update list (`:450-478`).
- `npm_packages` has no `source` column, and updates do not distinguish by source (`:558-564`).

**Handling of failures**

- HTTP retries: transport errors and 5xx responses are attempted at most 3 times, with waits of 1 and 2 seconds between attempts (`:70`, `:113-118`, `:133-137`); for 429, up to 5 more retries are made, waiting 5, 15, 45, and 135 seconds, and `Retry-After` from the response header is used when it is larger (`:119-132`); other 4xx responses are not retried and are raised directly (`:138-139`).
- Category files: a failure on a single file only logs a warning and the file is skipped, with 0.3 seconds between files (`:334-345`).
- npm search: 0.8 seconds between pages (`:377`); at most 100 pages (`:60`, `:372-375`); of the search results, only packages whose names start with `@ohos-ports/` are kept (`:366-367`).
- Empty results: when the support list parses to 0 rows, an exception is raised, at which point nothing has been written to the database (`:703-704`); when the npm adapted search results are empty, an exception is raised, at which point none of the npm tables has been written (`:728-729`).
- Database writes: each write function opens its own session and commits (`:482`, `:518`, `:574`, `:609`, `:634`, `:693`). The session is rolled back when an exception occurs inside the block (`ECS/backend/shared/db.py:205-210`); writes already committed before that are not rolled back.
- The Python source runs in this order: update the support list, merge the artifact-registry supplemental rows, write the daily snapshot, write the state key (`:709-714`). If a step fails midway, the earlier writes stay in the database and the state key `python_last_sync_at` is not updated.
- Main flow: the Python source and the npm source are each wrapped in their own exception handler, and a failure only logs and sets the exit code to 1 (`:777-788`, `:798`); popular-artifact collection has a separate exception handler of its own, and a failure there only logs and does not affect the exit code (`:789-796`).
- There is no cleanup after a failure; the next run executes the INSERT, UPDATE, and two DELETE statements above again.

**Platform modules depended on**

- `shared.dialect`: `ts_cmp` (imported at top level; `:43`), `is_pg` (`:145`, `:161`, `:176`).
- `shared.timeutil`: `parse_iso_utc` (`:164`), `now_iso_utc` (`:170`).
- `shared.db.get_session` (`:427`, `:487`, `:535`, `:579`, `:623`, `:649`). `shared/db.py` itself imports the gateway's configuration loader (`ECS/backend/shared/db.py:26`).
- `collector.hot_packages.collect_hot_packages` (`:792`).
- Third-party libraries: `httpx`, `sqlalchemy` (`:40-41`).

### 1.2 `ECS/backend/collector/registry_collector.py`

319 lines in total, 254 non-empty, 235 non-empty non-comment.

**Entry point and command-line arguments**

- There are no command-line arguments. The entry point is `python -m collector.registry_collector`, which always calls `collect_all` with `ConanClient(remote="ohpcd")` (`:313-319`); alternatively, the module can be imported and `collect_all(client=..., fetch_info=False)` called (`:10-12`, `:253-257`).
- A file comment states that the entry point corresponds to `ohpcd-collector.service` (`:314`).

**Reads**

- It reads no HTTP endpoint and uses no environment variables. The data comes from invoking the `conan` command line locally through a subprocess: `conan list * -r ohpcd -f json`, with a 600-second timeout (`:163-167`, `:318`).
- When `fetch_info` is true, `conan graph info <名>/<版本> --format json` is called once more for each package, with a 60-second timeout (`:178-186`); it defaults to false (`:256`).
- A `RuntimeError` is raised when the `conan` executable is not found on the local machine (`:44-45`).

**Tables, columns, and how they are written**

- Writes `reg_packages`. This script does not write SQL itself; instead it assembles a `PackageUpsertInput` and calls `gateway.services.registry_service.bulk_upsert` (`:267`, `:304`), and the SQL is then executed by `ECS/backend/gateway/repositories/registry_repo.py`.
- Fields assembled: `name`, `version`, `category` (from `classify(name)`), `license`, `homepage`, and `deps` (`:289-298`). `description`, `pull_count`, `web_url`, `pusher`, and `registry_address` are not passed.
- `registry_repo.upsert_package` first looks up an existing row by `name` plus `version` (`ECS/backend/gateway/repositories/registry_repo.py:185`):
  - Existing: `UPDATE reg_packages SET category, license, homepage, description, deps, pull_count, web_url, pusher, registry_address, updated_at`; for the last four of these columns the old value is kept when the new value is null; the five columns `category`, `license`, `homepage`, `description`, and `deps` are overwritten directly with the values passed in this call, and the `license` and `homepage` passed by the collection script are null (`ECS/backend/gateway/repositories/registry_repo.py:188-220`).
  - Absent: `INSERT INTO reg_packages (name, version, category, license, homepage, description, deps, pull_count, web_url, pusher, registry_address, synced_at, created_at, updated_at)`, where 0 is written for `pull_count` when it is null (`ECS/backend/gateway/repositories/registry_repo.py:222-250`).
- Each row is committed immediately after it is written (`ECS/backend/gateway/repositories/registry_repo.py:219`, `:251`). There is no deletion.

**Source protection**

- `reg_packages` has no `source` column, and updates do not distinguish by source (`ECS/backend/gateway/repositories/registry_repo.py:189-202`).

**Handling of failures**

- Listing packages fails (`RuntimeError`): an error is logged, 0 is returned, and nothing is written to the database (`:271-275`).
- Fetching a package's details fails: a warning is logged and the result is treated as empty (`:187-189`).
- Writing a single package raises `OhpcdException` (for example, because the dependency list cannot be serialized or a unique conflict occurs on insert): that package is skipped and the remaining packages continue (`ECS/backend/gateway/repositories/registry_repo.py:274-281`, `:252-256`).
- When there are no packages to write, 0 is returned (`:300-302`). There is no cleanup.

**Platform modules depended on**

- `collector.package_classifier.classify` (`:23`).
- The gateway's data models `gateway.schemas.registry.PackageDep` and `PackageUpsertInput` (`:24`); for fields and length limits see `ECS/backend/gateway/schemas/registry.py:73-91`.
- `gateway.services.registry_service.bulk_upsert` (`:267`).

**Comments versus code**

- The file header of `cnb_sync_service.py` says "scheduled task (optional integration with collector/registry_collector.py)" (`ECS/backend/gateway/services/cnb_sync_service.py:14`); a comment in the admin endpoints says "the collector scheduled task still calls cnb_sync_service.sync_all directly (see collector/registry_collector.py)" (`ECS/backend/gateway/routers/admin.py:178`).
- Nowhere in `registry_collector.py` is `cnb_sync_service` imported or called (the import list at `:14-24` of that file, and the body of `collect_all` at `:253-310`).

### 1.3 `ECS/backend/collector/hot_packages.py`

211 lines in total, 180 non-empty, 178 non-empty non-comment.

**Entry point and command-line arguments**

- There are no command-line arguments. It can be run on its own with `python -m collector.hot_packages` (`:11`, `:208-211`); normally `collect_hot_packages()` is called at the end of the main flow of `support_sync.py` (`ECS/backend/collector/support_sync.py:791-793`).
- There is also a read function, `load_hot_packages()`, used by the endpoint `/api/ecosystem/hot-packages` (`:187-205`; `ECS/backend/gateway/routers/dashboard.py:166-178`).

**Reads**

- The package list of the CNB artifact registry: through the gateway's `CnbRegistryClient.list_packages`, iterating once over each of `("pypi", "pypi")` and `("Conan", "conan")`, 100 items per page (`:27`, `:41-61`, `:151-152`). The address and credentials come from the gateway configuration (see 1.6). The repository name in the second argument is capitalized and goes into the endpoint path as is (`:151-152`; `ECS/backend/gateway/services/cnb_registry_client.py:100`).
- The names of packages with `type = 'adapted'` in this database's `npm_packages` (`:95-101`).
- npm download counts: one request per package to `https://api.npmjs.org/downloads/point/last-month/<去掉 @ohos-ports/ 前缀的包名>`; this address is hard-coded, and there is no environment variable (`:101`, `:110`).

**Tables, columns, and how they are written**

- Writes `hot_packages_stats`, one row per registry: `repo` (`pypi`, `conan`, `npm`), `stats_date`, `payload` (the JSON text of the whole statistics block), and `generated_at` (`:155-177`).
- PostgreSQL: INSERT, updating these four columns on conflict by `repo` (`:158-168`). Other dialects: `INSERT OR REPLACE` (`:170-176`). There is no deletion.
- Structure of `payload`: `total_packages`, `packages_with_downloads`, `total_downloads`, and `top50` (the two CNB registries; `:74-82`); `total_packages`, `month_total`, `coverage`, `top50`, and `note` (npm; `:131-141`).
- `stats_date` is the server's local date (`:31-32`).

**Source protection and handling of incomplete fetches**

- The table has `repo` as its primary key, and updates do not distinguish by source (`:158-168`).
- This script has no notion of an "incomplete fetch": when an endpoint call fails, the client returns an empty result (`ECS/backend/gateway/services/cnb_registry_client.py:105-110`, `:120-122`), this script stops paging on "current page is empty" (`ECS/backend/collector/hot_packages.py:54-56`), and then computes from the data already fetched and writes to the database (`:65-82`, `:156-177`).
- Paging ends when "the current page has fewer than 100 items", with a limit of 200 pages (`:59-63`).

**Handling of failures**

- npm download counts: concurrency 3, a 0.15-second wait before each request, a 15-second timeout; on 429, one retry after a 30-second wait; other status codes and exceptions are all skipped as "no data for this package" (`:28`, `:105`, `:111-126`).
- When collection for the two CNB registries or npm collection raises an exception, the exception propagates to the caller; in `support_sync.py` it is only logged (`ECS/backend/collector/support_sync.py:791-795`). When run on its own, the exception is raised directly (`:208-211`).
- The database writes are done in one session, with all three registries committed together (`:156-177`). There is no cleanup.

**Platform modules depended on**

- `gateway.config.get_settings().cnb_registry` and `gateway.services.cnb_registry_client.CnbRegistryClient` (`:43-47`).
- `shared.timeutil.now_iso_utc` (`:36`), `shared.db.get_session` (`:92`, `:146`, `:189`), `shared.dialect.is_pg` (`:147`).
- Third-party libraries: `httpx`, `sqlalchemy` (`:22`, `:93`, `:148`).

### 1.4 `ECS/backend/collector/brew_sync.py`

143 lines in total, 120 non-empty, 116 non-empty non-comment.

**Entry point and command-line arguments**

- There are no command-line arguments. The entry point is `python -m collector.brew_sync`, which calls `run()` (`:106`, `:141-143`). The file header states that it is triggered every 30 minutes by the timer `ohpcd-brew-sync.timer` (`:13-14`).

**Reads**

- The Git repository `https://gitcode.com/OpenHarmonyPCDeveloper/ohpcd-brew.git`, checked out into the local directory `<配方仓库目录>` (`:27-28`); when a checkout already exists, it first runs `fetch` and then hard-resets to the remote tracking branch (`:85-103`). There are no environment variables.
- The generator script inside the repository, `tools/gen_manifest.py` (`:30`, `:119-122`).
- The official formula manifest `https://harmonybrew.atomgit.com/api/formula.jws.json`, with a 120-second timeout (`:33-34`, `:41-45`).

**Writes**

- It does not write any database table.
- It writes the file `<平台数据目录>/brew-manifest.json`: the generator script writes it first, and then `core_formula_count` is written into it (a temporary file is written first and then replaces the target; `:29`, `:66-82`, `:135-136`).
- Where the gateway reads this file: `ECS/backend/gateway/routers/brew.py:22-23`, `:35`.

**Handling of failures**

- Git update fails: when an old file exists, the old file is kept and a status is returned (`:108-116`); when there is no old file, an exception is raised (`:117`).
- The generator script's exit code is neither 0 nor 2: when an old file exists, the old file is kept (`:126-131`); otherwise an exception is raised (`:132`).
- Fetching or parsing the official manifest fails: the `core_formula_count` already in the file is kept; when there was none, this item is not written (`:54-63`, `:73-77`).
- There is no cleanup.

**Platform modules depended on**

- It uses only the Python standard library (`:17-24`); it does not import `shared`, `gateway`, or any other collection script.

### 1.5 `ECS/backend/collector/package_classifier.py`

119 lines in total, 100 non-empty, 86 non-empty non-comment.

- A pure-function library: it is not run on its own, reads no external address or file, writes no database, and has no environment variables (`:1-12`).
- `classify(name, hint=None)`: takes the part of the package name before the first slash, lowercases it, and performs "contains" matching against the rule table in order; the first rule that matches gives the category; when no rule matches, `uncategorized` is returned (`:81-106`).
- The rule table has 40 rules in 11 categories, and the order is the priority (`:23-75`).
- There are also `is_valid_package_name` (`:109-114`) and `known_categories` (`:117-119`).
- Callers: `registry_collector.py` passes only the package name (`ECS/backend/collector/registry_collector.py:293`); `cnb_sync_service.py` additionally passes the package description as the hint text (`ECS/backend/gateway/services/cnb_sync_service.py:155`).

### 1.6 `ECS/backend/gateway/services/cnb_sync_service.py` and `ECS/backend/gateway/services/cnb_registry_client.py`

`cnb_sync_service.py` has 453 lines in total, 392 non-empty, 370 non-empty non-comment. `cnb_registry_client.py` has 275 lines in total, 246 non-empty, 238 non-empty non-comment. Both run in the gateway process.

**Entry points**

- There is no command-line entry point. There are three callers:
  - The gateway's in-process periodic task `cnb-sync` (`ECS/backend/gateway/services/scheduler.py:365-374`, `:393-422`).
  - The endpoint `POST /api/internal/registry/sync`, which takes an optional query parameter `only` specifying a list of repository names (`ECS/backend/gateway/routers/internal.py:43-61`).
  - The endpoint `POST /api/admin/scheduler/tasks/{task_name}/trigger`, which triggers a task manually by task name (`ECS/backend/gateway/routers/admin.py:230-238`).
- The entry point named in the file header is `POST /admin/registry/sync` (`ECS/backend/gateway/services/cnb_sync_service.py:13`); a comment in the admin endpoints says that this address has moved to `/api/internal/registry/sync` (`ECS/backend/gateway/routers/admin.py:175-177`).

**CNB endpoints called**

The base URL defaults to `https://api.cnb.cool` and the group name to `OpenHarmonyPCDeveloper` (`ECS/backend/gateway/config.py:147`, `:152`). These two can only be changed through the `cnb_registry` section of the configuration file; there are no corresponding environment variables (`ECS/backend/gateway/config.py:398-415` handles only three items: username, token, and purge scope).

| Endpoint | Address | Source |
|---|---|---|
| List the packages in a repository (one page) | `GET <基地址>/<组>/<仓库名>/-/packages?type=<类型>&page=<页码>&page_size=<每页条数>` | `ECS/backend/gateway/services/cnb_registry_client.py:99-104` |
| Details of a single package | `GET <基地址>/<组>/<仓库名>/-/packages/<类型>/<包名>`, with `/<版本>` optionally appended at the end | `ECS/backend/gateway/services/cnb_registry_client.py:242-247` |
| All version tags of a single package (paginated) | `GET <基地址>/<组>/<仓库名>/-/packages/<类型>/<包名>/-/tags?page=<页码>&page_size=<每页条数>` | `ECS/backend/gateway/services/cnb_registry_client.py:195-201` |

- The supported type parameters are `conan`, `pypi`, `npm`, `cargo`, and `maven` (`ECS/backend/gateway/services/cnb_registry_client.py:31`).
- There is also a function that only assembles a string and sends no request, generating the web address: `<网页基地址>/<组>/<仓库名>/-/registries/<包名>`, optionally followed by `/-/tag/<版本>`; the web base URL defaults to `https://cnb.cool`, and the repository name `conan` is written as `Conan` in the address (`ECS/backend/gateway/services/cnb_registry_client.py:264-275`; `ECS/backend/gateway/config.py:149`).

**Authentication**

- HTTP Basic authentication: the username is taken from the configuration item `cnb_registry.username`, and the password is the content of the configuration item `cnb_registry.token` (`ECS/backend/gateway/services/cnb_registry_client.py:71-75`). The token value was not read and is not written into this document.
- The corresponding environment variable names are `CNB_REGISTRY_USER` and `CNB_REGISTRY_TOKEN` (`ECS/backend/gateway/config.py:399-406`). The username's default in the code is `cnb` (`ECS/backend/gateway/config.py:156`; file comment at `ECS/backend/gateway/services/cnb_registry_client.py:10`).
- When the token is empty, requests carry no authentication information (`ECS/backend/gateway/services/cnb_registry_client.py:73-75`). The timeout defaults to 30 seconds and the page size to 50 (`ECS/backend/gateway/config.py:159`, `:161`).

**Synchronization scope**

- The repository list is taken from the configuration item `cnb_registry.registries`, default `("conan", "pypi")` (`ECS/backend/gateway/config.py:154`); when `only` is passed, only the repositories it lists are kept (`ECS/backend/gateway/services/cnb_sync_service.py:425-427`).
- The type is obtained by lowercasing the repository name (`:451-453`). When the type is `pypi`, `python_packages` is written; when the type is `conan`, `cargo`, `npm`, or `maven`, `reg_packages` is written (`:33-39`, `:433-436`). A configuration comment says that `npm`, `cargo`, and `maven` are not synchronized for now (`ECS/backend/gateway/config.py:144`, `:153`).
- When no token is configured, the whole synchronization is skipped, and one error, `no token configured`, is logged per repository (`:418-423`).
- For each repository, all package names are first fetched by paging, and then each package's details are fetched with a concurrency of 10 (`:42`, `:205-214`, `:296-299`).
- `reg_packages`: only one row is written per package, for the newest version, where the version is taken from the tag with the latest push time (`:103-117`, `:146-164`).
- `python_packages`: one row is written per version tag; when the number of tags given in the details is fewer than `tag_total`, the tags endpoint is used to page through and fetch the full set (`:301-323`, `:335-361`).

**Hard-coded values written to `python_packages`**

- `license` is fixed to empty, `home_page` to empty, `category` to `"utilities"`, `status` to `"adapted"`, `requires_python` to empty, `tested` to false, and `ci_status` to `"none"` (`:348-355`).
- `requires_dist` and `blockers`, which are not passed, take the defaults of `upsert_package`, both of which are empty lists (`ECS/backend/gateway/repositories/python_repo.py:149`, `:152`, `:167-168`).
- `project_url` and `web_url` are the same web address (`:350`, `:357`). `summary` is taken from the detail description, then the list description, and is an empty string when neither exists (`:346`). `author` and `pusher` are both taken from the pusher's nickname (`:347`, `:358`).
- On the `reg_packages` side: `license` is fixed to empty, `homepage` to empty, and `deps` to an empty list (`:156-159`); the reason given in a file comment is that CNB's list and detail endpoints do not directly return license information (`:156`).

**Columns written to `python_packages`**

- When a row for the same package and version exists: `version`, `summary`, `author`, `license`, `home_page`, `project_url`, `category`, `status`, `requires_python`, `requires_dist`, `tested`, `ci_status`, `uploaded_at`, `blockers`, and `updated_at` are updated; for `pull_count`, `web_url`, `pusher`, `registry_address`, and `synced_at`, the old value is kept when the new value is null (`ECS/backend/gateway/repositories/python_repo.py:172-222`).
- When none exists: `name`, `version`, `summary`, `author`, `license`, `home_page`, `project_url`, `category`, `status`, `requires_python`, `requires_dist`, `tested`, `ci_status`, `uploaded_at`, `blockers`, `pull_count`, `web_url`, `pusher`, `registry_address`, and `synced_at` are inserted (`ECS/backend/gateway/repositories/python_repo.py:224-240`). `created_at`, `updated_at`, and `owner_user_id` are not in the insert list.
- `uploaded_at` is set to the current time on every write (`ECS/backend/gateway/repositories/python_repo.py:212`, `:255`).

**Protection against incomplete fetches**

- Client side (`ECS/backend/gateway/services/cnb_registry_client.py:124-175`):
  - The page limit is 400 (`ECS/backend/gateway/services/cnb_registry_client.py:129`).
  - An empty page encountered after the first page is fetched again after a 1-second wait, with at most 2 retries; paging ends only if it is still empty (`ECS/backend/gateway/services/cnb_registry_client.py:144-158`); if the first page itself is empty, paging ends immediately (`:159-160`).
  - When a page is not full, the same page is fetched once more after a 0.5-second wait, and if the new result is longer, paging continues with the new result (`ECS/backend/gateway/services/cnb_registry_client.py:161-171`).
- Three checks before old data is deleted:
  1. When the number of package names in the listing is less than 60% of the number of distinct package names in the database, nothing is deleted in this round. For `reg_packages`, the count is based on web addresses containing the repository name (`ECS/backend/gateway/services/cnb_sync_service.py:245-258`); for `python_packages`, all distinct package names in the table are counted (`:371-381`).
  2. Nothing is deleted when the repository name is not in the configuration item `cnb_registry.purge_registries`; this item defaults to `("pypi",)` (`:259-263`, `:382-386`; `ECS/backend/gateway/config.py:164`). The corresponding environment variable name is `CNB_PURGE_REGISTRIES`, with multiple repository names separated by commas (`ECS/backend/gateway/config.py:401`, `:407-410`).
  3. Only for `reg_packages`: nothing is deleted when more than 20% of the packages fail to have their details fetched (`:264-270`).
- Delete statements:
  - `reg_packages`: deletes rows whose web address matches the repository name and whose package name is not in the current listing (`:272-274`; `ECS/backend/gateway/repositories/registry_repo.py:291-328`).
  - `python_packages`: `DELETE FROM python_packages WHERE name NOT IN <本次列表里的包名>`, with no restriction by repository or source (`:387-395`).

**Source protection**

- Neither `python_packages` nor `reg_packages` has a `source` column, and writes do not distinguish by source.

**Handling of failures**

- A repository's listing is empty: return directly, writing nothing and deleting nothing (`:207-208`, `:293-294`).
- Fetching details fails: the package is counted as skipped; `reg_packages` does not get this package, and `python_packages` gets one row written with the version from the listing or `latest` (`:222-225`, `:334-340`).
- Writing a single version fails: a warning is logged and it is counted as skipped (`:341-364`).
- The database write phase raises an exception: an error is logged, and the result for this repository is recorded as `db write failed` (`:278-280`, `:397-400`).
- The HTTP client is closed after the whole synchronization ends (`:444-446`).

**Platform modules depended on**

- `cnb_sync_service.py`: `collector.package_classifier.classify` (`:23`), `gateway.config.CnbRegistryConfig` (`:24`), `gateway.repositories.python_repo` and `registry_repo` (`:25`, `:234`, `:342`), `gateway.schemas.registry.PackageUpsertInput` (`:26`), `CnbRegistryClient` and `build_web_url` from `cnb_registry_client` (`:27`), and `shared.db.get_session` (`:28`).
- `cnb_registry_client.py`: `gateway.config.CnbRegistryConfig` (`ECS/backend/gateway/services/cnb_registry_client.py:25`) and the third-party library `httpx` (`:23`).

**Comments versus code**

- The client's file header says the detail endpoint returns complete fields such as license, homepage, and description (`ECS/backend/gateway/services/cnb_registry_client.py:7-8`); the synchronization service writes license and homepage as fixed empty values (`ECS/backend/gateway/services/cnb_sync_service.py:156-157`).
- The popular-artifact script notes that the `count` returned by the CNB list endpoint is the number of items on the current page, not the total (`ECS/backend/collector/hot_packages.py:58`); the synchronization service's client decides to stop based on "page not full" and does not use `count` (`ECS/backend/gateway/services/cnb_registry_client.py:161-171`).

### 1.7 `ECS/backend/collector/timeline_sync.py`

- It performs ecosystem timeline synchronization: it reads `events.yml` in the locally checked-out directory `<生态大事记源仓目录>` and writes the `timeline_events` table; it is unrelated to artifact data (`ECS/backend/collector/timeline_sync.py:1-8`, `:25-26`). Only the file header and the constant-definition lines were read; the file was not read through in full.

### 1.8 All Write Points of These Tables in Non-Test Code

The search covered `collector`, `gateway`, `shared`, `dispatcher`, and `scripts` under `ECS/backend/`, excluding test directories; the search patterns were `insert into`, `insert or replace into`, `update`, and `delete from` immediately followed by the table name.

| Table | Write points |
|---|---|
| `python_support` | `ECS/backend/collector/support_sync.py:444`, `:674` (INSERT or UPDATE), `:689` (DELETE); `ECS/backend/gateway/routers/report.py:504` (INSERT or UPDATE) |
| `python_support_daily` | `ECS/backend/collector/support_sync.py:492` |
| `python_packages` | `ECS/backend/gateway/repositories/python_repo.py:175` (UPDATE), `:226` (INSERT), `:275` (DELETE by package name; the foreign key cascades so that the corresponding rows in `python_wheels` are deleted as well); `ECS/backend/gateway/services/cnb_sync_service.py:391` (DELETE); `ECS/backend/gateway/routers/report.py:560` (INSERT or UPDATE) |
| `reg_packages` | `ECS/backend/gateway/repositories/registry_repo.py:190` (UPDATE), `:223` (INSERT), `:263` (DELETE by id), `:310`, `:320` (DELETE by repository name); `ECS/backend/gateway/services/ai_task_close.py:69` (INSERT of a package name with an empty version; does nothing if it already exists); `ECS/backend/gateway/services/scheduler.py:832`, `:1094` (INSERT of a package name with an empty version; does nothing if it already exists) |
| `npm_packages` | `ECS/backend/collector/support_sync.py:552` (INSERT or UPDATE), `:571` (DELETE) |
| `npm_daily` | `ECS/backend/collector/support_sync.py:584` |
| `support_sync_state` | `ECS/backend/collector/support_sync.py:628` |
| `hot_packages_stats` | `ECS/backend/collector/hot_packages.py:161`, `:172` |
| `python_wheels` | No write points (see 2.11) |

- `python_repo.delete_package` has no caller in non-test code; the only call found is in `ECS/backend/tests/test_routers/test_python.py:178`.
- The callers of `registry_repo.delete_package` (DELETE by id) were not checked one by one.

## 2. Table Structures

All CREATE TABLE statements are in `ECS/backend/shared/schema_pg.sql` (for PostgreSQL). They are listed table by table below; "Nullable" being "No" means the column carries `NOT NULL`.

### 2.1 `python_support` (`:3556-3574`)

| Column | Type | Nullable | Default | Constraints |
|---|---|---|---|---|
| `name` | TEXT | No | None | Unique (`:3557`); the table does not declare a separate primary key |
| `version` | TEXT | Yes | None | |
| `flag` | TEXT | No | None | The value can only be `是` ("yes") or `否` ("no") (`:3561`, `:3573`) |
| `success_date` | date | Yes | None | |
| `first_seen` | timestamptz | No | `now()` | |
| `last_seen` | timestamptz | No | `now()` | |
| `prev_success_date` | date | Yes | None | |
| `category` | TEXT | No | `'other'` | |
| `source` | TEXT | No | `'support_list'` | |

Indexes: `idx_python_support_flag (flag)` (`:3924`), `idx_python_support_success_date (success_date)` (`:3926`), `idx_python_support_last_seen (last_seen)` (`:3928`).

### 2.2 `python_support_daily` (`:3577-3591`)

| Column | Type | Nullable | Default | Constraints |
|---|---|---|---|---|
| `date` | date | No | None | Primary key (`:3578`) |
| `total` | integer | No | 0 | |
| `native` | integer | No | 0 | |
| `pure` | integer | No | 0 | |
| `in_progress` | integer | No | 0 | |
| `new_rows` | integer | No | 0 | |
| `newly_succeeded` | integer | No | 0 | |

No indexes other than the primary key.

### 2.3 `python_packages` (`:425-461`)

| Column | Type | Nullable | Default | Constraints |
|---|---|---|---|---|
| `id` | bigint | No | Auto-increment | Primary key (`:426`) |
| `name` | TEXT | No | None | |
| `version` | TEXT | No | None | |
| `summary` | TEXT | No | `''` | |
| `author` | TEXT | Yes | None | |
| `license` | TEXT | Yes | None | |
| `home_page` | TEXT | Yes | None | |
| `project_url` | TEXT | Yes | None | |
| `category` | TEXT | No | None | |
| `status` | TEXT | No | `'planned'` | The value can only be `adapted`, `pure_python`, `in_progress`, `blocked`, or `planned` (`:459`) |
| `requires_python` | TEXT | Yes | None | |
| `requires_dist` | TEXT | No | `'[]'` | |
| `tested` | smallint | No | 0 | |
| `ci_status` | TEXT | No | `'none'` | The value can only be `passed`, `failed`, `pending`, or `none` (`:460`) |
| `uploaded_at` | timestamptz | Yes | None | |
| `blockers` | TEXT | No | `'[]'` | |
| `created_at` | timestamptz | No | `now()` | |
| `updated_at` | timestamptz | No | `now()` | |
| `registry_address` | TEXT | Yes | None | |
| `pull_count` | integer | No | 0 | |
| `web_url` | TEXT | Yes | None | |
| `pusher` | TEXT | Yes | None | |
| `synced_at` | timestamptz | Yes | None | |
| `owner_user_id` | bigint | Yes | None | Foreign key to `users(id)`, set to null on delete (`:455`) |

- Unique constraint `(name, version)` (`:458`). The comment above the statement says: originally only the package name was unique; in production this was changed first to package name plus version, and the CREATE TABLE statement in the repository was changed to match only this time (`:456-457`).
- Indexes: `idx_python_packages_name (name)` (`:3689`), `idx_python_packages_category (category)` (`:3691`), `idx_python_packages_status (status)` (`:3693`), `idx_python_packages_owner (owner_user_id)` (`:3771`).
- Trigger `trg_sync_id_seq`: on insert, if an `id` is given explicitly, the auto-increment sequence is synchronized to that value (`:4874-4875`; function definition at `:4808`).

### 2.4 `python_wheels` (`:464-482`)

| Column | Type | Nullable | Default | Constraints |
|---|---|---|---|---|
| `id` | bigint | No | Auto-increment | Primary key (`:465`) |
| `package_id` | bigint | No | None | Foreign key to `python_packages(id)`, with cascading delete (`:466`, `:479`) |
| `arch` | TEXT | No | None | The value can only be `aarch64`, `x86_64`, or `noarch` (`:481`) |
| `python_tag` | TEXT | No | None | |
| `abi_tag` | TEXT | No | None | |
| `platform_tag` | TEXT | No | None | |
| `filename` | TEXT | No | None | Unique (`:480`) |
| `size` | integer | No | None | |
| `sha256` | TEXT | No | None | |
| `uploaded_at` | timestamptz | No | `now()` | |

Index: `idx_python_wheels_pkg (package_id)` (`:3695`). Trigger `trg_sync_id_seq` (`:4876-4877`).

### 2.5 `npm_packages` (`:3594-3608`)

| Column | Type | Nullable | Default | Constraints |
|---|---|---|---|---|
| `name` | TEXT | No | None | Unique (`:3595`); the table does not declare a separate primary key |
| `version` | TEXT | Yes | None | |
| `type` | TEXT | No | None | The value can only be `adapted` or `compatible` (`:3606`) |
| `is_platform_binary` | smallint | No | 0 | The value can only be 0 or 1 (`:3607`) |
| `published_at` | timestamptz | Yes | None | |
| `first_seen` | timestamptz | No | `now()` | |
| `last_seen` | timestamptz | No | `now()` | |

Indexes: `idx_npm_packages_type (type)` (`:3930`), `idx_npm_packages_last_seen (last_seen)` (`:3932`).

### 2.6 `npm_daily` (`:3611-3623`)

| Column | Type | Nullable | Default | Constraints |
|---|---|---|---|---|
| `date` | date | No | None | Primary key (`:3612`) |
| `adapted_total` | integer | No | 0 | |
| `adapted_main` | integer | No | 0 | |
| `adapted_platform` | integer | No | 0 | |
| `compatible` | integer | No | 0 | |
| `new_adapted` | integer | No | 0 | |

No indexes other than the primary key.

### 2.7 `reg_packages` (`:402-422`)

| Column | Type | Nullable | Default | Constraints |
|---|---|---|---|---|
| `id` | bigint | No | Auto-increment | Primary key (`:403`) |
| `name` | TEXT | No | None | |
| `version` | TEXT | No | None | |
| `category` | TEXT | Yes | None | |
| `license` | TEXT | Yes | None | |
| `homepage` | TEXT | Yes | None | |
| `description` | TEXT | Yes | None | |
| `deps` | TEXT | No | `'[]'` | |
| `created_at` | timestamptz | No | `now()` | |
| `updated_at` | timestamptz | No | `now()` | |
| `registry_address` | TEXT | Yes | None | |
| `pull_count` | integer | No | 0 | |
| `web_url` | TEXT | Yes | None | |
| `pusher` | TEXT | Yes | None | |
| `synced_at` | timestamptz | Yes | None | |
| `owner_user_id` | bigint | Yes | None | Foreign key to `users(id)`, set to null on delete (`:420`) |

Unique constraint `(name, version)` (`:421`). Indexes: `idx_reg_name (name)` (`:3685`), `idx_reg_category (category)` (`:3687`), `idx_reg_packages_owner (owner_user_id)` (`:3769`). Trigger `trg_sync_id_seq` (`:4878-4879`).

### 2.8 `hot_packages_stats` (`:4914-4919`)

| Column | Type | Nullable | Default | Constraints |
|---|---|---|---|---|
| `repo` | TEXT | No | None | Primary key (`:4915`) |
| `stats_date` | TEXT | No | None | |
| `payload` | TEXT | No | None | |
| `generated_at` | timestamptz | No | `now()` | |

This statement carries `IF NOT EXISTS` and sits at the end of the file; the comment above it is labeled with migration number 090 (`:4913-4914`). No indexes other than the primary key.

### 2.9 `support_sync_state` (`:3626-3629`)

| Column | Type | Nullable | Default | Constraints |
|---|---|---|---|---|
| `key` | TEXT | No | None | Primary key (`:3627`) |
| `value` | TEXT | Yes | None | |

### 2.10 Tables Whose Names Contain `report`

There are three tables whose names contain `report`. `api_reporters` and `api_report_logs` are related to third-party library reporting; `content_reports` is the content-report table (the reported objects are comments, announcements, profiles, etc.; `:844-865`) and is unrelated to third-party library reporting.

`api_reporters` (`:3632-3643`):

| Column | Type | Nullable | Default | Constraints |
|---|---|---|---|---|
| `id` | bigint | No | Auto-increment | Primary key (`:3633`) |
| `user_id` | bigint | No | None | Unique; foreign key to `users(id)`, with cascading delete (`:3634`) |
| `token_hash` | TEXT | No | None | |
| `token_prefix` | TEXT | No | None | |
| `allowed_langs` | TEXT | No | `'["python"]'` | |
| `allowed_scopes` | TEXT | No | `'["no_adapt","published"]'` | |
| `rate_limit_per_hour` | integer | No | 120 | |
| `status` | TEXT | No | `'active'` | The value can only be `active` or `revoked` (`:3640`) |
| `created_at` | timestamptz | No | `now()` | |
| `last_used_at` | timestamptz | Yes | None | |

Index: `idx_api_reporters_hash (token_hash)` (`:3934`).

`api_report_logs` (`:3646-3658`):

| Column | Type | Nullable | Default | Constraints |
|---|---|---|---|---|
| `id` | bigint | No | Auto-increment | Primary key (`:3647`) |
| `reporter_id` | bigint | No | None | Foreign key to `api_reporters(id)`, with cascading delete (`:3648`) |
| `endpoint` | TEXT | No | None | |
| `lang` | TEXT | No | `''` | |
| `packages_total` | integer | No | 0 | |
| `accepted` | integer | No | 0 | |
| `rejected` | integer | No | 0 | |
| `status` | TEXT | No | None | |
| `detail` | TEXT | No | `''` | |
| `ip` | TEXT | Yes | None | |
| `created_at` | timestamptz | No | `now()` | |

Index: `idx_api_report_logs_rep (reporter_id, created_at)` (`:3936`). Trigger `trg_sync_id_seq` (`:4827`).

### 2.11 Later Changes Made to These Tables by Migration Scripts

The migration scripts are in `ECS/backend/migrations/`. A comment in `096_python_packages_unique_name_version.pg.sql` says: PostgreSQL does not scan this directory; when the tables are created, `shared/schema_pg.sql` is executed only once, and only when the tables do not exist; files with the `.pg` suffix are executed manually with `psql` (`ECS/backend/migrations/096_python_packages_unique_name_version.pg.sql:14-18`).

| File | Statements | Source |
|---|---|---|
| `001_init_schema.sql` | Creates `reg_packages` (original version, 9 columns) and two indexes | `:218-234` |
| `003_add_python_apps.sql` | Creates `python_packages` with 3 indexes; creates `python_wheels` with 1 index | `:13-42`, `:48-66` |
| `007_add_cnb_metadata.sql` | Adds `pull_count`, `web_url`, `pusher`, and `synced_at` to each of `reg_packages` and `python_packages` | `:15-23` |
| `008_add_registry_address.sql` | Adds `registry_address` to each of the two tables | `:8-9` |
| `019_unify_timestamps.sql` | Converts the old-format time strings in three tables to `YYYY-MM-DDTHH:MM:SSZ` (`created_at`, `updated_at`, and `synced_at` of `reg_packages`; `created_at`, `updated_at`, `uploaded_at`, and `synced_at` of `python_packages`; `uploaded_at` of `python_wheels`). This is a data update and does not change the structure | `:97-130` |
| `021_create_packages_unified_view.sql` | Drops and then recreates the view `packages_unified`, which merges `reg_packages` and `python_packages` | `:34-69`; the view is also written in `ECS/backend/shared/schema_pg.sql:3940-3973` |
| `023_add_resource_owner.sql` | Adds `owner_user_id` and the corresponding index to each of the two tables; fills all existing empty owners with one user uniformly | `:25-30`, `:42-48` |
| `084_support_sync.sql` | Creates `python_support` (7 columns) with 3 indexes, `python_support_daily`, `npm_packages` with 2 indexes, `npm_daily`, and `support_sync_state` | `:21-35`, `:40-48`, `:53-67`, `:72-79`, `:84-87` |
| `085_python_support_category.sql` | Adds `category TEXT NOT NULL DEFAULT 'other'` to `python_support` | `:9` |
| `086_python_support_source.sql` | Adds `source TEXT NOT NULL DEFAULT 'support_list'` to `python_support` | `:7` |
| `088_api_reporters.sql` | Creates `api_reporters`, `api_report_logs`, and two indexes | `:9-36` |
| `090_hot_packages_stats.sql` | Creates `hot_packages_stats` | `:4-9` |
| `096_python_packages_unique_name_version.sql` (for SQLite) | Renames `python_packages`, recreates it with the new structure, copies the rows back as they were, drops the old table, and recreates 4 indexes. The file header states that it is executed on a connection with foreign key checks disabled, because with foreign key checks enabled, dropping the old table would delete the wheel rows too through the cascading delete on `python_wheels` | `:18-22`, `:24-79` |
| `096_python_packages_unique_name_version.pg.sql` (for PostgreSQL) | First checks the existing constraints: if the table is already "unique on package name plus version" and not "unique on package name only", nothing is changed; otherwise it drops the package-name-only unique constraint or index and then adds the constraint `python_packages_name_version_key UNIQUE (name, version)` | `:60-90` |

- In the current content of `003_add_python_apps.sql`, the unique constraint of `python_packages` is already `(name, version)`; the comment beside it says that originally only the package name was unique, and that databases created from the original statement are corrected by 096 (`ECS/backend/migrations/003_add_python_apps.sql:33-35`).
- `024_user_role_assignments.sql` reads the owner columns of `reg_packages` and `python_packages` to generate role assignment records and does not modify these two tables (`ECS/backend/migrations/024_user_role_assignments.sql:62-72`).
- A comment in `046_packages_unified.sql` mentions these two tables, but what it actually creates is another table, `packages` (`ECS/backend/migrations/046_packages_unified.sql:4-16`).
- `shared/schema_pg.sql` registers the four migration file names 084, 085, 086, and 088 (`ECS/backend/shared/schema_pg.sql:4783-4797`).
- Whether these migrations have been executed in each environment was not verified (see Section 7).

### 2.12 All Occurrences of the `python_wheels` Table

Search method: `git grep --untracked` was used to search for `python_wheels` in the `ECS/` repository and in the Go repository separately, excluding dependency directories and files the task forbids reading; the workspace root repository was also searched once.

| Location | Read or write | Notes |
|---|---|---|
| `ECS/backend/shared/schema_pg.sql:464-482` | CREATE TABLE | See 2.4 |
| `ECS/backend/shared/schema_pg.sql:3695`, `:4876-4877` | CREATE INDEX, CREATE TRIGGER | |
| `ECS/backend/migrations/003_add_python_apps.sql:48-66` | CREATE TABLE (for SQLite) | |
| `ECS/backend/migrations/019_unify_timestamps.sql:127-130` | Write (data update during the migration) | `UPDATE python_wheels SET uploaded_at = …`, changing only the time format |
| `ECS/backend/migrations/096_python_packages_unique_name_version.sql:15-20` | Appears only in a comment | Explains how to avoid the cascading deletion of wheel rows when `python_packages` is recreated |
| `ECS/backend/gateway/repositories/python_repo.py:114-128` | Read | `list_wheels`: queries `arch`, `python_tag`, `abi_tag`, `platform_tag`, `filename`, `size`, `sha256`, and `uploaded_at` by `package_id` |
| `ECS/backend/gateway/services/python_service.py:123` | Read | Calls `list_wheels` in the package details; the external endpoint is `GET /api/python/packages/{name}` (`ECS/backend/gateway/routers/python.py:41-43`) |
| `ECS/backend/gateway/repositories/python_repo.py:272-278` | Indirect deletion | `delete_package` deletes the rows with the same name in `python_packages`; the foreign key has cascading delete, so the corresponding wheel rows are deleted as well. No non-test code calls this function |
| `ECS/backend/tests/test_migrations.py:113-281` | Write (test) | Creates a table with a simplified structure and inserts data |
| `ECS/backend/tests/test_routers/test_python.py:154`, `:226`, `:366` | Write (test) | Inserts test data |
| `ECS/portalapi/internal/portalapi/catalog/python.go:147-148`, `:259-262` | Read (Go) | Queries by `package_id`, with the same statement as the Python version |
| `ECS/portalapi/internal/portalapi/catalog/models_test.go:303`, `ECS/portalapi/internal/legacycmp/compare_test.go:962` | Test | |
| `ECS/backend/docs/README.md:253`, `:293`; `ECS/backend/docs/DB_UNIFIED_DESIGN.md:29` | Documentation | In the latter's table, the row-count column for this table says 0 |
| `ECS/portalapi/legacyref/legacy-samples/fixture.json:839` | Sample data | |
| `backend-go/internal/routes/catalog/python.go:147-148`, `:259-262` and their tests in the Go repository | Read (Go) | Correspond to the files of the same names under `ECS/portalapi/` |
| Research and debugging documents under `dev/` in the workspace root repository | Documentation | For example `dev/backend-go/调研/网关数据访问与公共库-调研.md` and `dev/research/20261220-artifact-collection-inventory.md`; their content was not checked item by item |

Search results: searching the `ECS/` repository for "`insert into`, `update`, or `delete from` immediately followed by `python_wheels`" matched only one statement in migration 019 and the INSERT statements in test files; no `.go` file in the Go repository matched.

## 3. How the Platform Endpoints Read These Tables

### 3.1 `ECS/backend/gateway/routers/support.py`

The Python support list endpoint is `GET /api/python/support` (`:73-77`).

- Total count: when filter conditions are given, the total is the number of `python_support` rows that satisfy them — `SELECT COUNT(*) FROM python_support ps {where_sql}` (`:141-146`). The filter conditions are a fuzzy search on the library name, status, success date, and category (`:94-111`).
- Distribution (not affected by filter conditions):
  - `adapted`: the number of rows with `flag = '是'` that satisfy the "in the artifact registry" criterion.
  - `in_progress`: the number of rows with `flag = '是'` that do not satisfy the "in the artifact registry" criterion.
  - `pure_python`: the number of rows with `flag = '否'`.
  - Source: `:148-162`.
- The "in the artifact registry" criterion: a row with the same name exists in `python_packages`, and at least one of `uploaded_at` and `registry_address` is non-null (`:28-34`). The status of each row is computed from the same criterion (`:35-41`, `:127-139`).
- Counts by category: `SELECT category AS k, COUNT(*) AS n FROM python_support GROUP BY category` (`:166-174`).
- Data cutoff time: the key `python_last_sync_at` is taken from `support_sync_state` (`:57-63`, `:164`).
- This endpoint counts rows of `python_support` and neither deduplicates nor counts `python_packages`.
- The other three read points in the same file: the daily trend reads `python_support_daily` (`:200-232`); the npm package list reads `npm_packages` and performs the same kind of full distribution statistics (`:238-340`); the npm daily trend reads `npm_daily` (`:342-375`).

### 3.2 `ECS/backend/gateway/services/stats_service.py`

**Home page**: the endpoint is `GET /api/dashboard/metrics`, with a 30-second in-process cache (`ECS/backend/gateway/routers/dashboard.py:56-72`).

- Total number of available third-party libraries, `_get_packages_total` (`ECS/backend/gateway/services/stats_service.py:140-174`):
  - Conan: `SELECT COUNT(*) FROM reg_packages` (`:149`; the statement is in `ECS/backend/gateway/repositories/registry_repo.py:284-288`).
  - Python: `SELECT COUNT(*) FROM python_support ps WHERE ps.flag = '否' OR EXISTS (SELECT 1 FROM python_packages pp WHERE pp.name = ps.name AND (pp.uploaded_at IS NOT NULL OR pp.registry_address IS NOT NULL))` (`:155-165`).
  - npm: `SELECT COUNT(*) FROM npm_packages` (`:169-171`).
  - The total is the sum of the three (`:174`). If any one of them fails, it is counted as 0 (`:166-167`, `:172-173`).
- Number of artifacts added in the last 7 days, `_get_packages_released_recently`: the number of `reg_packages` rows whose `created_at` is not earlier than 7 days ago, plus the number of `python_packages` rows meeting the same condition (`:177-206`).
- Artifact count trend, `_load_pkg_times` (`:296-378`):
  - Conan: `reg_packages.created_at` is taken for each row (`:309-315`).
  - Python: `python_support` is left-joined to `python_packages` on the condition that the package names are equal — `FROM python_support ps LEFT JOIN python_packages pp ON pp.name = ps.name WHERE ps.flag = '否' OR (pp.uploaded_at IS NOT NULL OR pp.registry_address IS NOT NULL)` (`:323-335`). The time is taken preferentially from `pp.created_at`, then from `ps.success_date`; when neither exists, the rows are spread evenly over the last 180 days in package-name order (`:337-351`).
  - npm: `npm_packages.published_at` is taken for each row; when it is null, the row is likewise spread over the last 180 days (`:355-375`).
- There are two places where `python_support` is joined to `python_packages`: an `EXISTS` subquery in `_get_packages_total` (`:158-163`) and a `LEFT JOIN` in `_load_pkg_times` (`:326-333`). The `LEFT JOIN` neither deduplicates nor restricts the rows on the `python_packages` side by version or by the "in the artifact registry" condition: each row of the query result contributes one time point (`:342-351`).

**Ecosystem overview**: the endpoint is `GET /api/ecosystem/overview` (`ECS/backend/gateway/routers/dashboard.py:157-164`), implemented in `get_ecosystem_overview` (`ECS/backend/gateway/services/stats_service.py:480-576`).

- Conan: `total` and `released` are the same, both `SELECT COUNT(*) FROM reg_packages` (`:509-511`).
- Python: `total` is `SELECT COUNT(*) FROM python_support ps`; `released` is the number of those rows with `flag = '否'` or satisfying the "in the artifact registry" criterion (`:517-526`; criterion at `:497-503`).
- npm: `total` and `released` are the same, both `SELECT COUNT(*) FROM npm_packages` (`:532-534`).
- `testing` is always 0 (`:571`); `wishlist` comes from the `wishlist_tasks` table (`:539-560`).
- The returned `total` is the sum of the `total` values of the three languages (`:566`).

**Popular artifacts**: the endpoint `GET /api/ecosystem/hot-packages` reads `hot_packages_stats`, and the read function is in the collection script (`ECS/backend/gateway/routers/dashboard.py:166-178`; `ECS/backend/collector/hot_packages.py:187-205`). Results are returned only when data for all three registries is present; otherwise the endpoint returns 404 (`ECS/backend/collector/hot_packages.py:205`; `ECS/backend/gateway/routers/dashboard.py:172-177`).

### 3.3 `ECS/backend/gateway/routers/python.py`

- Rows here are in units of "package name plus version": the unique constraint of `python_packages` is `(name, version)` (`ECS/backend/shared/schema_pg.sql:458`), and CNB synchronization writes one row for each version tag (`ECS/backend/gateway/services/cnb_sync_service.py:335-361`).
- `GET /api/python/stats`: `total` is `SELECT COUNT(*) FROM python_packages`; there are also grouped counts by `status` and by `category` (`ECS/backend/gateway/routers/python.py:45-80`).
- `GET /api/python/packages`: the list and the total both come directly from the rows of `python_packages`, without deduplication by package name (`ECS/backend/gateway/routers/python.py:25-39`; `ECS/backend/gateway/repositories/python_repo.py:68-92`).
- `GET /api/python/packages/{name}`: takes the first row by package name (the query has no ordering), and then fetches this package's wheel list (`ECS/backend/gateway/routers/python.py:41-43`; `ECS/backend/gateway/repositories/python_repo.py:95-111`; `ECS/backend/gateway/services/python_service.py:115-125`).
- `GET /api/python/mirror/status`: `package_count` is `SELECT COUNT(*) FROM python_packages` (`ECS/backend/gateway/services/python_service.py:145-149`).

### 3.4 `ECS/backend/gateway/routers/report.py`

**Data models**

- A single package, `ReportPackage`: `name` (required), `version` (nullable), `category` (nullable), `success_date` (nullable) (`:77-83`).
- A batch, `ReportBatch`: `packages` (at least 1), `batch_id` (nullable, recorded only in the audit log) (`:86-88`). The limit is 500 packages per batch (`:66`, `:466-470`).
- Validation rules: the package name is at most 128 characters long, may contain only letters, digits, dots, underscores, and hyphens, and must start with a letter or digit; the version is at most 64; the category must be one of the 8 category keys; the date format is `YYYY-MM-DD` (`:67-74`, `:448-459`).

**Endpoints**

- All three groups of routers are mounted under `/api` (`ECS/backend/gateway/main.py:292-294`); the routers' own prefixes are `/v1/report`, `/report`, and `/admin/reporters` respectively (`ECS/backend/gateway/routers/report.py:93`, `:167`, `:253-254`).
- External teams call with a token: `POST /api/v1/report/{lang}/no-adapt` (writes `flag = '否'`; `:105-126`) and `POST /api/v1/report/{lang}/published` (writes `flag = '是'`; `:128-160`). Authentication and rate limiting are in `ECS/backend/gateway/services/reporter_auth.py:54-116`.
- Platform users manage their own tokens: `GET`, `POST`, and `DELETE /api/report/my-token` (`:165-248`).
- Administrators manage reporting permissions: the group of endpoints under `/api/admin/reporters` (`:251-443`).

**Write statements**

- Writing `python_support` (`:502-525`):
  - Columns inserted: `name`, `version`, `flag`, `success_date`, `category`, `source` (fixed `'api_report'`), `first_seen`, `last_seen`.
  - Update on conflict: `version` (the old value is kept when the new value is null), `flag`, `success_date` (when the reported value is "是" and the new value is null, the old value is kept; when the reported value is "否", it is set to null), `category` (changed only when the new value is not `other`), `source` (written as `api_report`), and `last_seen` (`:510-521`).
- Writing `python_packages` (`:558-569`): when the report is "adapted and published" and the endpoint accepted at least one package, a background task queries CNB for each package's details; when they are found, it executes `INSERT INTO python_packages (name, version, uploaded_at, updated_at) … ON CONFLICT(name) DO UPDATE SET version = excluded.version, updated_at = …` (`:141-144`, `:529-570`).
- Writing `api_report_logs`: one row is inserted after each report request ends, with the columns `reporter_id`, `endpoint`, `lang`, `packages_total`, `accepted`, `rejected`, `status`, `detail`, and `ip` (`:114-124`, `:145-155`; the statement is in `ECS/backend/gateway/services/reporter_auth.py:155-167`).
- Writing `api_reporters`: INSERT (`:357-370`); updates of the token, status, and permissions (`:215-222`, `:240-244`, `:406-408`; the last-used time is updated during authentication at `ECS/backend/gateway/services/reporter_auth.py:102-106`); DELETE (`ECS/backend/gateway/routers/report.py:419-422`).

**Columns used for conflict detection**

- `python_support`: `ON CONFLICT(name)` (`:510`). The table's unique constraint is also on `name` (`ECS/backend/shared/schema_pg.sql:3557`).
- `python_packages`: `ON CONFLICT(name)` (`:563`). The table's unique constraint is `(name, version)` (`ECS/backend/shared/schema_pg.sql:458`).
- This INSERT statement supplies only the columns `name`, `version`, `uploaded_at`, and `updated_at` (`:560-562`); the `category` column is NOT NULL and has no default value (`ECS/backend/shared/schema_pg.sql:434`).

**Source protection**

- When the report endpoints write `python_support`, they do not check the `source` of the existing row; they always update, and they write `source` as `api_report` (`:510-521`).

## 4. Scheduling and How They Run

### 4.1 Quoted from `dev/backend-go/调研/采集器脚本-调研.md`

The following is quoted from the table in Section 2.1 of that document and the "supplementary facts" that follow it. That document read the current unit files under `ECS/_ops/`; under the constraints of this task, those files were not opened.

| Script | Timer name | Period | Working directory | Environment file |
|---|---|---|---|---|
| `registry_collector.py` | Archived copy `ohpcd-collector.timer`; that document says the production unit file is not in the repository | `OnCalendar=*-*-* 00/6:00:00`, i.e. every 6 hours; `Persistent=true` | `<后端目录（旧版本）>` (as written in the archived copy; an old directory name) | `<平台凭据文件>`; also `OHPCD_CONFIG=<平台配置文件>`; run user `ohpcd` |
| `support_sync.py` | `ohpcd-support-sync.timer` (the unit file is under `ECS/_ops/`) | `OnCalendar=*-*-* 04:40:00`, i.e. once a day; `Persistent=true` | `<后端目录（现行版本）>` | `<平台凭据文件>`; also `OHPCD_CONFIG=<平台配置文件>`; run user `ohpcd` |
| `hot_packages.py` | Has no timer of its own | Every day, after `support_sync.py` finishes the support list synchronization | Same as `support_sync.py` | Same as `support_sync.py` |
| `brew_sync.py` | No unit file in the repository | The file header says every 30 minutes; the period registered on the status page is 1800 seconds | Not recorded in the repository | Not recorded in the repository |
| `timeline_sync.py` | No unit file in the repository | The file header says "daily"; the period registered on the status page is 1800 seconds (that document notes that the two disagree) | Not recorded in the repository | Not recorded in the repository |
| `package_classifier.py` | Not run on its own | None | None | None |

- That document notes that the collector's production unit file is not in the repository, and that the working directory written in the archived copy, `<后端目录（旧版本）>`, is an old directory name (Section 2.1, "supplementary facts", first item).
- The `registry_collector.py` row of that document also relays a record in the comment of the production cleanup script: when verified on 2026-12-20, the collector was still running at 12:00 that day and had fetched 11,287 packages (Section 2.1, table).
- `cnb_sync_service.py` and `cnb_registry_client.py` run in the gateway process and have no separate timer (see 4.2).

### 4.2 Registration of the CNB Synchronization Task in `ECS/backend/gateway/services/scheduler.py`

- The task is named `cnb-sync`; the registration statement is `_register("cnb-sync", interval, "同步 CNB 制品仓（conan/pypi，6 小时）", enabled=True)` (the description string reads "Synchronize the CNB artifact registry (conan/pypi, every 6 hours)"), and it also registers an execution function that can be triggered manually (`:417-418`).
- The interval is taken from the configuration item `cnb_sync_interval_seconds`, whose default in the code is `21600` (`:411`; `ECS/backend/gateway/config.py:246`); the corresponding environment variable name is `CNB_SYNC_INTERVAL_SECONDS` (`ECS/backend/gateway/config.py:365`).
- The switch is the configuration item `cnb_sync_enabled`, true by default, with the corresponding environment variable name `CNB_SYNC_ENABLED` (`ECS/backend/gateway/config.py:252`, `:366`); when it is off, the task is not started (`ECS/backend/gateway/services/scheduler.py:400-402`).
- At startup, if the token and the username cannot be obtained, the task is not started either (`:405-410`). The token field's type in the configuration class is `SecretStr` (`ECS/backend/gateway/config.py:157`); what `:406` obtains is an object of this type, and `:408` evaluates its truth value directly (whether this branch can actually be triggered when the token is empty was not verified; see Section 7).
- The periodic loop `_run_periodic` by default executes once immediately after startup and then once per interval (`:177-226`; the call site at `:419-422` specifies nothing different).
- This task is started only in the leader process that has acquired the file lock (`ECS/backend/gateway/main.py:100-112`, `:136`, `:144`).
- The task status can be viewed via `GET /api/admin/scheduler/tasks` (`ECS/backend/gateway/routers/admin.py:221-228`; `ECS/backend/gateway/services/scheduler.py:125-130`).

### 4.3 Timers Listed on the Status Page in `ECS/backend/gateway/routers/admin_system_status.py`

- The list of timers is written in `TIMERS`; each entry is a "display name, and how many seconds without a successful run count as abnormal", and that number of seconds is 1.5 times the period (`:53-67`).

| Timer | Display name | Threshold (seconds) | Source |
|---|---|---|---|
| `ohpcd-collector.timer` | Artifact catalog collection | 1.5 times 6 hours | `:60` |
| `ohpcd-catalog-export.timer` | Ecosystem catalog export | 1.5 times 1 hour | `:61` |
| `ohpcd-brew-sync.timer` | brew formula synchronization | 1.5 times 30 minutes | `:62` |
| `ohpcd-timeline-sync.timer` | Timeline synchronization | 1.5 times 30 minutes | `:63` |
| `ohpcd-buildbot-watchdog.timer` | Build engine watchdog | 1.5 times 5 minutes | `:64` |
| `ohpcd-buildbot-maint.timer` | Build engine routine maintenance | 1.5 times 1 day | `:65` |
| `ohpcd-support-sync.timer` | Support list synchronization | 1.5 times 1 day | `:66` |

- The comment above the list states each timer's period: collection `00/6:00:00`, i.e. every 6 hours; catalog export every hour; brew sync and timeline sync `*:00/30:00`, i.e. every 30 minutes; watchdog `OnUnitActiveSec=5min`; routine maintenance at 04:30 and support list sync at 04:40, i.e. once a day. The comment also states that these periods are copied from the unit files and that this list must be updated whenever a unit file is changed (`:55-58`).
- `cnb-sync` is not in this list; it is a task inside the gateway process (see 4.2).
- How the status is determined: a timer that is not enabled is recorded as not running; the last run result and exit time recorded by systemd are read, and if the last success was longer ago than the threshold the timer is recorded as degraded, and if the last run failed it is recorded as not running (`:171-207`).

### 4.4 Archived Unit Files (`ECS/_archive/ops-history/systemd/`)

The `.timer` files were opened to verify the periods; for the `.service` files, only the few kinds of lines the task permits reporting were viewed.

| File | Line | Content |
|---|---|---|
| `ohpcd-collector.timer` | `:6` | `OnCalendar=*-*-* 00/6:00:00` |
| `ohpcd-collector.timer` | `:7` | `Persistent=true` |
| `ohpcd-collector.service` | `:7` | `User=ohpcd` |
| `ohpcd-collector.service` | `:9` | `WorkingDirectory=<后端目录（旧版本）>` |
| `ohpcd-collector.service` | `:10` | `EnvironmentFile=<平台凭据文件>` |
| `ohpcd-collector.service` | `:12` | `ExecStart=<后端目录（旧版本）>/.venv/bin/python -m collector.registry_collector` |
| `ohpcd-gateway.service` | `:7` | `User=ohpcd` |
| `ohpcd-gateway.service` | `:9` | `WorkingDirectory=<后端目录（旧版本）>` |
| `ohpcd-gateway.service` | `:10` | `EnvironmentFile=<平台凭据文件>` |
| `ohpcd-gateway.service` | `:12-16` | `ExecStart=<后端目录（旧版本）>/.venv/bin/uvicorn gateway.main:create_app --factory --host 127.0.0.1 --port 8098 --workers 2` |
| `ohpcd-dispatcher.service` | `:8` | `User=ohpcd` |
| `ohpcd-dispatcher.service` | `:10` | `WorkingDirectory=<后端目录（旧版本）>` |
| `ohpcd-dispatcher.service` | `:11` | `EnvironmentFile=<平台凭据文件>` |

- Each of the three `.service` files has 1 `Environment` line, which was not read.
- This directory has no unit files for support list sync, brew sync, or timeline sync.
- The working directory in the archived copies is `<后端目录（旧版本）>`; the current support list sync unit file quoted in 4.1 says `<后端目录（现行版本）>`.

## 5. Whether the Go Rewrite Contains This Collection Code

- There is no Go implementation of the collection code. The `.go` files in the Go repository were searched by table name and by keywords such as "support sync", "cnb", "`/-/packages`", "registry.npmjs.org", "ohos-python", "ohos-ports", "hot packages", and "brew sync", and `insert into`, `update`, and `delete from` targeting these tables were searched for separately; no write statement matched.
- The Go code contains only endpoint code that reads these tables:

| File in the Go repository | What it does |
|---|---|
| `backend-go/internal/routes/catalog/support.go` | `GET /api/python/support` (reads `python_support` and `support_sync_state`; `:52-132`) and the daily trend endpoint (reads `python_support_daily`; `:226-240`) |
| `backend-go/internal/routes/catalog/python.go` | Python package list, details (including reads of `python_wheels`; `:258-262`), statistics, and mirror status (reads `python_packages`; `:170-359`) |
| `backend-go/internal/routes/catalog/registry.go` | Conan artifact list, category summary, statistics, and details (reads `reg_packages`; `:168-298`) |
| `backend-go/internal/routes/bizops/ecosystem.go` | Ecosystem overview (reads `reg_packages`, `python_support`, `python_packages`, and `npm_packages`; `:98-134`) and popular artifacts (reads `hot_packages_stats`; `:58-80`) |
| `backend-go/internal/routes/bizops/npm.go` | npm package list (reads `npm_packages` and `support_sync_state`; `:71-155`) and daily trend (reads `npm_daily`; `:195-208`) |
| `backend-go/internal/routes/resources/discovery.go`, `brew.go` | The former is a discovery service list text hard-coded in the code, which contains the address of the CNB artifact registry (`discovery.go:47-71`); the latter reads the brew manifest file (`brew.go:14-47`); from line 50 of the same file onward is `GET /api/brew/catalog` (`brew.go:50-105`). The `backend-go/internal/routes/resources/` directory is untracked content in the Go repository's working tree and does not belong to commit `ebc1eaa` |
| `catalog/python.go`, `catalog/registry.go`, `bizops/ecosystem.go`, and `bizops/npm.go` under `portalapi/internal/portalapi/` | Read endpoints corresponding to the ones above; files with the same names exist under `ECS/portalapi/` |

- The Go code has no part of the home page metrics that uses these tables: searching for `dashboard/metrics`, `packages_total`, and `packages_trend` matched nothing.
- The Go code has no report endpoints: searching for `v1/report`, `no-adapt`, `api_reporters`, `api_report_logs`, `my-token`, and `admin/reporters` matched nothing.
- The Go code has no CNB synchronization task: `cnb-sync` appears only in the sample data of one test file (`backend-go/internal/app/approutes_test.go:120-121`).
- The Go repository's `backend/` directory is a copy of the Python backend and contains the same 6 scripts under `backend/collector/`. Compared one by one with `ECS/backend/`: `support_sync.py`, `hot_packages.py`, `brew_sync.py`, `package_classifier.py`, `timeline_sync.py`, `cnb_sync_service.py`, `cnb_registry_client.py`, `scheduler.py`, and `schema_pg.sql` are identical in content; `registry_collector.py` differs only in line endings; `python_repo.py` and `registry_repo.py` differ in how search escaping is written (the Go repository's copy has no `LIKE_ESCAPE`). Whether this Python copy is deployed or run was not verified.

## 6. Parsing of the Upstream Support List

The parsing function is `parse_support_markdown`, located at `ECS/backend/collector/support_sync.py:211-241`.

- **How the header row is recognized**: it is not recognized by its text. Each line starting with `|` is processed: the leading and trailing `|` are stripped and the line is split on `|` into cells (`:220-224`); lines with fewer than 5 cells are skipped (`:225-226`); lines whose 2nd cell is empty, or whose 4th cell is neither `是` nor `否`, are skipped — this is how the header row and the separator row are skipped (`:227-229`).
- **Which cells are taken**: only the first 5 cells, corresponding in order to the sequence number, library name, version number, whether migration is needed, and final success date (`:214`, `:227`). The library name and the migration flag are stored as is; the version number is stored as null when empty; the success date is stored only if it matches `YYYY-MM-DD`, otherwise it is stored as null (`:186`, `:233-240`).
- **How duplicate rows are handled**: when a library name is repeated, the row of its first occurrence is kept (`:219`, `:230-232`).
- **The newly added "Adapted Python Versions" column**: it is currently not read. The function's comment states that "later columns are not collected (upstream added the 'Adapted Python Versions' column at the end in 2026-12)" (`:214-215`); the 6th cell onward does not enter any variable (`:227`).

The corresponding tests are in `ECS/backend/tests/test_support_sync.py`:

- There are two sample headers: the current header has 6 columns (sequence number, library name, version number, whether migration is needed, final success date, and adapted Python versions; `:7`); the old header has 5 columns (`:8`). The separator row is written with 5 columns (`:9`).
- Columns covered by assertions: library name (`:23`, `:34`, `:50`), version number (`:24`, `:51`), whether migration is needed (`:25`, `:27`), and success date (`:26`, `:28`, `:35`, `:52`). The sequence number column and the "Adapted Python Versions" column have no assertions.
- Cases covered: a 6-column row can be parsed (`:13-28`); a 5-column row can still be parsed (`:30-35`); the handling of the header row, the separator row, rows with too few cells, rows with duplicate library names, rows with a wrong date format, and rows that are not table rows (`:37-52`); empty input and input without a table return an empty list (`:54-56`).
- Another test, `ECS/backend/tests/test_routers/test_support.py:140-182`, also calls this function, and its assertions likewise cover only the library name, version number, migration flag, and success date (`:146-178`).

## 7. Items Not Verified

| No. | Item | Why it was not verified |
|---|---|---|
| 1 | The timer unit files actually installed on the production machine: the current periods, working directories, and environment files of the collector, support list sync, brew sync, and timeline sync | The current files are under `ECS/_ops/`, which the task forbids opening; only the archived copies and the research document's account of them were read. Confirming this would require logging in to the server |
| 2 | The content of the `Environment` lines in the three archived `.service` files | The task stipulates that they are not to be read or reported |
| 3 | The actual structure of these tables in the production and test databases: the form and names of the unique constraints, whether migrations 084 through 096 have been executed, and the row counts of each table | Requires connecting to the database, which the task forbids |
| 4 | The runtime behavior of the statement in `report.py` that writes `python_packages`: whether `ON CONFLICT(name)` matches the `(name, version)` unique constraint on the table; whether an error occurs when the INSERT statement does not supply the `category` column | No code was run and no database was connected to. Only the wording of the statement against the CREATE TABLE statement was verified |
| 5 | Whether the branch in `scheduler.py:405-410` that does not start the task when the token and the username cannot be obtained is actually triggered when the token is empty | The token obtained is an object of type `SecretStr`, and the truth-value test applies to that object; this was not verified by running the code |
| 6 | The actual responses of the CNB endpoints: whether the list endpoint includes versions and tags, whether the detail endpoint includes license and homepage, the meaning of the `count` field, and the response structure of the tags endpoint | The CNB endpoints were not called; only the comments in the code were read, and the code comments are inconsistent with each other (see 1.6) |
| 7 | Whether the public CNB documentation has an endpoint that "lists all files of a package" | 5 pages were checked (see below) and no description of such an endpoint was found; the endpoint list file was truncated while being read, so its absence cannot be asserted on that basis |
| 8 | The current header and column count of the upstream support list | Verified on 2026-12-21 00:30 (the public file was fetched once; 3,517,219 bytes): the header is `序号 | 库名 | 版本号 | 是否需要迁移 | 最终成功日期 | 已适配 Python 版本` (sequence number, library name, version number, whether migration is needed, final success date, adapted Python versions), and all 61,740 data rows have 6 cells with a value in the 6th |
| 9 | Whether the npm download count API `api.npmjs.org/downloads/point/last-month/…` is currently available | It was not called |
| 10 | The actual output format of the `conan list` and `conan graph info` commands | `conan` was not run |
| 11 | The actual values of the environment variables (`OHPCD_SUPPORT_LIST_URL`, `CNB_REGISTRY_*`, `CNB_SYNC_*`, etc.) | The task stipulates writing only variable names and default addresses, not reading values |
| 12 | Whether the tests mentioned in this document pass on the current code | The tests were not run |
| 13 | The complete logic of `timeline_sync.py` | The task required only a one-line description, and only the file header and the constant-definition lines were read |
| 14 | Whether the Python copy in the Go repository's `backend/` directory is deployed or run | Only file comparison was done; the deployment documentation and the server were not checked |
| 15 | Whether the statements about `python_wheels` in the documents under `dev/` in the workspace root repository are accurate | Only the occurrences were counted; the content was not checked item by item |
| 16 | The callers of `registry_repo.delete_package` in non-test code | Not checked one by one |

The 5 pages visited for item 7:

1. `https://docs.cnb.cool/zh/`: the home page, which has no description of artifact registry endpoints, only two entry links, "制品库" (artifact registry) and "Open API".
2. `https://docs.cnb.cool/zh/artifact/intro.html`: an introduction to the artifact registry, listing the sub-pages for each kind of artifact registry, without listing any endpoint path.
3. `https://docs.cnb.cool/zh/artifact/pypi.html`: usage instructions for the PyPI artifact registry, giving only the index address `https://pypi.cnb.cool/cnb/pypi-repo/-/packages/simple` and how to pull and upload with pip, twine, and poetry; there is no description of an endpoint that "lists all files of a package".
4. `https://docs.cnb.cool/zh/develops/openapi.html`: an Open API overview, with no endpoint paths, pointing to `https://api.cnb.cool` and `https://api.cnb.cool/swagger.json`.
5. `https://api.cnb.cool/swagger.json`: the content read was truncated partway through, and the visible part contains no artifact-registry-related paths.

The content of these 5 pages was read as relayed by a web scraping tool and was not checked verbatim against the original.
