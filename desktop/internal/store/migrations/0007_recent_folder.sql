-- 资料库「文件夹」页签打开的磁盘根（docs/desktop-local-file.md §3.10）。
-- 与 recent_file 对称：全局表、不按 scope 隔离；只存路径 / 名称 / 时间。
create table if not exists recent_folder (
    path      text primary key,
    name      text not null,
    opened_at integer not null
);
