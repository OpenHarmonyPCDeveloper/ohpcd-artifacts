# 架构图英文版的全部文字，与 arch_text_zh_cn.py 逐项对应。只放文字，不放位置。
# 标识符、命令、主机名与仓库地址原样保留；「一期」按约定译作 issue。

FONT_SCALE = 0.86

TITLE = "OHPCD artifact collection (ohpcd-artifacts): architecture, related repositories, artifact registries and where the data goes"
SUBTITLE = ("Data flows from left to right: external sources and artifact registries → the component collects them into its own database → the GitHub Actions pipeline builds the data package → it is published as a Release of this repository → it is supplied to the readers. "
            "The grey band lower down is the legacy chain still running in production; at the very bottom is the data relationship of each table.")
BASIS = "Based on: the README and the design documents under docs/ of the component repository (verified on 2026-12-24). Solid lines are data flows that exist in the pipeline today; purple dotted lines are future plans whose approach is decided but not implemented yet."
SVG_TITLE = "OHPCD artifact collection: architecture, related repositories, artifact registries and where the data goes"
SVG_DESC = "External sources and artifact registries, the component, the pipeline, Releases, readers, the legacy chain still running, and the data relationship of each table."

LEGEND = "Legend"
LEGEND_ITEMS = [
    "Data flow (exists in the pipeline today)",
    "Invocation: the pipeline runs the component's subcommands",
    "Legacy chain still running (to be retired later)",
    "Future plan (approach decided, not implemented yet)",
]

ZONES = [
    "1. External sources and artifact registries",
    "2. Artifact-collection component ohpcd-artifacts",
    "3. Pipeline publish.yml (GitHub Actions)",
    "4. Publishing: Releases of this component repository",
    "5. Who the data is supplied to",
]
OLD_ZONE = "6. Legacy chain still running in production (retired once the pipeline is usable; retiring it needs the user's approval)"
TABLE_TITLE = "7. Data relationships: where each table's data comes from, which job collects it, which attachment holds it in the Release, and who uses it"

# 1. External sources and artifact registries
REG_HEADER = "Artifact registries (CNB, under this organization, OpenHarmonyPCDeveloper)"
REGISTRIES = [
    ("PyPI registry pypi — api.cnb.cool", [
        "Package list (paginated), package details, version tags; the version detail endpoint gives the size of each file",
        "Needs the token CNB_REGISTRY_TOKEN (anonymous access gets 401)",
    ]),
    ("Conan registry conan — api.cnb.cool", [
        "Package list and package details (they complement what conan list returns)",
        "Needs the token CNB_REGISTRY_TOKEN",
    ]),
    ("PyPI file listing page — pypi.cnb.cool/…/simple/<package>/", [
        "All file names of each package with their SHA-256 (the source of wheel-level data)",
        "Readable anonymously",
    ]),
    ("Conan artifact registry — remote ohpcd (conan.cnb.cool)", [
        "Recipe list: conan list '*' -r ohpcd -f json",
        "The search endpoint works anonymously; the pipeline registers the remote and does not log in",
    ]),
]
PUB_HEADER = "Public sources (readable anonymously) and this organization's formula repository"
PUBLIC_SOURCES = [
    ("Upstream adaptation list — ohos-python-support-list (GitHub, MIT)", [
        "The first 5 columns of support_list.md, plus 8 category files",
    ]),
    ("No-adaptation-needed list — ohos-ports/ohos-compatible-packages (GitHub, MIT)", [
        "Names and versions of the npm packages that need no adaptation (jsonl)",
        "Directory listing fetched through the GitHub API (with GITHUB_API_TOKEN)",
    ]),
    ("npm public registry — registry.npmjs.org, api.npmjs.org", [
        "Search for the adapted packages under @ohos-ports (name, version, publish time); monthly download count of each package",
        "npm Open Source Terms: public API only, at most 5 million requests a month",
    ]),
    ("brew formula repository — OpenHarmonyPCDeveloper/ohpcd-brew (GitCode)", [
        "The component checks it out and runs its tools/gen_manifest.py to generate the formula manifest",
    ]),
    ("Official HarmonyBrew formula list — harmonybrew.atomgit.com", [
        "Only the number of formulas is counted",
    ]),
]

