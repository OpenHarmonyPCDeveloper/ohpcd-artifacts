# Facts About the Count Convention

[English] | [简体中文](../../research/count-convention-facts.md)

- Data collection time: 2026-12-21, 00:30 to 00:36 (Beijing time, read from the clock); from 00:42 to 00:47 the figures were recalculated once more as a check, using the complete file name parsing rules, and the figures below follow that check.
- Only public files were retrieved; no server was logged in to, and no database was read.
- What was retrieved: the upstream adaptation list once (3,517,219 bytes); the file listing pages of the artifact registry's pip index 84 times, corresponding to 83 different packages (`Pillow` and `pillow` are the same page and were retrieved twice). The package names came from two parts: 62 were taken from the 7,346 package names in the published version list `python-packages.json.gz`, one out of every 120 in alphabetical order; another 21 were specified separately (common pure Python packages and representative third-party libraries).
- The figures for the published files are taken from a fixed batch (`data` branch commit `b6cfe75`).
- The root address of the artifact registry index (the page that lists all package names) returned 404, so the package names were taken from the published version list.
- Besides the files compiled for this platform, the index pages contain a large number of generic wheels and source packages (for example, setuptools has 629 versions); these are not counted in the "HarmonyOS wheels" below.

## 1. Range of Runtime Versions

In `manifest.json`, the `python` runtime has 4 versions: `3.12.15`, `3.13.16`, `3.14.8`, and `3.15.0` (the version keys are all of the form `kernel-1.13.0/<版本>`). In the discovery document, `runtimes.python.latest` is `3.12.15`; it gives only the latest version, not all versions.

## 2. What the Two Published Python Lists Currently Look Like

| File | Fields in each row | Number of rows |
|---|---|---|
| `python-status.json.gz` (status list) | `name`, `version`, `status`, `category` | 56,364 |
| `python-packages.json.gz` (version list) | `name`, `version` | 12,163 |

The two files have the same top-level fields: `schema_version`, `generated_at`, `kind`, `ecosystem`, `rows_total`, `packages`, and `note`.

- Status list: `status` has three possible values — `pure_python` 49,157, `adapted` 6,951, and `in_progress` 256; `category` has eight possible values — `other` 42,357, `ai-ml` 3,702, `dev-test` 3,005, `system-cloud` 2,987, `web-network` 2,309, `data-science` 1,059, `database` 655, and `office` 290.
- Version list: 7,346 package names. There are 3,448 rows whose `version` is written as `latest`, involving 3,448 package names, all of which also have rows with real version numbers; after these rows are removed, there are 8,715 (package name, version) pairs, all distinct. Another 10 rows have version numbers with a local version segment or an epoch (such as `1.5.1+ohos1` and `1!1.0.0`).
- Origin of the `latest` rows: when the synchronization service writes `python_packages`, it writes the version as `latest` when the tag name cannot be obtained (`ECS/backend/gateway/services/cnb_sync_service.py:336-339`). The inference is that the artifact registry's detail endpoint returns "latest" as a tag without a name; no endpoint requiring credentials was called, so this point remains to be verified (one look at the raw response of the endpoint is enough).

## 3. Upstream Adaptation List

| Item | Value |
|---|---|
| Header | `Index | Library name | Version number | Migration needed | Final success date | Adapted Python versions` |
| Data rows | 61,740 (all have 6 cells, and the 6th cell always has a value) |
| Migration needed | 是 (yes) 8,701; 否 (no) 53,039 |
| Library names (as written) | 59,761 |
| Library names that appear in more than one row | 1,128 (numpy 43 rows, cryptography 29, grpcio 23, regex 21, aiohttp 19, pydantic-core 16, jaxlib 16, lxml 14) |
| (Library name, version number) | 61,740, all distinct |
| Library names (normalized by the PyPI rules: case-insensitive, with `-`, `_`, and `.` treated as equivalent) | 59,681 (normalization merged 80 spellings, for example `Pillow` and `pillow`) |
| Forms of the version number cell | Ordinary version numbers 61,486; `-` 239; version ranges (such as `>=4.6`) 7; version numbers with an epoch (such as `1!3.0.1`) 8 |
| Values of the adapted Python versions | `3.12` 58,760; `3.12, 3.13, 3.14, 3.15` 1,987; `3.13, 3.14, 3.15` 712; `3.12, 3.13, 3.14` 133; `3.12, 3.13` 85; `3.13, 3.14` 13; `3.13` 12; no other form has more than 9 |

