-- 云端命令改为纯在线后，本地不再产生待重放的写操作（docs/desktop-sync.md §8）。
-- 旧库中未重放的队列项随表一起丢弃：预发布阶段不承担兼容成本。
drop table if exists outbox;