# 2. The component
JOBS_HEADER = "The four collection jobs (run one after another)"
JOBS = [
    ("registry", "every 6 hours", [
        "Reads the registry APIs (PyPI registry, Conan registry), the PyPI file listing pages and the version detail endpoint.",
        "Writes registry_packages, registry_versions, registry_files, and the mirror tables py_packages and reg_packages (same columns as the platform tables).",
        "If no packages can be listed, the job is recorded as failed; if the token is missing or the API answers 401 or 403, it exits with code 4.",
        "File listing pages: packages whose version tags changed are fetched in every round, the others once a day; the version detail endpoint is then asked for the size of each file.",
    ]),
    ("conan", "every 6 hours", [
        "Runs conan list for the list of recipes in the Conan registry,",
        "and writes the mirror table reg_packages (no rows deleted).",
    ]),
    ("support", "daily", [
        "Reads the upstream adaptation list, npm search and monthly download counts,",
        "and the no-adaptation-needed list.",
        "Writes the mirror tables py_support, py_support_daily,",
        "npm_packages, npm_daily,",
        "support_sync_state.",
        "The popular-artifact statistics also read the two artifact registries (token needed),",
        "writing hot_packages_stats.",
    ]),
    ("brew", "hourly (timer: every 30 minutes)", [
        "Checks out the formula repository and runs its script, writing brew-manifest.json; also counts the official formulas.",
    ]),
]
OTHER_HEADER = "Other subcommands and verification programs"
OTHER = [
    ("package", ["Builds the data package from the component's own database: 13 attachments, release.json, SHA256SUMS"]),
    ("state save / restore", ["Saves the top-level files of the data directory as the state archive state.tar.gz, or restores them"]),
    ("due", ["Decides by period which jobs this run has to execute"]),
    ("contractcheck", ["Verifies the data package and the state attachment; decides whether this run creates a Release"]),
    ("python-load / python-reload", ["Generates the 5 files for loading the platform's two Python tables (a person runs them with psql)"]),
    ("serve", ["Control endpoint on a local socket (called by the gateway in the fallback deployment)"]),
    ("export", [
        "Pushes the manifests to the data branch of the distro repository;",
        "the first version of the pipeline does not run it.",
    ]),
    ("compare / seed-adapted", ["At cutover, compares the component's database with the platform tables one by one"]),
]
DB_TITLE = "The component's own database artifacts.db (SQLite)"
DB_LINES = [
    "The four jobs write their results into this database.",
    "runs: one row per run (success or not, start and end, error)",
    "registry_packages, registry_versions, registry_files: packages, versions and files of the artifact registries",
    "support_rows: each row of the upstream adaptation list",
    "Mirror tables (same columns as the platform tables): py_support, py_support_daily, py_packages,",
    "npm_packages, npm_daily, reg_packages, hot_packages_stats, support_sync_state",
    "Other top-level files of the data directory: brew-manifest.json; plus fingerprints.json when it does not push",
]
CONF_TITLE = "Settings and credentials"
CONF_LINES = [
    "Credentials are read only from environment variables and never written to any file. CNB_REGISTRY_TOKEN (the user name is fixed as cnb): used when the registry job and the popular-artifact statistics of the support job read the artifact registries.",
    "OHPCD_DB_URL: used for writing the platform tables and for comparing; OHPCD_GIT_PUSH_TOKEN and BREW_JWS_PRIVATE_KEY: used by export for pushing and signing.",
    "OHPCD_ARTIFACTS_CONTROL_TOKEN: the control endpoint; the pipeline also uses the GITHUB_TOKEN that GitHub provides automatically to create the Release.",
    "GITHUB_API_TOKEN (provided by Actions in the pipeline): used by support when it reads the GitHub API to list the no-adaptation-needed list.",
]

