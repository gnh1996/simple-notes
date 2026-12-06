# 桌面端同步设计（本地优先 + 懒加载）

> **状态：v2.0 · 2026-12-06（M0–M4；云端命令（新建 / 删除 / 文件夹写）全部纯在线，outbox 已移除；离线 = 云端只读 + 本地可写）**
> 范围：桌面端本地数据模型、同步协议、冲突处理、账号隔离、后端接口增量
> 关联：`docs/content-model.md`（内容模型 / 发布快照）、`docs/auth-rbac.md`（JWT 会话）、`docs/tech-stack.md`、`desktop/README.md`、`desktop/AGENTS.md`
> 非目标：多服务器 / 多账号同时在线、附件离线缓存、发布历史同步、实时协作、全文索引

## 0. 决策摘要

| 决策点 | 结论 |
| --- | --- |
| 同步范围 | 随手记（`NOTE`）+ 博客文章草稿（`POST`）；**不**同步 `note_revision` 历史；发布是显式动作 |
| 拉取策略 | **懒加载**：登录只拉索引（manifest），打开某篇才拉正文；未缓存的正文离线不可读 |
| 冲突判定 | 服务端 `version` 作修订号 + 本地内容 hash；二者分工，不混用 |
| 冲突解决 | **整篇二选一**（本地 / 服务端），弹窗带文本 diff；被覆盖的一侧自动留「冲突副本」 |
| 删除 | **纯在线**：先 `DELETE` 成功再打本地墓碑；失败不改本地，不产生「本地已删、服务端还在」的幽灵状态 |
| 文件夹 | 同步（树形，≤5 级）；新建 / 改名 / 删除都是**云端命令**，先请求成功再改本地；**标签不同步**，只作为笔记字段（名字数组）随笔记走 |
| 云端新建 | **纯在线**：先 POST 成功再落本地并打开；失败不落本地；本地笔记仍可离线新建 |
| 离线边界 | **离线 = 云端只读 + 本地可写**；编辑是本地缓冲（`dirty` + 防抖推送），没有独立重试队列 |
| 账号 | 单服务器单账号；切换后只显示当前 scope 与纯本地笔记；旧 scope 数据保留但隐藏 |
| 附件 | v1 不缓存二进制；离线时显示占位，恢复网络后可看；桌面端插图见 `docs/desktop-media.md` |
| 传输 | 一律走 Go binding `api.Do`；令牌只在 SQLite；正文为 JSON 字符串 |

## 1. 目标与非目标

### 1.1 目标

1. 断网可编辑本地笔记与已缓存的云端笔记；云端命令（新建 / 删除 / 文件夹写）要求在线；编辑恢复网络后继续推送，不丢内容。
2. 启动与登录快：只拉索引，不拉正文；不因笔记总量线性变慢。
3. 冲突可解释、可恢复：明确告诉用户哪一端改了什么，覆盖前留副本。
4. 多端（Web 管理端 / 桌面端）编辑同一篇时，服务端 `version` 保证不静默覆盖。
5. 数据按「服务器 + 账号」隔离，切号不串数据、不误推送。
6. 云端状态可信：列表里的云端内容 = 服务端确实存在；没有「创建 / 删除还没生效」的中间态。

### 1.2 非目标（v1）

- 多服务器 / 多账号同时在线、跨账号复制笔记；
- 附件二进制离线缓存、断点续传；
- 发布快照（`note_revision`）的历史浏览与回滚（后续复用 `GET /posts/{id}/revisions`）；
- 实时协同、自动三方合并（字段级合并后续再议）；
- 全文离线索引（v1 只搜标题 + 已缓存正文）。

## 2. 术语

| 术语 | 含义 |
| --- | --- |
| scope | 数据归属：`local`（纯本地）或 `srv:<serverId>:user:<userId>` |
| manifest | 服务端返回的轻量索引：id / kind / 标题 / 文件夹 / 置顶 / 版本 / 更新时间 / 是否删除 |
| base_version | 上一次成功同步时服务端返回的 `version` |
| remote_version | manifest 中当前服务端 `version` |
| dirty | 本地有未推送的**编辑**（只由标题 / 正文 / 标签 / 置顶 / 文件夹归属产生） |
| cached | 正文已拉到本地（`content_loaded = 1`） |
| hash | 同步字段的规范化 SHA-256，用于判断「内容是否真的不同」 |
| 云端命令 | 有明确提交时刻的云端写操作：新建 / 删除 / 文件夹新建·改名·删除 / 纳入云端 / 同步到云端；纯在线执行 |

## 3. 同步协议

