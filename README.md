# miwifi-tools — 小米万兆路由器监控

监控初代小米万兆路由器的 CPU / 内存 / 温度 / WAN 上下行 / 每设备实时网速,并记录本地历史。

- **计划一(已完成)**:后端数据管道 + 验证 CLI(本仓库当前内容)。
- **计划二(待做)**:本地 Web 仪表盘(SSE 实时图表 + 设备表 + 历史趋势 + 自动开浏览器)。

技术栈:Go,纯 Go SQLite(`modernc.org/sqlite`,无 cgo),从 macOS 交叉编译出单个 Windows `.exe`,零运行时依赖。

## 在 Windows 上运行

把 `miwifi-dashboard.exe` 放到任意目录,用 PowerShell / CMD 在该目录运行。密码**不写盘**,运行时输入或经参数/环境变量传入。

### 1. 打印一次快照(真机验证第一步)

```
miwifi-dashboard.exe --dump
```

会提示输入路由器管理密码(登录 `192.168.31.1` 后台那个),然后打印一份 JSON:CPU、内存百分比、温度(若该型号提供)、WAN 上下行、各设备名称与上下行速度。

### 2. 看某接口的原始返回(字段对不上时用)

```
miwifi-dashboard.exe --raw misystem/status
miwifi-dashboard.exe --raw misystem/devicelist
```

直接打印路由器接口的原始 JSON,用于核对/纠正解析字段。

### 3. 持续采集并记录历史

```
miwifi-dashboard.exe --record
```

后台持续轮询并写入本地 `miwifi.db`(SQLite),终端显示实时进度行(CPU / 内存 / WAN / 设备数)。`Ctrl+C` 优雅停止。浏览器无关——只要这个进程在跑就一直记。默认每 2s 采一次路由器指标、每 5s 持久化一次每设备速度、历史保留 7 天自动清理。

### 常用参数

| 参数 | 默认 | 说明 |
|---|---|---|
| `--ip` | `192.168.31.1` | 路由器后台地址 |
| `--password` | (空) | 管理密码;也可用环境变量 `MIWIFI_PASSWORD`,留空则交互式输入 |
| `--dump` | | 登录并打印一次快照后退出 |
| `--raw <接口路径>` | | 透传请求某接口、打印原始返回(调试) |
| `--record` | | 持续采集入库 |
| `--db` | `miwifi.db` | 数据库文件路径 |
| `--interval` | `2s` | 轮询间隔 |
| `--device-interval` | `5s` | 每设备持久化最小间隔 |
| `--retention-days` | `7` | 历史保留天数 |

## 真机验证清单(请逐项核对)

MiWiFi 接口字段在不同固件上可能有差异,以下用真机数据证伪:

1. **`--dump` 能否登录成功?** 失败的话把报错贴回来(可能是登录算法 SHA1/SHA256 或登录页 key 抓取需按真机调整)。
2. **CPU / 内存百分比是否合理?**
3. **温度有没有值、是否合理?** 没有就确认该型号是否真的不暴露温度。
4. **跑流量时 WAN 上下行是否变化?**
5. **设备名是否正确映射、上下行速度是否对得上?**
6. 字段对不上 → 用 `--raw misystem/status` / `--raw misystem/devicelist` 把原始返回贴回来,据此校正解析器。

## 从源码构建(开发者)

```
# 本机(macOS/Linux)跑测试
go test ./...

# 交叉编译 Windows exe
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o dist/miwifi-dashboard.exe ./cmd/miwifi-dashboard
```