- The 53,039 rows that do not need migration also all have adapted Python versions filled in, almost all of them `3.12` (for example `requests 2.34.2 | 否 | 3.12`).
- Each row of the same library gives one version: for example, numpy has 43 rows, `numpy 2.2.6 | 是 | 3.12, 3.14, 3.15`, `numpy 2.1.3 | 是 | 3.12, 3.13`, and `numpy 1.26.4 | 是 | 3.12`.
- The current collection keeps only the first row for each library name (`ECS/backend/collector/support_sync.py`, lines 219 and 230–232), so each library has only one row in the published status list. Comparing the two sides:
  - The status list has 56,364 entries; 3,623 upstream library names (after normalization) are not in the status list.
  - Every library name in the status list can be found upstream after normalization.
  - Among the library names present on both sides, there are 56,128 for which the `version` in the status list equals the version number in the first upstream row of that library name.

## 4. File Listing Pages of the Artifact Registry Index

### 4.1 The 62 Packages Sampled at Fixed Intervals

| Item | Value |
|---|---|
| Packages with HarmonyOS wheels | 62 |
| Package versions | 72 |
| Package versions with HarmonyOS wheels | 72 |
| HarmonyOS wheel files | 152 (of which 10 are abi3 and 16 are pure wheels with `py3`) |
| Source packages | 0 |
| New convention (package versions × runtime versions with HarmonyOS wheels) | 214 (an average of 2.97 per package version) |

Number of runtime versions supported by each package version with HarmonyOS wheels: 23 versions support 1, 5 support 3, and 44 support 4.

### 4.2 The 21 Separately Specified Packages

| Item | The 10 that are in the version list | The 11 that are not in the version list |
|---|---|---|
| Packages with HarmonyOS wheels | 10 | 0 |
| Versions | 150 | 2,109 |
| Versions with HarmonyOS wheels | 149 | 0 |
| Versions with only generic wheels | 1 | 1,768 |
| Versions with only source packages | 0 | 261 |
| HarmonyOS wheel files | 228 (of which 7 are abi3) | 0 |
| Generic wheel files | 2 | 1,770 |
| Source package files | 0 | 2,259 |
| Other files | 0 | 80 (`.egg` 45, `.exe` 27, `.rpm` 8) |
| New convention | 237 (an average of 1.59 per version with HarmonyOS wheels) | 0 |

- The 10 that are in the version list: numpy, pandas, Pillow, cryptography, pydantic-core, bcrypt, argon2-cffi-bindings, lxml, charset-normalizer, and PyYAML.
- The 11 that are not in the version list: requests, flask, django, pip, setuptools, certifi, urllib3, idna, attrs, rich, and typer. Their files are all generic wheels and source packages.
- `requires-python` appears only on the links of generic wheels and source packages (about 1,280 each), and its values are lower bounds or exclusions of old versions (such as `>=3.7` and `>=3.6,<4.0`); the links of HarmonyOS wheels do not have this attribute (0 out of 380).

## 5. Examples

"Old" is the figure in the published version list, and the version count excludes the `latest` rows; "new" is counted by HarmonyOS wheel files, with the rules given in Section 7.

| Package | Old: number of package names | Old: number of versions | New: adaptation units | Notes |
|---|---|---|---|---|
| numpy | 1 | 43 | 61 | `2.2.6` has four files, cp312, cp313, cp314, and cp315, counted as 4; `2.1.3` has cp312 and cp313, counted as 2; `1.26.4` has only cp312, counted as 1 |
| cryptography | 1 | 29 | 47 | `43.0.3`, `44.0.2`, and `46.0.7` each have one set of files covering 4 runtime versions, each counted as 4; `49.0.0`, `50.0.1`, and `50.0.2` each have four files from cp312 to cp315, each counted as 4; the remaining 23 versions have only cp312, each counted as 1 |
| pydantic_core | 1 | 24 | 32 | |
| pandas | 1 | 11 | 21 | |
| lxml | 1 | 14 | 20 | |
| bcrypt | 1 | 10 | 16 | `5.0.0` has four files, counted as 4; `4.2.1` has only `cp312-abi3`, counted as 4; the remaining 8 versions are each counted as 1 |
| Pillow | 1 | 7 | 15 | The version list has 1 more row whose version is written as `latest`; it is not counted. `12.3.0` and `11.3.0` have four files each (each counted as 4), `13.0.0` has three (counted as 3), and the remaining 4 versions have one each (each counted as 1). Upstream writes `Pillow`, and the file name prefix is `pillow` |
| PyYAML | 1 | 7 | 12 | `6.0.3` has 7 files covering 4 runtime versions, counted as 4 (there are two cp312 files whose file names differ only in case: `PyYAML-6.0.3-…` and `pyyaml-6.0.3-…`; another 3 carry a build tag); `6.0.4` has three files, counted as 3; the remaining 5 versions are each counted as 1 |
| argon2-cffi-bindings | 1 | 3 | 12 | Each of the three versions has one `abi3` file, each counted as 4; `26.1.0` also has three files with a build tag (`…-26.1.0-1-cp313-…` and others), which belong to the same version and are not counted separately |
| gsd | 1 | 1 | 4 | Only one file, `cp311-abi3`; upstream writes `3.12` |
| striders | 1 | 1 | 4 | Only one file, `cp38-abi3`; upstream writes `3.12` |
| 102116078-topsis-py | 1 | 1 | 4 | Only one file, `py3-none-ohos_aarch64`; upstream writes the library name as `102116078_topsis-py` and the adapted versions as `3.12` |
| charset-normalizer | 1 | 2 | 1 | Only `3.4.9` has a HarmonyOS wheel (cp312); `3.4.7` has only a generic wheel |
| requests | — | — | 0 | A pure Python package, not in the version list; in the index it is a `py3-none-any` generic wheel; upstream writes "否" (no) and `3.12` |
| setuptools | — | — | 0 | Not in the version list; 629 versions in the index, all generic wheels and source packages |

