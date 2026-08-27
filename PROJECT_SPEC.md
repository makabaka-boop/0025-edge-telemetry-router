原始题目：
01｜【Go项目】边缘遥测帧解析与事件路由服务
请从零实现一套部署于边缘节点的遥测接入服务，供设备接入工程师用于接收、解析并路由物联网设备上报帧。服务采用 Go 开发，监听固定 8080 端口，接收 JSON 或紧凑二进制遥测帧。按设备类型注册的解析器执行协议解析，校验设备编号、序列号、时间戳与 CRC，拒绝格式错误、重复或过期帧，并以幂等去重保证同一序列号只处理一次。解析结果、原始报文及每次字段变更必须落库到启动时自动创建的 SQLite 文件，保留可追溯记录。规则引擎在解析完成后执行阈值规则和状态迁移规则，生成事件并按严重级别将事件路由到不同事件流；事件表需记录规则名称、命中值和时间。核心接口包括 POST /api/v1/ingest、GET /api/v1/events、GET /api/v1/devices/{id}、GET /healthz。要求提供独立 Dockerfile，EXPOSE 8080，同时支持 linux/arm64 与 linux/amd64；将传输接入、解析器注册、规则执行、存储访问、配置启动拆为独立包。scripts/smoke_test.sh 需启动服务、请求健康检查、确认成功，并用 trap 清理进程与临时数据。测试覆盖解析、幂等去重、规则执行与 SQLite 落库。 验收规模：非测试 Go 源码严格大于 2000 且小于 5000 行、非测试 .go 文件严格大于 20 且小于 50 个。

详细项目文档：
一、业务目标与真实使用者

本项目是部署于边缘节点的遥测接入服务，采用 Go 开发，监听固定 8080 端口。真实使用者是设备接入工程师与边缘运维人员。设备接入工程师负责配置设备类型解析器、接入帧格式与去重校验策略，使异构物联网设备可以通过统一 HTTP 入口上报数据；边缘运维人员负责健康检查、事件查询、落库审计和容器化部署。业务目标是实现遥测帧的接收、解析、校验、去重、持久化、规则评估和事件路由，支撑边缘侧实时告警与后续可追溯审计。

二、核心业务闭环

完整业务闭环如下：
1. 设备端向 POST /api/v1/ingest 上报 JSON 或紧凑二进制遥测帧。
2. transport 层根据 Content-Type 识别帧格式并解码为统一帧对象。
3. parser 注册表根据帧中的 device_type 获取对应解析器。
4. 解析器校验 device_id、seq_no、timestamp_ms、CRC，任一失败进入 rejected 并返回对应 4xx。
5. service 层执行幂等去重，若同一 device_id 与 seq_no 已处理过，则返回 409，不产生新事件。
6. 校验通过后解析业务字段，与设备当前字段比较，生成字段变更列表。
7. store 层在单个事务中保存原始报文、解析结果、字段变更，并更新设备最近字段和状态。
8. rules 引擎执行阈值规则和状态迁移规则，生成事件对象。
9. eventstream 路由器按 severity 将事件路由到不同事件流，并记录路由日志。
10. 查询接口从 devices、events 表读取数据，健康检查用于探活。

三、实体字段和关系

SQLite 文件包含以下核心表：

devices 表：device_id 主键；device_type；device_name；firmware_version；state；last_seen_at_ms；first_seen_at_ms；created_at_ms；updated_at_ms；last_fields_json。

ingest_frames 表：id 自增主键；device_id；seq_no；timestamp_ms；received_at_ms；frame_format；payload_raw；parser_name；crc_valid；state；error_code；error_message；dedupe_key 唯一。唯一约束为 device_id 加 seq_no。

frame_field_changes 表：id；frame_id；device_id；field_name；old_value；new_value；changed_at_ms；source。

events 表：id；device_id；rule_name；rule_type；severity；hit_value；occurred_at_ms；created_at_ms；status；routed_stream。

event_route_logs 表：id；event_id；stream_name；severity；routed_at_ms；success；error_message。

关系：devices 一对多 ingest_frames；ingest_frames 一对多 frame_field_changes；devices 一对多 events；events 一对多 event_route_logs。SQLite 开启外键约束。

四、状态流转与约束

设备状态：normal、warning、critical、offline。设备首次上报为 normal；阈值规则命中可迁移至 warning 或 critical；状态迁移规则驱动 normal、warning、critical 之间流转；超过离线阈值未上报时可由后台任务迁移为 offline，并生成离线事件。

帧处理状态：received、validated、parsed、processed、rejected。收到后为 received；格式解码完成为 validated；字段校验通过为 parsed；落库和规则处理完成后为 processed；重复、格式错误、CRC 失败、时间戳过期、设备未注册等进入 rejected。

事件状态：created、routed、failed。事件创建后为 created；路由成功为 routed；路由失败为 failed，但事件本身已落库，便于审计。

约束：同一设备同一 seq_no 全局只处理一次；时间戳与当前边缘时间差值超过配置阈值，默认 300 秒，拒绝；CRC 必须匹配；device_type 必须已注册；原始报文和解析结果必须在同一事务落库；字段变更只在值变化时产生；规则执行失败不导致帧数据丢失，事件可标记 failed。

五、API 输入输出和错误语义

统一错误响应体包含 code、message、details 三个字段。所有时间字段使用 epoch 毫秒。

