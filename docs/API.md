# HTTP 接口

所有请求和响应都使用 JSON，账户编号位于路径中。未知 JSON 字段会被拒绝，请求体最大为 1 MiB。

## 积分入账

`POST /v1/accounts/{account}/credits`

```json
{"transaction_id":"grant-001","source":"purchase","points":100,"expires_at":"2030-12-31T00:00:00Z"}
```

`expires_at` 可省略。时间必须晚于服务可控时钟的当前时间。

## 消费积分

`POST /v1/accounts/{account}/spends`

```json
{"transaction_id":"spend-001","points":30}
```

余额不足返回 HTTP 422，且不会产生流水或部分扣减。

## 撤销交易

`POST /v1/accounts/{account}/reversals`

```json
{"transaction_id":"reversal-001","original_transaction_id":"spend-001"}
```

消费撤销会恢复原批次；已被消费的入账交易不能直接撤销。撤销交易自身不能再次撤销。

## 查询

- `GET /v1/accounts/{account}/balance` 查询当前有效余额。
- `GET /v1/accounts/{account}/transactions?offset=0&limit=50` 按稳定顺序查询流水。
- `GET /healthz` 查询进程健康状态。

错误响应使用 `{"error":"错误代码"}`。参数错误为 HTTP 400，交易不存在为 404，幂等冲突或不可撤销为 409，余额不足为 422。
