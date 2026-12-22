-- 第 3 版：版本标签多一列，记「上一次取到这个版本各个文件大小时，这个版本标签的推送时间」。
-- 取文件大小（版本详情接口，一个版本一次）以后，推送时间没有变的版本不再请求；没有取过时是空。

ALTER TABLE registry_versions ADD COLUMN sizes_push_at TEXT;