POST /api/v1/ingest：
JSON 请求头 application/json，字段包括 device_id、device_type、seq_no、timestamp_ms、crc、fields。
二进制请求头 application/octet-stream，帧头依次为魔数 0xE701、版本 1、设备类型长度与内容、设备编号长度与内容、seq_no uint32、timestamp_ms uint64、payload CRC32、字段 payload 长度与内容。
成功返回 202，响应体包含 frame_id、status、event_ids。
错误：400 malformed frame；404 unsupported device type；409 duplicate sequence；422 crc invalid、timestamp expired、device id invalid、seq no invalid；500 store write failed。

GET /api/v1/events：
查询参数包括 device_id、severity、rule_name、from_ms、to_ms、limit、offset。
成功返回 200，响应体包含 items、total、limit、offset。
错误：400 invalid query parameter。

GET /api/v1/devices/{id}：
成功返回 200，响应体包含 device_id、device_type、state、last_seen_at_ms、last_fields。
错误：404 device not found。

GET /healthz：
成功返回 200，响应体包含 status、time_ms。

六、持久化与变更留存

SQLite 文件在启动时自动创建，默认路径为 data/telemetry.db，可用环境变量 TELEMETRY_DB_PATH 覆盖；目录不存在时自动创建。连接启用 WAL、busy_timeout 5000、foreign_keys on。迁移在启动路径中执行，创建五张表和必要索引。关键索引包括 ingest_frames 的 dedupe_key 唯一索引，events 的 device_id 加 occurred_at_ms 索引，以及 severity 加 occurred_at_ms 索引。每次摄取写入使用事务，先插入帧，再写字段变更，再 upsert devices，最后提交。原始报文以 base64 存入 payload_raw，完整保留不同格式原始数据。事件和路由日志在事件产生后立即写入，保证可追溯。

七、模块边界

cmd：启动入口、HTTP server、优雅退出。
internal/config：环境变量与默认值，包含端口 8080、DB 路径、过期窗口、事件流路径。
internal/model：实体、状态常量、错误码。
internal/store：SQLite 访问、迁移、帧、设备、事件、字段变更、路由日志 CRUD。
internal/parser：解析器接口和注册表，JSON 与二进制解码，CRC 工具，校验器，内置 temp_sensor_v1 和 water_meter_v1 两个解析器。
internal/rules：规则执行器、阈值规则、状态迁移规则、事件构造。
internal/eventstream：Router，file_stream 与 stdout_stream，按 severity 路由；critical/error 走 file_stream，warning/info 走 stdout_stream。
internal/service：摄取服务编排，调用解析、去重、存储、规则、事件流。
internal/transport：HTTP handler、请求解码、参数校验、错误映射。
所有包只通过接口依赖，不跨层直接访问 SQLite；main 是唯一启动路径，负责全量装配。

八、关键测试

parser：JSON 正常解析；二进制帧长度和 CRC 错误；时间戳过期；设备编号或序列号非法。
store：迁移建表；写入帧与变更事务；设备 upsert；事件记录和查询过滤。
service：同一 device_id 加 seq_no 第二次返回重复；阈值规则触发事件；状态迁移改变设备状态；CRC 失败不落库。
transport：POST ingest 成功返回 202；重复帧返回 409；格式错误返回 400；查询参数非法返回 400；设备不存在返回 404。
eventstream：不同 severity 路由到不同流；流写入失败时事件状态为 failed。
集成测试：使用临时 SQLite 启动服务，完整 POST 后查询 events 和 devices。

九、启动冒烟与验收场景

scripts/smoke_test.sh 使用 trap EXIT 确保退出时杀死服务进程并删除临时数据。步骤：设置 TELEMETRY_DB_PATH 为临时路径；后台启动二进制；循环请求 GET /healthz 直到返回 200；POST 一帧温度告警；重复 POST 同一帧期望 409；GET /api/v1/events 确认至少一条事件；GET /api/v1/devices/{id} 确认状态更新；退出触发 trap 清理。

验收场景：docker buildx 构建 linux/arm64 和 linux/amd64 镜像；容器运行 EXPOSE 8080；健康检查成功；上报一帧触发阈值事件和状态迁移；重复帧被拒绝；查询 API 返回正确数据；SQLite 文件中存在原始帧、字段变更、事件和路由日志；运行 go test ./... 与 go vet ./... 无异常。

十、0→1 最终实现计划

按单次完整实现执行，目标非测试 Go 有效代码约 2600 行，生产 .go 文件约 25 至 28 个，落在验收区间内。阶段一：搭建模块、配置、模型、错误码和 main 骨架。阶段二：实现 SQLite 迁移和存储 CRUD。阶段三：实现 parser 注册表、JSON/二进制解码、CRC 和两个内置解析器。阶段四：实现规则引擎和事件流路由。阶段五：实现 service 编排和 transport 四个接口。阶段六：集成 Dockerfile、smoke_test.sh 和测试，执行格式化、静态检查和全量测试。完成标准：服务真实启动，所有生产代码被 API、业务服务、后台任务或启动路径真实调用；无空实现、复制粘贴、无调用模块和死代码；服务可运行、可测试、可容器化，并符合规模限制。

代码质量与规模约束：不得用重复代码、死代码、空实现、无调用模块或无意义包装凑行数；每个生产文件、类型和函数都必须服务于文档中的真实业务路径，并由 API、业务服务、后台任务或启动流程实际使用。

本阶段最终提醒：按上面的最终规模分多轮、小批量写文件，一次完成可启动、可验收的项目。