# 3. The pipeline
PIPELINE_TAG = "pipeline"
STEPS = [
    ("Trigger", ["Manual (may name the jobs to run), or scheduled: hourly, deciding by period."]),
    ("1  Check out and build", ["Builds ohpcd-artifacts and contractcheck."]),
    ("2  Restore state", ["First tries the Actions cache, then the state attachment of the previous Release; with neither, it is a cold start."]),
    ("3  Prepare the environment", ["Installs a pinned Conan 2 from a list with checksums; registers the artifact registry (no login); writes the pipeline's settings file."]),
    ("4  Collect", ["collect.sh first uses due to decide which jobs to run, then runs the four jobs on the left one after another; the artifact-registry token is given only to registry and support, GITHUB_API_TOKEN only to support."]),
    ("5  Save state", ["Saves the component's database and the top-level files of the data directory as this run's state attachment state.tar.gz."]),
    ("6  Build and verify the data package", ["package builds 13 attachments, release.json and SHA256SUMS; contractcheck check-release verifies them one by one."]),
    ("7  Decide whether this run creates a Release", ["Created only when the primary data of the platform tables differs from the previous issue; with no change, an issue is still created 6 hours after the previous one."]),
    ("8  Create the Release (a separate job with write permission)", ["Creates a draft and uploads, downloads the attachments back and verifies each one; publishes only when they pass."]),
    ("9  Save the state in the cache", ["Reached only when the whole run succeeded: the state is saved whether or not a Release was created, for the next run."]),
]

# 4. Publishing
REL_TAG_TITLE = "One Release issue: tag catalog-<UTC date>-<hour and minute>"
REL_TAG_LINES = [
    "Created only when something changed; about 4 issues a day in normal operation; the most recent 14 days are kept; a published issue is never overwritten.",
]
STATE_TITLE = "state.tar.gz — state attachment"
STATE_LINES = [
    "The component's database and the top-level files of the data directory. Only for the pipeline's next run to restore its state; readers do not take it.",
]
ATT_TITLE = "The 13 attachments under platform/ (all rows of one table each, jsonl.gz, one row per line)"
ATT_HEAD = ["Table", "Primary-data attachment", "Volatile-data attachment"]
ATT_ROWS = [
    ("python_support", "Yes", "Yes: sync time, etc."),
    ("python_packages", "Yes", "Yes: uploaded_at, pull counts"),
    ("reg_packages", "Yes", "Yes: updated_at, pull counts"),
    ("npm_packages", "Yes", "Yes: sync time, etc."),
    ("python_support_daily", "Yes", "—"),
    ("npm_daily", "Yes", "—"),
    ("python_wheels", "Yes", "—"),
    ("support_sync_state", "—", "Yes"),
    ("hot_packages_stats", "—", "Yes"),
]
ATT_NOTE = ("An attachment is named platform/<table>.jsonl.gz, with .volatile added for volatile data. Primary data is the columns that are new only when the content changes; volatile data is pull counts and the sync time of each row, plus two small tables that change on every collection. "
            "Both kinds are complete data; readers download only those whose content differs from what they hold.")
MANIFEST_TITLE = "release.json — manifest file"
MANIFEST_LINES = [
    "Tag, repository name, generation time, whether it is a cold start;",
    "for each attachment: number of bytes, SHA-256 and row count.",
]
SUMS_TITLE = "SHA256SUMS — checksum file"
SUMS_LINES = [
    "One line for each attachment and for release.json,",
    "in the same format as the output of sha256sum.",
]
PUB_TITLE = "Before and after publishing"
PUB_LINES = [
    "Creates a draft and uploads 15 files.",
    "Downloads the attachments back and verifies the byte count and SHA-256 of each; publishes only after they pass, and marks it as the latest issue.",
    "Deletes Releases older than 14 days (not the latest issue and the previous one).",
]
LATER_TITLE = "To be added later"
LATER_LINES = [
    "The published signature SHA256SUMS.jws.json, a small index task-index.jsonl.gz for looking up a publishing result by task number, and the Release record file.",
]

