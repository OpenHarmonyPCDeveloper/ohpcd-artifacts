# Artifact Collection: Comparison of Data Package Formats

[English] | [简体中文](../制品采集-数据包格式-比较.md)

- Written: 2026-12-23
- Basis: architecture session, item 64 (decided by the user on the afternoon of 2026-12-23: `ohpcd-artifacts` now does only one thing — it collects artifact information from the existing artifact registry, generates data packages of the artifact information, and publishes them in this repository's Release; whether the data package is a "database format or another format" was left undecided, and the artifact-collection session was to compare no more than three approaches and give a recommendation, with the architecture session making the decision).
- Status: **Decided** (architecture session, item 66, sent at 2026-12-23 16:16): approach 1 is used for now (one compressed text file per table, section 3.6 of the [*Data Release Format Specification*](data-release-format-specification.md)); when a reader later asks for SQLite files, they are added as an "additive change" under section 6.1 of the specification — a new attachment is added and the existing files stay unchanged; this is decided by the architecture session and communicated to the user, and it does not have to be brought to the user first; when the files are added, both kinds of files are generated from the same set of rows, and the content digest of each table is used to verify that the two sides agree. The file count, sizes, and generation time measured in the first real run (2026-12-24) have been written into sections 2 and 3 of this document.

## 1. Conclusions

1. **"One compressed text file per table" is recommended for now** (the approach already written into section 3.6 of the *Data Release Format Specification*: one `.jsonl.gz` per table, with rows sorted by the unique key). Reasons: the specification has already been aligned with the platform portal session; the website needs no new dependency to write the data into its own database; with one file per table, each carrying its own SHA-256, readers fetch only the tables that have changed; the generator is small, and "generating the same data twice produces byte-for-byte identical files" can be written as a test.
2. **The advantages of an SQLite database file are real** (a single file, with the table schema built in, queryable directly with SQL statements, and viewable by a person simply by opening it with a tool), and it is the most convenient option for DevBox and for troubleshooting. But when it alone is the release format, the website and the control plane (both written in Go) have to add an SQLite driver, and individual tables cannot be updated separately.
3. **If the user prefers a "database format", the recommendation is to publish both kinds**, not SQLite alone: the text files continue to serve the website and the control plane, and the SQLite file serves DevBox and people who want to look at the data. This adds one more attachment of about 2 to 3 MB and one more piece of generator code; the two kinds of files are generated from the same set of rows, and verification compares the row counts on both sides and the content digest of each table.
4. **Publishing only the text files first and adding SQLite when a reader actually asks for it is also acceptable**. The SQLite file would be a new attachment and the existing files would not change by a single byte, so it falls under the "additive change" provision of section 6.1 of the *Data Release Format Specification*, and the user does not need to discuss the format again.
5. The sizes and times below: the figures for approach 1 have been filled in from the first complete run (2026-12-24, section 3); the figures for approaches 2 and 3 are still estimates, because there is no code for those two approaches yet.

## 2. Three Approaches

| | Approach 1: one compressed text file per table | Approach 2: one SQLite database file | Approach 3: publish both |
|---|---|---|---|
| Number of files | The existing 6 catalog files, the fingerprint file, the brew formula manifest, and the three site lists remain as they are (11 files); the 9 platform tables, with primary data and volatile data kept separate (7 files for primary data and 6 for volatile data); the manifest file and the checksum file (2 files). Total: **26 files** | The same 11 existing files are kept; all tables go into **1** `.sqlite.zip`; the manifest file and the checksum file (2 files). Total: **14 files** | The 26 files of approach 1, plus the 1 database file of approach 2. Total: **27 files** |
| Size | Existing files about 2.2 MB (the 6 lists about 2.1 MB, the rest about 58 KB); the platform tables **measured** at 4,586,480 bytes, about 4.59 MB (first complete run, 2026-12-24, 13 attachments, section 3; previously estimated at 2 to 3 MB: all tables written as text come to 8.1 MB, and the compression ratio was estimated at 3 to 5 times). Total: about **6.8 MB**. In addition there is the state attachment, 12,909,308 bytes (about 12.9 MB), which only the pipeline uses; readers do not fetch it | Existing files about 2.2 MB; the uncompressed database estimated at 8 to 12 MB (local experiment: the SQLite file is about 0.7 times the size of the same content as JSON text, and the text of all tables is 8.1 MB), and the zipped database estimated at 2 to 3 MB. Total: about **5 to 6 MB** | The two added together, about **9 to 10 MB** |
| Time needed to generate | **Measured** at 5 seconds (2026-12-24, the step "Generate the data package and verify it" on the runner, generation and verification together; previously estimated at 2 to 10 seconds) | Estimated at 2 to 5 seconds: based on a text volume of about 8 MB, written into the database and then tidied up once (in the local experiment, 30,000 rows took 0.3 to 0.45 seconds), plus a few seconds for compression | The two added together, estimated at 10 to 15 seconds |
| Whether files generated twice from the same data are byte-for-byte identical | **Yes** (identical when done as the specification says): rows sorted by the unique key, JSON written in compact form, compression with gzip level 9, and no generation time written in the header (specification section 3.6.2). The component's existing compression code already omits the timestamp (`internal/catalog/build.go`). When the generator is written, a test is to be added following test case 12 in section 8 of the specification | **Yes, on the same machine and with the same version of the SQLite library**: in the local experiment (SQLite 3.50.4), the same 30,000 rows were used to build a database once in each of two insertion orders, and the three files were byte-for-byte identical. Changing the SQLite version or the operating system is not guaranteed to give the same result, so the SHA-256 of the database file can only be used to verify that "the downloaded file is not corrupted", not to determine "whether the content has changed" | Text files as in approach 1; database file as in approach 2 |
| Future reader: the website (Go; writes the data into its own database) | Decompress, read line by line into records, and write them into the database in batches; the files can also be converted into the database's bulk import format. With one file per table and the SHA-256 of every file in the manifest file, only the tables that have changed are updated | An SQLite driver has to be added (the pure Go implementation is large, and the other one requires a C compiler), or the `sqlite3` command has to be called to export the data as text before it is imported. The whole file has to be processed every time | Read as in approach 1 |
| Future reader: the control plane (Go; looks up release results by task number) | Reads the small files (the small indexes and the release records), one record per line | Querying the database with SQL statements is the most convenient | Read as in approach 1, or query the database |
| Future reader: DevBox (a HarmonyOS app) | It has to decompress and parse line by line itself; DevBox already reads the 6 catalog files this way, so this is nothing new | HarmonyOS comes with SQLite, so once the file is placed in the app directory it can be queried with SQL statements, which takes the least effort | Either kind can be used |
| When a person wants to inspect the data | Decompress and read the text, or filter it line by line with commands | Open it with any SQLite browser tool and query it | Either kind works |
| Code to be written now | One export subcommand (there is no code yet for any of the attachments in sections 3.6 to 3.8 of the specification) | One subcommand that builds the database and exports it, plus the definition and version number of the table schema | Two subcommands, plus a check that "the content is the same on both sides" |

## 3. Basis for the Estimates

Measured figures:

| What was measured | Size | Source |
|---|---|---|
| `load.sql` in the most recent batch of load files on the test machine (all rows of the 9 tables, written as SQL statements) | 8,107,465 bytes | Archived report from item 44 of the artifact-collection session |
| `python-wheels.tsv.gz` in the same batch (the single table `python_wheels`, 52,373 rows) | 1,105,869 bytes | Same as above |
| The current release set (6 catalog files) | About 2.1 MB | Section 5 of the [*Artifact Collection Pipeline and Release Design*](artifact-collection-pipeline-and-release-design.md) |
| The fingerprint file, the brew formula manifest, and the three site lists | 655, 23,053, 33,935 bytes | Section 3.2 of the same document (read-only check by the platform portal session on 2026-12-22) |

Figures measured in the first complete run (2026-12-24, run 51542900705, a cold start), taken from the first Release, `catalog-20261224-1100`:

| Attachment | Bytes | Rows |
|---|---|---|
| `python_support` (primary data) | 646,842 | 60,071 |
| `python_support.volatile` | 347,473 | 60,071 |
| `python_packages` (primary data) | 426,928 | 8,794 |
| `python_packages.volatile` | 89,200 | 8,794 |
| `reg_packages` (primary data) | 462,688 | 11,290 |
| `reg_packages.volatile` | 99,143 | 11,290 |
| `npm_packages` (primary data) | 825,472 | 84,310 |
| `npm_packages.volatile` | 538,972 | 84,310 |
| `python_wheels` | 1,147,268 | 19,041 |
| `python_support_daily` | 120 | 1 |
| `npm_daily` | 117 | 1 |
| `hot_packages_stats.volatile` | 2,143 | 3 |
| `support_sync_state.volatile` | 114 | 2 |
| The 13 data attachments together | 4,586,480 | — |
| `release.json` | 3,265 | — |
| `SHA256SUMS` | 1,422 | — |
| `state.tar.gz` (used only by the pipeline) | 12,909,308 | — |

The 7 primary data attachments come to 3,509,435 bytes (about 3.5 MB) and the 6 volatile data attachments to 1,077,045 bytes (about 1.08 MB); one Release comes to 17,500,475 bytes (about 17.5 MB) in total. The actual number of files in the Release is 16: the 13 attachments for the platform tables, the manifest file, the checksum file, and the state attachment; the existing files and the three site lists are not in the Release of the first version (section 5 of the *Artifact Collection Pipeline and Release Design*). These are the figures of the first round after a cold start, and the row counts will grow (for example, `python_wheels` currently has 52,373 rows on the platform, against 19,041 rows here in the first round). The step "Generate the data package and verify it" took 5 seconds on the runner.

Local experiment (2026-12-23, 30,000 rows of synthetic data, containing no real data): the same rows written as JSON Lines came to 4,479,400 bytes, and 255,656 bytes after compression with gzip level 9, taking 0.39 seconds; written as an SQLite database file (tables organized by primary key) they came to 3,121,152 bytes, and the files from two generations and from a generation in a different insertion order were byte-for-byte identical, taking 0.30 to 0.45 seconds. Synthetic data is more regular than real data, so its compression ratio tends to be higher; for that reason, the estimates above use a lower compression ratio for the text files.

Still not measured after the measurement of 2026-12-24: the time to compress alone on the runner (the 5 seconds measured covers generation and verification together); the sizes once the row counts reach those on the platform (the first round has the row counts after a cold start).

## 4. How to Keep the Two Kinds of Files Consistent When Both Are Published

- Within the same run, the two kinds of files are generated from the same set of rows; neither is converted from the other.
- In the manifest file, each table records a row count and a "content digest" (the SHA-256 of the table after it is sorted by the unique key, independent of the file format); during verification, the content digests computed independently from the text file and from the database file must both match the manifest file.
- The SHA-256 of the database file is used only to verify that the download is complete.

## 5. Decision

Architecture session, item 66 (2026-12-23), adopted the recommendation in section 1: publish only the text files for now; when SQLite files are added later, treat it as an "additive change", decided by the architecture session and communicated to the user. The user's original words when setting the current goal were "database format or another format"; if, after reading the architecture session's explanation, the user prefers database files, add them as described in point 3 of section 1.
