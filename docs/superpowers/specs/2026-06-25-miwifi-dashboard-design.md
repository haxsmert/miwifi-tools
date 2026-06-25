# 小米万兆路由器监控仪表盘 — 设计文档

- 日期:2026-06-25
- 状态:待用户复核
- 目标设备:**初代小米万兆路由器**(非 BE10000 Pro),后台地址 `192.168.31.1`
- 运行环境:**Windows**(开发环境为 macOS,通过交叉编译产出 Windows 可执行文件)

## 1. 目标与非目标

### 目标
- 在一个本地 Web 仪表盘里实时看到路由器的:CPU 占用、内存占用、温度、WAN 总上/下行、在线设备数、运行时长。
- **每个设备**的实时上/下行速度,可排序(一眼看穿谁在占带宽),并可查看单设备历史流量曲线。
- 后台**持续采集并记录本地历史**(浏览器关闭也照常记录),可回看最近一段时间的趋势。
- 工具本身对用户**透明、可控、可纠偏**:看得懂、改得动、出问题能定位(内置原始 JSON 调试面板)。

### 非目标(YAGNI,v1 不做)
- 不做告警/通知/推送。
- 不做多路由器管理、不做远程/公网访问、不做云端。
- 不做历史数据降采样/汇总(v1 只存原始 + 到期清理)。
- 仪表盘自身不做账号登录鉴权(默认只绑 `127.0.0.1`,本机访问)。

## 2. 关键约束

- 部署形态:**单个 `miwifi-dashboard.exe`**,双击即跑,启动后自动打开浏览器到仪表盘。
- 技术栈:**Go**(后端 + 内嵌前端静态资源)。
  - 选 Go 不选 Node/Python:免运行时安装、单文件分发,最合 Windows + "可控、不绑定"。
- 数据通路:走小米路由器内置 Web 管理 API(LuCI),**无需 root、无需刷机**。
- 密码:在仪表盘页面运行时输入,**默认只存内存**,不写盘、不"记住"。

## 3. 整体架构

单进程,内部四个组件:

1. **采集器 Collector** — 后台常驻协程。
   - 用 MiWiFi 登录算法换取 `stok` 令牌,**凭证(IP + 密码)保留在内存**,`stok` 过期自动重登。
   - 按节奏轮询路由器 API,解析后写入存储并更新内存"最新快照"。
   - 与浏览器是否打开无关——常驻采集,持续记历史。
   - 断线/登录失败/路由器离线时自动重连重登(指数退避),状态对前端可见。

2. **存储 Store** — 纯 Go SQLite(`modernc.org/sqlite`,**无 cgo**,可从 macOS 直接交叉编译到 Windows)。
   - 存时序指标 + 设备名映射。
   - 后台周期性清理超过保留期的数据。

3. **Web + API 服务** — 内嵌静态前端(Go `embed`)+ JSON/SSE 接口。

4. **启动器** — 起 HTTP 服务后自动打开默认浏览器到 `http://127.0.0.1:<port>/`。

## 4. 数据流

```
浏览器登录页(IP 默认 192.168.31.1 + 密码)
        │  POST /api/login
        ▼
后端跑 MiWiFi 登录算法 → 拿 stok,凭证存内存
        │
        ▼
Collector 持续轮询 misystem/status 等接口
        │  解析 CPU / 内存 / 温度 / WAN / 每设备速度
        ▼
  ┌─────────────┬─────────────────────┐
  ▼             ▼                     ▼
写 SQLite    更新内存"最新快照"     设备名映射(MAC→名称)
  │             │
  │             ▼
  │        SSE 推送给前端(实时画图、设备表实时刷新)
  ▼
历史视图按时间范围查 SQLite
```

## 5. MiWiFi API 集成

> 登录算法与接口字段对照已知开源实现(Home Assistant 的 miwifi 集成 / 社区库)来写,**确切字段必须在真机上联调确认**——开发环境碰不到目标路由器。内置调试面板即为此服务。

### 5.1 登录(换取 stok)— 待真机验证
大致流程(社区逆向得到的通用流程,以真机为准):
1. 从登录页 / `init_info` 取得 `key`(每设备公开串)与路由器 MAC。
2. 构造 `nonce = "0_" + mac + "_" + 时间戳 + "_" + 随机数`。
3. 计算 `password 哈希`(典型为两段 SHA1:`sha1(nonce + sha1(明文密码 + key))`,部分固件用 SHA256——**真机确认**)。
4. `POST /cgi-bin/luci/api/xqsystem/login`,表单 `username=admin&password=<哈希>&logtype=2&nonce=<nonce>`。
5. 响应含 `url: /cgi-bin/luci/;stok=<STOK>/...`,从中取出 `STOK`。

### 5.2 数据接口(待真机验证字段)
- `;stok=<STOK>/api/misystem/status` — 预期含 CPU、内存、温度(部分型号)、WAN 上/下行速度、`dev[]`(每设备 MAC + 上/下行 + 累计)。
- 设备名映射:`status` 的 `dev[]` 可能只给 MAC;名称/IP 来自设备列表接口(如 `api/misystem/devicelist` / `api/xqnetwork/wifi_list`,真机确认),按 MAC join。
- 运行时长:`api/misystem/sys_time` 或 `status` 内字段(真机确认)。
- **温度**:若该型号 API 未暴露,UI 优雅留空并标注"该型号未提供",**绝不假装有值**。