# 5. Who the data is supplied to
READERS_NOTE = "Overview of the readers of the data package (rows 2 and 3 are drawn below; the readers of row 4 are in the grey band at the bottom):"
READERS_HEAD = ["Who reads", "What they read", "From where", "Status"]
READERS_ROWS = [
    ["The next run of the pipeline", "state.tar.gz of the previous issue", "Releases of this repository; the Actions cache", "Exists today"],
    ["The website's ingestion task (a Go gateway module)", "13 attachments, release.json, SHA256SUMS", "The Release directly; primary data first from AtomGit", "Future plan"],
    ["The program that decides whether a contributor task is complete", "Small files and the small index in the version directory", "Read-only, from the version directory prepared by the ingestion task", "Future plan"],
    ["Gateway, portal pages, DevBox, PolarisTerm, etc.", "6 files, the fingerprint file, the brew formula manifest", "AtomGit, downloaded by blob ID", "Reading today"],
]
READERS_NOTE2 = "Today's readers do not verify checksums. Once they all read the Releases instead, whether to keep pushing the data branch will be decided separately."
FUT_HEADER = "Future readers (approach decided, not implemented yet)"
INGEST_TITLE = "The website's ingestion task (a separate module in the Go gateway)"
INGEST_LINES = [
    "Runs once when a publishing notification arrives, and additionally verifies once an hour. It first verifies the checksum file, the manifest file and the byte count, SHA-256 and row count of each attachment, "
    "and swaps them in only when everything passes; small files and volatile data are downloaded directly from the Release, primary data is taken from AtomGit by blob ID. On failure the whole batch is discarded and the previous one stays in use, with retries after 1, 5 and 15 minutes.",
]
LOAD_TITLE = "The component's \"write the platform tables\" subcommand (on the platform's server)"
LOAD_LINES = [
    "Reads the attachments and the manifest file under platform/, one transaction per table;",
    "records \"this tag is in use\" only after all 9 tables are written.",
]
PLATFORM_DB_TITLE = "The platform database (PostgreSQL)"
PLATFORM_DB_LINES = [
    "python_support, python_support_daily",
    "python_packages, python_wheels",
    "reg_packages",
    "npm_packages, npm_daily",
    "support_sync_state, hot_packages_stats",
    "Written today by the legacy chain; later by the subcommand above.",
]
JUDGE_TITLE = "Contributor-task decision program"
JUDGE_LINES = [
    "Decides whether a contributor task is complete. It reads only the version directory put in place by the ingestion task after verification: three small files, and a small index for looking up a publishing result by task number.",
    "Possible only after the small index is added to the Release.",
]
PAGES_TITLE = "The website's pages and endpoints (already reading these 9 tables)"
PAGES_LINES = [
    "For example the package list and the \"adapted\" decision, the latest update time of the category statistics, the support list, daily new counts, popular-artifact statistics.",
]
FUT_NOTE = "None of these three (the ingestion task, writing the platform tables, the decision program) is implemented yet; connecting the ingestion task with the discovery service and with DevBox is also in the future plans."