### 3.1 为什么用 `version` 而不是服务端 hash

`NoteService.update()` 每次保存都会显式刷新 `update_time`，所以 `version` 每次 PUT 必涨——它**不是内容指纹**，但正好可以当「服务端修订号」：

- `version` 判断「远端是否变过」，服务端权威、列表已返回，零额外成本；
- 正文拉到本地后再算 `hash`，判断「变了之后是否真的不同」，抑制无意义冲突（例如 Web 端只改了置顶）。

因此 **v1 不需要服务端存 `content_hash` 列**。若将来要「不拉正文就判断内容相等」，再加列与回填（见 §10）。

### 3.2 manifest 拉取

```
GET /api/desktop/notes/sync?cursor=<opaque>&limit=500
GET /api/desktop/posts/sync?cursor=<opaque>&limit=500
→ { items: [{ id, kind, title, folderId, pinned, publishStatus,
              version, updateTime, deleted }], nextCursor, hasMore }
```

- **路径域必须是 `/api/desktop/**`**：`SessionJwtFilter` 校验会话端与路径域一致，`DESKTOP` 会话不能调用 `/api/admin/**`；
- 权限码：`desktop:note`（随手记 / 文件夹）、`desktop:post`（文章），见 §5 与 `V13__add_desktop_sync_permissions.sql`；
- 游标基于 `(coalesce(update_time, create_time), id)` keyset，避免深分页；`deleted=true` 的行来自软删除记录（专用 `JdbcTemplate` 读取，代码注释说明理由）；
- 首次同步 `cursor` 为空；之后从上次游标继续；
- `hasUnpublishedChanges` 不在 manifest 中（需要加载发布快照，成本高），由详情接口返回；
- 索引体量：1000 篇约 300KB（gzip ≈ 50KB），1–3 个请求。

登录**只**做认证与 `GET /auth/me`；manifest 在进入主界面后后台执行，不阻塞首屏。M0 实现中登录成功即触发一次索引同步。

### 3.3 判定表

对 manifest 每一项：

| 本地状态 | remote_version vs base_version | 动作 |
| --- | --- | --- |
| 不存在 | — | 插入存根（`content_loaded = 0`），**不拉正文** |
| 干净 | 相等 | 无变化 |
| 干净 | 不等 | 标记「远端有更新」，打开时拉正文 |
| 脏 | 相等 | 保留 `dirty`，下次编辑时重试推送（无独立队列） |
| 脏 | 不等 | 标记「可能冲突」，打开时精判；索引同步不覆盖本地未推送字段 |
| 墓碑标记 | 远端存在且版本变新 | 冲突（本地删 / 远端改） |
| 任意 | `deleted = true` | 本地干净 → 删除；本地脏 → 冲突 |

### 3.4 打开即拉取

```
打开笔记：
  if !cached or remote_version != base_version:
      GET /notes/{id}（或 /posts/{id}）
      remote_hash = hash(title, content, tags, folderId, pinned, publishStatus)
      比较 local_hash / base_hash / remote_hash（见 §6.1）
  else:
      直接用本地缓存
```

- 拉取后若 `remote_hash == local_hash` → 静默对齐，只更新 `base_version` / `base_hash`；
- 拉取与打开并行，编辑区先展示缓存内容（如有），避免白屏；
- 并发保护：拉取返回的 `version` 与 manifest 不一致时，以详情为准重新判定。

### 3.5 保存推送

```
输入防抖 800ms → 写本地（dirty=1, local_hash 更新）
  → PUT /api/desktop/notes/{id}（或 /posts/{id}）
      body: { version: base_version, title, content, tags, folderId, pinned }
      200 → base_version = remote_version = 新 version, dirty=0, base_hash=local_hash
      409 VERSION_CONFLICT → 拉一次详情 → 冲突状态（M1：整篇二选一；M3 加 diff）
      401 → 提示重新登录
      网络错误 → 保留 dirty，状态「离线（本地已保存）」，下次编辑时重试；索引同步只拉不推，且不覆盖本地未推送字段
```

- 文章（`POST`）推送前会 `GET` 一次详情，把 `summary / slug / coverAttachmentId / authoredAt` 原样回传，避免误清空；
- 推送使用 `base_version`（不是刚拉到的版本），否则会绕过冲突检测；
- 冲突处理：`以本地为准` = 用服务端最新 `version` 强制覆盖；`以服务端为准` = 用详情覆盖本地并更新基线；
- 切换笔记前会先 flush 未保存的编辑（仍受 800ms 防抖约束）；
- 关闭窗口前 flush 本地写入（推送可留待下次启动）。

### 3.6 删除（纯在线）

