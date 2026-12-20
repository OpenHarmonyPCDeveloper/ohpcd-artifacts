CREATE TABLE runs (
  run_id     TEXT PRIMARY KEY,
  job        TEXT NOT NULL,
  started_at TEXT NOT NULL,
  ended_at   TEXT,
  status     TEXT NOT NULL,
  outcome    TEXT,
  inputs     TEXT NOT NULL DEFAULT '{}',
  outputs    TEXT NOT NULL DEFAULT '{}',
  result     TEXT,
  details    TEXT,
  error      TEXT
);

CREATE TABLE support_rows (
  id           INTEGER PRIMARY KEY,
  name         TEXT NOT NULL,
  version      TEXT NOT NULL,
  need_migrate TEXT,
  success_date TEXT,
  py_versions  TEXT,
  first_seen   TEXT NOT NULL,
  last_seen    TEXT NOT NULL,
  UNIQUE (name, version)
);

CREATE TABLE registry_packages (
  id              INTEGER PRIMARY KEY,
  registry        TEXT NOT NULL,
  name            TEXT NOT NULL,
  listed          INTEGER NOT NULL DEFAULT 1,
  description     TEXT,
  pull_count      INTEGER,
  address         TEXT,
  tag_total       INTEGER,
  detail_ok       INTEGER NOT NULL DEFAULT 0,
  tags_digest     TEXT,
  files_tags_digest TEXT,
  files_status    TEXT,
  files_checked_at TEXT,
  first_seen      TEXT NOT NULL,
  last_seen       TEXT NOT NULL,
  UNIQUE (registry, name)
);

CREATE TABLE registry_versions (
  id          INTEGER PRIMARY KEY,
  package_id  INTEGER NOT NULL REFERENCES registry_packages(id) ON DELETE CASCADE,
  name        TEXT NOT NULL,
  push_at     TEXT,
  pull_count  INTEGER,
  pusher      TEXT,
  description TEXT,
  first_seen  TEXT NOT NULL,
  last_seen   TEXT NOT NULL,
  UNIQUE (package_id, name)
);

CREATE TABLE registry_files (
  id               INTEGER PRIMARY KEY,
  package_id       INTEGER NOT NULL REFERENCES registry_packages(id) ON DELETE CASCADE,
  version          TEXT NOT NULL,
  filename         TEXT NOT NULL,
  kind             TEXT NOT NULL,
  build_tag        TEXT,
  python_tag       TEXT,
  abi_tag          TEXT,
  platform_tag     TEXT,
  sha256           TEXT,
  size             INTEGER,
  requires_python  TEXT,
  is_ohos_wheel    INTEGER NOT NULL DEFAULT 0,
  first_seen       TEXT NOT NULL,
  last_seen        TEXT NOT NULL,
  UNIQUE (package_id, filename)
);

CREATE INDEX registry_files_version ON registry_files (package_id, version);

CREATE TABLE platform_rows (
  tbl        TEXT NOT NULL,
  row_key    TEXT NOT NULL,
  row_json   TEXT NOT NULL,
  synced_at  TEXT NOT NULL,
  PRIMARY KEY (tbl, row_key)
);

CREATE TABLE published (
  name        TEXT PRIMARY KEY,
  batch       TEXT NOT NULL,
  run_id      TEXT NOT NULL,
  blob_sha    TEXT NOT NULL,
  bytes       INTEGER NOT NULL,
  sha256      TEXT NOT NULL,
  published_at TEXT NOT NULL
);