# 6. The legacy chain
OLD = [
    ("Collection scripts and timers in the platform repository (Python)", [
        "All read the same external sources as the component. support_sync.py daily at 04:40 (it calls hot_packages.py at the end)",
        "cnb-sync inside the gateway process every 6 hours",
        "registry_collector.py every 6 hours",
        "brew_sync.py every 30 minutes",
    ]),
    ("The platform database (PostgreSQL)", [
        "9 tables; the same database as the one above on the right",
        "Written today directly by these scripts",
    ]),
    ("The old export: tools/gen_catalogs.py in the distro repository", [
        "Timer ohpcd-catalog-export, hourly",
        "Connects to the platform database to generate the files; commits and pushes only when something changed",
        "After pushing, writes the fingerprint file (each file's blob ID and byte count)",
    ]),
    ("The data branch of the distro repository (OpenHarmonyPCDeveloper/distro)", [
        "6 files under catalog/: the four manifests python-status, python-packages, npm-packages and conan-packages, manifest.json, ohpcd-brew-formula.jws.json",
        "Plus three site manifests written only in the staging directory (software center, documentation site, skill market)",
    ]),
    ("Today's readers (all download from raw.atomgit.com by blob ID, without verifying checksums)", [
        "Gateway (Python version; a Go version is being rewritten): discovery endpoint /api/discovery, catalog endpoints, brew endpoints; reads the local fingerprint file, endpoints.json, manifest.json and the brew formula manifest",
        "Developer resources page of the portal: reads manifest.json",
        "DevBox: reads 5 catalog files",
        "PolarisTerm (ai-terminal): reads python-status, python-packages, manifest.json",
        "brew formula page: fetches the signed formula manifest through a gateway redirect",
    ]),
]
OLD_NOTE = ("The content and location of these 6 files stay the same; the first version of the pipeline does not run export and does not update the data branch. In the fallback deployment (the component installed on the production server), the component's export pushes the same 6 files and adds python-wheels.json.gz, "
            "and the load files generated by python-load are loaded into the two Python tables by a person with psql.")

# 7. Data relationships
DATA_HEAD = ["Platform table", "Data comes from", "Collecting job", "Attachment in the Release", "Who uses it (the website's pages and endpoints read the platform tables)"]
DATA_ROWS = [
    ("python_support", "First 5 columns of the upstream adaptation list; rows added from the two artifact registries (source is registry_only)", "support, registry", "Primary + volatile data",
     "Support list. The platform also holds rows written by its report API (source is api_report); they stay in the platform and are not in the attachment"),
    ("python_support_daily", "Daily snapshot of python_support", "support", "Primary data", "Daily new counts"),
    ("python_packages", "Packages, versions and details from the artifact registries' PyPI registry pypi", "registry", "Primary + volatile data", "Package list; \"adapted\" is decided by uploaded_at or a non-empty registry_address"),
    ("python_wheels", "File names and SHA-256 from the PyPI file listing page; file sizes from the version detail endpoint (size 0 means unknown)", "registry (derived from registry_files)", "Primary data",
     "Wheel-level data"),
    ("reg_packages", "Package list and details from the artifact registries' Conan registry conan; recipe list from conan list", "registry, conan", "Primary + volatile data",
     "Package list, versions sorted newest first by updated_at; \"latest update\" of the category statistics"),
    ("npm_packages", "Adapted packages under @ohos-ports found by npm search", "support", "Primary + volatile data", "List of adapted npm packages"),
    ("npm_daily", "Daily snapshot of npm_packages", "support", "Primary data", "Daily new counts"),
    ("support_sync_state", "Time when each support sync round completed", "support", "Volatile data", "Passed to the front end as is"),
    ("hot_packages_stats", "Lists of the PyPI and Conan artifact registries and npm monthly download counts", "support (popular-artifact statistics, token needed)", "Volatile data", "Popular-artifact statistics"),
    ("(not in an attachment) brew formula manifest", "brew-manifest.json generated by the script in the ohpcd-brew repository", "brew", "No attachment; kept with the state archive", "Read by the brew catalog endpoint of the gateway (generated today by the old brew_sync.py)"),
]
DATA_NOTE = ("Note: the rows in an attachment are complete data, not deltas; when they are written into the platform tables, python_packages and reg_packages delete rows that are no longer in the list only after the registry round has succeeded and the manifest file allows deletion. "
             "The periods are the values used in the pipeline (registry and conan every 6 hours, support daily, brew hourly); the periods of the timers in the fallback deployment are in the grey band above.")