## 6. Differences Between the Upstream Claims and the Actual Files (Examples)

| Package version | Adapted Python versions written upstream | HarmonyOS wheel files in the index | Counted by file |
|---|---|---|---|
| numpy 2.2.6 | 3.12, 3.14, 3.15 | cp312, cp313, cp314, cp315 | 4 |
| numpy 2.5.5 | 3.13, 3.14, 3.15 | cp313, cp314, cp315 | 3 |
| numpy 2.1.3 | 3.12, 3.13 | cp312, cp313 | 2 |
| numpy 1.26.4 | 3.12 | cp312 | 1 |
| bcrypt 5.0.0 | 3.12, 3.13, 3.14, 3.15 | cp312, cp313, cp314, cp315 | 4 |
| cryptography 49.0.0 | 3.12, 3.13, 3.14, 3.15 | cp312, cp313, cp314, cp315 | 4 |
| PyYAML 6.0.3 | 3.12, 3.13, 3.14, 3.15 | cp312 to cp315, plus 3 with a build tag | 4 |
| Pillow 12.3.0 | 3.12, 3.13, 3.14, 3.15 | cp312, cp313, cp314, cp315 | 4 |
| argon2-cffi-bindings 26.1.0 | 3.13, 3.14, 3.15 | `cp310-abi3`, plus one each of cp313, cp314, and cp315 (with a build tag) | 4 |
| cryptography 44.0.2 | 3.12 | Only `cp37-abi3` | 4 |
| gsd 5.0.1 | 3.12 | Only `cp311-abi3` | 4 |

## 7. Tags in the Wheel File Names and the Counting Rules Used This Time

There are 380 distinct HarmonyOS wheels in total among those retrieved (the 152 sampled plus the 228 from the separately specified packages):

- python tag: `cp312` 190, `cp313` 56, `cp314` 55, `cp315` 51, `py3` 15, `cp37` 4, `cp310` 3, `cp39` 2, `cp38` 2, `cp311` 1, `py2.py3` 1.
- abi tag: `cp312` 185, `cp313` 56, `cp314` 55, `cp315` 51, `abi3` 17, `none` 16.
- The platform tag is always `ohos_aarch64`.
- Build tag: 6 files carry one (3 of `argon2_cffi_bindings-26.1.0-1-…` and 3 of `pyyaml-6.0.3-1-…`). Under the rules of the packaging library, they are another build of versions 26.1.0 and 6.0.3, not separate versions.
- How many runtime versions' wheels a package version has: in most cases there is one file per runtime version. Three exceptions were seen:
  - `datefinder 1.0.0`: besides one file each for cp312, cp313, cp314, and cp315, there is also a `cp39-abi3` file; the 5 files still cover the same 4 runtime versions.
  - `PyYAML 6.0.3`: there are two cp312 files whose file names differ only in case and whose checksums differ.
  - `argon2-cffi-bindings 26.1.0`: one `cp310-abi3` file plus three files with a build tag, cp313, cp314, and cp315.

The rules used this time to compute the "new convention":

1. Count only wheel files whose platform tag is `ohos_aarch64`.
2. For files of the `cp312-cp312` kind, count the one runtime version they name; those naming a version outside 3.12 to 3.15 are not counted.
3. For files whose abi tag is `abi3`, count all runtime versions from the one it was compiled for upwards (for example, `cp38-abi3` and `cp311-abi3` are both counted as 4).
4. For files whose python tag is `py3`, count 4 runtime versions.
5. Files with a build tag are attributed to the version they belong to; when there are two files for the same runtime version, count only 1.
6. Generic wheels (platform tag `any`) and source packages are not counted; they are listed separately.
