# Edge Telemetry Router

部署于边缘节点的遥测接入服务，用于接收、解析并路由物联网设备上报帧。服务采用 Go 开发，监听固定 **8080** 端口，接收 JSON 或紧凑二进制遥测帧，按设备类型注册的解析器执行协议解析，校验设备编号、序列号、时间戳与 CRC，并以幂等去重保证同一序列号只处理一次。

## 业务闭环

1. 设备端向 `POST /api/v1/ingest` 上报 JSON 或二进制遥测帧。
2. transport 层根据 `Content-Type` 识别帧格式并解码为统一帧对象。
3. parser 注册表根据帧中的 `device_type` 获取对应解析器。
4. 解析器校验 `device_id`、`seq_no`、`timestamp_ms`、CRC，任一失败进入 `rejected` 并返回对应 4xx。
5. service 层执行幂等去重，若同一 `device_id` 与 `seq_no` 已处理过，则返回 409。
6. 校验通过后解析业务字段，与设备当前字段比较，生成字段变更列表。
7. store 层在单事务中保存原始报文、解析结果、字段变更，并更新设备最近字段和状态。
8. rules 引擎执行阈值规则和状态迁移规则，生成事件对象。
9. eventstream 路由器按 severity 将事件路由到不同事件流，并记录路由日志。
10. 查询接口从 devices、events 表读取数据，健康检查用于探活。

## 核心接口

- `POST /api/v1/ingest` —— 上报帧，成功返回 202（`frame_id`、`status`、`event_ids`）。
- `GET /api/v1/events` —— 事件查询（`device_id`、`severity`、`rule_name`、`from_ms`、`to_ms`、`limit`、`offset`）。
- `GET /api/v1/devices/{id}` —— 设备详情。
- `GET /healthz` —— 健康检查。

统一错误响应体包含 `code`、`message`、`details` 三个字段。所有时间字段使用 epoch 毫秒。

## 模块边界

| 包 | 职责 |
| --- | --- |
| `cmd` | 启动入口、HTTP server、优雅退出 |
| `internal/config` | 环境变量与默认值 |
| `internal/model` | 实体、状态常量、错误码 |
| `internal/store` | SQLite 访问、迁移、CRUD |
| `internal/parser` | 解析器接口与注册表、JSON/二进制解码、CRC、校验器 |
| `internal/rules` | 规则执行器、阈值规则、状态迁移规则 |
| `internal/eventstream` | Router、file_stream 与 stdout_stream |
| `internal/service` | 摄取服务编排 |
| `internal/transport` | HTTP handler、参数校验、错误映射 |

所有包只通过接口依赖，不跨层直接访问 SQLite；`main` 是唯一启动路径，负责全量装配。

## 配置

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `TELEMETRY_PORT` | `8080` | 监听端口 |
| `TELEMETRY_DB_PATH` | `data/telemetry.db` | SQLite 文件路径 |
| `TELEMETRY_STREAM_DIR` | `data/streams` | 事件流目录 |
| `TELEMETRY_EXPIRE_SECONDS` | `300` | 时间戳过期窗口（秒） |
| `TELEMETRY_OFFLINE_SECONDS` | `3600` | 离线判定阈值（秒） |
| `TELEMETRY_CRITICAL_FILE` | `critical.log` | critical 事件流文件名 |
| `TELEMETRY_READ_HEADER_SECONDS` | `5` | HTTP 读取请求头超时（秒） |
| `TELEMETRY_READ_SECONDS` | `10` | HTTP 读取请求体超时（秒） |
| `TELEMETRY_WRITE_SECONDS` | `10` | HTTP 写响应超时（秒） |
| `TELEMETRY_IDLE_SECONDS` | `60` | HTTP 空闲连接超时（秒） |

## 内置解析器

| 设备类型 | 字段 | 阈值规则 |
| --- | --- | --- |
| `temp_sensor_v1` | `temperature` | `>=80` warning，`>=100` critical |
| `water_meter_v1` | `flow_rate` | `>=500` warning，`>=900` critical |
| `air_quality_v1` | `pm25`、`co2` | `pm25 >=150` warning，`>=300` critical；`co2 >=1000` warning |
| `power_meter_v1` | `voltage`、`current`、`power` | `power >=3000` warning，`>=5000` critical |
| `gps_tracker_v1` | `latitude`、`longitude`、`speed_kmh` | `speed_kmh >=120` warning，`>=160` critical |

当告警字段回落到阈值以下时，状态迁移规则会驱动设备从 warning/critical 恢复为 normal，并生成 `state_recovery` 事件。

## 运行

```sh
go build -o edgetelemetry ./cmd/edgetelemetry
./edgetelemetry
```

使用 `cmd/framegen` 生成带正确 CRC 的 JSON 帧并上报：

```sh
go run ./cmd/framegen -id dev-001 -fields temperature=95 | \
  curl -s -X POST -H 'Content-Type: application/json' --data-binary @- \
  http://localhost:8080/api/v1/ingest
```

## 测试与冒烟

```sh
gofmt -l .
go mod tidy
go build ./...
go test -count=1 ./...
go vet ./...
./scripts/smoke_test.sh
```

## 容器化

镜像同时兼容 `linux/arm64` 与 `linux/amd64`，暴露 8080 端口。

```sh
docker build --platform linux/amd64 -t edgetelemetry .
docker build --platform linux/arm64 -t edgetelemetry .
docker run --rm -p 8080:8080 edgetelemetry
```
