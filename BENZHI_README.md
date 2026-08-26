这是一个基于 Go 开发的边缘遥测接入后端服务，用于接收、解析并路由物联网设备上报的 JSON 或紧凑二进制遥测帧，落库 SQLite 并按阈值规则生成与分发事件。

## 构建

```sh
go build ./...
```

## 运行

启动服务（默认监听 8080 端口，SQLite 数据库默认写入 data/telemetry.db）：

```sh
go run ./cmd/edgetelemetry
```

如需生成带正确 CRC 的测试帧并上报：

```sh
go run ./cmd/framegen -id dev-001 -fields temperature=95 | \
  curl -s -X POST -H 'Content-Type: application/json' --data-binary @- \
  http://localhost:8080/api/v1/ingest
```

## 测试

```sh
go test ./...
```

完整冒烟测试（启动服务、请求健康检查、校验去重与落库）：

```sh
./scripts/smoke_test.sh
```

## 容器镜像

评测镜像使用单阶段官方 golang:1.22 基础镜像并保留完整 Go 工具链，构建时预下载依赖并执行 go build ./...，启动后进入 bash：

```sh
./build_benzhi_docker.sh edgetelemetry linux/arm64
./build_benzhi_docker.sh edgetelemetry linux/amd64
docker run -it edgetelemetry:latest
```