```
点击删除
  → 取消该标签的待推送保存
  → DELETE /api/desktop/notes|posts/{id}
      204 / 404 → 本地打墓碑（deleted=1, dirty=0, remote_deleted=1）
      401       → 提示重新登录，本地不变
      4xx/5xx   → 报错，本地不变
      网络/超时 → 置离线并报错，本地不变（离线时云端只读）
```

- 删除是**云端命令**：先服务端成功，再改本地；失败不产生「本地已删、服务端还在」的幽灵状态；
- 服务端删除（其他端）：manifest `deleted=true` 写入 `remote_deleted=1`；本地干净 → 不可见；本地有修改 → 保留为冲突行（列表角标「冲突」），可选「保留为本地副本」（复制到 `scope=local`）或「放弃本地修改」；
- 墓碑保留在本地，不参与列表；回收站 / 永久删除仍在服务端处理。

### 3.7 文件夹

- 全量拉取 `GET /api/desktop/note-folders`（量小，无需游标），按 `UpsertRemoteFolders` 对账本地镜像；
- **新建只 upsert 响应里的那一条**（`UpsertRemoteFolder`），禁止拿全量对账函数传单条：全量会删除「不在列表里」的镜像行，导致其他云端文件夹暂时消失。
- 本地镜像保存 `parentId` / `createTime`，排序与 admin 一致：`sort ASC, create_time DESC`；父子写入顺序不敏感（SQLite 无自引用外键）；
- **新建 / 改名 / 删除都是云端命令**：先请求成功，再改本地镜像；失败不改本地，网络失败同时置离线（离线时云端文件夹只读）；
- **树形**：根为第 1 级、最多 5 级；同父级唯一、跨层级可同名；有子文件夹时禁止删除；
- 删除后该文件夹下笔记由服务端置为「未分类」，下次 manifest 同步跟进；
- 冲突策略：服务端是唯一权威；不存在本地待推送的文件夹改名，因此无需 LWW 合并；
- 桌面端可修改笔记的 `folderId`（编辑器内切换），本地先置 dirty；manifest 同步遇到 dirty 行时保留本地 `folder_id`，避免未推送的归类被打回；
- 侧栏列表 = 虚拟分组「全部笔记 / 未分类」+ 本地文件夹树 + 云端文件夹树；`noteCount` 按**子树**（含自身）聚合，不额外请求服务端；
- 虚拟分组（`''` / `uncategorized`）不写入 `folder_local`、不参与同步；**本地文件夹**写 `folder_local(scope_id='local')`，仅在本地可见、不参与同步；本地 / 云端两棵树**完全独立**，不做名称 / 路径映射。

### 3.8 文章发布（桌面端不执行）

- **发布 / 更新发布 / 下架只在 admin 完成**：摘要、slug、封面、预览、校验（`summary` 非空、`slug` 规则）与发布快照都在 admin，桌面端不复制这套表单；
- 桌面端只同步草稿，并展示 `publishStatus` + `hasUnpublishedChanges`；已发布文章仍可在桌面编辑草稿，保存后提示「有未发布更改」；
- 「管理端发布」按钮：系统浏览器打开 `<server>/admin/posts/{id}`；管理端地址默认由后端地址推导，部署形态不同可用 `SIMPLE_NOTES_ADMIN_BASE` 覆盖；
- 发布 / 下架会推进服务端 `version`；桌面保存遇到 409 时先比较内容 hash，**内容一致则静默对齐版本**，避免发布引起的假冲突。

### 3.9 云端新建（纯在线）

```
点击新建云端文档
  → 校验登录 / 在线 / 标签数
  → 客户端生成 UUID v4
  → POST /api/desktop/notes|posts { id, title, content, tags, pinned, folderId? }
      200/201 → 用响应写 note_local（synced，dirty=0）→ 打开并选中
      409     → GET 详情 → 写本地 → 打开（幂等）
      网络/超时 → GET 详情验证：找到则按成功；否则报错，不落本地、不开标签
      401     → 提示重新登录，不落本地
      4xx/5xx → 报错，不落本地
```

- 服务端 `CreateNoteRequest` / `CreatePostRequest` 接受可选 `id`（UUID 校验），已存在返回 409；客户端 UUID 用于 409 对齐与传输失败后的详情验证；
- 正文校验由 `@NotBlank` 放宽为 `@NotNull`：允许空白笔记（新建后立即开始写）；
- **不再先写本地**：创建失败不产生本地行 / 标签；outbox 已随纯在线改造移除，旧版本未重放的队列项在升级时丢弃（预发布，不承担兼容成本）；
- 创建成功后由前端切到云端页签 / 类型 / 文件夹并打开标签；创建后的编辑仍本地先写 + 800ms 防抖推送；
- 「纳入云端」「同步到云端」同样先 POST 成功，再写本地 / 迁移 scope；失败保持原样；
- 冲突副本等「纯本地」笔记使用 `scope=local`，也会进入列表并标「本地」。