### 5.3 调试面板
`GET /api/raw?endpoint=<相对路径>` 用当前 `stok` 透传请求路由器并回原始 JSON,前端有一块面板直接展示。接口字段对不上时,用户能看到真实返回、开发者能立刻改解析。

## 6. 凭证处理(诚实说明)

- 要后台持续记历史,后端**必须在内存保留密码**以便 `stok` 过期时自动重登。
- **默认只存内存**:`.exe` 重启后需重新登录,期间历史采集暂停。
- 不实现"记住密码"(本次用户明确不需要)。
- 安全:HTTP 服务默认仅绑 `127.0.0.1`(不暴露在局域网),避免本工具成为旁路访问路由器的入口。

## 7. 存储与保留

### 采样节奏
- 路由器级指标(CPU/内存/温度/WAN 上下行):每次轮询写入,默认轮询间隔 **2s**。
- 每设备速度:每 **5s** 持久化一条(实时画面仍每 2s 刷新,持久化按 5s 降频以控制数据量)。
- 保留期:默认 **7 天**,后台周期清理更早的数据。
- 以上(轮询间隔、设备持久化间隔、保留天数、端口、DB 路径)均可通过命令行参数/环境变量覆盖,内置合理默认。

### 表结构(初稿)
```sql
router_metrics(
  ts INTEGER,            -- unix 秒
  cpu_pct REAL, cpu_load REAL,
  mem_used INTEGER, mem_total INTEGER, mem_pct REAL,
  temp REAL,             -- 可空,型号不提供则 NULL
  wan_up INTEGER, wan_down INTEGER,   -- 字节/秒
  dev_count INTEGER, uptime INTEGER
);

device_metrics(
  ts INTEGER,
  mac TEXT,
  up INTEGER, down INTEGER,            -- 字节/秒
  up_total INTEGER, down_total INTEGER -- 累计字节(若 API 提供)
);  -- 索引: (mac, ts), (ts)

devices(
  mac TEXT PRIMARY KEY,
  name TEXT, ip TEXT,
  first_seen INTEGER, last_seen INTEGER
);
```

## 8. HTTP / API 接口

- `GET /` — 仪表盘(内嵌静态页)。
- `POST /api/login` `{ip, password}` — 启动采集器并尝试登录;返回成功/错误。密码不落盘。
- `POST /api/logout` — 停止采集器、清除内存凭证。
- `GET /api/status` — 采集器状态(已连接/错误信息/上次轮询时间)。
- `GET /api/live` — **SSE**,每次轮询推送最新快照(路由器级 + 设备级)。
- `GET /api/history?metric=&from=&to=&mac=` — 查历史时序(画趋势图)。
- `GET /api/devices` — 当前设备列表(含名称/IP)。
- `GET /api/raw?endpoint=` — 透传原始路由器响应(调试)。

## 9. 前端

- 暗色、信息密、有序的单页仪表盘;**无构建步骤**(vanilla HTML/CSS/JS + 本地内置 uPlot),用户可直接读改。
  - 选 uPlot 不选 ECharts:更轻(~40KB)、可离线内置、实时多序列更快;想要更花的可视化以后可换。
- 顶部卡片:CPU、内存、温度(无则留空标注)、WAN 总上/下行、在线设备数、运行时长。
- 实时滚动曲线(最近几分钟),数据来自 SSE。
- 设备表:名称 / IP / MAC + 当前上/下行,**可按速度排序**;点开看单设备历史流量曲线。
- 历史视图:选时间范围,看 CPU/温度/各设备趋势(查 `/api/history`)。
- 调试面板:展示 `/api/raw` 原始 JSON。
- 连接/错误状态(登录失败、路由器离线、stok 过期)在 UI 明确呈现,不静默假装。

## 10. 错误处理 / 韧性

- 登录失败、stok 过期、路由器离线、字段缺失:UI 明确报错,**绝不静默假装**。
- 采集器断线自动重连重登,带指数退避。
- 解析对缺失字段健壮:某指标缺失时该指标留空 + 标注,不影响其他指标。

## 11. 测试策略(TDD)

- 解析器:用录制的真机样例 JSON 作为 fixtures,先写测试再写解析。
- 登录算法:已知向量单测(nonce 构造 + 密码哈希)。
- 存储与保留:写入、按 MAC/时间查询、到期清理的单测。
- 历史查询:时间范围 + 设备过滤的单测。

## 12. 技术选型小结

| 维度 | 选择 | 放弃的替代 | 理由 |
|---|---|---|---|
| 语言/分发 | Go 单 exe | Node / Python | 免运行时、单文件、Windows 友好 |
| 存储 | modernc.org/sqlite(纯 Go) | cgo SQLite / bbolt | 无 cgo 可交叉编译;比 KV 更易做时序查询 |
| 实时通道 | SSE | WebSocket / 轮询 | 单向推送够用、最简单 |
| 图表 | uPlot(内置) | ECharts / Chart.js | 轻、离线、实时多序列快 |
| 前端 | vanilla,无构建 | React/Vite | 无工具链、用户可直接读改 |

## 13. 待真机联调确认的开放项

1. 登录密码哈希算法(SHA1 vs SHA256)与 `key` 来源。
2. `misystem/status` 的确切字段(CPU/内存/温度/WAN/每设备)。
3. 温度是否暴露、暴露在哪个字段/接口。
4. 设备名/IP 映射所用的接口与字段。
5. 运行时长来源字段。

> 这些都靠调试面板 + 真机联调收敛;设计已为"字段对不上能快速改"留好出口。
