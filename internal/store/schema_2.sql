-- 平台表的映像：组件将要写进平台数据库的那 9 张表的内容。列名与平台的表相同。
-- 时间列一律写成世界时的 ISO 8601 文本（YYYY-MM-DDTHH:MM:SSZ），日期写成 YYYY-MM-DD。
-- 组件靠这些表生成发布集、与平台数据库比对（第 10 节）、在接管以后写平台的表。

CREATE TABLE py_support (
    name TEXT PRIMARY KEY,
    version TEXT,
    flag TEXT NOT NULL,
    success_date TEXT,
    prev_success_date TEXT,
    category TEXT NOT NULL DEFAULT 'other',
    source TEXT NOT NULL DEFAULT 'support_list',
    first_seen TEXT NOT NULL,
    last_seen TEXT NOT NULL
);
CREATE INDEX idx_py_support_last_seen ON py_support(last_seen);

CREATE TABLE py_support_daily (
    date TEXT PRIMARY KEY,
    total INTEGER NOT NULL DEFAULT 0,
    native INTEGER NOT NULL DEFAULT 0,
    pure INTEGER NOT NULL DEFAULT 0,
    in_progress INTEGER NOT NULL DEFAULT 0,
    new_rows INTEGER NOT NULL DEFAULT 0,
    newly_succeeded INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE py_packages (
    name TEXT NOT NULL,
    version TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    author TEXT,
    license TEXT,
    home_page TEXT,
    project_url TEXT,
    category TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'planned',
    requires_python TEXT,
    requires_dist TEXT NOT NULL DEFAULT '[]',
    tested INTEGER NOT NULL DEFAULT 0,
    ci_status TEXT NOT NULL DEFAULT 'none',
    uploaded_at TEXT,
    blockers TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    registry_address TEXT,
    pull_count INTEGER NOT NULL DEFAULT 0,
    web_url TEXT,
    pusher TEXT,
    synced_at TEXT,
    PRIMARY KEY (name, version)
);
CREATE INDEX idx_py_packages_name ON py_packages(name);

CREATE TABLE npm_packages (
    name TEXT PRIMARY KEY,
    version TEXT,
    type TEXT NOT NULL,
    is_platform_binary INTEGER NOT NULL DEFAULT 0,
    published_at TEXT,
    first_seen TEXT NOT NULL,
    last_seen TEXT NOT NULL
);
CREATE INDEX idx_npm_packages_last_seen ON npm_packages(last_seen);

CREATE TABLE npm_daily (
    date TEXT PRIMARY KEY,
    adapted_total INTEGER NOT NULL DEFAULT 0,
    adapted_main INTEGER NOT NULL DEFAULT 0,
    adapted_platform INTEGER NOT NULL DEFAULT 0,
    compatible INTEGER NOT NULL DEFAULT 0,
    new_adapted INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE reg_packages (
    name TEXT NOT NULL,
    version TEXT NOT NULL,
    category TEXT,
    license TEXT,
    homepage TEXT,
    description TEXT,
    deps TEXT NOT NULL DEFAULT '[]',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    registry_address TEXT,
    pull_count INTEGER NOT NULL DEFAULT 0,
    web_url TEXT,
    pusher TEXT,
    synced_at TEXT,
    PRIMARY KEY (name, version)
);

CREATE TABLE hot_packages_stats (
    repo TEXT PRIMARY KEY,
    stats_date TEXT NOT NULL,
    payload TEXT NOT NULL,
    generated_at TEXT NOT NULL
);

CREATE TABLE support_sync_state (
    key TEXT PRIMARY KEY,
    value TEXT
);
