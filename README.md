# 会员积分账本

这是一个仅依赖 Go 标准库的内存会员积分服务。积分按来源批次入账，可设置失效时间；消费会优先扣减最早失效的有效批次，无失效时间的批次最后使用。交易编号承担幂等键职责，相同请求重放返回原结果，不同参数复用同一编号会返回冲突。

## 运行

```bash
go test ./...
go run ./cmd/server
```

服务默认监听 `:8080`，可通过 `LISTEN_ADDR` 修改。健康检查为 `GET /healthz`，完整接口见 `docs/API.md`。数据保存在进程内存中，进程退出后不会持久化。

## 容器部署

仓库使用锁定摘要的 Go 1.26.5 基础镜像，所有模块语言版本为 Go 1.21，并设置 `GOTOOLCHAIN=local`。构建脚本依赖本机已经存在的 buildx builder、基础镜像和 Go 缓存，不会联网补取缺失内容。

```bash
./build_docker.sh points-ledger:amd64 linux/amd64
./build_docker.sh points-ledger:arm64 linux/arm64
docker run --rm --network none points-ledger:amd64 /usr/local/bin/points-ledger
```

镜像默认进入 `bash`，方便在保留源码的 `/workspace` 中执行验收命令。显式运行 `/usr/local/bin/points-ledger` 后服务监听 8080 端口，需要从宿主访问时可增加 `-p 8080:8080`；无网络验收使用 `--network none`，通过容器日志确认服务成功监听后停止容器。甲方评测入口和全局 canary 说明见 `BENZHI_README.md`。

## 设计约束

- 积分使用 `int64` 整数，不接受零或负数。
- 到期时间等于当前时间时视为已失效。
- 消费余额不足时不修改任何批次或流水。
- 已消费过的入账批次不能直接撤销；消费交易可撤销并按原分配恢复批次。
- 同一原交易只能成功撤销一次。
- 流水按服务内单调序号稳定排序，分页参数 `limit` 范围为 1 到 100。