## 4. 本地数据模型（SQLite）

> **DDL 唯一来源：`desktop/internal/store/migrations/0001_init.sql` + `docs/desktop-local-schema.md`（0001–0006）。本文只描述同步语义，不重复建表语句。**

| 表 | 同步相关语义 |
| --- | --- |
| `sync_scope` | `local` / `srv:<serverId>:user:<userId>`，仅一个远端 scope 激活；`local` 不参与同步 |
| `note_local` | `content_loaded=1` 才有正文，存根只有标题 / 文件夹 / 版本；`local/base_hash` 判冲突；`dirty` 只由编辑产生；云端新建成功后直接写 synced 行，不产生「未创建」脏行 |
| `folder_local` | v2.0 树（`parent_id` 根 NULL）；物理删除（无 `deleted` 列），删除只在服务端确认后执行 |

约定：

- 令牌沿用现有 `store`（SQLite），不落 `note_local`；
- `hash` 算法：同步字段 → 规范化 JSON（键序固定；正文 CRLF→LF；标签去重排序）→ SHA-256。两端只需桌面端一致；服务端 v1 不参与。
- `recent_file`（`docs/desktop-local-file.md`）与 `ui_state`（`docs/desktop-layout.md`）不参与同步。

## 5. 接口契约改动

| 改动 | 说明 | 状态 |
| --- | --- | --- |
| `GET /api/desktop/notes/sync`、`GET /api/desktop/posts/sync` | manifest + 游标 + 墓碑；权限 `desktop:note` / `desktop:post` | ✅ M0 |
| `GET /api/desktop/notes/{id}`、`GET /api/desktop/posts/{id}` | 打开即拉取正文 | ✅ M0 |
| `GET /api/desktop/note-folders` | 文件夹镜像 | ✅ M0 |
| `PUT /api/desktop/notes/{id}`、`PUT /api/desktop/posts/{id}` | 草稿编辑；`version` CAS，409 `VERSION_CONFLICT`；权限 `desktop:note:update` / `desktop:post:update` | ✅ M1 |
| `DELETE /api/desktop/notes/{id}`、`DELETE /api/desktop/posts/{id}` | 软删除；权限 `desktop:note:delete` / `desktop:post:delete` | ✅ M2 |
| `POST/PUT/DELETE /api/desktop/note-folders` | 文件夹新建 / 改名 / 删除；权限 `desktop:folder:write` | ✅ M2 |
| `POST /api/desktop/notes`、`POST /api/desktop/posts` | 纯在线新建（接受客户端 UUID，允许空白正文）；成功后桌面端才落本地；权限 `desktop:note:create` / `desktop:post:create` | ✅ M3 |
| `POST /api/desktop/media` | 桌面端图片上传；权限 `desktop:media:upload`；见 `docs/desktop-media.md` | ✅ v1 |
| `V13`–`V16` | desktop 读 / 写 / 删除 / 文件夹 / 新建权限节点（只追加） | ✅ |
| `NoteFolderResponse` 增 `updateTime` | 文件夹 LWW 判定 | ✅ M0 |
| `PUT /api/desktop/notes/{id}`、`POST`、`DELETE` | 编辑 / 新建 / 删除；`version` CAS | M1–M2 |
| `CreateNoteRequest` / `CreatePostRequest` 接受可选 `id` | 客户端 UUID，用于 409 对齐与传输失败验证 | M3 |
| `pnpm gen:api` | 契约变更后重新生成 `packages/api` | 每次 |

不改动：`PUT` 的 `version` 语义、发布快照、JWT 会话、admin 路径域。

> 权限模型：桌面端是独立入口（`entry:desktop`），内容权限单独成码，不复用 `admin:*`，避免把桌面端与 admin 角色耦合。超管自动放行。

## 6. 冲突处理

### 6.1 判定

```
local_hash = hash(本地字段)
remote_hash = hash(服务端字段)
base_hash = hash(上次同步的字段)

local_hash == remote_hash                     → 无冲突（对齐版本）
local_hash != base_hash 且 remote_hash == base_hash → 本地改过 → 自动推送
local_hash == base_hash 且 remote_hash != base_hash → 远端改过 → 自动拉取
local_hash != remote_hash 且均 != base_hash  → 冲突
```

