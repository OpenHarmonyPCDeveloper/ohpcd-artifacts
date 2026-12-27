# Whether Each Collection Source Can Be Reached from the GitHub Runner Environment (Verified Against the Official Documentation, 2026-12-21)

[English] | [简体中文](../../research/pipeline-sources-reachability.md)

How to read this document:

- "Stated in the official documentation": the original text was retrieved from the official documentation page with a fetching tool during this verification. Quotations were extracted by the tool, so individual punctuation marks may differ slightly from the page. [Translator's note: in this English version, quotations from Chinese-language pages are translated.]
- "Probed from the local machine": one request without credentials was sent from the local machine (on a network in mainland China), and only the status code was checked. This does not represent the GitHub runner environment.
- "Could not be retrieved": the official page could not be retrieved; the address is given below.
- "From memory, not verified": no evidence was retrieved. This is only a hint and must not be used as a fact.
- Hosts outside the allowlist (the documentation sites of the various vendors, GitHub's upload host) are written only as "a subdomain of such-and-such a host", without the full host name.
- The documentation was retrieved between the evening of 2026-12-21 and the early morning of 12-22 (local machine time).

From the local machine, several of GitHub's own hosts were unreachable or very slow: the connection to `github.com` timed out, `raw.githubusercontent.com` returned 0 bytes within 20 seconds, and `ohos-python.github.io` returned only 0.37 MB of 3.5 MB in 20 seconds. Therefore GitHub's documentation was retrieved only through the documentation site, and npm's repository documentation hosted on `github.com` could not be retrieved.

## 1 Source Table

Basis: `Default()` and `SecretsFromEnv()` in `采集组件仓库\internal\config\config.go`, the README sections "Settings and credentials" and "Details of each job", and `internal\cnb`, `internal\pipindex`, `internal\jobs`, `internal\fetch`, `internal\readers`, and `internal\contract`.

| ID | Address | Use (subcommand) | Credential (environment variable names only) | Notes |
|---|---|---|---|---|
| S1 | `https://api.cnb.cool/OpenHarmonyPCDeveloper/<仓>/-/packages?type=…&page=…&page_size=…`, and `…/-/packages/<类型>/<包>/-/tags` | List all packages in the Conan and PyPI repositories, then fetch the details and tags of each one (`registry`, the popular-artifact statistics of `support`, `serve`) | Required. HTTP Basic authentication, with the user name `cnb` and the access token as the password: `CNB_REGISTRY_USER`, `CNB_REGISTRY_TOKEN`. When the token is not configured, the `registry` job fails | On a 429, a 5xx, or a connection failure, at most 5 attempts are made, with waits of 1, 2, 4, and 8 seconds between them, or a wait of at most 60 seconds when following `Retry-After` |
| S2 | `https://pypi.cnb.cool/OpenHarmonyPCDeveloper/pypi/-/packages/simple/<包>/` | The file listing page of each PyPI package (`registry`) | Not required (the code sends no authentication header) | Same retry rules as S1 |
| S3 | The remote `ohpcd` configured in conan. The host is `conan.cnb.cool`; the address is not in the program but in conan's own configuration | `conan list '*' -r ohpcd -f json` (`conan`) | Not required. The search endpoint used by `conan list` is available anonymously; the pipeline registers the remote without logging in (the practice since the probe of 2026-12-23). The official documentation also shows a login example, recorded in the table in section 2.1 | When the address is wrong, conan still exits with code 0, and the component treats this as an error |
| S4 | `https://registry.npmjs.org/-/v1/search?text=…&size=250&from=…` | Adapted packages under `@ohos-ports` (`support`) | Not required | 250 entries per page, at most 100 pages, waiting 0.8 seconds between pages |
| S5 | `https://api.npmjs.org/downloads/point/last-month/<包名 1>,<包名 2>,…` (a bulk query, since 2026-12-24; previously `…/last-month/<包>`, 1 request per package) | The number of downloads in the last month of the upstream package corresponding to each adapted package (the name without `@ohos-ports/`) (`support`) | Not required | At most 128 package names per request, with the names and commas together at most 4,000 bytes, and 1 second between consecutive requests. A failure to retrieve is only logged and does not count as a failure |
| S6 | `https://api.github.com/repos/ohos-ports/ohos-compatible-packages/contents/data` | The directory listing of the no-adaptation-needed list (`support`) | Not required. In the pipeline the code carries the token provided automatically by GitHub (environment variable `GITHUB_API_TOKEN`, since 2026-12-24); when this variable is not set, the request is counted as anonymous | 1 request |
| S7 | `https://raw.githubusercontent.com/ohos-ports/ohos-compatible-packages/main/data/<文件>.jsonl` | The files of the no-adaptation-needed list (`support`) | Not required | The number of files could not be retrieved from the local machine |
| S8 | `https://ohos-python.github.io/ohos-python-support-list/support_list.md` | The upstream adaptation list, about 3.5 MB (`support`) | Not required | |
| S9 | `https://raw.githubusercontent.com/ohos-python/ohos-python-support-list/main/data/categories/<分类>` | 8 category files (`support`) | Not required | |
| S10 | `https://gitcode.com/OpenHarmonyPCDeveloper/ohpcd-brew.git` | Formula repository: clone and fetch (`brew`) | Not required for reading. The program has no credential configured for it | |
| S11 | `https://harmonybrew.atomgit.com/api/formula.jws.json` | The official formula manifest, about 12 MB (`brew`) | Not required | Timeout of 120 seconds |
| S12 | The `data` branch of `https://gitcode.com/OpenHarmonyPCDeveloper/distro.git` | Clone, fetch the previous batch of files, and push the new batch (`export`) | Pushing requires `OHPCD_GIT_PUSH_TOKEN` (git credential helper, user name `oauth2`); cloning and fetching are anonymous | When the token is not configured, this run does not push and reports an error |
| S13 | `https://raw.atomgit.com/<仓库>/blobs/<sha>/<文件名>` | The download address hard-coded in the reader models (DevBox, gateway). It is used as a rule only in the `contractcheck` verification; the program itself does not access it | Not required | `internal\readers\devbox.go`, `portal.go`, and `internal\contract\contract.go` |

Items that are related to the sources but are not network addresses:

- `OHPCD_DB_URL`: the connection string of the platform database. `compare` and `seed-adapted` use it, and `registry`, `support`, and `conan` also use it when `platform.write` is true in the settings. The platform database is on an internal network and cannot be reached from the GitHub runner environment.
- `BREW_JWS_PRIVATE_KEY`: the location of the signing private key file. Before running the signature script, the program checks that this file exists and can be opened.
- `DISCOVERY_FINGERPRINTS_PATH`: the location of the fingerprint file read by the gateway. It is written only when this export is going to push.
- `OHPCD_ARTIFACTS_CONTROL_TOKEN` and `CNB_PURGE_REGISTRIES`: used for the control API of `serve` and for the list of registries to purge and overwrite, respectively; unrelated to the sources.
- Implicit sources that are not in the configuration but that the pipeline will certainly use (inferred, not verified against the code): installing conan fetches packages from the official PyPI source, and building the program fetches Go modules.

## 2 Evidence for Each Source

### 2.1 CNB (S1, S2, S3)

| Source | Category | Credential required (variable names) | Region and rate limits | Basis (address and original text) | How far it was verified |
|---|---|---|---|---|---|
| S1 `api.cnb.cool` | Registry API | Required: `CNB_REGISTRY_USER`, `CNB_REGISTRY_TOKEN` | The documentation states neither a rate limit nor anything about regions or access from overseas | `https://docs.cnb.cool/zh/artifact/intro.html`: "For anonymous operations, only pulling artifacts from public artifact registries is allowed; all other operations are rejected." "When the access token is missing, the system treats the access as anonymous, and the operating permissions are limited." | The authentication method is stated in the official documentation; the 401 returned for an anonymous package listing was probed from the local machine |
| How S1 is authenticated | Same as above | The user name is fixed as `cnb`, and the password is the access token | The token has an expiration time | `https://docs.cnb.cool/zh/guide/access-token.html`: "When accessing code repositories and artifact registries, the user name is fixed as cnb, and the access token is entered as the password." "Expiration time: unusable after expiration" | Stated in the official documentation |
| Consequences of an invalid S1 token | Same as above | | | `https://docs.cnb.cool/zh/artifact/intro.html`: "If a wrong access token is carried (a token that has expired after login is also treated as an abnormal token), the request is rejected even when pulling artifacts from a public artifact registry." | Stated in the official documentation |
| S2 `pypi.cnb.cool` | File listing page | Not required (the installation examples in the documentation all carry a token, but no sentence says that a public registry requires a token) | Not stated in the documentation | Same page as above: "Artifacts in public artifact registries can be pulled by anyone, without login authentication"; the example address in `https://docs.cnb.cool/zh/artifact/pypi.html` ends with `/-/packages/simple` | Stated in the official documentation (anonymous pulling is allowed); the 200 returned anonymously by the file listing page was probed from the local machine |
| S3 `conan.cnb.cool` | conan remote | Required: `conan remote login -p <令牌> <remote> cnb` | Not stated in the documentation | `https://docs.cnb.cool/zh/artifact/conan.html`: the example `conan remote add cnb-conan-repo https://conan.cnb.cool/cnb/conan-repo/-/packages/`, and the login command `conan remote login -p <YOUR_TOKEN> <REMOTE_NAME> cnb` | Stated in the official documentation (the form of the address and the login method); the actual address of the `ohpcd` remote is in the server's conan configuration and was not examined this time. Current practice: the pipeline registers the remote without logging in, and the search endpoint used by `conan list` is available anonymously (it returned 200 from the runner environment in the probe of 2026-12-23, Section 5.1) |
| CNB as a whole | Hosting location and quotas | | The free quota covers storage only; there is no limit on traffic or on the number of calls | `https://docs.cnb.cool/zh/pricing.html`: "Object storage: the storage space occupied by artifacts, LFS objects, images, and attachments; the free quota is 100GiB." "Community edition data is hosted on the CNB public cloud and works out of the box" | Stated in the official documentation; "hosted on the CNB public cloud" is not a statement about the region |
| CNB access from overseas | | | | Checked 8 pages in total on `https://docs.cnb.cool/`: the home page (Chinese and English), access token, introduction to artifact registries, PyPI, Conan, pricing, and FAQ; none of them has a sentence about access from overseas, acceleration, regions, or rate limiting | Could not be retrieved: no official statement |

Probes from the local machine (without credentials; they do not represent the GitHub runner environment):

- The package-listing address on `api.cnb.cool` returned 401 in 0.28 seconds. This is consistent with the documentation: listing packages is not "pulling artifacts", so anonymous access is rejected.
- The file listing page of `numpy` on `pypi.cnb.cool` returned 200 in 0.44 seconds.
- `conan.cnb.cool/` returned 404: the host is reachable, and there is no page at the root path.
- On 2026-12-23 (architecture session, item 63) another probe was made without any credentials; the status code and elapsed time of each item are recorded in Section 8.6 of [*Artifact Collection Pipeline and Release Design*](../artifact-collection-pipeline-and-release-design.md). Key points: on `api.cnb.cool`, listing packages and fetching details both return 401 anonymously; the package name index read by pip has no root page (`/-/packages/simple/` returns 404 anonymously), and the list page on the web side (`/-/registries`) can be opened anonymously but contains no package names; the file listing page of each package returns 200 anonymously (only in the web form); downloading a public wheel anonymously succeeded, and its SHA-256 is the same as the one on the page; a HEAD request for a file returns 404, so the file size cannot be obtained anonymously; Conan: the search API used by `conan list` (`/-/packages/v2/conans/search`) returns 200 anonymously (11,287 entries), the revision list of a recipe (`/v2/conans/<包名>/<版本>/_/_/revisions`) and the recipe file (`/files/conanfile.py` under it) return 200 anonymously, `v2/ping` returns 404, and the correct form of the package-list address was not found. In total, 41 requests were made to the two artifact registry hosts, the web side, and the documentation site (39 GET and 2 HEAD).

### 2.2 npm (S4, S5)

| Source | Category | Credential required (variable names) | Region and rate limits | Basis (address and original text) | How far it was verified |
|---|---|---|---|---|---|
| S4 `registry.npmjs.org/-/v1/search` | Search API | Not required | Logged-in users may make requests at a higher rate than anonymous users; the specific numbers are not given | `https://blog.npmjs.org/post/164799520460/api-rate-limiting-rolling-out.html` (2017-08-30): "We're therefore rolling out more explicit rate-limiting for all registry apis." "We will be allowing logged-in users to make requests at a higher rate than anonymous users." "Your tools should be ready to handle responses with http status code 429" | The official blog states that rate limiting exists; there are no numbers |
| S4 query condition | Same as above | | The query must be at least 3 characters long | Same as above: "we limit package search requests to queries that are at least three characters long." | Stated in the official blog |
| S4 and S5 as a whole | Acceptable usage | | Up to 5 million requests per month are considered acceptable | `https://blog.npmjs.org/post/187698412060/acceptible-use.html` (2019-09-13): "Up to five million requests to the registry per month are considered acceptable at this time." "A request rate above that threshold is considered excessive, unacceptable use." | Stated in the official blog. This is the 2019 figure; whether the number is still the same now could not be retrieved |
| S5 `api.npmjs.org` | Download count API | Not required | At most 18 months of data can be requested at a time for a single package | Same as the first post: "You may now request at most 18 months of data at a time for single-package queries." "We reserve the right to further limit API usage without warning" | Stated in the official blog. Current practice: since 2026-12-24 the component uses the bulk query, see the paragraph below this table |
| Current limits for S4 and S5 | | | | The API documentation in the npm repository is hosted under the npm organization on `github.com`, and the connection timed out from the local machine | Could not be retrieved |
| Region | | | | None of the official pages checked has a statement about regions or access from overseas | Could not be retrieved |

The program's usage of npm is very small: at most 100 pages of search (the actual number of pages is determined by the total number of results), and for the download count npm's bulk query, carrying at most 128 upstream package names per request (the practice since 2026-12-24; previously 1 request per adapted package).

Probe from the local machine: the search API returned 200 (3.1 seconds), and the download count API returned 200 (1.0 seconds).

### 2.3 GitHub (S6 to S9, and the Runner Environment Itself)

| Source | Category | Credential required (variable names) | Region and rate limits | Basis (address and original text) | How far it was verified |
|---|---|---|---|---|---|
| S6 `api.github.com` | REST API | In the pipeline the token provided automatically by GitHub is sent (environment variable `GITHUB_API_TOKEN`, sent only to this one host, since 2026-12-24); when this variable is not set, no credentials are sent | Anonymous: 60 requests per hour per originating address; personal token: 5,000 per hour; `GITHUB_TOKEN` in Actions: 1,000 per hour per repository | GitHub documentation site (the docs subdomain of `github.com`), `/en/rest/using-the-rest-api/rate-limits-for-the-rest-api`: "The primary rate limit for unauthenticated requests is 60 requests per hour." "Unauthenticated requests are associated with the originating IP address, not with the user or application that made the request." "count towards your personal rate limit of 5,000 requests per hour." "The rate limit for `GITHUB_TOKEN` is 1,000 requests per hour per repository." | Stated in the official documentation |
| S6 after the limit is exceeded | Same as above | | Exceeding the limit returns 403 or 429; retry at the time given by `x-ratelimit-reset`; no more than 100 concurrent requests | Same page as above: "If you exceed your primary rate limit, you will receive a `403` or `429` response" "No more than 100 concurrent requests are allowed." | Stated in the official documentation |
| S7, S9 `raw.githubusercontent.com` | Raw files | Not required | No documentation stating a limit was found | None of the documentation pages retrieved specifically discusses the limit for this host | Could not be retrieved |
| S8 `ohos-python.github.io` | GitHub Pages site | Not required | Soft limit: 100 GB of bandwidth per month | GitHub documentation site, `/en/pages/getting-started-with-github-pages/github-pages-limits`: "GitHub Pages sites have a *soft* bandwidth limit of 100 GB per month." "If your site exceeds these usage quotas, we may not be able to serve your site" | Stated in the official documentation. Each round fetches it once, 3.5 MB, far below the limit |
| Where the runner environment runs | Runner environment | | Standard Linux runners use a multi-cloud compute pool, on AWS or Azure; the documentation retrieved does not say that a region can be selected | GitHub documentation site, `/en/actions/concepts/runners/github-hosted-runners`: "GitHub Actions uses a multi-cloud compute pool to help improve runner availability for eligible Linux jobs." "These jobs can run on either Amazon Web Services (AWS) or Microsoft Azure." "GitHub hosts Windows runners and Linux runners that don't use multi-cloud compute on virtual machines in Azure." | Stated in the official documentation. Neither of the two pages retrieved names a specific region or says that users can choose a region |
| Outbound addresses of the runner environment | Same as above | | The outbound addresses are not limited to Azure's address ranges and are not dedicated to Actions; the list is updated once a week; officially, adding these address ranges to an allowlist is not recommended | GitHub documentation site, `/en/actions/reference/runners/github-hosted-runners`: "Eligible Linux runners use a multi-cloud compute pool, so their outbound IP addresses are not limited to Azure datacenter ranges." "These ranges are not dedicated to GitHub Actions." "The list of GitHub Actions IP addresses returned by the API is updated once a week." "If you use an allowlist to control access to your internal resources from GitHub-hosted runners, we do not recommend adding these ranges to it." | Stated in the official documentation |
| List of outbound addresses | Same as above | | The `actions` field of `https://api.github.com/meta` | Same page as above: "To get the full set of IP address ranges from which GitHub-hosted runners may be assigned an IP address, use the `actions` key" | Stated in the official documentation. When this API was retrieved from the local machine, the response header was `Cache-Control: public, max-age=60, s-maxage=60`, and several hundred address ranges were listed (the content was truncated, so they were not counted exactly) |
| Whether the runner environment can initiate connections to the internet | Same as above | | The runner environment must be able to connect to several GitHub-owned domains; the documentation imposes no other restriction on internet access | Same page as above: "A GitHub-hosted runner must establish connections to GitHub-owned endpoints to perform essential communication" | Stated in the official documentation (only the domains that must be reachable are stated); "no restriction on internet access" is inferred from the fact that the documentation states no restriction |

Probe from the local machine: `raw.githubusercontent.com` timed out after 20 seconds, and `ohos-python.github.io` was not fully retrieved within 20 seconds. This shows that the direction from the local machine to GitHub is blocked, which is a different matter from the GitHub runner environment fetching these files.

### 2.4 GitCode and AtomGit (S10, S12, S13, S11)

| Source | Category | Credential required (variable names) | Region and rate limits | Basis (address and original text) | How far it was verified |
|---|---|---|---|---|---|
| S12 push | git push | Required: `OHPCD_GIT_PUSH_TOKEN` | | GitCode documentation site (the docs subdomain of `gitcode.com`), `/docs/apis/`: "Most GitCode API requests require authentication, or return only public data when no authentication is provided." "You can authenticate GitCode API requests with a personal access token." | What is stated in the official documentation is how the API is authenticated; the permission scope and validity period of the token used for pushing could not be retrieved |
| GitCode and AtomGit APIs | API | | API rate limiting: by default 400 requests per minute and 4,000 per hour | Same page as above: "429 Too Many Requests: the user has exceeded the application rate limit; default 400/minute, 4000/hour"; AtomGit API documentation site (the `atomgit-api-doc` subdomain of `atomgit.com`), `/guide/3.errors.html`: "429: back off according to the returned rate-limiting information and then retry; do not keep sending concurrent requests after reaching the limit." | Stated in the official documentation. This is the API limit; the documentation does not say whether git clone and push are counted against the same number |
| S10, S12 read | git clone and fetch | Public repositories are read anonymously | | No official documentation stating that public repositories can be cloned anonymously was found (the help home page, the getting-started guide, the quick start, and the API documentation home page were checked) | Could not be retrieved; the anonymous readability was probed from the local machine |
| S11 `harmonybrew.atomgit.com` | Formula manifest | Not required | | No official documentation was found | Could not be retrieved; probed from the local machine |
| S13 `raw.atomgit.com` | Raw files | Not required | | No official documentation describing the address form of this host was found | Could not be retrieved; probed from the local machine |
| Access from overseas | | | | GitCode's product introduction says only that it provides a "domestic GitHub acceleration service"; none of the pages retrieved has a statement about access from overseas | Could not be retrieved |

Probes from the local machine (they do not represent the GitHub runner environment):

- `git ls-remote` successfully listed the branches of `distro.git` anonymously (branches such as `data` and `main` were seen), and it also successfully listed the branches of `ohpcd-brew.git` anonymously.
- The formula manifest on `harmonybrew.atomgit.com` returned 200 in 7.8 seconds.
- `raw.atomgit.com` is reachable (0.29 seconds). Probing with an address from the test data returned 404; this address comes from a fixed test sample and may have expired, so this does not show that the address is invalid in production.

## 3 GitHub Facts Needed for the Pipeline Design

All sources are the GitHub documentation site (the docs subdomain of `github.com`); the paths are given in the table.

| Item | Conclusion | Basis (path and original text) |
|---|---|---|
| Download address of release assets | The documentation gives two forms: the repository address plus `releases/latest`, and `…/releases/latest/download/<资产文件名>` | `/en/repositories/releasing-projects-on-github/linking-to-releases`: "To link directly to a download of your latest release asset that was manually uploaded", with the suffix `/releases/latest/download/asset-name.zip` |
| Tagged download address | No original text giving the form `releases/download/<标签>/<资产文件名>` was retrieved from the documentation. This is a common form; from memory, not verified | |
| Downloading assets through the API | `GET /repos/{owner}/{repo}/releases/assets/{asset_id}`, with `Accept` set to `application/octet-stream`; the API may return a 302 redirect or stream the content directly, and both cases must be handled | `/en/rest/releases/assets`: "Alternatively, set the Accept header of the request to application/octet-stream." "The API will either redirect the client to the location, or stream it directly if possible." "API clients should handle both a 200 or 302 response." |
| Which host the redirect goes to | The documentation retrieved does not give the host name of the redirect target | Could not be retrieved |
| Size of a single asset | Each file must be under 2 GiB | `/en/repositories/releasing-projects-on-github/about-releases`: "Each file included in a release must be under 2 GiB." |
| Number and total size of assets | A single release can have at most 1000 assets; there is no limit on the total size or on bandwidth | Same page as above: "Up to 1000 release assets may be associated with a single release." "There is no limit on the total size of a release, nor bandwidth usage." |
| Uploading assets | Use the `upload_url` returned by the "Create a release" API; the upload host is another GitHub subdomain, the client is required to support SNI, and the body is the raw bytes of the file | `/en/rest/releases/assets`: "Use the upload_url returned in the response of the Create a release endpoint to upload a release asset." "You need to use an HTTP client which supports SNI to make calls to this endpoint." "GitHub expects the asset data in its raw binary form, rather than JSON." |
| Size limit for secrets | 48 KB per secret | `/en/actions/reference/security/secrets`: "Secrets are limited to 48 KB in size." |
| Number limit for secrets | 1,000 for an organization, 100 for a repository, and 100 for an environment | Same page as above: "You can store up to 1,000 organization secrets, 100 repository secrets, and 100 environment secrets." |
| Repository secrets and environment secrets | Environment secrets are read when a job referencing the environment starts; when the names are the same, the environment secret takes precedence | Same page as above: "environment secrets are read when a job referencing the environment starts" "the environment-level secret takes precedence" |
| Who can read secrets | Anyone with write access to the repository can read all the secrets in the repository; required reviewers of an environment can be used to protect environment secrets | `/en/actions/reference/security/secure-use`: "Any user with write access to your repository has read access to all secrets configured in your repository." "You can use required reviewers to protect environment secrets." |
| Log masking | GitHub automatically masks some sensitive information in logs (the documentation lists several kinds); anything else is masked with `::add-mask::VALUE` | `/en/actions/security-for-github-actions/security-guides/using-secrets-in-github-actions`: "Mask all sensitive information that is not a GitHub secret by using `::add-mask::VALUE`." |
| Runs triggered from forked repositories | Except for `GITHUB_TOKEN`, secrets are not passed to runs triggered from a forked repository | Same page as above: "With the exception of `GITHUB_TOKEN`, secrets are not passed to the runner when a workflow is triggered from a forked repository." |
| How to provide the private key file | The official documentation does not describe the practice of "putting the private key in a secret, decoding it into a file at run time, and deleting it after use". The workaround the documentation gives is to encrypt a large file with gpg and store it in the repository, with the passphrase stored as a secret. Decoding into a file is a common practice; from memory, not verified | Same page as above: "To use secrets that are larger than 48 KB, you can use a workaround to store secrets in your repository" |
| Artifact attestations (optional) | GitHub uses Sigstore to generate a signed provenance statement for an artifact, and consumers verify it with `gh attestation verify`. The documentation states that this is not a guarantee of "artifact security" | `/en/actions/concepts/security/artifact-attestations`: "Artifact attestations enable you to create unfalsifiable provenance and integrity guarantees for the software you build." "To generate artifact attestations, GitHub uses Sigstore" |
| Scheduled trigger | The shortest interval is 5 minutes, in UTC; the load is high around the top of the hour, scheduled events may be delayed, and when the load is very high queued jobs may be dropped; runs only on the latest commit of the default branch | `/en/actions/reference/workflows-and-actions/events-that-trigger-workflows`: "The shortest interval you can run scheduled workflows is once every 5 minutes." "The `schedule` event can be delayed during periods of high loads of GitHub Actions workflow runs." "High load times include the start of every hour." "If the load is sufficiently high enough, some queued jobs may be dropped." "Scheduled workflows run on the latest commit on the default branch."; `/en/actions/reference/workflows-and-actions/workflow-syntax`: "By default, scheduled workflows run in UTC.". The documentation gives no figure for how long the delay may be |
| Manual trigger `workflow_dispatch` | The workflow file must be on the default branch; at most 25 inputs, with a total length of 65,535 characters | Same page as above: "This event will only trigger a workflow run if the workflow file exists on the default branch."; `/en/actions/reference/workflows-and-actions/workflow-syntax`: "The maximum number of top-level properties for `inputs` is 25 ." "The maximum payload for `inputs` is 65,535 characters." |
| Trigger `workflow_run` after a preceding workflow completes | The name and branch of the preceding workflow can be restricted; at most 3 levels can be chained. The security documentation advises against using it together with untrusted content | Same two pages as above: "You can't use `workflow_run` to chain together more than three levels of workflows."; `/en/actions/reference/security/secure-use`: "Avoid using the `pull_request_target` and `workflow_run` workflow triggers with untrusted pull requests or code content." |
| Trigger `repository_dispatch` from an external notification | Triggered through the API; `event_type` is mandatory and limited to 100 characters | `/en/actions/reference/workflows-and-actions/events-that-trigger-workflows`: "When you make a request to create a `repository_dispatch` event, you must specify an `event_type` to describe the activity type." "The `event_type` value is limited to 100 characters." |
| Calls between workflows with `workflow_call` | One workflow can be called by another workflow, and the callee receives the same event content as the caller | Same page as above: "`workflow_call` is used to indicate that a workflow can be called by another workflow." |
| Running only one at a time | `concurrency` ensures that only one job or workflow in the same group is running at any given time; with `cancel-in-progress: true`, the one currently running in the group is cancelled | `/en/actions/reference/workflows-and-actions/workflow-syntax`: "This means that there can be at most one running job or workflow in a concurrency group at any time." "To also cancel any currently running job or workflow in the same concurrency group, specify `cancel-in-progress: true`." |
| Time limit of a single job | Each job can run for at most 6 hours; when the limit is reached, the job is terminated and recorded as failed; a run lasts at most 35 days | `/en/actions/reference/limits`: "Each job in a workflow can run for up to 6 hours of execution time. If a job reaches this limit, the job is terminated and fails." |
| Number of concurrently running jobs | Standard runners: Free 20, Pro 40, Team 60, Enterprise 500 | Same page as above (table) |
| Retention period of workflow artifacts | 90 days by default, automatically deleted on expiry; for public repositories it can be changed to anywhere from 1 to 90 days, and for private repositories to anywhere from 1 to 400 days, with the upper bound limited by the organization's or enterprise's settings | `/en/organizations/managing-organization-settings/configuring-the-retention-period-for-github-actions-artifacts-and-logs-in-your-organization`: "By default, checks, workflow runs, commit statuses, and the artifacts and log files generated by workflows are retained for 90 days before they are automatically deleted." "For public repositories: you can change this retention period to anywhere between 1 day or 90 days." "For private repositories: you can change this retention period to anywhere between 1 day or 400 days." |
| Retention period of release assets | The retention period above refers to workflow artifacts and logs. None of the pages retrieved states directly that release assets are not subject to this retention period | Could not be retrieved (a direct statement) |
| Specifications of the runner environment | `ubuntu-latest`: the documentation links it to the 24.04 page, so it currently corresponds to Ubuntu 24.04; in public repositories, 4 cores, 16 GB of memory, and 14 GB of disk, and in private repositories, 2 cores and 8 GB; passwordless `sudo` is available; each job is a new virtual machine (single-core machine types excepted) | `/en/actions/reference/runners/github-hosted-runners`: "The Linux and macOS virtual machines both run using passwordless `sudo`." "each GitHub-hosted runner is a new virtual machine (VM) hosted by GitHub." |
| Cost | Standard GitHub-hosted runners are free of charge in public repositories; for private repositories, a quota is included per month (Free USD 12, Pro USD 18, Team USD 18, Enterprise Cloud USD 300), and standard Linux runners cost USD 0.006 per minute | `/en/billing/managing-billing-for-your-products/managing-billing-for-github-actions/about-billing-for-github-actions`: "The use of standard GitHub-hosted runners is free:", and the first item under it is "In public repositories" |
| Artifact storage quota | Free 500 MB, Pro 1 GB, Team 2 GB, Enterprise Cloud 50 GB; the excess costs USD 0.25 per GB per month | Same page as above and `/en/actions/reference/limits` |

## 4 What Has Not Been Verified, and Suggested Live Tests

What has not been verified:

1. Whether CNB, GitCode, AtomGit, and npm have regional restrictions or special handling for access from overseas. No statement was found in the official documentation of any of them, and this cannot be taken to mean that there are no restrictions.
2. The actual connectivity, speed, and rate-limiting situation from the GitHub runner environment to these hosts. The local probes show only that the local machine can connect. On 2026-12-23 a live test without credentials was already run from the runner environment (Section 5): all the sources that need no credentials are reachable. The registry API with the token (S1) has succeeded many times in the pipeline's collection runs since then (since 2026-12-24; the run at 00:29 Beijing time on 2026-12-25 is recorded in Section 5.4); the search endpoint of the Conan repository (S3) is available anonymously and was already measured in the first probe (Section 5.1). The status code, elapsed time, and rate-limiting response headers of each source were measured twice, once in the daytime (2026-12-23, Section 5.1) and once at night (2026-12-28, Section 5.5): the statuses were the same both times, the largest difference in elapsed time for a single item was 0.47 seconds, and no difference between day and night was measured. Only one request was sent to each source at each of these moments.
3. npm's current anonymous rate-limit figures. Only blog posts from 2017 and 2019 were retrieved.
4. The permission scope and validity period of the GitCode push token, and whether git clone and push are counted against the API limit.
5. Whether GitHub's raw file host (`raw.githubusercontent.com`) has limits not mentioned in the documentation.
6. The actual address of the `ohpcd` conan remote. It is in the server's conan configuration and was not examined this time.
7. The tagged release download address, which host the asset download redirects to, and the default job timeout (commonly said to be 360 minutes). These three items are from memory and not verified.
8. Whether the repository is public or private. This determines whether the run time is charged, the upper bound of the artifact retention period, and the feasibility of anonymous access.

The biggest risks:

- The CNB access token has an expiration time, and after it expires even pulling public artifacts is rejected. Once the token is put into an Actions secret, someone must replace it regularly, and the pipeline must be able to recognize a 401 and report it explicitly.
- The outbound addresses of the GitHub runner environment are dynamic and shared by many users. Services that count by originating address or block by region may behave differently from the local machine.
- In the GitHub runner environment, the items that connect to the platform database (`compare`, `seed-adapted`, `serve`, and `platform.write`) cannot be used, and the fingerprint file read by the gateway cannot be written directly to the server from the runner environment either. These two places need to be changed in the design to be delivered through Releases.
- The signing private key must be put into an Actions secret. Anyone with write access to the repository can read repository-level secrets, so the private key should be placed in an environment secret protected by required reviewers.
- The implicit sources such as installing conan and fetching Go modules have not been verified, and the first run may fail there.

Suggested live tests (to be done after the design has been reviewed and presented to the user; not now):

1. The first workflow only probes, without collecting or pushing: send one request without credentials to each of S1, S2, and S4 to S12 (for S1, send one request with the token), and record the status codes, elapsed times, and response headers such as `x-ratelimit-*` and `retry-after`. For S1 to S3, first use a run without a real token to see how the 401 behaves, and then decide how the token is provided.
2. Run the same probe workflow once at each of two times of day, and compare whether there are differences in elapsed time and status codes.
3. After the probe passes, run a complete collection with `--no-push` and settings that do not write to the platform database, check the actual number of requests and the total elapsed time of each job, and then verify the 6-hour job time limit.
4. During the live test, also record which cloud provider the outbound address seen by the runner environment belongs to; this is for reference only and is not to be written into the allowlist.

## 5 Live Test: One Request to Each Source from the GitHub Runner Environment (2026-12-23 in the Daytime, 2026-12-28 at Night)

Method: the probe workflow in the component repository (`.github/workflows/probe-sources.yml`, script `.github/probe/probe_sources.py`, component repository commit `f27e6447`) was run manually once. The run number is 51306466984; it started at 18:12 Beijing time, and the job took 36 seconds (30 seconds for the script). The runner environment was `ubuntu-24.04` (image 20261129.29.1) on Azure in `westus2`; the preinstalled Go was 1.26.11 and Python was 3.12. Sections 5.1 to 5.3 record this run; the run at night (2026-12-28) is recorded in Section 5.5.

Only one request was sent to each source, with no retry and no credentials; git used `git ls-remote --heads`. The rate-limiting response headers are recorded verbatim, and how each vendor defines them has not been verified; the peer addresses of the requests are recorded in the job log and are not copied here. Of the suggestions above, the credential-free part of suggestion 1 was done, and suggestion 4 was done. The part of suggestion 1 that carries the token and suggestion 3 (one complete collection) were not done with the probe workflow: after the token was placed in the component repository's secrets (2026-12-24), the pipeline's complete collection runs succeeded many times; the elapsed time of each job is recorded in section 11.3 of *Artifact Collection Pipeline and Release Design*, and the run at night (2026-12-25) in Section 5.4. The actual number of requests of each job was not measured. Suggestion 2 (running the probe once more at night) was done on 2026-12-28 and is recorded in Section 5.5.

### 5.1 The 14 Items in the Source Table

| ID | What was requested | Status | Elapsed time (seconds) | Bytes | Rate-limiting response headers |
|---|---|---|---|---|---|
| S1 | Registry API, anonymous (401 expected) | 401 | 0.89 | 83 | None |
| S2 | File listing page of the artifact registry (`pyyaml`) | 200 | 0.89 | 4,263 | `x-ratelimit-limit=200 x-ratelimit-remaining=999 x-ratelimit-reset=4.999995ms` |
| S3 | Search API of the Conan repository, anonymous | 200 | 4.07 | 206,715 | `x-ratelimit-limit=100 x-ratelimit-remaining=499 x-ratelimit-reset=9.99999ms` |
| S4 | npm search API (first page) | 200 | 0.19 | 414,036 | None |
| S5 | npm download count API (`@ohos-ports/mwp-core`) | 200 | 0.21 | 91 | None |
| S6 | GitHub directory listing API, anonymous | 200 | 0.13 | 49,227 | `x-ratelimit-limit=60 x-ratelimit-remaining=43 x-ratelimit-reset=1798023513 x-ratelimit-resource=core x-ratelimit-used=17` |
| S7 | GitHub raw file (the first file in the directory, `0-9.jsonl`) | 200 | 0.16 | 7,121 | None |
| S8 | Upstream adaptation list (GitHub Pages) | 200 | 0.25 | 3,517,219 | None |
| S9 | Category file of the upstream adaptation list (`ai-ml.json`) | 200 | 0.24 | 573,281 | None |
| S10 | Remote branches of the formula repository (GitCode) | 5 branches listed | 1.39 | — | — |
| S11 | Official formula manifest | 200 | 4.24 | 12,181,168 | None |
| S12 | Remote branches of the distro repository (GitCode) | 3 branches listed (`data`, `docs/discovery-response-cap-8kb`, `main`) | 1.42 | — | — |
| S13 | `raw.atomgit.com` (sample address, 404 expected) | 404 | 1.13 | 98 | None |
| A1 | Remote branches of the distro repository (AtomGit) | 3 branches listed (same as S12) | 1.58 | — | — |

S1 was an addition outside the source table: Section 11.1 of the design document puts the registry API in the second step, so here it was requested only once, anonymously, to see whether it can be reached from the runner environment. The addresses of S5 and S7 are not fixed: S5 uses the name of the first package in the S4 result, and S7 uses the address of the first file in the S6 result.

### 5.2 The Two Implicit Sources

| Step | Result | Elapsed time (seconds) | Notes |
|---|---|---|---|
| Fetch conan 2.30.0 and the packages it depends on from PyPI (`pip download`) | Succeeded | 2.2 | 15 files were retrieved: conan and the 14 packages it depends on |
| Verify the SHA-256 of the conan wheel | Identical | 0.0 | `conan-2.30.0-py3-none-any.whl`, identical to the digest published by the PyPI API (`pypi.org/pypi/conan/2.30.0/json`) |
| Install (`pip install --no-index --find-links`, into a separate directory) | Succeeded | 1.8 | Installed only from the files retrieved in the previous step |
| `conan --version` | Succeeded | 0.4 | `Conan version 2.30.0` |
| Go in the runner environment | Succeeded | 1.3 | `go1.26.11 linux/amd64` |
| `GOPROXY`, `GOSUMDB`, and `GOTOOLCHAIN` in the runner environment | Succeeded | 0.0 | `https://proxy.golang.org,direct`, `sum.golang.org`, `auto` |
| Fetch Go modules (`go mod download`) | Succeeded | 6.5 | `go1.27.0` was downloaded automatically first: the component's go.mod specifies `go 1.27`, which is higher than the version preinstalled in the runner environment |
| Number of modules (`go list -m all`) | Succeeded | 0.5 | 41 lines |
| Size of the module cache | Succeeded | 0.2 | 683 MB |

The versions of the dependencies installed this time (`pip freeze --path`): certifi 2026.11.20, charset-normalizer 3.5.3, colorama 0.4.6, distro 1.9.0, fasteners 0.20, idna 3.22, Jinja2 3.1.6, MarkupSafe 3.0.4, patch-ng 1.19.1, python-dateutil 2.9.0.post0, PyYAML 6.0.5, requests 2.34.2, six 1.17.0, urllib3 2.8.1.

### 5.3 What This Run Shows and Does Not Show

What it shows:

- The sources that need no credentials (S2 to S13) are all reachable from the runner environment, with a single request taking 0.13 to 4.24 seconds. The official formula manifest, 12 MB, took 4.24 seconds, and the upstream adaptation list, 3.5 MB, took 0.25 seconds.
- The registry API returns 401 anonymously: it is reachable from the runner environment. With the token: after the token was placed in the component repository's secrets (2026-12-24), the `registry` job of the pipeline succeeded many times (Section 5.4 is one of them); the status code, elapsed time, and rate-limiting response headers of each source that the second step in Section 11.1 of the design document asks for have not been measured.
- The anonymous rate limit of `api.github.com` is counted per outbound address. The response headers this time showed a limit of 60 and 17 used: other people's requests from the same outbound address are included in that number. Each round, the component sends 1 request to it (one directory listing) and fetches the remaining files from `raw.githubusercontent.com`.
- Conan 2.30.0 can be retrieved from PyPI and installed, and conan's own wheel has the same digest as the one published by PyPI. On Conan's official release page, `2.30.0-SHA-256.txt` lists only the installers and not the PyPI wheel, so the digest of the wheel can only be taken from what the PyPI API publishes. The 14 dependency packages have no pinned digests, so the versions retrieved on two occasions may differ (the table above records this run's versions).
- Go modules can be retrieved (41 modules, a cache of 683 MB). The Go preinstalled in the runner environment is lower than the version specified in go.mod, so `go1.27.0` was downloaded automatically when the modules were fetched; the development machine uses 1.27.4.

What it does not show:

- This run was in the daytime. The run at night (2026-12-28, Section 5.5) had the same statuses as this one, with a largest difference in elapsed time of 0.47 seconds for a single item, and no difference between day and night was measured; only one request was sent to each source at each moment, so it only shows these two moments.
- The registry API with a token was not measured with the probe workflow (it succeeds in the pipeline's collection runs, Section 5.4); git push was not tested. The Conan repository (S3) is used without logging in the pipeline and is available anonymously; it was already measured in the first probe (Section 5.1).
- Each source was requested only once; the number of requests and the elapsed time per source during a complete collection were not measured (the elapsed time of each whole job is known: Section 5.4).
- The meaning of the rate-limiting response headers: for S2 and S3, `x-ratelimit-limit` and `x-ratelimit-remaining` are not of the same order of magnitude (200 and 999, 100 and 499), and which time window each of them is counted over has not been verified.

### 5.4 A Collection Run at Night (2026-12-25, 00:29 to 00:45 Beijing Time)

This section records not the probe workflow but one complete collection run of the pipeline, made to see whether the sources deliver data from the runner environment at night. It was triggered manually; the run number is 51625000427, the component repository commit `9348a1c`, with tokens: the artifact registry token is in the component repository's secrets, and GitHub's token is provided automatically by the runner environment. It started at 00:29:10 Beijing time and ended at 00:45:01; all four jobs succeeded. The start time, elapsed time, and result of each job were read from the state saved by this run (the state attachment of Release `catalog-20261224-1643`).

| Job | Sources used | Start (Beijing time) | Elapsed | Result |
|---|---|---|---|---|
| `registry` | S1 (with the token), S2 (without credentials) | 00:30:01 | 603 seconds (10 min 3 s) | Succeeded: listed 9,799 packages of the Conan repository and 7,384 of the PyPI repository |
| `conan` | S3 (anonymous, without logging in) | 00:40:04 | 5 seconds | Succeeded: 11,287 entries retrieved |
| `support` | S4 to S9 | 00:40:09 | 212 seconds (3 min 32 s) | Succeeded: the npm search retrieved 4,881 adapted packages; the no-adaptation-needed list, 79,443 entries; the upstream adaptation list, 59,761 rows; download counts were obtained for 2,317 of the 4,918 adapted packages |
| `brew` | S10, S11 | 00:43:41 | 11 seconds | Succeeded: the formula repository was cloned; the count of the official formula manifest was written (4,678) |

The two implicit sources succeeded as well: in this run conan was installed, the Go modules were fetched, and the program was built (section 5.2).

What it shows:

- At that moment, S1 with the token, S2 to S11 without credentials, and the two implicit sources all delivered data from the runner environment.
- The registry API with the token (S1) works in the collection runs: the token was placed in the component repository's secrets on 2026-12-24, runs with the token have succeeded many times since, and this is one of them. The search endpoint of the Conan repository (S3) is available anonymously: the pipeline registers the remote without logging in.

What it does not show:

- It is a collection run, not a probe: there are no status codes, elapsed times, or rate-limiting response headers for each source. The elapsed times in the table are those of whole jobs, which include processing the data; they are not network times.
- There is only one night and one moment (00:29 to 00:45 Beijing time). Whether day and night differ cannot be seen from this collection run itself; the probe at night is recorded in Section 5.5.
- S12 (pushing, which the pipeline does not do now) and S13 (which the program itself does not access) were not used in this run.

### 5.5 The Probe at Night (2026-12-28, 00:07 Beijing Time) Compared with the Daytime Run

Method: the same as in sections 5.1 and 5.2: the same probe workflow and script (these two files were not changed between the two runs), run manually once. The run number is 52135029045, the component repository commit `ad3285d`; it started at 00:07:00 Beijing time, and the job took 34 seconds (28 seconds for the script). The runner environment was the same as in the daytime run: `ubuntu-24.04` (image 20261129.29.1) on Azure in `westus2`. The results were read from the step summary and the complete log of this run, and the two agree. Only one request was sent to each source, without credentials.

| ID | What was requested | Status | Elapsed time (seconds) | Bytes | Rate-limiting response headers |
|---|---|---|---|---|---|
| S1 | Registry API, anonymous (401 expected) | 401 | 0.69 | 83 | None |
| S2 | File listing page of the artifact registry (`pyyaml`) | 200 | 0.83 | 4,263 | `x-ratelimit-limit=200 x-ratelimit-remaining=999 x-ratelimit-reset=4.999995ms` |
| S3 | Search API of the Conan repository, anonymous | 200 | 3.85 | 206,715 | `x-ratelimit-limit=100 x-ratelimit-remaining=499 x-ratelimit-reset=9.99999ms` |
| S4 | npm search API (first page) | 200 | 0.17 | 413,853 | None |
| S5 | npm download count API (`@ohos-ports/mwp-core`) | 200 | 0.31 | 91 | None |
| S6 | GitHub directory listing API, anonymous | 200 | 0.17 | 49,227 | `x-ratelimit-limit=60 x-ratelimit-remaining=59 x-ratelimit-reset=1798391235 x-ratelimit-resource=core x-ratelimit-used=1` |
| S7 | GitHub raw file (the first file in the directory, `0-9.jsonl`) | 200 | 0.16 | 7,121 | None |
| S8 | Upstream adaptation list (GitHub Pages) | 200 | 0.25 | 3,517,219 | None |
| S9 | Category file of the upstream adaptation list (`ai-ml.json`) | 200 | 0.71 | 573,281 | None |
| S10 | Remote branches of the formula repository (GitCode) | 5 branches listed | 1.37 | — | — |
| S11 | Official formula manifest | 200 | 4.36 | 12,183,638 | None |
| S12 | Remote branches of the distro repository (GitCode) | 3 branches listed (the same as in the daytime run) | 1.12 | — | — |
| S13 | `raw.atomgit.com` (sample address, 404 expected) | 404 | 0.93 | 98 | None |
| A1 | Remote branches of the distro repository (AtomGit) | 3 branches listed (same as S12) | 1.29 | — | — |

The two implicit sources:

| Step | Result | Elapsed time (seconds) | Notes |
|---|---|---|---|
| Fetch conan 2.30.0 and the packages it depends on from PyPI (`pip download`) | Succeeded | 3.3 | 15 files were retrieved |
| Verify the SHA-256 of the conan wheel | Identical | 0.0 | `conan-2.30.0-py3-none-any.whl` |
| Install (`pip install --no-index --find-links`, into a separate directory) | Succeeded | 1.5 | Installed only from the files retrieved in the previous step |
| `conan --version` | Succeeded | 0.3 | `Conan version 2.30.0` |
| Go in the runner environment | Succeeded | 0.6 | `go1.26.11 linux/amd64` |
| `GOPROXY`, `GOSUMDB`, and `GOTOOLCHAIN` in the runner environment | Succeeded | 0.0 | Same as in the daytime run |
| Fetch Go modules (`go mod download`) | Succeeded | 5.2 | `go1.27.4` was downloaded automatically first (`go1.27.0` in the daytime run) |
| Number of modules (`go list -m all`) | Succeeded | 0.1 | 44 lines |
| Size of the module cache | Succeeded | 0.1 | 685 MB |

The versions of the dependencies installed this time are the same as in the daytime run (`pip freeze --path`, 14 packages).

Compared with the daytime run (2026-12-23, 18:12 Beijing time; sections 5.1 and 5.2):

- Status: all 14 items are the same. 12 returned 200 or listed branches (with the same number of branches), S1 returned 401 both times, and S13 returned 404 both times. The two implicit sources succeeded both times.
- Elapsed time: the largest difference for a single item is 0.47 seconds (S9, 0.24 seconds against 0.71 seconds), and all the others are within 0.3 seconds. For the two largest responses (S3, about 207 KB, and S11, about 12 MB) the times are 4.07 against 3.85 seconds and 4.24 against 4.36 seconds. Eight items were somewhat faster at night, four somewhat faster in the daytime, and two were the same; the differences do not point in one direction.
- Bytes: S2, S3, S5 to S9, and S13 are the same; S4 (414,036 against 413,853) and S11 (12,181,168 against 12,183,638) differ, so the content retrieved was not the same; what differed was not examined.
- Rate-limiting response headers: S2 and S3 are the same both times. The limit of S6 is 60 both times; "used" was 17 in the daytime and 1 at night. This number is counted per outbound address (section 5.3): it is the number of requests already used from that outbound address in the current rate limit window, it changes with the outbound address and with other people's requests at the time, and it is not a rate-limiting behaviour of the source.
- Go modules: the number of modules (41 against 44) and the Go version downloaded automatically (`go1.27.0` against `go1.27.4`) differ because the two runs used different commits of the component repository and go.mod changed in between; this has nothing to do with day and night.

At these two moments, the sources that need no credentials were reachable at night as well, with the same statuses as in the daytime; the elapsed times fluctuate but differ by at most 0.47 seconds: no difference between day and night was seen. Only one request was sent to each source at each moment, and the elapsed time of a single request naturally fluctuates, so this comparison only shows that no difference was measured at these two moments; it does not show that other nights or other moments would be the same. The registry API with the token (S1) was not measured by the probe either time; the situation is as described in section 5.3.