### 6.2 UI

- 列表角标「冲突」；同步中心汇总；
- 弹窗：左「本地」右「服务端」，中部文本 diff（行级 LCS，红 = 服务端独有，绿 = 本地独有）；M3 已接入「查看差异」；
- 字段级对照：标题、文件夹、置顶、标签、发布状态；
- 操作：`以本地为准` / `以服务端为准` / `稍后处理`；
- 覆盖前把被覆盖的一侧写入**冲突副本**：`标题（冲突副本）`，`scope=local`，列表中标「本地」；编辑冲突与删除冲突都适用；
- 选择本地：`PUT` 携带服务端最新 `version`（强制覆盖）；选择服务端：本地覆盖并更新 `base_*`。

### 6.3 边界

- 仅本地删除 / 仅远端删除：按 §3.6，不弹对比，必要时提示；
- 纯本地笔记无远端版本，永不冲突；
- 批量「全部以服务端为准」v1 不提供（风险高），仅单篇处理。

## 7. 账号与服务器

- 设置页维护一个服务器地址 + 一个账号；地址校验：仅 `http/https`、去尾斜杠、禁止 URL 内嵌凭据；`http` 给明文传输提示；
- 登录：`POST /api/auth/login { username, password, client: "DESKTOP" }` → 令牌入 SQLite；`401` 统一回登录页；
- 切换账号 / 服务器：旧的 scope 置 `active = 0`，数据保留但列表过滤；当前 scope 显示 `srv:...`，纯本地笔记始终显示并带「本地」标记；
- 首次登录后若本地已有同 scope 数据，直接进入增量同步，不重建。

## 8. 在线与离线边界

**规则：离线 = 云端只读 + 本地可写。** 「本地优先」只覆盖本地数据与编辑缓冲，不覆盖云端命令。

| 类别 | 行为 |
| --- | --- |
| 云端命令（新建 / 删除 / 文件夹新建·改名·删除 / 纳入云端 / 同步到云端） | 纯在线：先请求成功，再改本地；失败无本地副作用，直接报错 |
| 连续编辑（标题 / 正文 / 标签 / 置顶 / 文件夹归属） | 本地先写 + 800ms 防抖推送；失败保留 `dirty`，下次编辑时重试 |
| 本地笔记 / 本地文件夹 / 临时文件 | 完全不触网 |

- **没有独立重试队列**：云端命令失败即失败，由用户重试；编辑失败只保留 `dirty`，不做后台重放。
- 索引同步只拉不推：`GET .../sync` 与 `note-folders` 不重放任何本地写操作。
- `ApplyRemoteNotes` 遇到 `dirty=1` 时保留本地 `title` / `folder_id` / `pinned` / `updated_at` / `deleted`，避免一次索引同步把未推送的编辑打回；打开时仍按 `remote_version` 与 hash 精判冲突。
- 区分依据是「有没有提交时刻」：命令可以原子失败，编辑不能（用户不会为每次按键等网络）。
- 队列与待重试项不再存在，顶栏 / 底栏不显示「待同步 N 项」；同步入口只表达同步中 / 离线 / 已同步。

## 9. 安全与约束

- WebView 不直连后端：所有请求经 Go `api.Do`，令牌不进 JS / localStorage；
- 大载荷不走 IPC：v1 不同步附件二进制；云端笔记插图走 `POST /api/desktop/media`，本地笔记图片留在本机，见 `docs/desktop-media.md`；
- 服务端地址由用户输入 → 只允许 http(s)，Go 侧做超时与响应体上限（现有 8MB 限制保留）；
- 纯本地笔记跨账号可见是**已确认的产品决定**，UI 必须有「本地」标识，避免误判为已同步。

## 10. 已知限制与后续

- 未缓存正文离线不可读（已确认接受）；如需改善，加后台预取与 LRU 缓存；
- 所有云端命令（新建 / 删除 / 文件夹写）要求在线；离线时只能操作本地笔记与本地文件夹，联网后再「同步到云端」；
- 全文搜索：在线走服务端 `keyword`，离线仅标题 + 已缓存正文；
- 服务端无 `content_hash` 时，内容相同但版本不同的场景要拉正文才能确认（低频，可接受）；
- 文件夹写操作在线执行，服务端是唯一权威；若将来需要离线改名，再补 LWW 与 `update_time`；
- 附件离线、发布历史、字段级合并、多账号同时在线属于 M4 之后；
- 打开本地 Markdown 文件 / 临时编辑 / 导入为笔记：独立设计见 `docs/desktop-local-file.md`，导入后复用本文的 `scope` / 冲突协议。
